//go:build linux

package x11

import (
	"fmt"
)

// XInput2 protocol constants.
const (
	// XIQueryVersion minor opcode.
	XIMinorOpcodeQueryVersion = 47
	// XISelectEvents minor opcode.
	XIMinorOpcodeSelectEvents = 46

	// XI2 event types (evtype field in GenericEvent).
	XIRawMotion   = 17
	XITouchBegin  = 18
	XITouchUpdate = 19
	XITouchEnd    = 20

	// Device ID constants.
	XIAllDevices       = 0
	XIAllMasterDevices = 1

	// Touch event flags.
	XITouchEmulatingPointer = 1 << 17

	// Extension name for QueryExtension.
	XIExtensionName = "XInputExtension"
)

// XIExtension holds XInput2 extension state after initialization.
type XIExtension struct {
	MajorOpcode uint8  // Assigned opcode from QueryExtension
	EventBase   uint8  // Base event code
	ErrorBase   uint8  // Base error code
	MajorVer    uint16 // Negotiated major version
	MinorVer    uint16 // Negotiated minor version
}

// XIDeviceEvent represents an XI2 device event (touch, button, motion).
// Used for XI_TouchBegin, XI_TouchUpdate, XI_TouchEnd.
type XIDeviceEvent struct {
	EventType   uint16     // XI event type (XITouchBegin, etc.)
	Sequence    uint16     // Sequence number
	DeviceID    uint16     // Master device ID
	Time        Timestamp  // Server timestamp
	Detail      uint32     // Touch ID for touch events
	Root        ResourceID // Root window
	Event       ResourceID // Event window
	Child       ResourceID // Child window (or 0)
	RootX       float64    // Root-relative X (converted from FP1616)
	RootY       float64    // Root-relative Y
	EventX      float64    // Event-window-relative X
	EventY      float64    // Event-window-relative Y
	SourceID    uint16     // Physical device that generated this event
	Flags       uint32     // Event flags
	Mods        uint32     // Effective modifier mask
	ButtonsMask []byte     // Button mask
	AxisValues  []float64  // Valuator axis values (FP3232 converted)
}

func (*XIDeviceEvent) eventMarker() {}

// IsTouchEmulating returns true if this touch event is emulating pointer events.
func (e *XIDeviceEvent) IsTouchEmulating() bool {
	return e.Flags&XITouchEmulatingPointer != 0
}

// SupportsTouch reports whether the server speaks XI 2.2, the first version
// with touch events.
func (xi *XIExtension) SupportsTouch() bool {
	return xi.MajorVer > 2 || (xi.MajorVer == 2 && xi.MinorVer >= 2)
}

// InitXInput2 queries and initializes the XInput2 extension.
// Returns an error if the extension is not available or its version is
// below 2.0. Raw motion needs XI 2.0; touch needs 2.2 (see SupportsTouch).
func (c *Connection) InitXInput2() (*XIExtension, error) {
	// Step 1: QueryExtension for "XInputExtension"
	ext, err := c.QueryExtension(XIExtensionName)
	if err != nil {
		return nil, fmt.Errorf("xinput2: QueryExtension failed: %w", err)
	}
	if !ext.Present {
		return nil, fmt.Errorf("xinput2: extension not available")
	}

	xi := &XIExtension{
		MajorOpcode: ext.MajorOpcode,
		EventBase:   ext.FirstEvent,
		ErrorBase:   ext.FirstError,
	}

	// Step 2: XIQueryVersion requesting 2.2
	major, minor, err := c.xiQueryVersion(xi.MajorOpcode, 2, 2)
	if err != nil {
		return nil, fmt.Errorf("xinput2: XIQueryVersion failed: %w", err)
	}

	xi.MajorVer = major
	xi.MinorVer = minor

	if major < 2 {
		return nil, fmt.Errorf("xinput2: server version %d.%d < 2.0", major, minor)
	}

	return xi, nil
}

// xiQueryVersion sends an XIQueryVersion request and returns the server version.
func (c *Connection) xiQueryVersion(majorOpcode uint8, clientMajor, clientMinor uint16) (uint16, uint16, error) {
	e := NewEncoder(c.byteOrder)
	e.PutUint8(majorOpcode)
	e.PutUint8(XIMinorOpcodeQueryVersion)
	e.PutUint16(2) // request length: 8 bytes / 4 = 2 units
	e.PutUint16(clientMajor)
	e.PutUint16(clientMinor)

	reply, err := c.sendRequestWithReply(e.Bytes())
	if err != nil {
		return 0, 0, err
	}

	if len(reply) < 12 {
		return 0, 0, fmt.Errorf("xinput2: XIQueryVersion reply too short")
	}

	d := NewDecoder(c.byteOrder, reply[8:12])
	serverMajor, _ := d.Uint16()
	serverMinor, _ := d.Uint16()

	return serverMajor, serverMinor, nil
}

// XISelectTouchEvents enables touch event delivery on the given window.
func (c *Connection) XISelectTouchEvents(xi *XIExtension, window ResourceID) error {
	// Build event mask for XI_TouchBegin(18), XI_TouchUpdate(19), XI_TouchEnd(20)
	mask := [4]byte{}
	xiSetMask(mask[:], XITouchBegin)
	xiSetMask(mask[:], XITouchUpdate)
	xiSetMask(mask[:], XITouchEnd)

	_, err := c.sendRequest(xiSelectEventsRequest(c.byteOrder, xi.MajorOpcode, window, XIAllMasterDevices, mask))
	return err
}

// XISelectRawMotion selects XI_RawMotion from all master devices on window,
// which must be the root window (the server delivers raw events only there),
// or, with enable false, clears that selection.
func (c *Connection) XISelectRawMotion(xi *XIExtension, window ResourceID, enable bool) error {
	_, err := c.sendRequest(xiRawMotionSelectRequest(c.byteOrder, xi.MajorOpcode, window, enable))
	return err
}

// xiRawMotionSelectRequest encodes the XISelectEvents request that selects
// XI_RawMotion from all master devices on window, or clears the selection.
func xiRawMotionSelectRequest(order ByteOrder, majorOpcode uint8, window ResourceID, enable bool) []byte {
	mask := [4]byte{}
	if enable {
		xiSetMask(mask[:], XIRawMotion)
	}
	return xiSelectEventsRequest(order, majorOpcode, window, XIAllMasterDevices, mask)
}

// xiSelectEventsRequest encodes an XISelectEvents request with one 4-byte
// event mask for one device. An all-zero mask clears the device's selection.
func xiSelectEventsRequest(order ByteOrder, majorOpcode uint8, window ResourceID, deviceID uint16, mask [4]byte) []byte {
	e := NewEncoder(order)
	e.PutUint8(majorOpcode)
	e.PutUint8(XIMinorOpcodeSelectEvents)
	e.PutUint16(5) // request length: (12 + 4 + 4) / 4 = 5 units
	e.PutUint32(uint32(window))
	e.PutUint16(1)        // num_masks
	e.PutUint16(0)        // padding
	e.PutUint16(deviceID) // deviceid
	e.PutUint16(1)        // mask_len (1 x 4-byte unit)
	e.PutBytes(mask[:])
	return e.Bytes()
}

// ParseXIDeviceEvent parses an XI2 device event from a GenericEvent.
// The data must contain the full event (32-byte header + payload).
func (c *Connection) ParseXIDeviceEvent(ge *GenericEvent) (*XIDeviceEvent, error) {
	buf := ge.Data
	if len(buf) < 96 { // 32 header + 64 fixed payload minimum
		return nil, fmt.Errorf("xinput2: device event too short (%d bytes)", len(buf))
	}

	d := NewDecoder(c.byteOrder, buf)

	// GenericEvent header (32 bytes)
	_, _ = d.Uint8()          // type (35)
	_, _ = d.Uint8()          // extension
	seq, _ := d.Uint16()      // sequence number
	_, _ = d.Uint32()         // length
	evtype, _ := d.Uint16()   // XI event type
	deviceID, _ := d.Uint16() // device ID
	time, _ := d.Uint32()     // timestamp

	// Remaining 16 bytes of GenericEvent header (padding/reserved)
	_ = d.Skip(16)

	// Fixed payload (64 bytes at offset 32)
	detail, _ := d.Uint32()     // touch ID
	root, _ := d.Uint32()       // root window
	event, _ := d.Uint32()      // event window
	child, _ := d.Uint32()      // child window
	rootXRaw, _ := d.Int32()    // FP1616 root_x
	rootYRaw, _ := d.Int32()    // FP1616 root_y
	eventXRaw, _ := d.Int32()   // FP1616 event_x
	eventYRaw, _ := d.Int32()   // FP1616 event_y
	buttonsLen, _ := d.Uint16() // button mask length (4-byte units)
	valuatorsLen, _ := d.Uint16()
	sourceID, _ := d.Uint16()
	_, _ = d.Uint16() // pad0
	flags, _ := d.Uint32()

	// Modifier info (16 bytes)
	_, _ = d.Uint32() // base_mods
	_, _ = d.Uint32() // latched_mods
	_, _ = d.Uint32() // locked_mods
	effectiveMods, _ := d.Uint32()

	// Group info (4 bytes)
	_ = d.Skip(4)

	// Variable: buttons mask (buttonsLen * 4 bytes)
	var buttonsMask []byte
	if buttonsLen > 0 {
		buttonsMask, _ = d.Bytes(int(buttonsLen) * 4)
	}

	// Variable: valuators mask (valuatorsLen * 4 bytes)
	var valuatorsMask []byte
	if valuatorsLen > 0 {
		valuatorsMask, _ = d.Bytes(int(valuatorsLen) * 4)
	}

	// Variable: axis values (FP3232, 8 bytes each, one per set bit in valuators)
	numValuators := popcount(valuatorsMask)
	var axisValues []float64
	if numValuators > 0 {
		axisValues = make([]float64, numValuators)
		for i := 0; i < numValuators; i++ {
			integral, _ := d.Int32()
			frac, _ := d.Uint32()
			axisValues[i] = fp3232ToFloat64(integral, frac)
		}
	}

	return &XIDeviceEvent{
		EventType:   evtype,
		Sequence:    seq,
		DeviceID:    deviceID,
		Time:        Timestamp(time),
		Detail:      detail,
		Root:        ResourceID(root),
		Event:       ResourceID(event),
		Child:       ResourceID(child),
		RootX:       fp1616ToFloat64(rootXRaw),
		RootY:       fp1616ToFloat64(rootYRaw),
		EventX:      fp1616ToFloat64(eventXRaw),
		EventY:      fp1616ToFloat64(eventYRaw),
		SourceID:    sourceID,
		Flags:       flags,
		Mods:        effectiveMods,
		ButtonsMask: buttonsMask,
		AxisValues:  axisValues,
	}, nil
}

// XIRawEvent represents an XI2 raw event (XI_RawMotion). Raw events carry
// the device's valuator values twice: as the server processed them (pointer
// acceleration applied) and as the device reported them.
type XIRawEvent struct {
	EventType    uint16    // XI event type (XIRawMotion)
	DeviceID     uint16    // Device the event was selected for
	Time         Timestamp // Server timestamp
	Detail       uint32    // Unused for motion
	SourceID     uint16    // Physical device that generated this event
	Flags        uint32    // Event flags
	ValuatorMask []byte    // Bit i set: valuator i is present in this event
	Values       []float64 // Processed values, one per set mask bit, in bit order
	RawValues    []float64 // Unprocessed device values, one per set mask bit, in bit order
}

func (*XIRawEvent) eventMarker() {}

// RawValuator returns the raw (unaccelerated) value of valuator i and
// whether the event carries that valuator. For a relative pointer device,
// valuators 0 and 1 are its X and Y motion.
func (e *XIRawEvent) RawValuator(i int) (float64, bool) {
	index, ok := xiValuatorIndex(e.ValuatorMask, i)
	if !ok || index >= len(e.RawValues) {
		return 0, false
	}
	return e.RawValues[index], true
}

// xiValuatorIndex answers the position of valuator i among the values of an
// event with the given valuator mask, and whether the mask has valuator i.
func xiValuatorIndex(mask []byte, i int) (int, bool) {
	if i < 0 || i>>3 >= len(mask) || mask[i>>3]&(1<<(i&7)) == 0 {
		return 0, false
	}
	index := popcount(mask[:i>>3])
	below := mask[i>>3] & (1<<(i&7) - 1)
	for ; below != 0; below >>= 1 {
		index += int(below & 1)
	}
	return index, true
}

// ParseXIRawEvent parses an XI2 raw event (XI_RawMotion) from a GenericEvent.
// The data must contain the full event: the 32-byte header, then the
// valuator mask (valuators_len 4-byte units), then one FP3232 processed
// value per set mask bit, then one FP3232 raw value per set mask bit.
func (c *Connection) ParseXIRawEvent(ge *GenericEvent) (*XIRawEvent, error) {
	buf := ge.Data
	if len(buf) < 32 {
		return nil, fmt.Errorf("xinput2: raw event too short (%d bytes)", len(buf))
	}

	d := NewDecoder(c.byteOrder, buf)

	_, _ = d.Uint8()          // type (35)
	_, _ = d.Uint8()          // extension
	_, _ = d.Uint16()         // sequence number
	_, _ = d.Uint32()         // length
	evtype, _ := d.Uint16()   // XI event type
	deviceID, _ := d.Uint16() // device ID
	time, _ := d.Uint32()     // timestamp
	detail, _ := d.Uint32()   // detail
	sourceID, _ := d.Uint16() // source device ID
	valuatorsLen, _ := d.Uint16()
	flags, _ := d.Uint32()
	_ = d.Skip(4) // pad

	numValuators := 0
	var valuatorMask []byte
	if valuatorsLen > 0 {
		var err error
		valuatorMask, err = d.Bytes(int(valuatorsLen) * 4)
		if err != nil {
			return nil, fmt.Errorf("xinput2: raw event valuator mask truncated: %w", err)
		}
		numValuators = popcount(valuatorMask)
	}

	if d.Remaining() < numValuators*16 {
		return nil, fmt.Errorf("xinput2: raw event has %d valuators but %d bytes of values", numValuators, d.Remaining())
	}
	readValues := func() []float64 {
		values := make([]float64, numValuators)
		for i := range values {
			integral, _ := d.Int32()
			frac, _ := d.Uint32()
			values[i] = fp3232ToFloat64(integral, frac)
		}
		return values
	}
	values := readValues()
	rawValues := readValues()

	return &XIRawEvent{
		EventType:    evtype,
		DeviceID:     deviceID,
		Time:         Timestamp(time),
		Detail:       detail,
		SourceID:     sourceID,
		Flags:        flags,
		ValuatorMask: valuatorMask,
		Values:       values,
		RawValues:    rawValues,
	}, nil
}

// xiSetMask sets the bit for event type in the mask byte array.
func xiSetMask(mask []byte, event int) {
	mask[event>>3] |= 1 << (event & 7)
}

// fp1616ToFloat64 converts a 16.16 fixed-point value to float64.
func fp1616ToFloat64(v int32) float64 {
	return float64(v) / 65536.0
}

// fp3232ToFloat64 converts a 32.32 fixed-point value to float64.
func fp3232ToFloat64(integral int32, frac uint32) float64 {
	return float64(integral) + float64(frac)/4294967296.0
}

// popcount returns the number of set bits in a byte slice.
func popcount(mask []byte) int {
	count := 0
	for _, b := range mask {
		for b != 0 {
			count += int(b & 1)
			b >>= 1
		}
	}
	return count
}
