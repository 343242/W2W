package platform

// IsWindows returns true when compiled for Windows.
func IsWindows() bool {
	return isWindows
}

// IsLinux returns true when compiled for Linux.
func IsLinux() bool {
	return isLinux
}
