package platform

// HID usages of a mouse's motion (HID Usage Tables, generic desktop page).
const (
	hidPageGenericDesktop = 0x01
	hidUsageX             = 0x30
	hidUsageY             = 0x31
)

// macRawActiveWindow is how long after a HID motion value the mouse counts
// as moving through HID (seconds): while it does, the NSEvent deltas are not
// reported, since they are the same motion, accelerated.
const macRawActiveWindow = 0.1

// macRawMotion is the raw mouse motion state of a macOS window, kept free of
// IOKit calls so that it is tested on every platform; rawmotion_darwin.go
// applies its actions.
//
// Raw motion comes from an IOHIDManager that matches every mouse. It is
// open only while raw motion was asked for and the cursor lock is engaged
// (locked mode, key window), as on Windows. HID reports each axis as its own
// value, so the values are summed until the next flush: the mouse moved or
// dragged NSEvent of the same motion, or the end of the event pump.
//
// Which source reports a motion is decided per NSEvent, not once for the
// whole lock: not every pointing device delivers HID motion. A trackpad
// (multitouch, no relative X/Y values), a tablet (absolute values), a device
// whose top-level usage is Pointer rather than Mouse, and remote-desktop or
// KVM software only produce NSEvents. So an NSEvent reports HID motion when
// HID values are pending or arrived within macRawActiveWindow, and its own
// (accelerated) deltas otherwise. The cost is at a switch of source: when a
// mouse starts moving and the NSEvent of its first motion comes before the
// HID values, that motion is counted twice, once from each source. A manager
// that fails to open (no Input Monitoring permission) leaves every motion on
// the NSEvent deltas.
type macRawMotion struct {
	requested bool // SetRawMouseMotion
	open      bool // the HID manager is open

	// lastValue is when the last HID motion value arrived (seconds on the
	// caller's clock), 0 when none arrived since the manager opened.
	lastValue float64

	// pendX/pendY is the HID motion not yet reported, in device units.
	pendX, pendY int64
}

// sync opens or closes the HID manager, through set, so that it is open
// exactly when raw motion is asked for and the lock is engaged. set reports
// whether the call succeeded; a failed open leaves raw motion off, so the
// NSEvent deltas keep being reported.
func (s *macRawMotion) sync(engaged bool, set func(open bool) bool) {
	want := s.requested && engaged
	if want == s.open {
		return
	}
	s.lastValue = 0
	s.pendX, s.pendY = 0, 0
	if want {
		s.open = set(true)
		return
	}
	set(false)
	s.open = false
}

// value records one HID value that arrived at now. Only the relative X and
// Y of the generic desktop page count; absolute elements (tablets, touch
// screens that also match as mice) and other usages (buttons, wheel) are
// ignored.
func (s *macRawMotion) value(usagePage, usage uint32, relative bool, v int64, now float64) {
	if !s.open || !relative || usagePage != hidPageGenericDesktop {
		return
	}
	switch usage {
	case hidUsageX:
		s.pendX += v
	case hidUsageY:
		s.pendY += v
	default:
		return
	}
	s.lastValue = now
}

// reportsRaw reports whether a mouse NSEvent at now is HID motion, so that
// its own deltas must not be reported: HID values are pending, or arrived
// within macRawActiveWindow.
func (s *macRawMotion) reportsRaw(now float64) bool {
	if !s.open {
		return false
	}
	if s.pendX != 0 || s.pendY != 0 {
		return true
	}
	return s.lastValue != 0 && now-s.lastValue < macRawActiveWindow
}

// take returns the motion summed since the last take; ok is false when
// nothing moved.
func (s *macRawMotion) take() (dx, dy float64, ok bool) {
	dx, dy = float64(s.pendX), float64(s.pendY)
	s.pendX, s.pendY = 0, 0
	return dx, dy, dx != 0 || dy != 0
}
