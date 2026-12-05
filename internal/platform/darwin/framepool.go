//go:build darwin

package darwin

import "runtime"

// RunInFramePool executes fn inside a fresh NSAutoreleasePool.
//
// Use on the render thread once per frame. Metal drawables and transient ObjC
// objects are autoreleased; without per-frame draining, IOSurface memory grows
// during live window resize (Apple MTLBestPracticesGuide, imgui #2910).
//
// The pool belongs to the OS thread that creates it: draining it from another
// thread corrupts ObjC's thread-local pool stack (seen as a SIGSEGV inside
// drain when the goroutine migrated across the pair). The function therefore
// owns its affinity for the pool's lifetime: LockOSThread before the pool
// exists, UnlockOSThread after the drain. The lock is counted, so a caller
// that already pinned its thread — the render thread (internal/thread) and the
// main goroutine (init.go) — keeps its pin after the unlock. AppKit's
// main-thread requirement is separate and unchanged: this wraps the caller's
// work on the caller's thread; it never moves work between threads.
func RunInFramePool(fn func()) {
	defer PopFramePool(PushFramePool())
	fn()
}

// PushFramePool opens a fresh NSAutoreleasePool for a frame split across two
// calls, HostLoop's BeginFrame and EndFrame; PopFramePool drains it. The pair
// owns the OS thread for the pool's lifetime, as RunInFramePool does: Push
// locks it before the pool exists, and Pop unlocks it after the drain, so the
// goroutine cannot migrate between the two. Each Push is matched by one Pop,
// on the same goroutine.
func PushFramePool() uintptr {
	initSelectors()
	initClasses()

	runtime.LockOSThread()
	return uintptr(classes.NSAutoreleasePool.Send(selectors.new))
}

// PopFramePool drains the pool PushFramePool returned, when it opened one, and
// releases the thread Push locked.
func PopFramePool(pool uintptr) {
	defer runtime.UnlockOSThread()
	if pool != 0 {
		ID(pool).Send(selectors.drain)
	}
}
