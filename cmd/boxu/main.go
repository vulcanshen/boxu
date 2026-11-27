// boxu is the terminu family's container TUI: Docker, Podman, Apple's
// container, containerd and CRI-O in one screen.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/vulcanshen/boxu/internal/ui"
	"github.com/vulcanshen/boxu/internal/version"
	terminu "github.com/vulcanshen/terminu-go"
)

const usage = `boxu: every container runtime in one place

Usage:
  boxu              start
  boxu version      print the version (-v, --version)
  boxu help         print this help (-h, --help)
  boxu update       update boxu to its latest release
  boxu iconwidth    print how many cells an icon and a powerline symbol take
`

func main() {
	os.Exit(command(os.Args[1:], os.Stdout, os.Stderr))
}

// command runs boxu with args and returns its exit status (tdp E1): 0 done,
// 1 not done, 2 used wrongly.
func command(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		if err := ui.New().Run(); err != nil {
			fmt.Fprintln(stderr, "boxu:", err)
			return 1
		}
		return 0
	}
	switch args[0] {
	case "version", "-v", "--version":
		fmt.Fprintln(stdout, version.Display())
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
	case "update":
		return terminu.SelfUpdate{App: "boxu", Version: version.Version, Owner: "vulcanshen", Tap: "vulcanshen/tap",
			Source: "git pull && make install"}.Run(stdout, stderr)
	case "iconwidth":
		for _, line := range terminu.Probe("boxu").Lines() {
			fmt.Fprintln(stdout, line)
		}
	default:
		fmt.Fprintf(stderr, "boxu: Unknown command %q\n\n%s", args[0], usage)
		return 2
	}
	return 0
}
