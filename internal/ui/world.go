package ui

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/vulcanshen/boxu/internal/box"
	"github.com/vulcanshen/boxu/internal/cli"
	"github.com/vulcanshen/boxu/internal/docker"
	"github.com/vulcanshen/boxu/internal/store"
)

// World is what boxu reaches outside itself: the machine's contexts, the
// engines behind them, its own files, the clock. Tests give it one of their
// own.
type World struct {
	// Dirs are where boxu's own files are (tdp E3).
	Dirs store.Dirs
	// Detect finds the contexts on this machine, in the order they are listed.
	Detect func() []box.Context
	// Open makes the engine of a context; it does not connect yet.
	Open func(box.Context) (box.Engine, error)
	// Now is the time.
	Now func() time.Time
	// Exec runs a program in dir (the current one when "") and returns what
	// it printed, a line each; HasProgram reports whether it is on PATH.
	Exec       func(ctx context.Context, dir, name string, args ...string) ([]string, error)
	HasProgram func(name string) bool
	// FileExists reports whether a file is there.
	FileExists func(path string) bool
	// ShellCommand is the command line of a shell in a container of a
	// context.
	ShellCommand func(ctx box.Context, id string) []string
}

// realWorld is the user's machine.
func realWorld() World {
	home, _ := os.UserHomeDir()
	return World{
		Dirs: store.FindDirs(home, os.Getenv),
		Detect: func() []box.Context {
			var conns []byte
			if _, err := exec.LookPath("podman"); err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				conns, _ = exec.CommandContext(ctx, "podman", "system", "connection", "list", "--format", "json").Output()
			}
			exists := func(path string) bool { _, err := os.Stat(path); return err == nil }
			run := func(name string, args ...string) ([]byte, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				return exec.CommandContext(ctx, name, args...).Output()
			}
			found := append(docker.Detect(home, os.Getenv), docker.DetectPodman(conns, os.Getenv, exists)...)
			found = append(found, cli.DetectContainerd(exists, run, exists(strings.TrimPrefix(docker.DefaultSocket, "unix://")))...)
			found = append(found, cli.DetectCRIO(exists, os.ReadFile)...)
			return append(found, cli.DetectApple(func(name string) bool { _, err := exec.LookPath(name); return err == nil })...)
		},
		Open: func(c box.Context) (box.Engine, error) {
			switch c.Runtime {
			case box.Docker:
				return docker.Open(c.Address)
			case box.Podman:
				return docker.OpenPodman(c.Address, c.Identity)
			case box.Containerd:
				return cli.OpenContainerd(c)
			case box.CRIO:
				return cli.OpenCRIO(c)
			case box.Apple:
				return cli.OpenApple(c)
			}
			return nil, &box.Problem{State: box.Unreachable, Why: "boxu cannot talk to " + string(c.Runtime) + " yet"}
		},
		Now: time.Now,
		Exec: func(ctx context.Context, dir, name string, args ...string) ([]string, error) {
			cmd := exec.CommandContext(ctx, name, args...)
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			var lines []string
			for _, line := range strings.Split(string(out), "\n") {
				if line = strings.TrimRight(line, "\r"); line != "" {
					lines = append(lines, line)
				}
			}
			return lines, err
		},
		HasProgram:   func(name string) bool { _, err := exec.LookPath(name); return err == nil },
		FileExists:   func(path string) bool { _, err := os.Stat(path); return err == nil },
		ShellCommand: shellCommand,
	}
}
