// daemon.go - command that starts the Open Turkey daemon.
//
// WHAT IS A DAEMON?
// A daemon is a program that runs in the background with no direct user
// interaction. Think of it as a guard that stays awake the whole time, even when
// nobody is watching.
//
// WHY DOES OPEN TURKEY NEED ONE?
// Without a daemon the block would be trivial to escape. The user could:
//   - edit the hosts file by hand to remove our entries
//   - flush the firewall rules
//   - delete the browser policy files
//   - simply reboot to clear everything
//
// The daemon continuously checks all of those and re-applies the block when it
// detects that someone (or a system update) removed it. It is the reason the
// block survives an impulse.
//
// HOW IS IT STARTED?
// This command is normally NOT called by the user. On Linux it is started by
// systemd through the unit file in /etc/systemd/system/, and on Windows by the
// Service Control Manager.
//
// Manual use, for debugging:
//
//	sudo open-turkey daemon           (Linux)
//	open-turkey daemon                (Windows, elevated terminal)
//
// The correct way, via the service manager:
//
//	sudo systemctl start open-turkey  (Linux)
//	Start-Service OpenTurkey          (Windows)
package cli

import (
	"github.com/brunodcdo/open-turkey/internal/daemon"
	"github.com/spf13/cobra"
)

// daemonCmd starts the Open Turkey daemon.
//
// It runs an infinite loop that enforces the blocking layers and only returns
// when the process receives a stop request or is killed. All of the logic lives
// in the "internal/daemon" package; this command is only a bridge between Cobra
// and that package.
var daemonCmd = &cobra.Command{
	Use:   "daemon",
	Short: "Start the Open Turkey daemon (normally managed by the system service)",
	RunE: func(cmd *cobra.Command, args []string) error {
		// On Windows the service already runs as LocalSystem, and on Linux as
		// root. This check only fires on a manual run outside the service,
		// which is exactly the debugging case where the layers need permission.
		if err := requireElevation(); err != nil {
			return err
		}

		// daemon.Run() starts the main loop. This call BLOCKS: it only returns
		// when the daemon stops (signal, service stop request or fatal error).
		return daemon.Run()
	},
}

// init registers the daemon command under rootCmd.
//
// After this, the user can run:
//
//	open-turkey daemon
func init() {
	rootCmd.AddCommand(daemonCmd)
}
