package platform

/*
#cgo LDFLAGS: -landroid -llog -ldl

#include <stdint.h>

void gogpuFinishActivity(uintptr_t activity);
int32_t gogpuSetKeyboardVisible(uintptr_t javaVM, uintptr_t object, int32_t visible);
*/
import "C" //nolint:gocritic // cgo imports unsafe for itself: dupImport false positive

import (
	"os"
	"runtime"
	"unsafe" //nolint:gocritic // see import "C"
)

// The NativeActivity bootstrap, bootstrap_android.c, calls these from the Java
// main thread. They only record what Android told and queue events.

func init() {
	processActivity.finish = func(activityHandle uintptr) { C.gogpuFinishActivity(C.uintptr_t(activityHandle)) }
	processActivity.setKeyboardVisible = func(activity AndroidActivity, visible bool) bool {
		show := C.int32_t(0)
		if visible {
			show = 1
		}
		return C.gogpuSetKeyboardVisible(C.uintptr_t(activity.JavaVM), C.uintptr_t(activity.JavaObject), show) != 0
	}
}

//export gogpuActivityCreated
func gogpuActivityCreated(activityHandle, javaVM, javaObject, assetManager C.uintptr_t, internalDataPath *C.char, sdkVersion, density, nightMode C.int32_t) {
	activity := AndroidActivity{
		JavaVM:           uintptr(javaVM),
		JavaObject:       uintptr(javaObject),
		AssetManager:     uintptr(assetManager),
		InternalDataPath: C.GoString(internalDataPath),
		SDKVersion:       int(sdkVersion),
	}
	processActivity.bind(uintptr(activityHandle), activity, int(density), nightMode != 0)
}

//export gogpuActivityDestroyed
func gogpuActivityDestroyed(finishing C.int32_t) {
	if processActivity.unbind(finishing != 0) {
		os.Exit(0)
	}
}

//export gogpuConfigurationChanged
func gogpuConfigurationChanged(density, nightMode C.int32_t) {
	processActivity.configure(int(density), nightMode != 0)
}

//export gogpuNativeWindowCreated
func gogpuNativeWindowCreated(window C.uintptr_t, width, height C.int32_t) {
	processActivity.attachNativeWindow(uintptr(window), int(width), int(height))
}

//export gogpuNativeWindowResized
func gogpuNativeWindowResized(width, height C.int32_t) {
	processActivity.resizeNativeWindow(int(width), int(height))
}

// gogpuNativeWindowDestroyed answers 0 when the app did not release its
// surface on the native window in time: the bootstrap logs it.
//
//export gogpuNativeWindowDestroyed
func gogpuNativeWindowDestroyed() C.int32_t {
	if processActivity.detachNativeWindow() {
		return 1
	}
	return 0
}

//export gogpuActivityStarted
func gogpuActivityStarted() {
	processActivity.reportLifecycle(EventResumed)
}

//export gogpuActivityStopped
func gogpuActivityStopped() {
	processActivity.reportLifecycle(EventSuspended)
}

//export gogpuLowMemory
func gogpuLowMemory() {
	processActivity.reportLifecycle(EventMemoryWarning)
}

//export gogpuWindowFocusChanged
func gogpuWindowFocusChanged(focused C.int32_t) {
	processActivity.changeFocus(focused != 0)
}

//export gogpuTextChanged
func gogpuTextChanged(was *C.char, wasLength C.int32_t, now *C.char, nowLength C.int32_t) {
	processActivity.reportTextChange(C.GoStringN(was, C.int(wasLength)), C.GoStringN(now, C.int(nowLength)))
}

//export gogpuTextKeyPressed
func gogpuTextKeyPressed(keyCode C.int32_t) {
	processActivity.reportTextKey(int32(keyCode))
}

// gogpuInsetsChanged takes the 12 insets GoGPUActivity.insetsChanged tells,
// in pixels: the display cutout's left, top, right and bottom, then the
// visible system bars', then the keyboard's.
//
//export gogpuInsetsChanged
func gogpuInsetsChanged(values *C.int32_t) {
	told := unsafe.Slice(values, 12)
	side := func(first int) Insets {
		return Insets{Left: float64(told[first]), Top: float64(told[first+1]), Right: float64(told[first+2]), Bottom: float64(told[first+3])}
	}
	processActivity.reportInsets(WindowInsets{DisplayCutout: side(0), SystemBars: side(4), OnScreenKeyboard: side(8)})
}

// gogpuStartProgram runs the program's main.main, at mainPC, on a goroutine
// locked to its thread: the program thread, never the Java main thread. The
// bootstrap calls it once per process. Once main.main returns, the activity is
// finished and the process exits at its destruction.
//
//export gogpuStartProgram
func gogpuStartProgram(mainPC C.uintptr_t) {
	go runProgram(uintptr(mainPC))
}

// runProgram calls the function at pc, as gomobile calls main.main, through a
// func value: one points at a word holding the code address.
func runProgram(pc uintptr) {
	runtime.LockOSThread()
	code := &pc
	program := *(*func())(unsafe.Pointer(&code))
	program()
	if processActivity.endProgram() {
		os.Exit(0)
	}
}
