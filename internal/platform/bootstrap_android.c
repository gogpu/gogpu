// The NativeActivity bootstrap: Android's NativeActivity loads the program's
// library and calls ANativeActivity_onCreate, which binds the activity's
// callbacks and, the first time in the process, starts the program's main.main
// on a goroutine of its own (gogpuStartProgram). Every callback runs on the Java
// main thread and only tells the Go side, bootstrap_android.go, what changed.

#include <dlfcn.h>
#include <jni.h>
#include <stdint.h>
#include <stdlib.h>

#include <android/configuration.h>
#include <android/input.h>
#include <android/log.h>
#include <android/looper.h>
#include <android/native_activity.h>
#include <android/native_window.h>

#include "_cgo_export.h"

// programStarted is set once main.main runs: it runs once per process, and a
// recreated activity only binds its callbacks.
static int programStarted;

// heldWindow is the native window the bootstrap holds a reference to, NULL
// while it holds none.
static ANativeWindow* heldWindow;

void gogpuFinishActivity(uintptr_t activity) {
	ANativeActivity_finish((ANativeActivity*)activity);
}

static void readConfiguration(ANativeActivity* activity, int32_t* density, int32_t* nightMode) {
	AConfiguration* configuration = AConfiguration_new();
	AConfiguration_fromAssetManager(configuration, activity->assetManager);
	*density = AConfiguration_getDensity(configuration);
	*nightMode = AConfiguration_getUiModeNight(configuration) == ACONFIGURATION_UI_MODE_NIGHT_YES;
	AConfiguration_delete(configuration);
}

// isFinishing answers Activity.isFinishing, through JNI: onDestroy does not
// tell a finishing activity from one destroyed to be recreated.
static int32_t isFinishing(ANativeActivity* activity) {
	JNIEnv* env = activity->env;
	jclass class = (*env)->GetObjectClass(env, activity->clazz);
	jmethodID method = (*env)->GetMethodID(env, class, "isFinishing", "()Z");
	jboolean finishing = (*env)->CallBooleanMethod(env, activity->clazz, method);
	(*env)->DeleteLocalRef(env, class);
	if ((*env)->ExceptionCheck(env)) {
		(*env)->ExceptionClear(env);
		return 1;
	}
	return finishing == JNI_TRUE;
}

static void onStart(ANativeActivity* activity) {
	gogpuActivityStarted();
}

static void onResume(ANativeActivity* activity) {}

static void* onSaveInstanceState(ANativeActivity* activity, size_t* outSize) {
	*outSize = 0;
	return NULL;
}

static void onPause(ANativeActivity* activity) {}

static void onStop(ANativeActivity* activity) {
	gogpuActivityStopped();
}

static void onDestroy(ANativeActivity* activity) {
	gogpuActivityDestroyed(isFinishing(activity));
}

static void onWindowFocusChanged(ANativeActivity* activity, int hasFocus) {
	gogpuWindowFocusChanged(hasFocus != 0);
}

static void onNativeWindowCreated(ANativeActivity* activity, ANativeWindow* window) {
	ANativeWindow_acquire(window);
	heldWindow = window;
	gogpuNativeWindowCreated((uintptr_t)window, ANativeWindow_getWidth(window), ANativeWindow_getHeight(window));
}

// reportWindowSize tells the held native window's size, if one is held.
static void reportWindowSize(void) {
	if (heldWindow != NULL) {
		gogpuNativeWindowResized(ANativeWindow_getWidth(heldWindow), ANativeWindow_getHeight(heldWindow));
	}
}

static void onNativeWindowResized(ANativeActivity* activity, ANativeWindow* window) {
	reportWindowSize();
}

static void onNativeWindowRedrawNeeded(ANativeActivity* activity, ANativeWindow* window) {}

// onNativeWindowDestroyed returns once the app released its surface on the
// window, or the Go side's wait for it timed out: nothing may touch the window
// after it returns.
static void onNativeWindowDestroyed(ANativeActivity* activity, ANativeWindow* window) {
	if (!gogpuNativeWindowDestroyed()) {
		__android_log_print(ANDROID_LOG_WARN, "gogpu", "the app did not release its surface on the destroyed native window in time: releasing the window anyway");
	}
	heldWindow = NULL;
	ANativeWindow_release(window);
}

// drainInput finishes every input event unhandled, after the IME saw it, so
// the system keeps its own handling of keys and Android reports no stalled
// input. It is the main looper's callback for the activity's input queue.
static int drainInput(int fd, int events, void* data) {
	AInputQueue* queue = data;
	AInputEvent* event = NULL;
	while (AInputQueue_getEvent(queue, &event) >= 0) {
		if (AInputQueue_preDispatchEvent(queue, event)) {
			continue;
		}
		AInputQueue_finishEvent(queue, event, 0);
	}
	return 1;
}

static void onInputQueueCreated(ANativeActivity* activity, AInputQueue* queue) {
	AInputQueue_attachLooper(queue, ALooper_forThread(), 0, drainInput, queue);
}

static void onInputQueueDestroyed(ANativeActivity* activity, AInputQueue* queue) {
	AInputQueue_detachLooper(queue);
}

static void onContentRectChanged(ANativeActivity* activity, const ARect* rect) {
	reportWindowSize();
}

static void onConfigurationChanged(ANativeActivity* activity) {
	int32_t density;
	int32_t nightMode;
	readConfiguration(activity, &density, &nightMode);
	gogpuConfigurationChanged(density, nightMode);
	reportWindowSize();
}

static void onLowMemory(ANativeActivity* activity) {
	gogpuLowMemory();
}

JNIEXPORT void ANativeActivity_onCreate(ANativeActivity* activity, void* savedState, size_t savedStateSize) {
	ANativeActivityCallbacks* callbacks = activity->callbacks;
	callbacks->onStart = onStart;
	callbacks->onResume = onResume;
	callbacks->onSaveInstanceState = onSaveInstanceState;
	callbacks->onPause = onPause;
	callbacks->onStop = onStop;
	callbacks->onDestroy = onDestroy;
	callbacks->onWindowFocusChanged = onWindowFocusChanged;
	callbacks->onNativeWindowCreated = onNativeWindowCreated;
	callbacks->onNativeWindowResized = onNativeWindowResized;
	callbacks->onNativeWindowRedrawNeeded = onNativeWindowRedrawNeeded;
	callbacks->onNativeWindowDestroyed = onNativeWindowDestroyed;
	callbacks->onInputQueueCreated = onInputQueueCreated;
	callbacks->onInputQueueDestroyed = onInputQueueDestroyed;
	callbacks->onContentRectChanged = onContentRectChanged;
	callbacks->onConfigurationChanged = onConfigurationChanged;
	callbacks->onLowMemory = onLowMemory;

	int32_t density;
	int32_t nightMode;
	readConfiguration(activity, &density, &nightMode);
	gogpuActivityCreated((uintptr_t)activity, (uintptr_t)activity->vm, (uintptr_t)activity->clazz,
		(uintptr_t)activity->assetManager, (char*)activity->internalDataPath, activity->sdkVersion, density, nightMode);

	if (!programStarted) {
		// In a c-shared library the runtime and every init have run when it
		// loaded, but not main.main, which the program exports as a symbol.
		void* mainPC = dlsym(RTLD_DEFAULT, "main.main");
		if (mainPC == NULL) {
			__android_log_print(ANDROID_LOG_FATAL, "gogpu", "the library has no main.main: build the program's main package with -buildmode=c-shared");
			abort();
		}
		programStarted = 1;
		gogpuStartProgram((uintptr_t)mainPC);
	}
}
