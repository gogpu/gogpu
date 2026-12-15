//go:build windows

package platform

import (
	"fmt"
	"os"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"unicode/utf8"
	"unsafe"

	"github.com/gogpu/gogpu/internal/platform/eventqueue"
	"github.com/gogpu/gpucontext"
)

var (
	// procLoadKeyboardLayoutW loads one of the keyboard layouts Windows ships.
	procLoadKeyboardLayoutW   = user32.NewProc("LoadKeyboardLayoutW")
	procUnloadKeyboardLayout  = user32.NewProc("UnloadKeyboardLayout")
	procGetKeyboardLayoutList = user32.NewProc("GetKeyboardLayoutList")
)

// klfNotTellShell keeps the shell from announcing the test layouts to its
// hooks; Windows documents it for loading several layouts one after another.
const klfNotTellShell = 0x80

// LoadKeyboardLayoutW adds a layout to the session-wide loaded-layout list: it
// outlives the test binary (and shows up in the Windows language switcher)
// until UnloadKeyboardLayout or logoff. The tests therefore remember every HKL
// they loaded themselves, and TestMain unloads those after the run.
var (
	// testLayoutsBefore is the loaded-layout set seen before the tests loaded
	// any layout; layouts already there belong to the session and are kept.
	testLayoutsBefore map[uintptr]bool
	// testLayoutsToUnload holds the unique HKLs the tests added.
	testLayoutsToUnload []uintptr
)

func TestMain(m *testing.M) {
	code := m.Run()
	for _, hkl := range testLayoutsToUnload {
		if r, _, err := procUnloadKeyboardLayout.Call(hkl); r == 0 {
			fmt.Fprintf(os.Stderr, "UnloadKeyboardLayout(%#x) failed: %v\n", hkl, err)
			if code == 0 {
				code = 1
			}
		}
	}
	os.Exit(code)
}

// loadedKeyboardLayouts returns the HKLs currently loaded in the session.
func loadedKeyboardLayouts() []uintptr {
	n, _, _ := procGetKeyboardLayoutList.Call(0, 0)
	if n == 0 || n > 256 {
		return nil
	}
	list := make([]uintptr, n)
	got, _, _ := procGetKeyboardLayoutList.Call(n, uintptr(unsafe.Pointer(&list[0])))
	if got > n {
		got = n
	}
	return list[:got]
}

// loadTestLayout loads klid (e.g. "00000409", U.S.) and returns its HKL.
// Tests use the real Windows layout DLLs through LoadKeyboardLayoutW. A layout
// the tests add to the session is remembered so TestMain unloads it.
func loadTestLayout(t *testing.T, klid string) uintptr {
	t.Helper()
	if testLayoutsBefore == nil {
		testLayoutsBefore = make(map[uintptr]bool)
		for _, loaded := range loadedKeyboardLayouts() {
			testLayoutsBefore[loaded] = true
		}
	}
	p, err := syscall.UTF16PtrFromString(klid)
	if err != nil {
		t.Fatal(err)
	}
	hkl, _, _ := procLoadKeyboardLayoutW.Call(uintptr(unsafe.Pointer(p)), klfNotTellShell)
	if hkl == 0 {
		t.Fatalf("LoadKeyboardLayoutW(%s) failed", klid)
	}
	if !testLayoutsBefore[hkl] && !slices.Contains(testLayoutsToUnload, hkl) {
		testLayoutsToUnload = append(testLayoutsToUnload, hkl)
	}
	return hkl
}

// TestLoadTestLayoutTracksSessionLayout checks that LoadKeyboardLayoutW's HKL
// is the one GetKeyboardLayoutList reports and that a layout the tests add is
// queued for TestMain to unload.
func TestLoadTestLayoutTracksSessionLayout(t *testing.T) {
	hkl := loadTestLayout(t, "0000040a")
	if !slices.Contains(loadedKeyboardLayouts(), hkl) {
		t.Fatalf("loaded layout %#x is missing from GetKeyboardLayoutList", hkl)
	}
	if !testLayoutsBefore[hkl] && !slices.Contains(testLayoutsToUnload, hkl) {
		t.Fatalf("layout %#x added by the tests is not queued for unload", hkl)
	}
}

// withLayoutAndState points the LayoutText helpers at layout hkl and a
// synthetic GetKeyState table for the test: a pressed key is 0x8000, a
// toggled lock is 0x0001, as GetKeyState reports them.
func withLayoutAndState(t *testing.T, hkl uintptr, states map[uintptr]uintptr) {
	t.Helper()
	oldLayout, oldState := keyboardLayoutFn, keyStateFn
	keyboardLayoutFn = func() uintptr { return hkl }
	keyStateFn = func(vk uintptr) uintptr { return states[vk] }
	t.Cleanup(func() {
		keyboardLayoutFn = oldLayout
		keyStateFn = oldState
	})
}

// scanFor answers the scan code the layout hkl assigns to virtual key vk.
func scanFor(t *testing.T, hkl, vk uintptr) uintptr {
	t.Helper()
	sc, _, _ := procMapVirtualKeyEx.Call(vk, mapVKToVSCEx, hkl)
	if sc == 0 {
		t.Fatalf("MapVirtualKeyExW(vk=%#x, hkl=%#x) = 0", vk, hkl)
	}
	return sc
}

// TestLayoutHasAltGrRealLayouts pins the level-3 plane probe on the real
// layouts: U.S. has none, Spanish and German have one.
func TestLayoutHasAltGrRealLayouts(t *testing.T) {
	if layoutHasAltGr(loadTestLayout(t, "00000409")) {
		t.Error("U.S. layout reported an AltGr plane, want none")
	}
	if !layoutHasAltGr(loadTestLayout(t, "0000040a")) {
		t.Error("Spanish layout missed its AltGr plane")
	}
	if !layoutHasAltGr(loadTestLayout(t, "00000407")) {
		t.Error("German layout missed its AltGr plane")
	}
}

// TestProbeLayoutAltGrSpaceAndEmptyBase pins the probe's candidate coverage:
// a level-3 mapping on Space, or a key whose plain level has no text, is
// found; a layout where Ctrl+Alt matches the plain level is not.
func TestProbeLayoutAltGrSpaceAndEmptyBase(t *testing.T) {
	identity := func(vk uintptr) uintptr { return vk }
	// keyText returns plain for the unmodified state, alt for Ctrl+Alt.
	keyText := func(plain, alt func(vk uintptr) string) func(uintptr, uintptr, *[256]byte) string {
		return func(vk, _ uintptr, state *[256]byte) string {
			if state[vkControl] != 0 && state[vkMenu] != 0 {
				return alt(vk)
			}
			return plain(vk)
		}
	}

	t.Run("Space level-3 mapping", func(t *testing.T) {
		translate := keyText(
			func(vk uintptr) string {
				if vk == vkSpace {
					return " "
				}
				return "x"
			},
			func(vk uintptr) string {
				if vk == vkSpace {
					return "€"
				}
				return "x"
			},
		)
		if !probeLayoutAltGr(translate, identity) {
			t.Error("AltGr on Space was not detected")
		}
	})

	t.Run("base-empty key level-3 mapping", func(t *testing.T) {
		translate := keyText(
			func(vk uintptr) string {
				if vk == 0x30 {
					return ""
				}
				return "x"
			},
			func(vk uintptr) string {
				if vk == 0x30 {
					return "€"
				}
				return "x"
			},
		)
		if !probeLayoutAltGr(translate, identity) {
			t.Error("AltGr on a key with no plain text was not detected")
		}
	})

	t.Run("no level-3 plane", func(t *testing.T) {
		translate := keyText(
			func(uintptr) string { return "x" },
			func(uintptr) string { return "x" },
		)
		if probeLayoutAltGr(translate, identity) {
			t.Error("a layout with identical Ctrl+Alt translation reported AltGr")
		}
	})
}

// TestLayoutTextForKeyUSModifiers drives the production layoutTextForKey with
// the real U.S. layout: Shift and Caps Lock apply, Ctrl, Alt, Super and a
// layout without AltGr ignore AltGr; control text is kept; F-keys and an
// IME-consumed virtual key have no layout text.
func TestLayoutTextForKeyUSModifiers(t *testing.T) {
	us := loadTestLayout(t, "00000409")
	scA := scanFor(t, us, 'A')

	for _, tc := range []struct {
		name   string
		states map[uintptr]uintptr
		want   string
	}{
		{"plain", nil, "a"},
		{"Shift", map[uintptr]uintptr{uintptr(vkShift): 0x8000}, "A"},
		{"Caps Lock toggle", map[uintptr]uintptr{uintptr(vkCapital): 0x0001}, "A"},
		{"Shift+Caps Lock", map[uintptr]uintptr{uintptr(vkShift): 0x8000, uintptr(vkCapital): 0x0001}, "a"},
		{"Ctrl ignored", map[uintptr]uintptr{uintptr(vkControl): 0x8000}, "a"},
		{"Alt ignored", map[uintptr]uintptr{uintptr(vkMenu): 0x8000}, "a"},
		{"Ctrl+Alt on a layout without AltGr", map[uintptr]uintptr{uintptr(vkControl): 0x8000, uintptr(vkMenu): 0x8000}, "a"},
		{"right Alt on a layout without AltGr", map[uintptr]uintptr{uintptr(vkRMenu): 0x8000}, "a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withLayoutAndState(t, us, tc.states)
			if got := layoutTextForKey('A', keyMessageLParam(scA)); got != tc.want {
				t.Errorf("layoutTextForKey(A) = %q, want %q", got, tc.want)
			}
		})
	}

	withLayoutAndState(t, us, nil)
	for _, tc := range []struct {
		name string
		vk   uintptr
		sc   uintptr
		want string
	}{
		{"Enter", vkReturn, scanFor(t, us, vkReturn), "\r"},
		{"Tab", vkTab, scanFor(t, us, vkTab), "\t"},
		{"Escape", vkEscape, scanFor(t, us, vkEscape), "\x1b"},
		{"F1", vkF1, scanFor(t, us, vkF1), ""},
		{"IME-consumed key", vkProcessKey, 0, ""},
	} {
		if got := layoutTextForKey(tc.vk, keyMessageLParam(tc.sc)); got != tc.want {
			t.Errorf("%s: layoutTextForKey = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestLayoutTextForKeySpanishAltGr drives the production layoutTextForKey
// with the real Spanish layout: plain 2 is "2"; AltGr+2 is "@" through both
// right Alt and Ctrl+Alt; a layout with a level-3 plane keeps AltGr.
func TestLayoutTextForKeySpanishAltGr(t *testing.T) {
	es := loadTestLayout(t, "0000040a")
	sc2 := scanFor(t, es, '2')

	for _, tc := range []struct {
		name   string
		states map[uintptr]uintptr
		want   string
	}{
		{"plain 2", nil, "2"},
		{"right Alt+2", map[uintptr]uintptr{uintptr(vkRMenu): 0x8000}, "@"},
		{"Ctrl+Alt+2", map[uintptr]uintptr{uintptr(vkControl): 0x8000, uintptr(vkMenu): 0x8000}, "@"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withLayoutAndState(t, es, tc.states)
			if got := layoutTextForKey('2', keyMessageLParam(sc2)); got != tc.want {
				t.Errorf("layoutTextForKey(2) = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestLayoutTextDeadKeyReadOrder drives keyLayoutText, the production
// pre/post-TranslateMessage selection, with the real Spanish dead key and
// ToUnicodeEx's real dead-key state. It pins:
//   - preTranslateLayoutText answers a dead key's own spacing text before
//     TranslateMessage would arm it;
//   - keyLayoutText reads a dead key before translateMessage and returns its
//     single spacing character;
//   - a non-dead key after a pending dead key is read after translateMessage
//     consumed it: the committed translation composes ("è"), while the
//     LayoutText stays the clean layout text ("e").
func TestLayoutTextDeadKeyReadOrder(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	es := loadTestLayout(t, "0000040a")
	withLayoutAndState(t, es, nil)

	const (
		deadVK uintptr = vkOEM1 // the layout's dead key (dead acute on Spanish)
		deadSC uintptr = 0x2B
		eVK    uintptr = 'E'
		eSC    uintptr = 0x12
	)
	flushDead := func() {
		var state [256]byte
		var buf [8]uint16
		for range 2 {
			procToUnicodeEx.Call(vkSpace, scanFor(t, es, vkSpace),
				uintptr(unsafe.Pointer(&state[0])),
				uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, es)
		}
	}
	t.Cleanup(flushDead)
	flushDead()

	preText, ok := preTranslateLayoutText(deadVK, keyMessageLParam(deadSC))
	if !ok {
		t.Fatal("preTranslateLayoutText(dead key) = not dead, want dead")
	}
	if n := utf8.RuneCountInString(preText); n != 1 {
		t.Errorf("preTranslateLayoutText(dead key) = %q (%d runes), want one spacing character", preText, n)
	}
	if text, ok := preTranslateLayoutText(eVK, keyMessageLParam(eSC)); ok || text != "" {
		t.Errorf("preTranslateLayoutText(E) = %q, %v; want not dead", text, ok)
	}

	// translateMessage models what TranslateMessage does: ToUnicodeEx with
	// flag 0 arms the dead key on the first call and consumes it on the next.
	translateCalls := 0
	typed := ""
	translateMessage := func() {
		translateCalls++
		var state [256]byte
		var buf [8]uint16
		sc := deadSC
		vk := deadVK
		if translateCalls == 2 {
			vk, sc = eVK, eSC
		}
		n, _, _ := procToUnicodeEx.Call(vk, sc,
			uintptr(unsafe.Pointer(&state[0])),
			uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, es)
		count := int32(n)
		if count < 0 {
			count = 1
		}
		typed = syscall.UTF16ToString(buf[:count])
	}

	deadText := keyLayoutText(deadVK, keyMessageLParam(deadSC), translateMessage)
	if translateCalls != 1 {
		t.Fatalf("translateMessage called %d times for the dead key, want 1", translateCalls)
	}
	if deadText != preText {
		t.Errorf("keyLayoutText(dead key) = %q, want the dead key's own spacing text %q", deadText, preText)
	}

	eText := keyLayoutText(eVK, keyMessageLParam(eSC), translateMessage)
	if translateCalls != 2 {
		t.Fatalf("translateMessage called %d times after E, want 2", translateCalls)
	}
	if typed != "è" {
		t.Fatalf("committed translation of dead+E = %q, want composed \"è\"", typed)
	}
	if eText != "e" {
		t.Errorf("keyLayoutText(E after dead) = %q, want clean layout text \"e\", not the composition %q", eText, typed)
	}
}

// TestLayoutTextDispatchAndPreKeyPins the Windows dispatch payload: a press
// carries the payload's LayoutText, a release carries none, and wndProc takes
// the text PollEvents read once, falling back only when none was read.
func TestLayoutTextDispatchAndPreKeyPins(t *testing.T) {
	p := &windowsPlatform{events: eventqueue.New[Event](8)}
	w := &win32Window{id: 7, platform: p}

	w.dispatchKeyEvent(gpucontext.KeySemicolon, gpucontext.ModAlt|gpucontext.ModShift, true, ";")
	w.dispatchKeyEvent(gpucontext.KeySemicolon, gpucontext.ModAlt|gpucontext.ModShift, false, "")

	down, ok := p.events.Pop()
	if !ok || down.Type != EventKeyDown || down.Key != gpucontext.KeySemicolon {
		t.Fatalf("press event = %+v, present = %t", down, ok)
	}
	if down.LayoutText() != ";" || down.Mods != gpucontext.ModAlt|gpucontext.ModShift {
		t.Errorf("press LayoutText = %q Mods = %v, want \";\" with ModAlt|ModShift", down.LayoutText(), down.Mods)
	}
	up, ok := p.events.Pop()
	if !ok || up.Type != EventKeyUp {
		t.Fatalf("release event = %+v, present = %t", up, ok)
	}
	if up.LayoutText() != "" {
		t.Errorf("release LayoutText = %q, want empty", up.LayoutText())
	}

	p.preKeyLayoutText = "A"
	p.preKeyLayoutSet = true
	if got := p.takePreKeyLayoutText(func() string {
		t.Error("fallback called when PollEvents read the text")
		return "bad"
	}); got != "A" {
		t.Errorf("takePreKeyLayoutText = %q, want \"A\"", got)
	}
	if p.preKeyLayoutSet {
		t.Error("preKeyLayoutSet still true after take")
	}
	if got := p.takePreKeyLayoutText(func() string { return "fallback" }); got != "fallback" {
		t.Errorf("takePreKeyLayoutText fallback = %q, want \"fallback\"", got)
	}
}
