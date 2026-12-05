// The NativeActivity bootstrap: Android's NativeActivity loads the program's
// library and calls ANativeActivity_onCreate, which binds the activity's
// callbacks and, the first time in the process, starts the program's main.main
// on a goroutine of its own (gogpuStartProgram). Every callback runs on the Java
// main thread and only tells the Go side, bootstrap_android.go, what changed.
// So do the natives of org.gogpu.GoGPUActivity, android/GoGPUActivity.java,
// which tell of its hidden text field and of the window's insets.

#include <dlfcn.h>
#include <jni.h>
#include <stdint.h>
#include <stdlib.h>

#include <android/configuration.h>
#include <android/input.h>
#include <android/log.h>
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

// textChanged is GoGPUActivity.textChanged: its hidden text field went from
// was to now, both UTF-8.
static void textChanged(JNIEnv* env, jclass class, jbyteArray was, jbyteArray now) {
	jbyte* wasBytes = (*env)->GetByteArrayElements(env, was, NULL);
	jbyte* nowBytes = (*env)->GetByteArrayElements(env, now, NULL);
	gogpuTextChanged((char*)wasBytes, (*env)->GetArrayLength(env, was), (char*)nowBytes, (*env)->GetArrayLength(env, now));
	(*env)->ReleaseByteArrayElements(env, was, wasBytes, JNI_ABORT);
	(*env)->ReleaseByteArrayElements(env, now, nowBytes, JNI_ABORT);
}

// textKeyPressed is GoGPUActivity.keyPressed: a key its hidden text field
// does not edit itself.
static void textKeyPressed(JNIEnv* env, jclass class, jint keyCode) {
	gogpuTextKeyPressed(keyCode);
}

// insetsChanged is GoGPUActivity.insetsChanged: what covers the window's
// edges, in pixels, the display cutout's left, top, right and bottom insets,
// then the visible system bars', then the keyboard's.
static void insetsChanged(JNIEnv* env, jclass class, jintArray insets) {
	jint values[12] = {0};
	(*env)->GetIntArrayRegion(env, insets, 0, 12, values);
	gogpuInsetsChanged((int32_t*)values);
}

// registerGoGPUActivityNatives registers GoGPUActivity's natives, when the APK
// holds the class. FindClass would look through the class loader of its
// caller, NativeActivity's, which is the system's: the class is loaded through
// the activity's own.
static void registerGoGPUActivityNatives(ANativeActivity* activity) {
	static const JNINativeMethod natives[] = {
		{"textChanged", "([B[B)V", (void*)textChanged},
		{"keyPressed", "(I)V", (void*)textKeyPressed},
		{"insetsChanged", "([I)V", (void*)insetsChanged},
	};
	JNIEnv* env = activity->env;
	jclass activityClass = (*env)->GetObjectClass(env, activity->clazz);
	jmethodID getClassLoader = (*env)->GetMethodID(env, activityClass, "getClassLoader", "()Ljava/lang/ClassLoader;");
	jobject loader = (*env)->CallObjectMethod(env, activity->clazz, getClassLoader);
	jclass loaderClass = (*env)->GetObjectClass(env, loader);
	jmethodID loadClass = (*env)->GetMethodID(env, loaderClass, "loadClass", "(Ljava/lang/String;)Ljava/lang/Class;");
	jstring name = (*env)->NewStringUTF(env, "org.gogpu.GoGPUActivity");
	jclass goGPUActivityClass = (*env)->CallObjectMethod(env, loader, loadClass, name);
	if ((*env)->ExceptionCheck(env)) {
		(*env)->ExceptionClear(env); // a plain NativeActivity's APK, with no GoGPUActivity
	} else {
		(*env)->RegisterNatives(env, goGPUActivityClass, natives, sizeof(natives) / sizeof(natives[0]));
		(*env)->DeleteLocalRef(env, goGPUActivityClass);
	}
	(*env)->DeleteLocalRef(env, name);
	(*env)->DeleteLocalRef(env, loaderClass);
	(*env)->DeleteLocalRef(env, loader);
	(*env)->DeleteLocalRef(env, activityClass);
}

// gogpuSetKeyboardVisible calls the activity object's showKeyboard or
// hideKeyboard, GoGPUActivity's, from any thread, attaching it to the Java VM
// for the call if it is not, and answers 0 when the activity has none.
int32_t gogpuSetKeyboardVisible(uintptr_t javaVM, uintptr_t object, int32_t visible) {
	JavaVM* vm = (JavaVM*)javaVM;
	JNIEnv* env;
	int attached = 0;
	switch ((*vm)->GetEnv(vm, (void**)&env, JNI_VERSION_1_6)) {
	case JNI_OK:
		break;
	case JNI_EDETACHED:
		if ((*vm)->AttachCurrentThread(vm, &env, NULL) != JNI_OK) {
			return 0;
		}
		attached = 1;
		break;
	default:
		return 0;
	}
	jclass class = (*env)->GetObjectClass(env, (jobject)object);
	jmethodID method = (*env)->GetMethodID(env, class, visible ? "showKeyboard" : "hideKeyboard", "()V");
	(*env)->DeleteLocalRef(env, class);
	int32_t called = 0;
	if (method != NULL) {
		(*env)->CallVoidMethod(env, (jobject)object, method);
		called = !(*env)->ExceptionCheck(env);
	}
	(*env)->ExceptionClear(env);
	if (attached) {
		(*vm)->DetachCurrentThread(vm);
	}
	return called;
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

// The input queue is the input thread's, inputthread_android.go: these hand it
// over and return once the thread attached or detached it.
static void onInputQueueCreated(ANativeActivity* activity, AInputQueue* queue) {
	gogpuInputQueueCreated(queue);
}

static void onInputQueueDestroyed(ANativeActivity* activity, AInputQueue* queue) {
	gogpuInputQueueDestroyed(queue);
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

	registerGoGPUActivityNatives(activity);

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
