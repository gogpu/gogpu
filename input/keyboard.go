package input

import (
	"sync/atomic"
)

// Key represents a keyboard key.
type Key uint16

// Keyboard key codes
const (
	KeyUnknown Key = iota

	// Function keys
	KeyF1
	KeyF2
	KeyF3
	KeyF4
	KeyF5
	KeyF6
	KeyF7
	KeyF8
	KeyF9
	KeyF10
	KeyF11
	KeyF12

	// Number keys
	Key0
	Key1
	Key2
	Key3
	Key4
	Key5
	Key6
	Key7
	Key8
	Key9

	// Letter keys
	KeyA
	KeyB
	KeyC
	KeyD
	KeyE
	KeyF
	KeyG
	KeyH
	KeyI
	KeyJ
	KeyK
	KeyL
	KeyM
	KeyN
	KeyO
	KeyP
	KeyQ
	KeyR
	KeyS
	KeyT
	KeyU
	KeyV
	KeyW
	KeyX
	KeyY
	KeyZ

	// Special keys
	KeySpace
	KeyEnter
	KeyEscape
	KeyBackspace
	KeyTab
	KeyCapsLock
	KeyShiftLeft
	KeyShiftRight
	KeyControlLeft
	KeyControlRight
	KeyAltLeft
	KeyAltRight
	KeySuperLeft  // Windows/Command key
	KeySuperRight // Windows/Command key

	// Arrow keys
	KeyUp
	KeyDown
	KeyLeft
	KeyRight

	// Navigation keys
	KeyInsert
	KeyDelete
	KeyHome
	KeyEnd
	KeyPageUp
	KeyPageDown

	// Punctuation
	KeyMinus
	KeyEqual
	KeyLeftBracket
	KeyRightBracket
	KeyBackslash
	KeySemicolon
	KeyApostrophe
	KeyGrave
	KeyComma
	KeyPeriod
	KeySlash

	// Numpad
	KeyNumpad0
	KeyNumpad1
	KeyNumpad2
	KeyNumpad3
	KeyNumpad4
	KeyNumpad5
	KeyNumpad6
	KeyNumpad7
	KeyNumpad8
	KeyNumpad9
	KeyNumpadAdd
	KeyNumpadSubtract
	KeyNumpadMultiply
	KeyNumpadDivide
	KeyNumpadEnter
	KeyNumpadDecimal
	KeyNumLock

	// Other
	KeyPrintScreen
	KeyScrollLock
	KeyPause
	KeyCancel // Win32 Ctrl+Break (VK_CANCEL); distinct from KeyPause

	KeyCount // Number of keys
)

// keyWords is the number of 64-bit words that hold one bit per Key.
const keyWords = (int(KeyCount) + 63) / 64

// keyBits is a lock-free set of keys, one bit per Key.
type keyBits [keyWords]atomic.Uint64

func (b *keyBits) has(key Key) bool {
	return b[key/64].Load()&(1<<(key%64)) != 0
}

// KeyboardState holds keyboard input state.
// All methods are thread-safe and lock-free: the platform thread writes
// while the game loop polls, and neither ever waits for the other.
type KeyboardState struct {
	current  keyBits
	previous keyBits
}

func newKeyboardState() KeyboardState {
	return KeyboardState{}
}

// SetKey sets key state (called by platform layer).
// Thread-safe.
func (k *KeyboardState) SetKey(key Key, pressed bool) {
	if key >= KeyCount {
		return
	}
	w, bit := &k.current[key/64], uint64(1)<<(key%64)
	if pressed {
		w.Or(bit)
	} else {
		w.And(^bit)
	}
}

// Pressed returns true if key is currently pressed.
// Thread-safe.
func (k *KeyboardState) Pressed(key Key) bool {
	if key >= KeyCount {
		return false
	}
	return k.current.has(key)
}

// JustPressed returns true if key was just pressed this frame.
// Thread-safe.
func (k *KeyboardState) JustPressed(key Key) bool {
	if key >= KeyCount {
		return false
	}
	return k.current.has(key) && !k.previous.has(key)
}

// JustReleased returns true if key was just released this frame.
// Thread-safe.
func (k *KeyboardState) JustReleased(key Key) bool {
	if key >= KeyCount {
		return false
	}
	return !k.current.has(key) && k.previous.has(key)
}

// AnyPressed returns true if any key is pressed.
// Thread-safe.
func (k *KeyboardState) AnyPressed() bool {
	for i := range k.current {
		if k.current[i].Load() != 0 {
			return true
		}
	}
	return false
}

// Modifier returns true if a modifier key is pressed.
// Thread-safe.
func (k *KeyboardState) Modifier(mod Modifier) bool {
	switch mod {
	case ModShift:
		return k.current.has(KeyShiftLeft) || k.current.has(KeyShiftRight)
	case ModControl:
		return k.current.has(KeyControlLeft) || k.current.has(KeyControlRight)
	case ModAlt:
		return k.current.has(KeyAltLeft) || k.current.has(KeyAltRight)
	case ModSuper:
		return k.current.has(KeySuperLeft) || k.current.has(KeySuperRight)
	}
	return false
}

// Reset clears every pressed key, modifiers included, and the frame's
// just-pressed/just-released history. Call it when keyboard input continuity
// ends — a window losing focus — so a key held through the transition does not
// stay pressed with its release event lost.
// Thread-safe.
func (k *KeyboardState) Reset() {
	for i := range k.current {
		k.current[i].Store(0)
		k.previous[i].Store(0)
	}
}

// UpdateFrame advances the keyboard state to the next frame.
// Call this once per frame before processing new events.
// Thread-safe. Each key's bit is copied atomically.
func (k *KeyboardState) UpdateFrame() {
	for i := range k.current {
		k.previous[i].Store(k.current[i].Load())
	}
}

// Modifier represents keyboard modifiers.
type Modifier uint8

const (
	ModShift Modifier = 1 << iota
	ModControl
	ModAlt
	ModSuper
)
