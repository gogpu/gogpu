//go:build linux

package x11

import (
	"errors"
	"fmt"
	"sync"
)

// RandR extension protocol constants.
const (
	// RandRExtensionName is the X11 extension name for RandR.
	RandRExtensionName = "RANDR"

	// RandR minor opcodes.
	randrMinorOpcodeQueryVersion = 0
	randrMinorOpcodeSelectInput  = 4
	randrMinorOpcodeGetMonitors  = 42

	// RandR event masks for SelectInput: the screen's size or mode, a CRTC's
	// mode or position, and an output's connection.
	randrScreenChangeNotifyMask = 1 << 0
	randrCrtcChangeNotifyMask   = 1 << 1
	randrOutputChangeNotifyMask = 1 << 2

	// RandR event codes, added to the extension's first event: the screen
	// changed, and RRNotify, which carries a CRTC's or an output's change.
	randrScreenChangeNotify = 0
	randrNotify             = 1

	// The rotations of a ScreenChangeNotify's rotation byte that turn the
	// screen a quarter.
	randrRotate90  = 1 << 1
	randrRotate270 = 1 << 3

	// randrMonitorsVersion is the minor version of RandR 1 that has
	// GetMonitors.
	randrMonitorsVersion = 5

	// randrMonitorInfoSize is the size of a GetMonitors reply's monitor,
	// before its outputs.
	randrMonitorInfoSize = 24
)

// RandRExtension holds RandR extension state after initialization.
type RandRExtension struct {
	MajorOpcode uint8  // Assigned opcode from QueryExtension
	EventBase   uint8  // Base event code for RandR events
	MajorVer    uint32 // Negotiated major version
	MinorVer    uint32 // Negotiated minor version
}

// HasMonitors reports whether the server has RandR 1.5's GetMonitors.
func (r *RandRExtension) HasMonitors() bool {
	return r.MajorVer > 1 || (r.MajorVer == 1 && r.MinorVer >= randrMonitorsVersion)
}

// IsEvent reports whether an event of type eventType, which parseEvent leaves
// unknown, is one of RandR's.
func (r *RandRExtension) IsEvent(eventType uint8) bool {
	return eventType == r.EventBase+randrScreenChangeNotify || eventType == r.EventBase+randrNotify
}

// MonitorRect is where a RandR monitor sits on the screen, in pixels.
type MonitorRect struct {
	X, Y          int
	Width, Height int
}

// InitRandR queries the RandR extension, asks for version 1.5, and selects
// root's screen, CRTC and output change events. It returns an error when
// RandR is not available.
func (c *Connection) InitRandR(root ResourceID) (*RandRExtension, error) {
	ext, err := c.QueryExtension(RandRExtensionName)
	if err != nil {
		return nil, fmt.Errorf("randr: QueryExtension failed: %w", err)
	}
	if !ext.Present {
		return nil, errors.New("randr: extension not available")
	}
	randr := &RandRExtension{MajorOpcode: ext.MajorOpcode, EventBase: ext.FirstEvent}
	if randr.MajorVer, randr.MinorVer, err = c.randrQueryVersion(randr.MajorOpcode, 1, randrMonitorsVersion); err != nil {
		return nil, fmt.Errorf("randr: QueryVersion failed: %w", err)
	}
	mask := uint16(randrScreenChangeNotifyMask | randrCrtcChangeNotifyMask | randrOutputChangeNotifyMask)
	if err := c.randrSelectInput(randr.MajorOpcode, root, mask); err != nil {
		return nil, fmt.Errorf("randr: SelectInput failed: %w", err)
	}
	return randr, nil
}

// GetMonitors answers RandR 1.5's active monitors of root's screen.
func (c *Connection) GetMonitors(randr *RandRExtension, root ResourceID) ([]MonitorRect, error) {
	e := NewEncoder(c.byteOrder)
	e.PutUint8(randr.MajorOpcode)
	e.PutUint8(randrMinorOpcodeGetMonitors)
	e.PutUint16(3) // request length: 12 bytes / 4
	e.PutUint32(uint32(root))
	e.PutUint8(1) // get_active
	e.PutPadN(3)

	reply, err := c.sendRequestWithReply(e.Bytes())
	if err != nil {
		return nil, err
	}
	return decodeMonitors(c.byteOrder, reply)
}

// ScreenSizeFromEvent answers the screen's new size a RandR
// ScreenChangeNotify carries, and false for RandR's other events.
func (r *RandRExtension) ScreenSizeFromEvent(order ByteOrder, e *UnknownEvent) (width, height int, ok bool) {
	if e.Type != r.EventBase+randrScreenChangeNotify {
		return 0, 0, false
	}
	// ScreenChangeNotify: rotation(1) sequence(2) timestamp(4)
	// config_timestamp(4) root(4) window(4) size_id(2) subpixel(2) width(2)
	// height(2), after its type byte: width at Data[23], height at Data[25].
	d := NewDecoder(order, e.Data[23:27])
	w, _ := d.Uint16()
	h, _ := d.Uint16()
	// The size is the unrotated one: a screen turned a quarter swaps it, as
	// Xlib's XRRUpdateConfiguration does.
	if rotation := e.Data[0]; rotation&(randrRotate90|randrRotate270) != 0 {
		w, h = h, w
	}
	return int(w), int(h), true
}

// randrQueryVersion sends RandR's QueryVersion and answers the version the
// server agrees to.
func (c *Connection) randrQueryVersion(majorOpcode uint8, wantMajor, wantMinor uint32) (uint32, uint32, error) {
	e := NewEncoder(c.byteOrder)
	e.PutUint8(majorOpcode)
	e.PutUint8(randrMinorOpcodeQueryVersion)
	e.PutUint16(3) // request length: 12 bytes / 4
	e.PutUint32(wantMajor)
	e.PutUint32(wantMinor)

	reply, err := c.sendRequestWithReply(e.Bytes())
	if err != nil {
		return 0, 0, err
	}
	if len(reply) < 16 {
		return 0, 0, fmt.Errorf("randr: QueryVersion reply too short (%d bytes)", len(reply))
	}
	d := NewDecoder(c.byteOrder, reply[8:16])
	major, _ := d.Uint32()
	minor, _ := d.Uint32()
	return major, minor, nil
}

// randrSelectInput sends RandR's SelectInput for window's events in mask.
func (c *Connection) randrSelectInput(majorOpcode uint8, window ResourceID, mask uint16) error {
	e := NewEncoder(c.byteOrder)
	e.PutUint8(majorOpcode)
	e.PutUint8(randrMinorOpcodeSelectInput)
	e.PutUint16(3) // request length: 12 bytes / 4
	e.PutUint32(uint32(window))
	e.PutUint16(mask)
	e.PutPadN(2)

	_, err := c.sendRequest(e.Bytes())
	return err
}

// decodeMonitors reads a GetMonitors reply: a 32-byte header holding the
// monitor count at byte 12, then each monitor's info and its outputs.
func decodeMonitors(order ByteOrder, reply []byte) ([]MonitorRect, error) {
	if len(reply) < 32 {
		return nil, fmt.Errorf("randr: GetMonitors reply too short (%d bytes)", len(reply))
	}
	count, _ := NewDecoder(order, reply[12:16]).Uint32()
	d := NewDecoder(order, reply[32:])
	monitors := make([]MonitorRect, 0, count)
	for range count {
		if d.Remaining() < randrMonitorInfoSize {
			return nil, errors.New("randr: GetMonitors reply ends inside a monitor")
		}
		_ = d.Skip(6) // name, primary, automatic
		outputCount, _ := d.Uint16()
		x, _ := d.Int16()
		y, _ := d.Int16()
		width, _ := d.Uint16()
		height, _ := d.Uint16()
		_ = d.Skip(8) // width and height in millimeters
		if err := d.Skip(4 * int(outputCount)); err != nil {
			return nil, errors.New("randr: GetMonitors reply ends inside a monitor's outputs")
		}
		monitors = append(monitors, MonitorRect{X: int(x), Y: int(y), Width: int(width), Height: int(height)})
	}
	return monitors, nil
}

// monitorHolding answers the monitor holding most of the window at x, y of
// size width by height, and when it overlaps none, the one nearest its
// center. It answers false when there is no monitor.
func monitorHolding(monitors []MonitorRect, x, y, width, height int) (MonitorRect, bool) {
	if len(monitors) == 0 {
		return MonitorRect{}, false
	}
	best := monitors[0]
	bestArea := -1
	for _, monitor := range monitors {
		overlapWidth := min(x+width, monitor.X+monitor.Width) - max(x, monitor.X)
		overlapHeight := min(y+height, monitor.Y+monitor.Height) - max(y, monitor.Y)
		if overlapWidth > 0 && overlapHeight > 0 && overlapWidth*overlapHeight > bestArea {
			best = monitor
			bestArea = overlapWidth * overlapHeight
		}
	}
	if bestArea > 0 {
		return best, true
	}
	centerX := x + width/2
	centerY := y + height/2
	bestDistance := -1
	for _, monitor := range monitors {
		dx := max(monitor.X-centerX, 0, centerX-(monitor.X+monitor.Width))
		dy := max(monitor.Y-centerY, 0, centerY-(monitor.Y+monitor.Height))
		if distance := dx*dx + dy*dy; bestDistance < 0 || distance < bestDistance {
			best = monitor
			bestDistance = distance
		}
	}
	return best, true
}

// monitorTracker is what Platform knows of the monitors and of where its
// window sits among them. Its mutex guards every field: PollEvents writes
// them and MonitorSize reads them, from whichever thread calls it.
type monitorTracker struct {
	mu sync.Mutex
	// randr is RandR, nil when the server has none.
	randr *RandRExtension
	// monitors are RandR 1.5's active monitors, nil without them.
	monitors []MonitorRect
	// screenWidth and screenHeight are the default screen's size, which
	// RandR's screen change events keep current.
	screenWidth, screenHeight int
	// windowX and windowY are where the window sits on the root window,
	// read while there are monitors to choose between.
	windowX, windowY int
	// monitorsStale and windowMoved hold a RandR event and a ConfigureNotify
	// of the window until the end of PollEvents' read settles them, once
	// however many came.
	monitorsStale, windowMoved bool
	// reported is what MonitorSize and ScaleFactor answered when the window
	// last reported its monitor.
	reported reportedMonitor
}

// reportedMonitor is what a window reported of its monitor: its size, the
// scale, and whether it was known.
type reportedMonitor struct {
	width, height int
	scale         float64
	known         bool
}

// MonitorSize answers the size in pixels of the RandR 1.5 monitor holding
// most of the window, or, without RandR 1.5, of the default screen, which
// spans every monitor of a multi-head desktop. ok is false without a
// connection or a screen.
func (p *Platform) MonitorSize() (width, height int, ok bool) {
	p.monitor.mu.Lock()
	defer p.monitor.mu.Unlock()
	monitor, ok := p.monitorHoldingWindow()
	return monitor.Width, monitor.Height, ok
}

// initMonitors reads the default screen's size and, where the server has
// RandR, selects its change events on the root window and reads its
// monitors, and records the monitor window opens on as reported.
func (p *Platform) initMonitors(window ResourceID) {
	screen := p.conn.DefaultScreen()
	root := p.conn.RootWindow()
	p.monitor.mu.Lock()
	defer p.monitor.mu.Unlock()
	if screen != nil {
		p.monitor.screenWidth = int(screen.WidthInPixels)
		p.monitor.screenHeight = int(screen.HeightInPixels)
	}
	randr, err := p.conn.InitRandR(root)
	if err != nil {
		logger().Info("RandR not available, monitors are the default screen", "error", err)
	} else {
		p.monitor.randr = randr
		p.readMonitors()
	}
	p.readWindowPosition(window)
	p.monitor.reported = p.currentReport()
}

// handleRandREvent marks the monitors stale when e is a RandR event, keeping
// the screen's size a ScreenChangeNotify carries, and answers whether it was
// one.
func (p *Platform) handleRandREvent(e *UnknownEvent) bool {
	p.monitor.mu.Lock()
	defer p.monitor.mu.Unlock()
	randr := p.monitor.randr
	if randr == nil || !randr.IsEvent(e.Type) {
		return false
	}
	if width, height, ok := randr.ScreenSizeFromEvent(p.conn.byteOrder, e); ok {
		p.monitor.screenWidth = width
		p.monitor.screenHeight = height
	}
	p.monitor.monitorsStale = true
	return true
}

// markWindowMoved records that the window moved or resized, which may put
// most of it on another monitor.
func (p *Platform) markWindowMoved() {
	p.monitor.mu.Lock()
	p.monitor.windowMoved = true
	p.monitor.mu.Unlock()
}

// settleMonitor reads again what the RandR events and the window's moves
// since the last call made stale, once, and queues EventTypeMonitorChanged on
// w when what MonitorSize and ScaleFactor answer differs from what w last
// reported.
func (p *Platform) settleMonitor(w *x11Window) {
	p.monitor.mu.Lock()
	if !p.monitor.monitorsStale && !p.monitor.windowMoved {
		p.monitor.mu.Unlock()
		return
	}
	if p.monitor.monitorsStale {
		p.readMonitors()
	}
	p.readWindowPosition(w.window)
	p.monitor.monitorsStale = false
	p.monitor.windowMoved = false
	report := p.currentReport()
	changed := report != p.monitor.reported
	p.monitor.reported = report
	p.monitor.mu.Unlock()
	if changed {
		w.queueEvent(PlatformEvent{Type: EventTypeMonitorChanged})
	}
}

// readMonitors reads RandR 1.5's monitors, keeping none where the server
// lacks them or the read fails. monitor.mu is held.
func (p *Platform) readMonitors() {
	p.monitor.monitors = nil
	if p.monitor.randr == nil || !p.monitor.randr.HasMonitors() {
		return
	}
	monitors, err := p.conn.GetMonitors(p.monitor.randr, p.conn.RootWindow())
	if err != nil {
		logger().Warn("x11: RandR GetMonitors failed", "error", err)
		return
	}
	p.monitor.monitors = monitors
}

// readWindowPosition reads where window sits on the root window, when there
// are monitors to choose between: a reparenting window manager reports its
// position relative to its frame. monitor.mu is held.
func (p *Platform) readWindowPosition(window ResourceID) {
	if len(p.monitor.monitors) < 2 {
		return
	}
	_, x, y, err := p.conn.TranslateCoordinates(window, p.conn.RootWindow(), 0, 0)
	if err != nil {
		return
	}
	p.monitor.windowX = int(x)
	p.monitor.windowY = int(y)
}

// currentReport answers what MonitorSize and ScaleFactor answer now, as a
// window reports it. monitor.mu is held.
func (p *Platform) currentReport() reportedMonitor {
	monitor, ok := p.monitorHoldingWindow()
	if !ok {
		return reportedMonitor{}
	}
	return reportedMonitor{width: monitor.Width, height: monitor.Height, scale: p.ScaleFactor(), known: true}
}

// monitorHoldingWindow answers the monitor MonitorSize describes: the RandR
// 1.5 monitor holding most of the window, or the default screen. The
// screen's rect is at the origin. monitor.mu is held.
func (p *Platform) monitorHoldingWindow() (MonitorRect, bool) {
	if len(p.monitor.monitors) > 0 {
		width, height := 0, 0
		if w := p.primary; w != nil {
			w.eventMu.Lock()
			width, height = w.width, w.height
			w.eventMu.Unlock()
		}
		return monitorHolding(p.monitor.monitors, p.monitor.windowX, p.monitor.windowY, width, height)
	}
	if p.monitor.screenWidth <= 0 || p.monitor.screenHeight <= 0 {
		return MonitorRect{}, false
	}
	return MonitorRect{Width: p.monitor.screenWidth, Height: p.monitor.screenHeight}, true
}
