package platform

/*
#include <android/input.h>
#include <android/looper.h>
*/
import "C" //nolint:gocritic // cgo imports unsafe for itself: dupImport false positive

import (
	"runtime"
	"sync"
)

// The input thread reads the activity's input queue: a goroutine locked to its
// thread, with an ALooper of its own the queue is attached to, as gomobile's
// runInputQueue does. The bootstrap's onInputQueueCreated and
// onInputQueueDestroyed hand it the queue, and nil, and return once it has
// attached or detached it: Android may not be told of the queue after.

// processInputThread is the input thread, one per process, started at the
// first queue handed to it.
var processInputThread = sync.OnceValue(newInputThread)

// inputThread is the thread the activity's input queue is attached to.
type inputThread struct {
	looper *C.ALooper

	// pending is the queue handed to the thread, nil for none, until it has
	// attached it; attached tells the hand that it has.
	pending  chan *C.AInputQueue
	attached chan struct{}

	// event is the event read last, kept here so reading one allocates
	// nothing; pointers is the buffer each motion event's pointers are read
	// into.
	event    *C.AInputEvent
	pointers []motionPointer
}

// newInputThread makes the input thread and starts its goroutine, returning
// once its looper is prepared.
func newInputThread() *inputThread {
	thread := &inputThread{pending: make(chan *C.AInputQueue, 1), attached: make(chan struct{})}
	prepared := make(chan struct{})
	go thread.run(prepared)
	<-prepared
	return thread
}

//export gogpuInputQueueCreated
func gogpuInputQueueCreated(queue *C.AInputQueue) {
	processInputThread().hand(queue)
}

//export gogpuInputQueueDestroyed
func gogpuInputQueueDestroyed(_ *C.AInputQueue) {
	processInputThread().hand(nil)
}

// hand gives the thread queue in place of the one it reads, and returns once
// it is attached.
func (t *inputThread) hand(queue *C.AInputQueue) {
	t.pending <- queue
	C.ALooper_wake(t.looper)
	<-t.attached
}

// run reads the queue it was handed, finishing each event once the IME saw
// it. A queue handed meanwhile replaces it, read to its end first. It looks
// for one at every return of the looper, not only at a wake: a wake and the
// queue's input in one poll answer the input alone.
func (t *inputThread) run(prepared chan<- struct{}) {
	runtime.LockOSThread()
	t.looper = C.ALooper_prepare(C.ALOOPER_PREPARE_ALLOW_NON_CALLBACKS)
	close(prepared)
	var queue *C.AInputQueue
	for {
		C.ALooper_pollOnce(-1, nil, nil, nil)
		select {
		case next := <-t.pending:
			if queue != nil {
				t.readQueue(queue)
				C.AInputQueue_detachLooper(queue)
			}
			queue = next
			if queue != nil {
				C.AInputQueue_attachLooper(queue, t.looper, 0, nil, nil)
			}
			t.attached <- struct{}{}
		default:
		}
		if queue != nil {
			t.readQueue(queue)
		}
	}
}

// readQueue reports and finishes every event queue holds.
func (t *inputThread) readQueue(queue *C.AInputQueue) {
	for C.AInputQueue_getEvent(queue, &t.event) >= 0 {
		event := t.event
		if C.AInputQueue_preDispatchEvent(queue, event) != 0 {
			continue // the IME took it, and finishes it
		}
		handled := C.int(0)
		if t.report(event) {
			handled = 1
		}
		C.AInputQueue_finishEvent(queue, event, handled)
	}
}

// report reports event to the activity and answers whether it was handled:
// every motion is, and a key as reportKey answers.
func (t *inputThread) report(event *C.AInputEvent) bool {
	switch C.AInputEvent_getType(event) {
	case C.AINPUT_EVENT_TYPE_MOTION:
		processActivity.reportMotion(t.readMotion(event))
		return true
	case C.AINPUT_EVENT_TYPE_KEY:
		return processActivity.reportKey(int32(C.AKeyEvent_getAction(event)), int32(C.AKeyEvent_getKeyCode(event)))
	}
	return false
}

// readMotion reads a motion event's action, time and pointers, the pointers
// into t's buffer.
func (t *inputThread) readMotion(event *C.AInputEvent) motionEvent {
	t.pointers = t.pointers[:0]
	for i := range C.size_t(C.AMotionEvent_getPointerCount(event)) {
		t.pointers = append(t.pointers, motionPointer{
			id:         int32(C.AMotionEvent_getPointerId(event, i)),
			toolType:   int32(C.AMotionEvent_getToolType(event, i)),
			x:          float32(C.AMotionEvent_getX(event, i)),
			y:          float32(C.AMotionEvent_getY(event, i)),
			pressure:   float32(C.AMotionEvent_getPressure(event, i)),
			touchMajor: float32(C.AMotionEvent_getTouchMajor(event, i)),
			touchMinor: float32(C.AMotionEvent_getTouchMinor(event, i)),
		})
	}
	return motionEvent{
		action:    int32(C.AMotionEvent_getAction(event)),
		eventTime: int64(C.AMotionEvent_getEventTime(event)),
		pointers:  t.pointers,
	}
}
