//go:build linux

package x11

import (
	"bytes"
	"reflect"
	"testing"
)

// TestIconifyRequest verifies the SendEvent that Minimize sends: what Xlib's
// XIconifyWindow sends, a WM_CHANGE_STATE ClientMessage with IconicState to
// the root window, with SubstructureRedirect|SubstructureNotify.
func TestIconifyRequest(t *testing.T) {
	got := iconifyRequest(LSBFirst, 0x11223344, 0x000004D2, 0x0155)
	want := []byte{
		25, 0, 11, 0, // SendEvent, propagate = false, length 11
		0xD2, 0x04, 0x00, 0x00, // destination: the root window
		0x00, 0x00, 0x18, 0x00, // event mask: SubstructureNotify | SubstructureRedirect
		33 | 0x80, 32, 0, 0, // ClientMessage (sent), format 32, sequence
		0x44, 0x33, 0x22, 0x11, // window
		0x55, 0x01, 0x00, 0x00, // type: WM_CHANGE_STATE
		3, 0, 0, 0, // data[0]: IconicState
		0, 0, 0, 0,
		0, 0, 0, 0,
		0, 0, 0, 0,
		0, 0, 0, 0,
	}
	if !bytes.Equal(got, want) {
		t.Errorf("iconify request =\n%v, want\n%v", got, want)
	}
}

func TestWMStateIsIconic(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want bool
	}{
		{"iconic", []byte{3, 0, 0, 0, 0, 0, 0, 0}, true},
		{"normal", []byte{1, 0, 0, 0, 0, 0, 0, 0}, false},
		{"withdrawn", []byte{0, 0, 0, 0, 0, 0, 0, 0}, false},
		{"state only", []byte{3, 0, 0, 0}, true},
		{"missing", nil, false},
		{"short", []byte{3, 0}, false},
	}
	for _, tt := range tests {
		if got := wmStateIsIconic(LSBFirst, tt.data); got != tt.want {
			t.Errorf("%s: wmStateIsIconic(%v) = %v, want %v", tt.name, tt.data, got, tt.want)
		}
	}
	if !wmStateIsIconic(MSBFirst, []byte{0, 0, 0, 3}) {
		t.Error("big-endian IconicState is not iconic")
	}
}

func TestAtomListHas(t *testing.T) {
	const hidden, maxVert, fullscreen = Atom(0x1A0), Atom(0x1A1), Atom(0x1A2)
	data := []byte{0xA1, 0x01, 0, 0, 0xA0, 0x01, 0, 0}
	if !atomListHas(LSBFirst, data, hidden) {
		t.Error("the list with _NET_WM_STATE_HIDDEN does not have it")
	}
	if atomListHas(LSBFirst, data, fullscreen) {
		t.Error("the list has an atom that is not in it")
	}
	if atomListHas(LSBFirst, data[:4], hidden) {
		t.Error("a list of one other atom has _NET_WM_STATE_HIDDEN")
	}
	if atomListHas(LSBFirst, nil, hidden) {
		t.Error("an empty list has _NET_WM_STATE_HIDDEN")
	}
	if atomListHas(LSBFirst, []byte{0, 0, 0, 0}, AtomNone) {
		t.Error("an atom that was not interned is in the list")
	}
	if !atomListHas(MSBFirst, []byte{0, 0, 0x01, 0xA1}, maxVert) {
		t.Error("big-endian list does not have its atom")
	}
}

// TestMinimizedStateFollowsTheWindowManager feeds the window what the window
// manager says, one property at a time: the window is minimized while either
// property says so, and the App sees a resize to 0x0 when it is minimized and
// to its size when it is restored, and nothing for changes in between.
func TestMinimizedStateFollowsTheWindowManager(t *testing.T) {
	w := &x11Window{window: 7, width: 640, height: 480}
	p := &Platform{primary: w}

	steps := []struct {
		name          string
		source        minimizedBy
		on            bool
		wantEvent     PlatformEvent
		wantW, wantH  int
		wantMinimized bool
	}{
		{"WM_STATE IconicState", minimizedByWMState, true, PlatformEvent{Type: EventTypeResize}, 0, 0, true},
		{"WM_STATE IconicState again", minimizedByWMState, true, PlatformEvent{Type: EventTypeNone}, 0, 0, true},
		{"_NET_WM_STATE_HIDDEN set", minimizedByNetWMState, true, PlatformEvent{Type: EventTypeNone}, 0, 0, true},
		{"WM_STATE NormalState, still hidden", minimizedByWMState, false, PlatformEvent{Type: EventTypeNone}, 0, 0, true},
		{"_NET_WM_STATE_HIDDEN cleared", minimizedByNetWMState, false, PlatformEvent{Type: EventTypeResize, Width: 640, Height: 480}, 640, 480, false},
		{"_NET_WM_STATE without HIDDEN again", minimizedByNetWMState, false, PlatformEvent{Type: EventTypeNone}, 640, 480, false},
		{"_NET_WM_STATE_HIDDEN alone", minimizedByNetWMState, true, PlatformEvent{Type: EventTypeResize}, 0, 0, true},
		{"_NET_WM_STATE_HIDDEN alone cleared", minimizedByNetWMState, false, PlatformEvent{Type: EventTypeResize, Width: 640, Height: 480}, 640, 480, false},
	}
	for _, s := range steps {
		if got := w.setMinimizedBy(s.source, s.on); !reflect.DeepEqual(got, s.wantEvent) {
			t.Errorf("%s: event %+v, want %+v", s.name, got, s.wantEvent)
		}
		if gotW, gotH := p.GetSize(); gotW != s.wantW || gotH != s.wantH {
			t.Errorf("%s: GetSize %dx%d, want %dx%d", s.name, gotW, gotH, s.wantW, s.wantH)
		}
		if gotW, gotH := p.LogicalSize(); gotW != s.wantW || gotH != s.wantH {
			t.Errorf("%s: LogicalSize %dx%d, want %dx%d", s.name, gotW, gotH, s.wantW, s.wantH)
		}
		if got := w.minimized != 0; got != s.wantMinimized {
			t.Errorf("%s: minimized %v, want %v", s.name, got, s.wantMinimized)
		}
	}
}

// TestAMinimizedWindowReportsItsNewSizeOnRestore: a ConfigureNotify while the
// window is minimized queues nothing, and the restore reports the size the
// window has then.
func TestAMinimizedWindowReportsItsNewSizeOnRestore(t *testing.T) {
	w := &x11Window{window: 7, width: 640, height: 480}
	p := &Platform{primary: w}

	w.setMinimizedBy(minimizedByWMState, true)
	if got := p.handleEvent(&ConfigureNotifyEvent{Window: 7, Width: 800, Height: 600}); got.Type != EventTypeNone {
		t.Errorf("a ConfigureNotify while minimized queued %+v, want nothing", got)
	}
	if gotW, gotH := p.GetSize(); gotW != 0 || gotH != 0 {
		t.Errorf("GetSize while minimized is %dx%d, want 0x0", gotW, gotH)
	}

	want := PlatformEvent{Type: EventTypeResize, Width: 800, Height: 600}
	if got := w.setMinimizedBy(minimizedByWMState, false); !reflect.DeepEqual(got, want) {
		t.Errorf("the restore queued %+v, want %+v", got, want)
	}
	if gotW, gotH := p.GetSize(); gotW != 800 || gotH != 600 {
		t.Errorf("GetSize after the restore is %dx%d, want 800x600", gotW, gotH)
	}

	want = PlatformEvent{Type: EventTypeResize, Width: 1024, Height: 768}
	if got := p.handleEvent(&ConfigureNotifyEvent{Window: 7, Width: 1024, Height: 768}); !reflect.DeepEqual(got, want) {
		t.Errorf("a ConfigureNotify after the restore queued %+v, want %+v", got, want)
	}
}

// TestPropertyNotifyWithoutAConnectionIsIgnored: handlePropertyNotify needs
// the connection to read the property; without one it changes nothing.
func TestPropertyNotifyWithoutAConnectionIsIgnored(t *testing.T) {
	w := &x11Window{window: 7, width: 640, height: 480}
	p := &Platform{primary: w}
	if got := p.handleEvent(&PropertyNotifyEvent{Window: 7, Atom: 1}); got.Type != EventTypeNone {
		t.Errorf("PropertyNotify queued %+v, want nothing", got)
	}
	if w.minimized != 0 {
		t.Error("PropertyNotify without a connection minimized the window")
	}
}
