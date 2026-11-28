// Command burnrate drives a STREONOR Stream Controller S15 from macOS.
//
// Run without arguments it opens the live AI board (a Fyne window plus a
// menu-bar icon). Subcommands configure keys from a TOML deck file, push
// images, listen for key presses and run host-side actions; see
// "burnrate --help".
//
// When the binary is invoked under the name "burnrate-hook-<provider>" it acts
// as a lifecycle hook for that AI agent, recording one event from stdin.
package main
