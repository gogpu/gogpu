package gogpu

import "github.com/gogpu/gogpu/internal/platform"

// AndroidActivity is the Android activity a program runs in, for hosts that
// reach Android through JNI or the NDK: the asset manager reads the APK's
// assets, the internal data path holds the app's private files, and the Java
// VM and the activity object call into Java.
type AndroidActivity struct {
	// JavaVM is the process's JavaVM*.
	JavaVM uintptr

	// JavaObject is the activity's jobject, a global reference to whatever
	// subclass of android.app.NativeActivity was launched, valid until the
	// activity is destroyed.
	JavaObject uintptr

	// AssetManager is the AAssetManager* of the APK's assets.
	AssetManager uintptr

	// InternalDataPath is the app's private files directory.
	InternalDataPath string

	// SDKVersion is the device's API level.
	SDKVersion int
}

// CurrentAndroidActivity answers the activity the program runs in, and false
// while none is: off Android, and on Android from an activity's destruction
// until it is created again. It may be called from any goroutine; a JNI call
// needs its thread attached to JavaVM first.
func CurrentAndroidActivity() (AndroidActivity, bool) {
	activity, ok := platform.CurrentAndroidActivity()
	return AndroidActivity(activity), ok
}
