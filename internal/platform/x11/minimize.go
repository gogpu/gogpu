//go:build linux

package x11

// Minimized-window tracking.
//
// The window manager, not the client, decides when a window is minimized
// (iconified): after Minimize, from its own title bar or taskbar, or never
// (no window manager). It says so in two properties of the client window,
// which the window selects PropertyChangeMask for:
//
//   - WM_STATE (ICCCM 4.1.3.1) is IconicState while the window is iconified
//     and NormalState otherwise. Every ICCCM window manager keeps it.
//   - _NET_WM_STATE (EWMH) contains _NET_WM_STATE_HIDDEN while the window
//     is minimized (or otherwise not visible, such as shaded).
//
// The window counts as minimized while either says so. UnmapNotify is not
// used: a reparenting window manager may unmap only its frame, and a client
// window is also unmapped by Hide and on withdrawal.
//
// A minimized window reports 0x0 (GetSize) and queues a resize to 0x0, and
// its restore queues a resize to its size, as WM_SIZE reports a minimize and
// a restore on Windows. The App then draws nothing until the restore.

// minimizedBy records which window-manager properties say the window is
// minimized. Zero means not minimized.
type minimizedBy uint8

const (
	// minimizedByWMState: WM_STATE is IconicState.
	minimizedByWMState minimizedBy = 1 << iota
	// minimizedByNetWMState: _NET_WM_STATE contains _NET_WM_STATE_HIDDEN.
	minimizedByNetWMState
)

// propertyNewValue is the PropertyNotify state of a changed property
// (PropertyDelete, 1, is a deleted one).
const propertyNewValue = 0

// setMinimizedBy records whether source says the window is minimized. When
// that changes whether the window is minimized, it returns the resize the
// App sees: to 0x0 when it is minimized, to the window's size when it is
// restored. Otherwise it returns EventTypeNone.
func (w *x11Window) setMinimizedBy(source minimizedBy, on bool) PlatformEvent {
	w.eventMu.Lock()
	was := w.minimized != 0
	if on {
		w.minimized |= source
	} else {
		w.minimized &^= source
	}
	now := w.minimized != 0
	width, height := w.width, w.height
	w.eventMu.Unlock()

	switch {
	case now == was:
		return PlatformEvent{Type: EventTypeNone}
	case now:
		return PlatformEvent{Type: EventTypeResize}
	default:
		return PlatformEvent{Type: EventTypeResize, Width: width, Height: height}
	}
}

// handlePropertyNotify reads WM_STATE or _NET_WM_STATE when the window
// manager changes it and updates the minimized state.
func (p *Platform) handlePropertyNotify(w *x11Window, e *PropertyNotifyEvent) PlatformEvent {
	if p.atoms == nil || p.conn == nil {
		return PlatformEvent{Type: EventTypeNone}
	}
	var source minimizedBy
	switch e.Atom {
	case p.atoms.WMState:
		source = minimizedByWMState
	case p.atoms.NetWMState:
		source = minimizedByNetWMState
	default:
		return PlatformEvent{Type: EventTypeNone}
	}

	on := false
	if e.State == propertyNewValue {
		// WM_STATE is two CARD32s; 64 atoms is more _NET_WM_STATE than any
		// window manager sets.
		data, _, _, err := p.conn.GetProperty(w.window, e.Atom, AtomNone, 0, 64, false)
		if err != nil {
			logger().Debug("x11: reading window state failed", "err", err)
			return PlatformEvent{Type: EventTypeNone}
		}
		if source == minimizedByWMState {
			on = wmStateIsIconic(p.conn.byteOrder, data)
		} else {
			on = atomListHas(p.conn.byteOrder, data, p.atoms.NetWMStateHidden)
		}
	}
	return w.setMinimizedBy(source, on)
}
