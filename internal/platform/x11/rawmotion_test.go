//go:build linux

package x11

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/gogpu/gpucontext"

	"github.com/gogpu/gogpu/internal/platform/eventqueue"
)

// putFP3232 writes v as a little-endian FP3232 (int32 integral, uint32 fraction).
func putFP3232(buf []byte, v float64) {
	integral := math.Floor(v)
	binary.LittleEndian.PutUint32(buf[0:4], uint32(int32(integral)))
	binary.LittleEndian.PutUint32(buf[4:8], uint32((v-integral)*4294967296.0))
}

// rawMotionEvent builds a little-endian XI_RawMotion GenericEvent with the
// given valuator mask (a multiple of 4 bytes), processed values and raw
// values, one of each per set mask bit.
func rawMotionEvent(mask []byte, values, raw []float64) *GenericEvent {
	buf := make([]byte, 32+len(mask)+16*len(values))
	buf[0] = EventGenericEvent
	buf[1] = 131
	binary.LittleEndian.PutUint16(buf[2:4], 7)
	binary.LittleEndian.PutUint32(buf[4:8], uint32((len(buf)-32)/4))
	binary.LittleEndian.PutUint16(buf[8:10], XIRawMotion)
	binary.LittleEndian.PutUint16(buf[10:12], 2)    // deviceid (master pointer)
	binary.LittleEndian.PutUint32(buf[12:16], 5000) // time
	binary.LittleEndian.PutUint32(buf[16:20], 0)    // detail
	binary.LittleEndian.PutUint16(buf[20:22], 8)    // sourceid (slave mouse)
	binary.LittleEndian.PutUint16(buf[22:24], uint16(len(mask)/4))
	binary.LittleEndian.PutUint32(buf[24:28], 0) // flags
	copy(buf[32:], mask)
	off := 32 + len(mask)
	for _, v := range values {
		putFP3232(buf[off:], v)
		off += 8
	}
	for _, v := range raw {
		putFP3232(buf[off:], v)
		off += 8
	}
	return &GenericEvent{Extension: 131, Sequence: 7, EventType: XIRawMotion, Data: buf}
}

// parsedRawMotion answers the parsed XI_RawMotion event of rawMotionEvent.
func parsedRawMotion(t *testing.T, mask []byte, values, raw []float64) *XIRawEvent {
	t.Helper()
	c := &Connection{byteOrder: LSBFirst}
	e, err := c.ParseXIRawEvent(rawMotionEvent(mask, values, raw))
	if err != nil {
		t.Fatalf("ParseXIRawEvent: %v", err)
	}
	return e
}

func TestParseXIRawEventMaskWithGaps(t *testing.T) {
	// Valuators 0, 1, 3 and 6 are set; 2, 4 and 5 are not.
	mask := []byte{0b0100_1011, 0, 0, 0}
	ge := rawMotionEvent(mask,
		[]float64{12, -6, 100, 7},        // processed (accelerated)
		[]float64{4, -2.5, 99.75, -0.25}) // raw

	c := &Connection{byteOrder: LSBFirst}
	e, err := c.ParseXIRawEvent(ge)
	if err != nil {
		t.Fatalf("ParseXIRawEvent: %v", err)
	}
	if e.EventType != XIRawMotion || e.DeviceID != 2 || e.SourceID != 8 || e.Time != 5000 {
		t.Errorf("header = type %d device %d source %d time %d, want %d 2 8 5000",
			e.EventType, e.DeviceID, e.SourceID, e.Time, XIRawMotion)
	}
	if len(e.Values) != 4 || len(e.RawValues) != 4 {
		t.Fatalf("got %d values and %d raw values, want 4 and 4", len(e.Values), len(e.RawValues))
	}
	if e.Values[0] != 12 || e.Values[1] != -6 {
		t.Errorf("processed X/Y = %v, %v, want 12, -6", e.Values[0], e.Values[1])
	}

	for _, tt := range []struct {
		valuator int
		want     float64
		ok       bool
	}{
		{0, 4, true},
		{1, -2.5, true},
		{2, 0, false},
		{3, 99.75, true},
		{4, 0, false},
		{5, 0, false},
		{6, -0.25, true},
		{7, 0, false},
		{31, 0, false},
		{32, 0, false}, // past the mask
		{-1, 0, false},
	} {
		got, ok := e.RawValuator(tt.valuator)
		if ok != tt.ok || got != tt.want {
			t.Errorf("RawValuator(%d) = %v, %v, want %v, %v", tt.valuator, got, ok, tt.want, tt.ok)
		}
	}
}

func TestParseXIRawEventTwoWordMask(t *testing.T) {
	// valuators_len 2: valuators 1, 2 and 33 are set, X (0) is not.
	mask := []byte{0b0000_0110, 0, 0, 0, 0b0000_0010, 0, 0, 0}
	ge := rawMotionEvent(mask, []float64{10, 20, 30}, []float64{1, 2, 3})

	c := &Connection{byteOrder: LSBFirst}
	e, err := c.ParseXIRawEvent(ge)
	if err != nil {
		t.Fatalf("ParseXIRawEvent: %v", err)
	}
	if _, ok := e.RawValuator(0); ok {
		t.Error("RawValuator(0) present, want absent")
	}
	if v, ok := e.RawValuator(1); !ok || v != 1 {
		t.Errorf("RawValuator(1) = %v, %v, want 1, true", v, ok)
	}
	if v, ok := e.RawValuator(2); !ok || v != 2 {
		t.Errorf("RawValuator(2) = %v, %v, want 2, true", v, ok)
	}
	if v, ok := e.RawValuator(33); !ok || v != 3 {
		t.Errorf("RawValuator(33) = %v, %v, want 3, true", v, ok)
	}
}

func TestParseXIRawEventNoValuators(t *testing.T) {
	ge := rawMotionEvent(nil, nil, nil)
	c := &Connection{byteOrder: LSBFirst}
	e, err := c.ParseXIRawEvent(ge)
	if err != nil {
		t.Fatalf("ParseXIRawEvent: %v", err)
	}
	if _, ok := e.RawValuator(0); ok {
		t.Error("RawValuator(0) present in an event without valuators")
	}
}

func TestParseXIRawEventTruncated(t *testing.T) {
	c := &Connection{byteOrder: LSBFirst}
	full := rawMotionEvent([]byte{0b11, 0, 0, 0}, []float64{1, 2}, []float64{3, 4})

	for _, n := range []int{
		0,
		31,                 // short header
		34,                 // mask cut
		36 + 16 + 8,        // raw values cut
		len(full.Data) - 1, // last byte missing
	} {
		ge := &GenericEvent{Extension: 131, EventType: XIRawMotion, Data: full.Data[:n]}
		if _, err := c.ParseXIRawEvent(ge); err == nil {
			t.Errorf("ParseXIRawEvent of %d of %d bytes: no error", n, len(full.Data))
		}
	}
}

func TestParseXIRawEventBigEndian(t *testing.T) {
	buf := make([]byte, 32+4+16)
	buf[0] = EventGenericEvent
	binary.BigEndian.PutUint16(buf[8:10], XIRawMotion)
	binary.BigEndian.PutUint16(buf[22:24], 1) // valuators_len
	buf[32] = 0b10                            // valuator 1 (Y) only
	// processed Y = 9, raw Y = -3
	binary.BigEndian.PutUint32(buf[36:40], 9)
	binary.BigEndian.PutUint32(buf[44:48], uint32(0xFFFFFFFD))

	c := &Connection{byteOrder: MSBFirst}
	e, err := c.ParseXIRawEvent(&GenericEvent{Data: buf})
	if err != nil {
		t.Fatalf("ParseXIRawEvent: %v", err)
	}
	if v, ok := e.RawValuator(1); !ok || v != -3 {
		t.Errorf("RawValuator(1) = %v, %v, want -3, true", v, ok)
	}
}

func TestXIRawMotionSelectRequest(t *testing.T) {
	want := func(mask byte) []byte {
		return []byte{
			131, XIMinorOpcodeSelectEvents, 5, 0, // opcode, minor, length
			0x44, 0x33, 0x22, 0x11, // window
			1, 0, // num_masks
			0, 0, // pad
			XIAllMasterDevices, 0, // deviceid
			1, 0, // mask_len
			0, 0, mask, 0, // XI_RawMotion is bit 17: byte 2, bit 1
		}
	}
	if got := xiRawMotionSelectRequest(LSBFirst, 131, 0x11223344, true); !bytes.Equal(got, want(0x02)) {
		t.Errorf("select request = %v, want %v", got, want(0x02))
	}
	if got := xiRawMotionSelectRequest(LSBFirst, 131, 0x11223344, false); !bytes.Equal(got, want(0)) {
		t.Errorf("deselect request = %v, want %v", got, want(0))
	}
}

func TestXIExtensionSupportsTouch(t *testing.T) {
	for _, tt := range []struct {
		major, minor uint16
		want         bool
	}{
		{2, 0, false},
		{2, 1, false},
		{2, 2, true},
		{2, 4, true},
		{3, 0, true},
	} {
		xi := &XIExtension{MajorVer: tt.major, MinorVer: tt.minor}
		if got := xi.SupportsTouch(); got != tt.want {
			t.Errorf("XI %d.%d SupportsTouch = %v, want %v", tt.major, tt.minor, got, tt.want)
		}
	}
}

func TestWantsRawMotion(t *testing.T) {
	for _, tt := range []struct {
		requested, supported bool
		mode                 int
		grabbed              bool
		want                 bool
	}{
		{true, true, 1, true, true},
		{false, true, 1, true, false}, // not asked for
		{true, false, 1, true, false}, // no XInput2
		{true, true, 0, true, false},  // normal cursor
		{true, true, 2, true, false},  // confined cursor
		{true, true, 1, false, false}, // focus lost, grab released
	} {
		if got := wantsRawMotion(tt.requested, tt.supported, tt.mode, tt.grabbed); got != tt.want {
			t.Errorf("wantsRawMotion(%v, %v, %d, %v) = %v, want %v",
				tt.requested, tt.supported, tt.mode, tt.grabbed, got, tt.want)
		}
	}
}

// wireRecorder is an X connection whose requests are recorded, not sent.
// It answers GrabPointer with Success; no other request the code under test
// sends waits for a reply.
type wireRecorder struct {
	net.Conn
	c    *Connection
	data []byte
}

func (r *wireRecorder) Write(b []byte) (int, error) {
	r.data = append(r.data, b...)
	if len(b) > 0 && b[0] == OpcodeGrabPointer {
		reply := make([]byte, 32)
		reply[0] = 1 // reply, status Success
		r.c.dispatchReply(uint16(r.c.nextSeq.Load()), reply)
	}
	return len(b), nil
}

// take answers the requests written since the last take.
func (r *wireRecorder) take() []byte {
	data := r.data
	r.data = nil
	return data
}

// newRecordedPlatform answers a Platform with one window whose requests go
// to the returned recorder.
func newRecordedPlatform() (*Platform, *wireRecorder) {
	rec := &wireRecorder{}
	conn := &Connection{
		conn:           rec,
		byteOrder:      LSBFirst,
		setup:          &SetupInfo{Screens: []ScreenInfo{{Root: 0x100}}},
		pendingReplies: make(map[uint16]chan []byte),
		done:           make(chan struct{}),
	}
	rec.c = conn
	w := &x11Window{
		window:    0x200,
		width:     200,
		height:    200,
		events:    eventqueue.New[PlatformEvent](eventqueue.DefaultCapacity),
		startTime: time.Now(),
	}
	p := &Platform{
		conn:    conn,
		xi:      &XIExtension{MajorOpcode: 131, MajorVer: 2, MinorVer: 2},
		primary: w,
		windows: map[ResourceID]*x11Window{w.window: w},
	}
	return p, rec
}

// grabAndRawRequests answers the pointer grab and XI_RawMotion selection
// requests in data, in order: "grab owner_events=0|1", "ungrab",
// "raw on|off". Other requests are left out.
func grabAndRawRequests(t *testing.T, data []byte) []string {
	t.Helper()
	var requests []string
	for len(data) >= 4 {
		n := int(binary.LittleEndian.Uint16(data[2:4])) * 4
		if n == 0 || n > len(data) {
			t.Fatalf("malformed request stream %v", data)
		}
		req := data[:n]
		switch {
		case req[0] == 131 && req[1] == XIMinorOpcodeSelectEvents:
			if root := binary.LittleEndian.Uint32(req[4:8]); root != 0x100 {
				t.Errorf("XISelectEvents on window %#x, want the root window 0x100", root)
			}
			if req[16+2]&0x02 != 0 {
				requests = append(requests, "raw on")
			} else {
				requests = append(requests, "raw off")
			}
		case req[0] == OpcodeGrabPointer:
			requests = append(requests, fmt.Sprintf("grab owner_events=%d", req[1]))
		case req[0] == OpcodeUngrabPointer:
			requests = append(requests, "ungrab")
		}
		data = data[n:]
	}
	return requests
}

func TestRawMotionSelectionFollowsLockAndFocus(t *testing.T) {
	p, rec := newRecordedPlatform()
	w := p.primary

	steps := []struct {
		name string
		do   func()
		want []string
		raw  bool // the window takes raw motion afterwards
	}{
		{"raw on, normal cursor", func() { p.SetRawMouseMotion(true) }, nil, false},
		{"lock", func() { p.SetCursorMode(1) }, []string{"grab owner_events=0", "raw on"}, true},
		{"focus out", func() { p.handleFocusOut(w) }, []string{"ungrab", "raw off"}, false},
		{"focus in", func() { p.handleFocusIn(w) }, []string{"grab owner_events=0", "raw on"}, true},
		{"raw off while locked", func() { p.SetRawMouseMotion(false) }, []string{"raw off", "grab owner_events=1"}, false},
		{"raw off again", func() { p.SetRawMouseMotion(false) }, nil, false},
		{"raw on while locked", func() { p.SetRawMouseMotion(true) }, []string{"grab owner_events=0", "raw on"}, true},
		{"confine", func() { p.SetCursorMode(2) }, []string{"grab owner_events=1", "raw off"}, false},
		{"lock again", func() { p.SetCursorMode(1) }, []string{"grab owner_events=0", "raw on"}, true},
		{"unlock", func() { p.SetCursorMode(0) }, []string{"ungrab", "raw off"}, false},
	}
	for _, step := range steps {
		step.do()
		if got := grabAndRawRequests(t, rec.take()); !slices.Equal(got, step.want) {
			t.Errorf("%s: sent %q, want %q", step.name, got, step.want)
		}
		if w.rawMotion != step.raw {
			t.Errorf("%s: window takes raw motion = %v, want %v", step.name, w.rawMotion, step.raw)
		}
	}
	if !p.RawMouseMotion() {
		t.Error("RawMouseMotion false after SetRawMouseMotion(true)")
	}
}

func TestLockWithoutRawMotionKeepsOwnerEventsGrab(t *testing.T) {
	p, rec := newRecordedPlatform()

	p.SetCursorMode(1)

	if got := grabAndRawRequests(t, rec.take()); !slices.Equal(got, []string{"grab owner_events=1"}) {
		t.Errorf("lock without raw motion sent %q, want the owner_events grab alone", got)
	}
}

func TestRawMotionUnsupportedWithoutXInput2(t *testing.T) {
	p, rec := newRecordedPlatform()
	p.xi = nil
	w := p.primary
	w.cursorMode = 1
	w.cursorGrabbed = true

	if p.RawMouseMotionSupported() {
		t.Error("RawMouseMotionSupported without XInput2")
	}
	p.SetRawMouseMotion(true)
	if data := rec.take(); len(data) != 0 {
		t.Errorf("raw motion without XInput2 sent %v", data)
	}
	if w.rawMotion {
		t.Error("window takes raw motion without XInput2")
	}
}

// popPointer answers the pointer events queued on w.
func popPointer(w *x11Window) []gpucontext.PointerEvent {
	var events []gpucontext.PointerEvent
	for {
		ev, ok := w.events.Pop()
		if !ok {
			return events
		}
		events = append(events, ev.Pointer)
	}
}

func TestLockedMotionReportsRawDeltasWhenRawIsOn(t *testing.T) {
	p, rec := newRecordedPlatform()
	w := p.primary
	w.cursorMode = 1
	w.cursorGrabbed = true
	w.cursorCenterX, w.cursorCenterY = 100, 100
	w.rawMotion = true

	// The X server moved the pointer 30,-10 (accelerated) from the center:
	// the warp brings it back, but no event is reported for it...
	p.handleMotionNotify(w, &MotionNotifyEvent{EventX: 130, EventY: 90, State: 1 << 8})
	if events := popPointer(w); len(events) != 0 {
		t.Fatalf("accelerated motion reported %+v with raw motion on", events)
	}
	if sent := rec.take(); len(sent) != 24 || sent[0] != OpcodeWarpPointer {
		t.Errorf("locked motion sent %v, want one WarpPointer", sent)
	}

	// ...the raw event for the same motion is.
	w.handleXIRawMotion(parsedRawMotion(t, []byte{0b11, 0, 0, 0}, []float64{30, -10}, []float64{15, -5}))
	events := popPointer(w)
	if len(events) != 1 {
		t.Fatalf("raw motion reported %d events, want 1", len(events))
	}
	ev := events[0]
	if ev.Type != gpucontext.PointerMove || ev.DeltaX != 15 || ev.DeltaY != -5 {
		t.Errorf("raw motion reported %v delta %v,%v, want PointerMove 15,-5", ev.Type, ev.DeltaX, ev.DeltaY)
	}
	if ev.X != 130 || ev.Y != 90 || ev.Buttons != gpucontext.ButtonsLeft || ev.Pressure != 0.5 {
		t.Errorf("raw motion event %+v, want the last pointer position and the left button", ev)
	}

	// The warp-back MotionNotify (at the center) is not motion.
	p.handleMotionNotify(w, &MotionNotifyEvent{EventX: 100, EventY: 100})
	if events := popPointer(w); len(events) != 0 {
		t.Errorf("warp-back reported %+v", events)
	}
}

func TestLockedMotionReportsAcceleratedDeltasWhenRawIsOff(t *testing.T) {
	p, rec := newRecordedPlatform()
	w := p.primary
	w.cursorMode = 1
	w.cursorGrabbed = true
	w.cursorCenterX, w.cursorCenterY = 100, 100

	p.handleMotionNotify(w, &MotionNotifyEvent{EventX: 130, EventY: 90})
	events := popPointer(w)
	if len(events) != 1 || events[0].DeltaX != 30 || events[0].DeltaY != -10 {
		t.Fatalf("locked motion reported %+v, want one event with delta 30,-10", events)
	}
	_ = rec.take()

	// A raw event arriving after the selection ended is dropped.
	w.handleXIRawMotion(parsedRawMotion(t, []byte{0b11, 0, 0, 0}, []float64{30, -10}, []float64{15, -5}))
	if events := popPointer(w); len(events) != 0 {
		t.Errorf("raw motion with raw off reported %+v", events)
	}
}

func TestRawMotionIgnoresEventsWithoutPointerAxes(t *testing.T) {
	w := &x11Window{
		cursorMode: 1,
		rawMotion:  true,
		events:     eventqueue.New[PlatformEvent](eventqueue.DefaultCapacity),
		startTime:  time.Now(),
	}

	// A smooth-scroll wheel moves valuators 2 and 3 only.
	w.handleXIRawMotion(parsedRawMotion(t, []byte{0b1100, 0, 0, 0}, []float64{1, 1}, []float64{1, 1}))
	// Zero motion on X and Y.
	w.handleXIRawMotion(parsedRawMotion(t, []byte{0b11, 0, 0, 0}, []float64{0, 0}, []float64{0, 0}))
	if events := popPointer(w); len(events) != 0 {
		t.Errorf("reported %+v for raw events without pointer motion", events)
	}

	// Y alone moves.
	w.handleXIRawMotion(parsedRawMotion(t, []byte{0b10, 0, 0, 0}, []float64{4}, []float64{2}))
	events := popPointer(w)
	if len(events) != 1 || events[0].DeltaX != 0 || events[0].DeltaY != 2 {
		t.Errorf("Y-only raw motion reported %+v, want delta 0,2", events)
	}
}
