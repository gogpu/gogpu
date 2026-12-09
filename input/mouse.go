package input

import (
	"math"
	"sync/atomic"
)

// MouseButton represents a mouse button.
type MouseButton uint8

const (
	MouseButtonLeft MouseButton = iota
	MouseButtonRight
	MouseButtonMiddle
	MouseButton4
	MouseButton5
	MouseButtonCount
)

// MouseState holds mouse input state.
// All methods are thread-safe and lock-free: the platform thread writes
// while the game loop polls, and neither ever waits for the other. Each
// (x, y) pair is stored as one 64-bit word, so it is always read whole.
type MouseState struct {
	pos         atomic.Uint64 // current position
	prevPos     atomic.Uint64 // position at the last UpdateFrame
	scroll      atomic.Uint64 // scroll accumulated since the last UpdateFrame
	frameScroll atomic.Uint64 // scroll of the current frame
	current     atomic.Uint32 // pressed buttons, one bit per MouseButton
	previous    atomic.Uint32 // pressed buttons at the last UpdateFrame
}

func newMouseState() MouseState {
	return MouseState{}
}

func packXY(x, y float32) uint64 {
	return uint64(math.Float32bits(x))<<32 | uint64(math.Float32bits(y))
}

func unpackXY(v uint64) (x, y float32) {
	return math.Float32frombits(uint32(v >> 32)), math.Float32frombits(uint32(v)) //nolint:gosec // G115: low 32 bits hold y by design
}

// SetPosition sets mouse position (called by platform layer).
// Thread-safe.
func (m *MouseState) SetPosition(x, y float32) {
	m.pos.Store(packXY(x, y))
}

// SetButton sets button state (called by platform layer).
// Thread-safe.
func (m *MouseState) SetButton(button MouseButton, pressed bool) {
	if button >= MouseButtonCount {
		return
	}
	if pressed {
		m.current.Or(1 << button)
	} else {
		m.current.And(^uint32(1 << button))
	}
}

// SetScroll adds a scroll delta (called by platform layer).
// Thread-safe.
func (m *MouseState) SetScroll(x, y float32) {
	for {
		old := m.scroll.Load()
		sx, sy := unpackXY(old)
		if m.scroll.CompareAndSwap(old, packXY(sx+x, sy+y)) {
			return
		}
	}
}

// Position returns current mouse position.
// Thread-safe.
func (m *MouseState) Position() (x, y float32) {
	return unpackXY(m.pos.Load())
}

// X returns current mouse X position.
// Thread-safe.
func (m *MouseState) X() float32 {
	x, _ := m.Position()
	return x
}

// Y returns current mouse Y position.
// Thread-safe.
func (m *MouseState) Y() float32 {
	_, y := m.Position()
	return y
}

// Delta returns mouse movement since last frame.
// Thread-safe.
func (m *MouseState) Delta() (dx, dy float32) {
	x, y := unpackXY(m.pos.Load())
	px, py := unpackXY(m.prevPos.Load())
	return x - px, y - py
}

// Scroll returns scroll wheel delta.
// Thread-safe.
func (m *MouseState) Scroll() (x, y float32) {
	return unpackXY(m.frameScroll.Load())
}

// Pressed returns true if button is currently pressed.
// Thread-safe.
func (m *MouseState) Pressed(button MouseButton) bool {
	if button >= MouseButtonCount {
		return false
	}
	return m.current.Load()&(1<<button) != 0
}

// JustPressed returns true if button was just pressed this frame.
// Thread-safe.
func (m *MouseState) JustPressed(button MouseButton) bool {
	if button >= MouseButtonCount {
		return false
	}
	bit := uint32(1) << button
	return m.current.Load()&bit != 0 && m.previous.Load()&bit == 0
}

// JustReleased returns true if button was just released this frame.
// Thread-safe.
func (m *MouseState) JustReleased(button MouseButton) bool {
	if button >= MouseButtonCount {
		return false
	}
	bit := uint32(1) << button
	return m.current.Load()&bit == 0 && m.previous.Load()&bit != 0
}

// Reset clears the pressed buttons and their frame history. The pointer
// position and scroll deltas stay: the pointer is still where it is, and only
// the button releases may have been lost. Call it when button input continuity
// ends — a window losing focus.
// Thread-safe.
func (m *MouseState) Reset() {
	m.current.Store(0)
	m.previous.Store(0)
}

// UpdateFrame advances the mouse state to the next frame.
// Call this once per frame before processing new events.
// Thread-safe. Scroll that arrives while it runs counts toward the next frame.
func (m *MouseState) UpdateFrame() {
	m.previous.Store(m.current.Load())
	m.prevPos.Store(m.pos.Load())
	m.frameScroll.Store(m.scroll.Swap(0))
}
