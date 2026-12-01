// gui.go - the "open-turkey gui" command.
//
// Opens the graphical interface. A shortcut for anyone who does not want the CLI:
// the same binary serves both audiences without duplicating logic.
package cli

import (
	"github.com/brunodcdo/open-turkey/internal/gui"
	"github.com/spf13/cobra"
)

// guiCmd opens the main Open Turkey window.
var guiCmd = &cobra.Command{
	Use:   "gui",
	Short: "Open the graphical interface (Windows only)",
	Long: "Opens the graphical interface.\n\n" +
		"Available on Windows only. On Linux, use the CLI commands directly.",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		// The GUI applies the same system layers as the CLI, so it also needs
		// administrator privileges.
		if err := requireElevation(); err != nil {
			return err
		}

		return gui.Run()
	},
}

func init() {
	rootCmd.AddCommand(guiCmd)
}
