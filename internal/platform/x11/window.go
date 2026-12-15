//go:build linux

package x11

import (
	"fmt"
	"image"
	"os"
)

// WindowConfig holds configuration for creating a window.
type WindowConfig struct {
	Title       string
	Width       uint16
	Height      uint16
	X           int16
	Y           int16
	Resizable   bool
	Fullscreen  bool
	Transparent bool
}

// X11 visual class for TrueColor (depth 24/32).
const classTrueColor = 4

// allocNone is the AllocNone value for CreateColormap: the server allocates
// color cells lazily from the colormap.
const allocNone = 0

// CreateWindow creates a new X11 window. It returns the window ID and, when
// a transparent ARGB visual was used, the matching colormap ID (0 otherwise)
// so callers can free it on teardown.
func (c *Connection) CreateWindow(config WindowConfig) (ResourceID, ResourceID, error) {
	screen := c.DefaultScreen()
	if screen == nil {
		return 0, 0, fmt.Errorf("x11: no default screen")
	}

	// Generate window ID
	windowID := c.GenerateID()
	colormap := ResourceID(0)

	// Background pixmap None, not a black BackPixel: a black BackPixel makes the X
	// server paint newly-exposed areas black on resize before the GPU repaints
	// (black flicker). None leaves the background untouched — we repaint on resize
	// and Expose. GLFW/SDL/Chromium pattern.
	valueMask := uint32(CWBackPixmap)
	depth := screen.RootDepth
	visual := screen.RootVisual

	// Event mask - listen for common events
	eventMask := uint32(
		EventMaskKeyPress |
			EventMaskKeyRelease |
			EventMaskButtonPress |
			EventMaskButtonRelease |
			EventMaskPointerMotion |
			EventMaskExposure |
			EventMaskStructureNotify |
			EventMaskFocusChange |
			EventMaskEnterWindow |
			EventMaskLeaveWindow |
			EventMaskPropertyChange)

	// Value list (order matters — must match ascending bit order in valueMask).
	// CWBackPixmap = None — no background fill on resize (anti-flicker).
	valueList := []uint32{0}

	// Per-pixel alpha: create the window with a 32-bit ARGB visual and a
	// matching colormap so the compositor can blend the surface alpha
	// against the desktop (GLFW/SDL3 pattern, ADR-060). Falls back to the
	// root visual when no ARGB visual is available — transparency then
	// silently degrades to opaque.
	if config.Transparent {
		if argb, argbDepth, ok := findARGBVisual(screen); ok {
			cmap := c.GenerateID()
			if err := c.CreateColormap(cmap, screen.Root, argb.VisualID, allocNone); err != nil {
				return 0, 0, err
			}
			colormap = cmap
			depth = argbDepth
			visual = argb.VisualID
			// X11 requires CWBorderPixel when the window depth differs from
			// the root visual; omitting it makes XCreateWindow return BadMatch
			// (winit sets border_pixel(0) for the same reason).
			valueMask |= CWBorderPixel
			valueList = append(valueList, 0) // CWBorderPixel = 0
			valueMask |= CWColormap
		}
	}

	valueMask |= CWEventMask
	valueList = append(valueList, eventMask) // CWEventMask
	if colormap != 0 {
		valueList = append(valueList, uint32(colormap)) // CWColormap
	}

	req := encodeCreateWindowRequest(
		c.byteOrder, windowID, screen.Root,
		config.X, config.Y, config.Width, config.Height,
		depth, visual, valueMask, valueList,
	)

	if _, err := c.sendRequest(req); err != nil {
		return 0, 0, fmt.Errorf("x11: CreateWindow failed: %w", err)
	}

	return windowID, colormap, nil
}

// encodeCreateWindowRequest builds the CreateWindow request body.
// Request length = 8 + len(valueList) in 4-byte units.
func encodeCreateWindowRequest(bo ByteOrder, windowID ResourceID, parent ResourceID, x, y int16, width, height uint16, depth uint8, visual uint32, valueMask uint32, valueList []uint32) []byte {
	e := NewEncoder(bo)
	e.PutUint8(OpcodeCreateWindow)
	e.PutUint8(depth) // depth
	e.PutUint16(uint16(8 + len(valueList)))
	e.PutUint32(uint32(windowID))
	e.PutUint32(uint32(parent))
	e.PutInt16(x)
	e.PutInt16(y)
	e.PutUint16(width)
	e.PutUint16(height)
	e.PutUint16(0) // border width
	e.PutUint16(WindowClassInputOutput)
	e.PutUint32(visual)
	e.PutUint32(valueMask)
	for _, v := range valueList {
		e.PutUint32(v)
	}
	return e.Bytes()
}

// findARGBVisual returns a 32-bit TrueColor visual whose RGB masks leave
// the top byte free for alpha, plus its depth. Returns ok=false when the
// screen has no ARGB visual so callers can fall back to the root visual.
func findARGBVisual(screen *ScreenInfo) (VisualType, uint8, bool) {
	if screen == nil {
		return VisualType{}, 0, false
	}
	for _, depth := range screen.Depths {
		if depth.Depth != 32 {
			continue
		}
		for _, v := range depth.Visuals {
			if v.Class != classTrueColor {
				continue
			}
			mask := v.RedMask | v.GreenMask | v.BlueMask
			// A 32-bit TrueColor visual without alpha covers all 32 bits;
			// an ARGB visual leaves the top byte unoccupied.
			if mask != 0 && mask != 0xFFFFFFFF {
				return v, depth.Depth, true
			}
		}
	}
	return VisualType{}, 0, false
}

// createColormapRequest builds the CreateColormap request body.
// Wire format: opcode, unused, length=5, colormap, window, visual, alloc, pad.
func createColormapRequest(bo ByteOrder, id, window ResourceID, visual uint32, alloc uint8) []byte {
	e := NewEncoder(bo)
	e.PutUint8(OpcodeCreateColormap)
	e.PutUint8(0)  // unused
	e.PutUint16(5) // length: 20 bytes / 4
	e.PutUint32(uint32(id))
	e.PutUint32(uint32(window))
	e.PutUint32(visual)
	e.PutUint8(alloc)
	e.PutPad()
	return e.Bytes()
}

// CreateColormap creates a colormap for the given visual.
func (c *Connection) CreateColormap(id, window ResourceID, visual uint32, alloc uint8) error {
	req := createColormapRequest(c.byteOrder, id, window, visual, alloc)
	if _, err := c.sendRequest(req); err != nil {
		return fmt.Errorf("x11: CreateColormap failed: %w", err)
	}
	return nil
}

// FreeColormap frees a colormap resource.
func (c *Connection) FreeColormap(colormap ResourceID) error {
	req := createFreeColormapRequest(c.byteOrder, colormap)
	if _, err := c.sendRequest(req); err != nil {
		return fmt.Errorf("x11: FreeColormap failed: %w", err)
	}
	return nil
}

// createFreeColormapRequest builds the FreeColormap request body.
// Wire format: opcode, unused, length=2, colormap.
func createFreeColormapRequest(bo ByteOrder, colormap ResourceID) []byte {
	e := NewEncoder(bo)
	e.PutUint8(OpcodeFreeColormap)
	e.PutUint8(0)  // unused
	e.PutUint16(2) // length
	e.PutUint32(uint32(colormap))
	return e.Bytes()
}

// MapWindow makes a window visible.
func (c *Connection) MapWindow(window ResourceID) error {
	e := NewEncoder(c.byteOrder)
	e.PutUint8(OpcodeMapWindow)
	e.PutUint8(0)  // unused
	e.PutUint16(2) // length
	e.PutUint32(uint32(window))

	if _, err := c.sendRequest(e.Bytes()); err != nil {
		return fmt.Errorf("x11: MapWindow failed: %w", err)
	}
	return nil
}

// UnmapWindow hides a window.
func (c *Connection) UnmapWindow(window ResourceID) error {
	e := NewEncoder(c.byteOrder)
	e.PutUint8(OpcodeUnmapWindow)
	e.PutUint8(0)  // unused
	e.PutUint16(2) // length
	e.PutUint32(uint32(window))

	if _, err := c.sendRequest(e.Bytes()); err != nil {
		return fmt.Errorf("x11: UnmapWindow failed: %w", err)
	}
	return nil
}

// DestroyWindow destroys a window.
func (c *Connection) DestroyWindow(window ResourceID) error {
	e := NewEncoder(c.byteOrder)
	e.PutUint8(OpcodeDestroyWindow)
	e.PutUint8(0)  // unused
	e.PutUint16(2) // length
	e.PutUint32(uint32(window))

	if _, err := c.sendRequest(e.Bytes()); err != nil {
		return fmt.Errorf("x11: DestroyWindow failed: %w", err)
	}
	return nil
}

// ChangeProperty changes a window property.
func (c *Connection) ChangeProperty(window ResourceID, property, propType Atom, format uint8, mode uint8, data []byte) error {
	dataLen := len(data)
	// Number of data elements (based on format)
	var numElements uint32
	switch format {
	case 8:
		numElements = uint32(dataLen)
	case 16:
		numElements = uint32(dataLen / 2)
	case 32:
		numElements = uint32(dataLen / 4)
	default:
		return fmt.Errorf("x11: invalid property format %d", format)
	}

	// Request length in 4-byte units
	reqLen := uint16(6 + (dataLen+3)/4)

	e := NewEncoder(c.byteOrder)
	e.PutUint8(OpcodeChangeProperty)
	e.PutUint8(mode)
	e.PutUint16(reqLen)
	e.PutUint32(uint32(window))
	e.PutUint32(uint32(property))
	e.PutUint32(uint32(propType))
	e.PutUint8(format)
	e.PutPadN(3) // unused
	e.PutUint32(numElements)
	e.PutBytes(data)
	e.PutPad()

	if _, err := c.sendRequest(e.Bytes()); err != nil {
		return fmt.Errorf("x11: ChangeProperty failed: %w", err)
	}
	return nil
}

// SetWindowTitle sets the window title using both WM_NAME and _NET_WM_NAME.
func (c *Connection) SetWindowTitle(window ResourceID, title string, atoms *StandardAtoms) error {
	titleBytes := []byte(title)

	// Set WM_NAME (legacy, STRING type)
	if err := c.ChangeProperty(window, AtomWMName, AtomString, 8, PropModeReplace, titleBytes); err != nil {
		return err
	}

	// Set _NET_WM_NAME (modern, UTF8_STRING type)
	if atoms.NetWMName != AtomNone && atoms.UTF8String != AtomNone {
		if err := c.ChangeProperty(window, atoms.NetWMName, atoms.UTF8String, 8, PropModeReplace, titleBytes); err != nil {
			return err
		}
	}

	return nil
}

// SetWMProtocols sets the WM_PROTOCOLS property to receive WM_DELETE_WINDOW events.
func (c *Connection) SetWMProtocols(window ResourceID, atoms *StandardAtoms) error {
	// Build array of atoms we want to receive (4 bytes per atom)
	protocols := make([]byte, 0, 4)

	// Add WM_DELETE_WINDOW
	protocols = append(protocols, byte(atoms.WMDeleteWindow), byte(atoms.WMDeleteWindow>>8),
		byte(atoms.WMDeleteWindow>>16), byte(atoms.WMDeleteWindow>>24))

	return c.ChangeProperty(window, atoms.WMProtocols, AtomAtom, 32, PropModeReplace, protocols)
}

// SetWMClass sets the WM_CLASS property (instance name and class name).
func (c *Connection) SetWMClass(window ResourceID, instanceName, className string) error {
	// WM_CLASS is two null-terminated strings concatenated
	data := []byte(instanceName)
	data = append(data, 0)
	data = append(data, []byte(className)...)
	data = append(data, 0)

	return c.ChangeProperty(window, AtomWMClass, AtomString, 8, PropModeReplace, data)
}

// SetWMPID sets the _NET_WM_PID property.
func (c *Connection) SetWMPID(window ResourceID, atoms *StandardAtoms) error {
	if atoms.NetWMPID == AtomNone {
		return nil
	}

	pid := uint32(os.Getpid())
	data := []byte{
		byte(pid),
		byte(pid >> 8),
		byte(pid >> 16),
		byte(pid >> 24),
	}

	return c.ChangeProperty(window, atoms.NetWMPID, AtomCardinal, 32, PropModeReplace, data)
}

// SetNetWMWindowType sets the _NET_WM_WINDOW_TYPE property.
func (c *Connection) SetNetWMWindowType(window ResourceID, windowType Atom, atoms *StandardAtoms) error {
	if atoms.NetWMWindowType == AtomNone {
		return nil
	}

	data := []byte{
		byte(windowType),
		byte(windowType >> 8),
		byte(windowType >> 16),
		byte(windowType >> 24),
	}

	return c.ChangeProperty(window, atoms.NetWMWindowType, AtomAtom, 32, PropModeReplace, data)
}

// SetNetWMIcon sets the _NET_WM_ICON property so window managers display
// the application icon in taskbars and window decorations.
// EWMH format: [width, height, w*h ARGB pixels] as CARDINAL/32,
// each pixel 0xAARRGGBB, non-premultiplied.
func (c *Connection) SetNetWMIcon(window ResourceID, atoms *StandardAtoms, img image.Image) error {
	if atoms.NetWMIcon == AtomNone || img == nil {
		return nil
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w == 0 || h == 0 {
		return nil
	}
	data := make([]byte, (2+w*h)*4)
	put := func(off int, v uint32) {
		data[off] = byte(v)
		data[off+1] = byte(v >> 8)
		data[off+2] = byte(v >> 16)
		data[off+3] = byte(v >> 24)
	}
	put(0, uint32(w))
	put(4, uint32(h))
	off := 8
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r16, g16, b16, a16 := img.At(x, y).RGBA()
			var argb uint32
			if a16 > 0 {
				a8 := a16 >> 8
				argb = (a8 << 24) | ((r16 * 255 / a16) << 16) | ((g16 * 255 / a16) << 8) | (b16 * 255 / a16)
			}
			put(off, argb)
			off += 4
		}
	}
	return c.ChangeProperty(window, atoms.NetWMIcon, AtomCardinal, 32, PropModeReplace, data)
}

// GetProperty reads a window property.
// It returns the property value as raw bytes, the actual type atom, and the format (8/16/32).
// If the property does not exist, it returns nil data with no error.
func (c *Connection) GetProperty(window ResourceID, property, reqType Atom, longOffset, longLength uint32, deleteAfter bool) (data []byte, actualType Atom, format uint8, err error) {
	var deleteByte uint8
	if deleteAfter {
		deleteByte = 1
	}

	e := NewEncoder(c.byteOrder)
	e.PutUint8(OpcodeGetProperty)
	e.PutUint8(deleteByte)
	e.PutUint16(6) // length = 6 4-byte units
	e.PutUint32(uint32(window))
	e.PutUint32(uint32(property))
	e.PutUint32(uint32(reqType))
	e.PutUint32(longOffset)
	e.PutUint32(longLength)

	reply, err := c.sendRequestWithReply(e.Bytes())
	if err != nil {
		return nil, AtomNone, 0, fmt.Errorf("x11: GetProperty failed: %w", err)
	}

	// Reply format:
	// [1:reply][1:format][2:seq][4:replyLength][4:type][4:bytesAfter][4:valueLength][12:unused][value...]
	if len(reply) < 32 {
		return nil, AtomNone, 0, fmt.Errorf("x11: GetProperty reply too short (%d bytes)", len(reply))
	}

	format = reply[1]
	d := NewDecoder(c.byteOrder, reply[8:])
	typeAtom, _ := d.Uint32()
	actualType = Atom(typeAtom)
	_, _ = d.Uint32() // bytesAfter
	valueLen, _ := d.Uint32()

	if actualType == AtomNone || valueLen == 0 {
		return nil, actualType, format, nil
	}

	// Value data starts at byte 32
	var dataLen uint32
	switch format {
	case 8:
		dataLen = valueLen
	case 16:
		dataLen = valueLen * 2
	case 32:
		dataLen = valueLen * 4
	}

	if uint32(len(reply)) < 32+dataLen {
		return nil, actualType, format, fmt.Errorf("x11: GetProperty reply data truncated")
	}

	return reply[32 : 32+dataLen], actualType, format, nil
}

// ConfigureWindow configures window position and size.
func (c *Connection) ConfigureWindow(window ResourceID, x, y int16, width, height uint16) error {
	// Value mask bits
	const (
		ConfigX      = 1 << 0
		ConfigY      = 1 << 1
		ConfigWidth  = 1 << 2
		ConfigHeight = 1 << 3
	)

	valueMask := uint16(ConfigX | ConfigY | ConfigWidth | ConfigHeight)

	e := NewEncoder(c.byteOrder)
	e.PutUint8(OpcodeConfigureWindow)
	e.PutUint8(0)  // unused
	e.PutUint16(7) // length: 3 header + 4 values = 7 4-byte units
	e.PutUint32(uint32(window))
	e.PutUint16(valueMask)
	e.PutUint16(0) // unused
	e.PutUint32(uint32(x))
	e.PutUint32(uint32(y))
	e.PutUint32(uint32(width))
	e.PutUint32(uint32(height))

	if _, err := c.sendRequest(e.Bytes()); err != nil {
		return fmt.Errorf("x11: ConfigureWindow failed: %w", err)
	}
	return nil
}

// moveWindowRequest builds the ConfigureWindow request body for a
// position-only change (X and Y value masks).
func moveWindowRequest(bo ByteOrder, window ResourceID, x, y int16) []byte {
	const (
		ConfigX = 1 << 0
		ConfigY = 1 << 1
	)
	valueMask := uint16(ConfigX | ConfigY)

	e := NewEncoder(bo)
	e.PutUint8(OpcodeConfigureWindow)
	e.PutUint8(0)  // unused
	e.PutUint16(5) // length: 3 header + 2 values = 5 4-byte units
	e.PutUint32(uint32(window))
	e.PutUint16(valueMask)
	e.PutUint16(0) // unused
	e.PutUint32(uint32(x))
	e.PutUint32(uint32(y))
	return e.Bytes()
}

// MoveWindow changes only the window position (physical pixels) without
// altering its size. Uses ConfigureWindow with the X and Y value masks.
func (c *Connection) MoveWindow(window ResourceID, x, y int16) error {
	req := moveWindowRequest(c.byteOrder, window, x, y)
	if _, err := c.sendRequest(req); err != nil {
		return fmt.Errorf("x11: MoveWindow failed: %w", err)
	}
	return nil
}

// ResizeWindow changes only the width and height of a window without
// altering its position. Uses ConfigureWindow with Width+Height value mask.
func (c *Connection) ResizeWindow(window ResourceID, width, height uint16) error {
	const (
		ConfigWidth  = 1 << 2
		ConfigHeight = 1 << 3
	)

	valueMask := uint16(ConfigWidth | ConfigHeight)

	e := NewEncoder(c.byteOrder)
	e.PutUint8(OpcodeConfigureWindow)
	e.PutUint8(0)  // unused
	e.PutUint16(5) // length: 3 header + 2 values = 5 4-byte units
	e.PutUint32(uint32(window))
	e.PutUint16(valueMask)
	e.PutUint16(0) // unused
	e.PutUint32(uint32(width))
	e.PutUint32(uint32(height))

	if _, err := c.sendRequest(e.Bytes()); err != nil {
		return fmt.Errorf("x11: ResizeWindow failed: %w", err)
	}
	return nil
}

// GetGeometry gets window geometry.
func (c *Connection) GetGeometry(drawable ResourceID) (x, y int16, width, height uint16, err error) {
	e := NewEncoder(c.byteOrder)
	e.PutUint8(OpcodeGetGeometry)
	e.PutUint8(0)  // unused
	e.PutUint16(2) // length
	e.PutUint32(uint32(drawable))

	reply, err := c.sendRequestWithReply(e.Bytes())
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("x11: GetGeometry failed: %w", err)
	}

	// Parse reply
	// Reply: [1][depth:1][seq:2][length:4][root:4][x:2][y:2][width:2][height:2][border:2][unused:2]
	if len(reply) < 24 {
		return 0, 0, 0, 0, fmt.Errorf("x11: GetGeometry reply too short")
	}

	d := NewDecoder(c.byteOrder, reply[12:])
	x, _ = d.Int16()
	y, _ = d.Int16()
	width, _ = d.Uint16()
	height, _ = d.Uint16()

	return x, y, width, height, nil
}

// SetInputFocus sets the input focus to a window.
func (c *Connection) SetInputFocus(window ResourceID, revertTo uint8, time Timestamp) error {
	e := NewEncoder(c.byteOrder)
	e.PutUint8(OpcodeSetInputFocus)
	e.PutUint8(revertTo)
	e.PutUint16(3) // length
	e.PutUint32(uint32(window))
	e.PutUint32(uint32(time))

	if _, err := c.sendRequest(e.Bytes()); err != nil {
		return fmt.Errorf("x11: SetInputFocus failed: %w", err)
	}
	return nil
}

// Revert to values for SetInputFocus.
const (
	RevertToNone        = 0
	RevertToPointerRoot = 1
	RevertToParent      = 2
)

// WMSizeHints holds the size constraint flags and values for WM_NORMAL_HINTS.
// Fields follow the ICCCM XSizeHints wire layout (18 × CARD32 = 72 bytes).
type WMSizeHints struct {
	// PMinSize and PMaxSize flag bits.
	Flags     uint32
	_         [4]uint32 // obsolete x, y, width, height
	MinWidth  uint32
	MinHeight uint32
	MaxWidth  uint32
	MaxHeight uint32
	_         [6]uint32 // width_inc, height_inc, min/max aspect, base size
	WinGrav   uint32
}

const (
	wmSizeHintsPMinSize = 1 << 4 // ICCCM PMinSize flag
	wmSizeHintsPMaxSize = 1 << 5 // ICCCM PMaxSize flag
)

// SetWMSizeHints sets WM_NORMAL_HINTS on the window to apply min/max size constraints.
// Pass 0 for a value to clear that constraint (its flag bit will not be set).
func (c *Connection) SetWMSizeHints(window ResourceID, minW, minH, maxW, maxH int) error {
	var h WMSizeHints
	if minW > 0 || minH > 0 {
		h.Flags |= wmSizeHintsPMinSize
		h.MinWidth = uint32(minW)
		h.MinHeight = uint32(minH)
	}
	if maxW > 0 || maxH > 0 {
		h.Flags |= wmSizeHintsPMaxSize
		h.MaxWidth = uint32(maxW)
		h.MaxHeight = uint32(maxH)
	}

	// 18 × 4 bytes = 72 bytes.
	data := make([]byte, 72)
	bo := c.byteOrder
	e := NewEncoder(bo)
	e.PutUint32(h.Flags)
	for range 4 {
		e.PutUint32(0) // obsolete
	}
	e.PutUint32(h.MinWidth)
	e.PutUint32(h.MinHeight)
	e.PutUint32(h.MaxWidth)
	e.PutUint32(h.MaxHeight)
	for range 6 {
		e.PutUint32(0) // inc, aspect, base
	}
	e.PutUint32(h.WinGrav)
	copy(data, e.Bytes())

	return c.ChangeProperty(window, AtomWMNormalHints, AtomWMSizeHints, 32, PropModeReplace, data)
}

// MotifWMHints structure for setting window decorations.
type MotifWMHints struct {
	Flags       uint32
	Functions   uint32
	Decorations uint32
	InputMode   int32
	Status      uint32
}

// Motif hint flags.
const (
	MotifHintsFunctions   = 1 << 0
	MotifHintsDecorations = 1 << 1
	MotifHintsInputMode   = 1 << 2
	MotifHintsStatus      = 1 << 3
)

// Motif decoration flags.
const (
	MotifDecorAll      = 1 << 0
	MotifDecorBorder   = 1 << 1
	MotifDecorResizeH  = 1 << 2
	MotifDecorTitle    = 1 << 3
	MotifDecorMenu     = 1 << 4
	MotifDecorMinimize = 1 << 5
	MotifDecorMaximize = 1 << 6
)

// SetMotifWMHints sets the _MOTIF_WM_HINTS property for window decorations.
func (c *Connection) SetMotifWMHints(window ResourceID, hints *MotifWMHints, atoms *StandardAtoms) error {
	if atoms.MotifWMHints == AtomNone {
		return nil
	}

	data := make([]byte, 20)
	c.putUint32LE(data[0:4], hints.Flags)
	c.putUint32LE(data[4:8], hints.Functions)
	c.putUint32LE(data[8:12], hints.Decorations)
	c.putUint32LE(data[12:16], uint32(hints.InputMode))
	c.putUint32LE(data[16:20], hints.Status)

	return c.ChangeProperty(window, atoms.MotifWMHints, atoms.MotifWMHints, 32, PropModeReplace, data)
}

// putUint32LE writes a uint32 in little-endian format.
func (c *Connection) putUint32LE(b []byte, v uint32) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
	b[2] = byte(v >> 16)
	b[3] = byte(v >> 24)
}

// SetWindowBorderless removes window decorations (borderless window).
func (c *Connection) SetWindowBorderless(window ResourceID, atoms *StandardAtoms) error {
	hints := &MotifWMHints{
		Flags:       MotifHintsDecorations,
		Decorations: 0, // No decorations
	}
	return c.SetMotifWMHints(window, hints, atoms)
}

// SetFullscreen sets window to fullscreen state using _NET_WM_STATE.
func (c *Connection) SetFullscreen(window ResourceID, fullscreen bool, atoms *StandardAtoms) error {
	if atoms.NetWMState == AtomNone || atoms.NetWMStateFullscreen == AtomNone {
		return nil
	}

	// Send _NET_WM_STATE client message to window manager
	var action uint32
	if fullscreen {
		action = 1 // _NET_WM_STATE_ADD
	} else {
		action = 0 // _NET_WM_STATE_REMOVE
	}

	return c.SendClientMessage(window, c.RootWindow(), atoms.NetWMState,
		action, uint32(atoms.NetWMStateFullscreen), 0, 0, 0)
}

// _NET_WM_STATE ClientMessage actions (EWMH 1.3.1).
const (
	netWMStateRemove uint32 = 0 // _NET_WM_STATE_REMOVE
	netWMStateAdd    uint32 = 1 // _NET_WM_STATE_ADD
)

// maximizeStateRequest encodes the _NET_WM_STATE SendEvent that adds or
// removes _NET_WM_STATE_MAXIMIZED_VERT and _HORZ in one ClientMessage to the
// root window: data[0] is the action, data[1] and data[2] the two atoms
// (EWMH 1.3.1).
func maximizeStateRequest(bo ByteOrder, window, root ResourceID, netWMState Atom, action uint32, vert, horz Atom) []byte {
	return clientMessageRequest(bo, window, root, netWMState,
		EventMaskSubstructureNotify|EventMaskSubstructureRedirect,
		[5]uint32{action, uint32(vert), uint32(horz), 0, 0})
}

// setMaximizedState sends the _NET_WM_STATE ClientMessage with action for
// _NET_WM_STATE_MAXIMIZED_VERT and _HORZ. Without the EWMH atoms it does
// nothing.
func (c *Connection) setMaximizedState(window ResourceID, atoms *StandardAtoms, action uint32) error {
	if atoms == nil || atoms.NetWMState == AtomNone ||
		atoms.NetWMStateMaximizedVert == AtomNone || atoms.NetWMStateMaximizedHorz == AtomNone {
		return nil
	}
	if _, err := c.sendRequest(maximizeStateRequest(c.byteOrder, window, c.RootWindow(), atoms.NetWMState,
		action, atoms.NetWMStateMaximizedVert, atoms.NetWMStateMaximizedHorz)); err != nil {
		return fmt.Errorf("x11: SendEvent failed: %w", err)
	}
	return nil
}

// Unmaximize removes _NET_WM_STATE_MAXIMIZED_VERT and _HORZ via a client
// message so the window manager releases its maximized geometry constraint.
// Both atoms are sent in one message (data1 + data2) per EWMH spec.
func (c *Connection) Unmaximize(window ResourceID, atoms *StandardAtoms) error {
	return c.setMaximizedState(window, atoms, netWMStateRemove)
}

// Maximize adds _NET_WM_STATE_MAXIMIZED_VERT and _HORZ via a client message
// so the window manager maximizes the window. Both atoms go in one message
// (data1 + data2) per EWMH spec.
func (c *Connection) Maximize(window ResourceID, atoms *StandardAtoms) error {
	return c.setMaximizedState(window, atoms, netWMStateAdd)
}

// SendClientMessage sends a ClientMessage event to a window with
// SubstructureNotify|SubstructureRedirect mask (for WM messages to root).
func (c *Connection) SendClientMessage(window, target ResourceID, msgType Atom, data0, data1, data2, data3, data4 uint32) error {
	return c.sendClientMessageWithMask(window, target, msgType,
		EventMaskSubstructureNotify|EventMaskSubstructureRedirect,
		data0, data1, data2, data3, data4)
}

// SendClientMessageDirect sends a ClientMessage with event_mask=0.
// Required for XDND protocol — target windows don't select SubstructureRedirect,
// so the X server silently drops events with that mask. All enterprise references
// (Qt6, GTK4, SDL3, winit) use event_mask=0 for XDND messages.
func (c *Connection) SendClientMessageDirect(window, target ResourceID, msgType Atom, data0, data1, data2, data3, data4 uint32) error {
	return c.sendClientMessageWithMask(window, target, msgType, 0,
		data0, data1, data2, data3, data4)
}

func (c *Connection) sendClientMessageWithMask(window, target ResourceID, msgType Atom, eventMask uint32, data0, data1, data2, data3, data4 uint32) error {
	req := clientMessageRequest(c.byteOrder, window, target, msgType, eventMask, [5]uint32{data0, data1, data2, data3, data4})
	if _, err := c.sendRequest(req); err != nil {
		return fmt.Errorf("x11: SendEvent failed: %w", err)
	}
	return nil
}

// clientMessageRequest encodes a SendEvent request (opcode 25) that delivers
// a format-32 ClientMessage about window to target.
func clientMessageRequest(bo ByteOrder, window, target ResourceID, msgType Atom, eventMask uint32, data [5]uint32) []byte {
	eventData := make([]byte, 32)
	eventData[0] = EventClientMessage | 0x80 // synthetic flag
	eventData[1] = 32                        // format: 32-bit
	putUint32LE(eventData[4:8], uint32(window))
	putUint32LE(eventData[8:12], uint32(msgType))
	for i, v := range data {
		putUint32LE(eventData[12+4*i:16+4*i], v)
	}

	e := NewEncoder(bo)
	e.PutUint8(OpcodeSendEvent)
	e.PutUint8(0)   // propagate = false
	e.PutUint16(11) // length = 11 4-byte units
	e.PutUint32(uint32(target))
	e.PutUint32(eventMask)
	e.PutBytes(eventData)
	return e.Bytes()
}

// wmStateIconic is IconicState, the ICCCM 4.1.3.1 WM_STATE value of an
// iconified window (NormalState is 1, WithdrawnState 0). The window manager
// keeps WM_STATE on each top-level window it manages; a client asks for
// IconicState with WM_CHANGE_STATE.
const wmStateIconic = 3

// iconifyRequest encodes what Xlib's XIconifyWindow sends (ICCCM 4.1.4): a
// WM_CHANGE_STATE ClientMessage with IconicState, sent to the root window
// with SubstructureRedirect|SubstructureNotify so the window manager gets it.
func iconifyRequest(bo ByteOrder, window, root ResourceID, wmChangeState Atom) []byte {
	return clientMessageRequest(bo, window, root, wmChangeState,
		EventMaskSubstructureNotify|EventMaskSubstructureRedirect,
		[5]uint32{wmStateIconic})
}

// IconifyWindow asks the window manager to iconify (minimize) window. With
// no window manager running, nobody acts on the request.
func (c *Connection) IconifyWindow(window ResourceID, atoms *StandardAtoms) error {
	if atoms == nil || atoms.WMChangeState == AtomNone {
		return nil
	}
	if _, err := c.sendRequest(iconifyRequest(c.byteOrder, window, c.RootWindow(), atoms.WMChangeState)); err != nil {
		return fmt.Errorf("x11: IconifyWindow failed: %w", err)
	}
	return nil
}

// wmStateIsIconic reports whether a WM_STATE property value (format 32:
// state, icon window) says IconicState. A missing or short value is not
// iconic.
func wmStateIsIconic(bo ByteOrder, data []byte) bool {
	if len(data) < 4 {
		return false
	}
	state, _ := NewDecoder(bo, data).Uint32()
	return state == wmStateIconic
}

// atomListHas reports whether a format-32 ATOM list property value, such as
// _NET_WM_STATE, contains atom.
func atomListHas(bo ByteOrder, data []byte, atom Atom) bool {
	if atom == AtomNone {
		return false
	}
	d := NewDecoder(bo, data)
	for range len(data) / 4 {
		v, err := d.Uint32()
		if err != nil {
			return false
		}
		if Atom(v) == atom {
			return true
		}
	}
	return false
}

// SetSelectionOwner sets the owner of a selection (opcode 22).
// Use owner=0 to release ownership. Timestamp 0 means CurrentTime.
func (c *Connection) SetSelectionOwner(selection Atom, owner ResourceID, timestamp Timestamp) error {
	e := NewEncoder(c.byteOrder)
	e.PutUint8(OpcodeSetSelectionOwner)
	e.PutUint8(0)  // unused
	e.PutUint16(4) // length = 4 (4-byte units)
	e.PutUint32(uint32(owner))
	e.PutUint32(uint32(selection))
	e.PutUint32(uint32(timestamp))

	if _, err := c.sendRequest(e.Bytes()); err != nil {
		return fmt.Errorf("x11: SetSelectionOwner failed: %w", err)
	}
	return nil
}

// GetSelectionOwner returns the current owner of a selection (opcode 23).
// Returns 0 if no owner.
func (c *Connection) GetSelectionOwner(selection Atom) (ResourceID, error) {
	e := NewEncoder(c.byteOrder)
	e.PutUint8(OpcodeGetSelectionOwner)
	e.PutUint8(0)  // unused
	e.PutUint16(2) // length = 2 (4-byte units)
	e.PutUint32(uint32(selection))

	reply, err := c.sendRequestWithReply(e.Bytes())
	if err != nil {
		return 0, fmt.Errorf("x11: GetSelectionOwner failed: %w", err)
	}

	// Reply: [1:reply][1:unused][2:seq][4:length=0][4:owner][20:unused]
	if len(reply) < 12 {
		return 0, fmt.Errorf("x11: GetSelectionOwner reply too short")
	}

	d := NewDecoder(c.byteOrder, reply[8:12])
	owner, _ := d.Uint32()
	return ResourceID(owner), nil
}

// ConvertSelection requests conversion of a selection to a target type (opcode 24).
// The result will be delivered as a SelectionNotify event.
func (c *Connection) ConvertSelection(requestor ResourceID, selection, target, property Atom, timestamp Timestamp) error {
	e := NewEncoder(c.byteOrder)
	e.PutUint8(OpcodeConvertSelection)
	e.PutUint8(0)  // unused
	e.PutUint16(6) // length = 6 (4-byte units)
	e.PutUint32(uint32(requestor))
	e.PutUint32(uint32(selection))
	e.PutUint32(uint32(target))
	e.PutUint32(uint32(property))
	e.PutUint32(uint32(timestamp))

	if _, err := c.sendRequest(e.Bytes()); err != nil {
		return fmt.Errorf("x11: ConvertSelection failed: %w", err)
	}
	return nil
}

// SendEvent sends a raw event to a destination window (opcode 25).
// eventData must be exactly 32 bytes. propagate controls whether the event
// propagates up the window hierarchy. eventMask selects which clients receive it.
func (c *Connection) SendEvent(destination ResourceID, propagate bool, eventMask uint32, eventData []byte) error {
	if len(eventData) != 32 {
		return fmt.Errorf("x11: SendEvent requires 32-byte event data, got %d", len(eventData))
	}

	var propagateByte uint8
	if propagate {
		propagateByte = 1
	}

	e := NewEncoder(c.byteOrder)
	e.PutUint8(OpcodeSendEvent)
	e.PutUint8(propagateByte)
	e.PutUint16(11) // length = 11 (4-byte units): 1+1+2+4+4+32 = 44 bytes / 4
	e.PutUint32(uint32(destination))
	e.PutUint32(eventMask)
	e.PutBytes(eventData)

	if _, err := c.sendRequest(e.Bytes()); err != nil {
		return fmt.Errorf("x11: SendEvent failed: %w", err)
	}
	return nil
}
