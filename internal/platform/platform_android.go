package platform

// newPlatformManager answers the platform of the NativeActivity the bootstrap
// started the program in: Android has the one window it holds.
func newPlatformManager() PlatformManager {
	return &nativeActivityPlatform{activity: &processActivity}
}
