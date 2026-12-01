//go:build linux

// privilege_linux.go - privilege check on Linux.
package privilege

import "os"

// isElevated treats only UID 0 (root) as elevated, which is what the sudo
// wrapper guarantees in a normal installation.
func isElevated() bool {
	return os.Geteuid() == 0
}
