//go:build android

package sound

// platformPlay is a no-op on Android: system sounds belong to the Java side,
// which a NativeActivity reaches only through JNI.
func platformPlay(_ SystemSound) {}

// platformPlayFile is a no-op on Android.
func platformPlayFile(_ string) error { return nil }
