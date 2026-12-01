// Package cli defines the command-line interface of Open Turkey, built on Cobra.
//
// Cobra organises an application into "commands" that may have subcommands,
// flags and arguments. For example, "open-turkey block create social-media" has:
//   - "open-turkey" as the root command
//   - "block" as a subcommand
//   - "create" as a sub-subcommand
//   - "social-media" as an argument
//
// This file defines the root command and the Execute() entry point.
package cli

import (
	"fmt"
	"os"

	"github.com/brunodcdo/open-turkey/internal/privilege"
	"github.com/spf13/cobra"
)

// rootCmd is the root command. Every other command is added as a child of it.
// When the user runs "open-turkey" with no arguments, Cobra prints this
// command's help automatically.
var rootCmd = &cobra.Command{
	Use:   "open-turkey",
	Short: "Command-line productivity blocker",

	// Silence Cobra's automatic error and usage printing: Execute() already
	// prints the message, and Cobra would additionally print "Error:" and the
	// full usage text, duplicating the output.
	SilenceUsage:  true,
	SilenceErrors: true,
}

// Execute runs the root command.
//
// Called by main.go - this is the CLI entry point. Any command that returns an
// error has its message printed to stderr, and the process exits with status 1.
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

// requireElevation checks whether the process can modify the system.
//
// All four blocking layers need root (Linux) or Administrator (Windows): the
// hosts file, the firewall, the browser policies and terminating other users'
// processes. Without an explicit check the user would hit "Access is denied"
// halfway through an operation, possibly after some layers were already
// applied. Checking up front gives a clear message and avoids partial state.
//
// On Linux the normal installation goes through a sudo wrapper, so this rarely
// fires. On Windows it is the safety net for anyone who builds without the
// embedded manifest.
func requireElevation() error {
	if privilege.IsElevated() {
		return nil
	}
	return fmt.Errorf("this command requires administrator privileges. " +
		"On Windows, run it from a terminal opened with 'Run as administrator'; " +
		"on Linux, use sudo")
}
