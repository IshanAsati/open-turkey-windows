// cleanup.go — emergency command that removes every blocking layer.
//
// WHY THIS EXISTS:
// The uninstaller (uninstall.ps1 / make uninstall) must leave the machine truly
// clean. If it only deleted the binary and the database, the hosts file would
// keep our section, the firewall would keep our rules and the browsers would keep
// our policies — and the user would be left with sites blocked forever and no tool
// to undo it.
//
// It also serves as recovery: if the database was deleted or corrupted, the daemon
// no longer knows which blocks were active, but the layers are still applied. This
// command cleans everything without depending on the database.
//
// It is HIDDEN because it is not an everyday command — it is an installation and
// recovery tool.
//
// WHY IT IS LOCK-AWARE:
// "Removes every layer, ignoring the lock" is the cheapest possible escape from a
// locked block: one command and every block is gone, without a single character of
// the typing challenge. Since the lock is the product's core promise, cleanup
// cannot be a free pass.
//
// The policy chosen here is:
//
//  1. If NO active block is locked (including "no database at all"), cleanup runs
//     silently. Recovery and a plain uninstall keep working unattended.
//  2. If ANY active block is locked, cleanup requires completing the SAME typing
//     challenge as "unlock" before touching a layer. A locked block is only
//     removable at the same price as unlocking it.
//  3. --force / --for-uninstall skips the challenge. Why keep such a flag at all,
//     when a flag is trivially a bypass?
//     - Because an unattended uninstall must never wedge: install/uninstall
//     scripts run where nobody can type a 300-character challenge.
//     - Because it adds no capability that the user lacks anyway. Whoever can run
//     cleanup can also open Notepad and delete the "# BEGIN OPEN-TURKEY" section
//     of the hosts file, run `netsh advfirewall reset`, delete the registry
//     policy keys, or just delete the whole install directory. A local
//     administrator can always defeat a single-machine blocker.
//     - The lock's purpose is friction against an impulse, not defence against a
//     determined administrator with the documentation open. The cost/benefit is
//     therefore: put real friction on the easy path (the plain command) and make
//     the deliberate path explicit, documented and loud.
//
// The flag therefore behaves exactly like "unlock" does — it is documented as
// equivalent to completing the typing challenge, and it prints a warning saying so.
package cli

import (
	"fmt"
	"os"

	"github.com/brunodcdo/open-turkey/internal/blocker"
	"github.com/brunodcdo/open-turkey/internal/db"
	"github.com/brunodcdo/open-turkey/internal/lock"
	"github.com/spf13/cobra"
)

// cleanupCmd removes the four blocking layers, tolerating individual errors.
//
// Tolerating errors is intentional: if a layer is already clean, its removal
// returns an error ("does not exist") and that must not prevent cleaning the
// others. The goal is to converge to the clean state on as many layers as
// possible.
var cleanupCmd = &cobra.Command{
	Use:   "cleanup",
	Short: "Remove every blocking layer from the system",
	Long: "Removes the hosts section, the firewall rules and the browser policies.\n\n" +
		"If any active block is locked, cleanup first requires the unlock typing\n" +
		"challenge. Use --force (alias --for-uninstall) to skip it: that flag is\n" +
		"documented as equivalent to unlocking, and is meant only for unattended\n" +
		"uninstall and recovery, never for escaping an active lock.",
	Hidden: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := requireElevation(); err != nil {
			return err
		}

		// Both flag names are accepted for the same thing: --force is the short name
		// the uninstaller uses, --for-uninstall is the explicit one. Accepting both
		// keeps an older or a newer install.ps1 working — a mismatched flag name would
		// make the uninstaller's cleanup fail and leave every layer applied.
		forUninstall, err := cmd.Flags().GetBool("for-uninstall")
		if err != nil {
			return fmt.Errorf("failed to read the --for-uninstall flag: %w", err)
		}

		force, err := cmd.Flags().GetBool("force")
		if err != nil {
			return fmt.Errorf("failed to read the --force flag: %w", err)
		}

		if err := authorizedToClean(forUninstall || force); err != nil {
			return err
		}

		// Remove each layer independently. Errors are reported as warnings, not as
		// fatal failures — the cleanup should be as complete as possible even if one
		// layer resists.
		if err := blocker.RemoveHosts(); err != nil {
			fmt.Printf("warning: hosts file: %v\n", err)
		} else {
			fmt.Println("hosts file cleaned")
		}

		if err := blocker.RemoveFirewall(); err != nil {
			fmt.Printf("warning: firewall: %v\n", err)
		} else {
			fmt.Println("firewall rules removed")
		}

		if err := blocker.RemoveBrowserPolicies(); err != nil {
			fmt.Printf("warning: browser policies: %v\n", err)
		} else {
			fmt.Println("browser policies removed")
		}

		fmt.Println("cleanup finished")
		return nil
	},
}

// authorizedToClean decides whether cleanup may proceed.
//
// See the file header for the policy and its justification. In short:
//   - no locked active block  → proceed (this includes an unreachable database,
//     which is the documented "recover a machine whose DB was deleted" case);
//   - --for-uninstall        → proceed, loudly, because that flag is defined as
//     equivalent to unlocking;
//   - otherwise              → run the typing challenge of the loudest locked
//     block and only proceed if it is completed.
func authorizedToClean(forUninstall bool) error {
	lockedChars, err := longestActiveLock()
	if err != nil {
		// The database could not be consulted. This is exactly the recovery
		// scenario cleanup exists for (DB deleted or corrupted with the layers
		// still applied), so we warn and continue instead of refusing.
		fmt.Fprintf(os.Stderr,
			"warning: could not read the database to check for locked blocks: %v\n", err)
		return nil
	}

	if len(lockedChars) == 0 {
		// No locked active block: nothing to protect.
		return nil
	}

	if forUninstall {
		fmt.Println("WARNING: --for-uninstall was given for a locked block.")
		fmt.Println("WARNING: this is equivalent to completing the unlock challenge and removes it now.")
		return nil
	}

	fmt.Println("At least one active block is locked, so cleanup needs the unlock challenge.")
	fmt.Println("Run 'open-turkey unlock <block>' instead if you only want to lift one block.")
	fmt.Println("Use 'cleanup --for-uninstall' for an unattended uninstall.")

	// Use the largest challenge among the locked blocks: it is the cost of the
	// most protected block, so a chain of easy-to-unlock blocks cannot be used to
	// lower the price of removing a hard one.
	length := 0
	for _, chars := range lockedChars {
		if chars > length {
			length = chars
		}
	}

	ok, err := lock.RunChallenge(length)
	if err != nil {
		return fmt.Errorf("failed to run the unlock challenge: %w", err)
	}
	if !ok {
		return fmt.Errorf("cleanup denied: the unlock challenge was not completed, " +
			"so the locked blocks stay in force (nothing was removed)")
	}

	return nil
}

// longestActiveLock returns the lock_chars value of every active locked block.
//
// It returns an error only when the database cannot be consulted at all; a
// missing block or an empty table is simply an empty result.
func longestActiveLock() (map[string]int, error) {
	database, err := openDB()
	if err != nil {
		return nil, err
	}
	defer database.Close()

	return lockedBlockChallenges(database)
}

// lockedBlockChallenges is the database-facing half of longestActiveLock, split
// out so it can be unit tested without the CLI's fixed database path.
func lockedBlockChallenges(database *db.DB) (map[string]int, error) {
	active, err := database.GetActiveBlocks()
	if err != nil {
		return nil, err
	}

	locked := make(map[string]int)
	for _, block := range active {
		if block.Locked {
			locked[block.BlockName] = block.LockChars
		}
	}

	return locked, nil
}

func init() {
	// Both names mean the same thing: skip the unlock challenge. They are documented
	// as EQUIVALENT TO UNLOCKING and exist only for unattended uninstall and
	// recovery, where nobody can type a 300-character challenge.
	//
	// --force is the name the PowerShell uninstaller passes; --for-uninstall is the
	// explicit spelling recommended to humans. Accepting both avoids a mismatch
	// between the binary and the scripts, which would make the uninstaller fail and
	// leave every blocking layer applied.
	cleanupCmd.Flags().Bool("force", false,
		"Skip the unlock challenge (equivalent to unlocking; unattended uninstall and recovery only)")
	cleanupCmd.Flags().Bool("for-uninstall", false,
		"Alias for --force")

	rootCmd.AddCommand(cleanupCmd)
}
