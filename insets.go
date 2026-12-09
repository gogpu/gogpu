package gogpu

// Insets are how far in from each edge of a window something covers it, in
// the window's logical pixels (DIP).
type Insets struct {
	Left, Top, Right, Bottom float64
}

// WindowInsets is what covers the edges of a window: Window.Insets answers
// it.
type WindowInsets struct {
	// DisplayCutout is where the display shows nothing of the window, such as
	// a camera's notch, as the strip along the edge it sits on.
	DisplayCutout Insets

	// SystemBars are the system's bars drawn over the window, such as a status
	// or a navigation bar, while they show: a hidden bar covers nothing, nor
	// do the system's gesture zones, which take only a swipe from an edge.
	SystemBars Insets

	// OnScreenKeyboard is the keyboard ShowOnScreenKeyboard shows, while it
	// shows: on Android, from the bottom edge to the keyboard's top.
	OnScreenKeyboard Insets
}
