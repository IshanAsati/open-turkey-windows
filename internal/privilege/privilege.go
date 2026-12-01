// Package privilege reports whether the process is running with administrator
// privileges.
//
// WHY THIS EXISTS:
//
// All four blocking layers need root/Administrator: writing the hosts file,
// changing the firewall, altering the browser policy registry keys and
// terminating other users' processes. Without an explicit check, a normal user
// would get confusing "Access is denied" errors in the middle of an operation,
// after some layers had already been applied.
//
// Checking up front gives a clear message and avoids partial state.
package privilege

// IsElevated returns true when the process has administrator privileges.
//
// The implementation is platform specific: privilege_linux.go and
// privilege_windows.go.
func IsElevated() bool {
	return isElevated()
}
