package gogpu

import "testing"

// keyboardWindow is a platform window with an on-screen keyboard, which
// records whether it is shown.
type keyboardWindow struct {
	mockWindow
	shown bool
}

func (w *keyboardWindow) ShowOnScreenKeyboard() bool {
	w.shown = true
	return true
}

func (w *keyboardWindow) HideOnScreenKeyboard() { w.shown = false }

func TestWindowShowsAndHidesItsOnScreenKeyboard(t *testing.T) {
	platWindow := &keyboardWindow{}
	w := &Window{platWindow: platWindow}
	if !w.ShowOnScreenKeyboard() || !platWindow.shown {
		t.Fatal("ShowOnScreenKeyboard did not show the platform window's keyboard")
	}
	w.HideOnScreenKeyboard()
	if platWindow.shown {
		t.Fatal("HideOnScreenKeyboard left the platform window's keyboard shown")
	}
}

func TestWindowWithNoOnScreenKeyboardShowsNone(t *testing.T) {
	for _, w := range []*Window{{platWindow: &mockWindow{}}, {}} {
		if w.ShowOnScreenKeyboard() {
			t.Errorf("ShowOnScreenKeyboard of %T = true, want false", w.platWindow)
		}
		w.HideOnScreenKeyboard()
	}
}
