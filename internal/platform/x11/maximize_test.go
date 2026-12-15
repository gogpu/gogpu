//go:build linux

package x11

import (
	"bytes"
	"testing"
)

// TestMaximizeStateRequest verifies the _NET_WM_STATE SendEvent that Maximize
// and Unmaximize send: the action in data[0], both maximized atoms in data[1]
// and data[2], in one ClientMessage to the root window with
// SubstructureNotify|SubstructureRedirect.
func TestMaximizeStateRequest(t *testing.T) {
	const (
		window  = ResourceID(0x11223344)
		root    = ResourceID(0x000004D2)
		netWMSt = Atom(0x0155)
		vert    = Atom(0x01A1)
		horz    = Atom(0x01A2)
	)
	head := []byte{
		25, 0, 11, 0, // SendEvent, propagate = false, length 11
		0xD2, 0x04, 0x00, 0x00, // destination: the root window
		0x00, 0x00, 0x18, 0x00, // event mask: SubstructureNotify | SubstructureRedirect
		33 | 0x80, 32, 0, 0, // ClientMessage (sent), format 32, sequence
		0x44, 0x33, 0x22, 0x11, // window
		0x55, 0x01, 0x00, 0x00, // type: _NET_WM_STATE
	}
	atoms := []byte{
		0xA1, 0x01, 0x00, 0x00, // data[1]: _NET_WM_STATE_MAXIMIZED_VERT
		0xA2, 0x01, 0x00, 0x00, // data[2]: _NET_WM_STATE_MAXIMIZED_HORZ
		0, 0, 0, 0,
		0, 0, 0, 0,
	}
	for _, tt := range []struct {
		name   string
		action uint32
		data0  []byte
	}{
		{"maximize", netWMStateAdd, []byte{1, 0, 0, 0}},
		{"unmaximize", netWMStateRemove, []byte{0, 0, 0, 0}},
	} {
		got := maximizeStateRequest(LSBFirst, window, root, netWMSt, tt.action, vert, horz)
		want := append(append(append([]byte{}, head...), tt.data0...), atoms...)
		if !bytes.Equal(got, want) {
			t.Errorf("%s request =\n%v, want\n%v", tt.name, got, want)
		}
	}
}

// TestNetWMStateMaximized checks the property parse: only a list holding both
// maximized atoms counts as maximized.
func TestNetWMStateMaximized(t *testing.T) {
	atoms := &StandardAtoms{
		NetWMStateMaximizedVert: Atom(0x1A1),
		NetWMStateMaximizedHorz: Atom(0x1A2),
	}
	list := func(ids ...Atom) []byte {
		b := make([]byte, 0, 4*len(ids))
		for _, id := range ids {
			b = append(b, byte(id), byte(id>>8), byte(id>>16), byte(id>>24))
		}
		return b
	}
	cases := []struct {
		name string
		data []byte
		want bool
	}{
		{"both atoms", list(0x1A1, 0x1A2), true},
		{"both atoms in another order with hidden", list(0x1A0, 0x1A2, 0x1A1), true},
		{"vertical only", list(0x1A1), false},
		{"horizontal only", list(0x1A2), false},
		{"other atoms only", list(0x1A0), false},
		{"empty", nil, false},
	}
	for _, tt := range cases {
		if got := netWMStateMaximized(LSBFirst, tt.data, atoms); got != tt.want {
			t.Errorf("%s: netWMStateMaximized = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// TestIsMaximizedReadsNETWMState_E2E sets _NET_WM_STATE on a real X window and
// reads it back through Platform.IsMaximized. Skips when no X server is
// reachable.
func TestIsMaximizedReadsNETWMState_E2E(t *testing.T) {
	conn, err := Connect()
	if err != nil {
		t.Skipf("no X server: %v", err)
	}
	defer conn.Close()

	atoms, err := conn.InternStandardAtoms()
	if err != nil {
		t.Fatalf("InternStandardAtoms: %v", err)
	}
	if atoms.NetWMState == AtomNone ||
		atoms.NetWMStateMaximizedVert == AtomNone || atoms.NetWMStateMaximizedHorz == AtomNone {
		t.Skip("_NET_WM_STATE atoms not supported by this X server")
	}
	window, _, err := conn.CreateWindow(WindowConfig{Width: 1, Height: 1})
	if err != nil {
		t.Fatalf("CreateWindow: %v", err)
	}
	defer conn.DestroyWindow(window)

	p := &Platform{conn: conn, atoms: atoms, primary: &x11Window{window: window}}
	if p.IsMaximized() {
		t.Fatal("IsMaximized on a window without _NET_WM_STATE = true, want false")
	}
	value := func(ids ...Atom) []byte {
		b := make([]byte, 0, 4*len(ids))
		for _, id := range ids {
			b = append(b, byte(id), byte(id>>8), byte(id>>16), byte(id>>24))
		}
		return b
	}
	if err := conn.ChangeProperty(window, atoms.NetWMState, AtomAtom, 32, PropModeReplace,
		value(atoms.NetWMStateMaximizedVert, atoms.NetWMStateMaximizedHorz)); err != nil {
		t.Fatalf("ChangeProperty both atoms: %v", err)
	}
	if !p.IsMaximized() {
		t.Error("IsMaximized with both atoms = false, want true")
	}
	if err := conn.ChangeProperty(window, atoms.NetWMState, AtomAtom, 32, PropModeReplace,
		value(atoms.NetWMStateMaximizedVert)); err != nil {
		t.Fatalf("ChangeProperty vertical only: %v", err)
	}
	if p.IsMaximized() {
		t.Error("IsMaximized with only the vertical atom = true, want false")
	}
}
