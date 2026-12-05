package platform

// motionEvent is an AMotionEvent as the input thread read it.
type motionEvent struct {
	// action is AMotionEvent_getAction: the action in its low byte, and the
	// index of the pointer a down or up is of above it.
	action int32

	// eventTime is AMotionEvent_getEventTime, in nanoseconds of the
	// System.nanoTime base.
	eventTime int64

	// pointers are the event's pointers, by index.
	pointers []motionPointer
}

// motionPointer is one pointer of an AMotionEvent, in the display's pixels.
type motionPointer struct {
	id         int32
	toolType   int32
	x, y       float32
	pressure   float32
	touchMajor float32
	touchMinor float32
}
