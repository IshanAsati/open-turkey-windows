// Package main is the entry point of Open Turkey - a command-line productivity
// blocker for Linux and Windows.
//
// WHY IS main.go SO SMALL?
//
// Separation of concerns. The only job of main.go is to bootstrap the
// application. All command, flag and execution logic lives in the internal/
// packages, which brings a few advantages:
//
//   - Testability: internal packages can be tested in isolation, without
//     running the whole binary.
//   - Organisation: each package has a single responsibility.
//   - Encapsulation: the internal/ directory prevents external modules from
//     accidentally importing our internals.
//
// main() simply delegates to cli.Execute(), which configures and runs the root
// command using the Cobra pattern.
package main

import (
	"github.com/brunodcdo/open-turkey/internal/cli"
)

// main is the application entry point. It calls cli.Execute(), which sets up
// the Cobra root command and processes the command-line arguments. On error,
// Execute() prints the message and exits with an appropriate status code.
func main() {
	cli.Execute()
}
