//go:build windows

// privilege_windows.go - privilege check on Windows.
package privilege

import "golang.org/x/sys/windows"

// isElevated inspects the current process token.
//
// IsElevated() is true when UAC has filtered the token to the "high" integrity
// level (Administrator). That covers both a session started as Administrator
// and a process elevated through a UAC prompt - what matters is the effective
// integrity level of the process.
func isElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}
