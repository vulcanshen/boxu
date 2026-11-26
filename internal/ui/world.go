package ui

import (
	"os"
	"time"

	"github.com/vulcanshen/boxu/internal/box"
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
}

// realWorld is the user's machine.
func realWorld() World {
	home, _ := os.UserHomeDir()
	return World{
		Dirs:   store.FindDirs(home, os.Getenv),
		Detect: func() []box.Context { return docker.Detect(home, os.Getenv) },
		Open: func(c box.Context) (box.Engine, error) {
			switch c.Runtime {
			case box.Docker:
				return docker.Open(c.Address)
			}
			return nil, &box.Problem{State: box.Unreachable, Why: "boxu cannot talk to " + string(c.Runtime) + " yet"}
		},
		Now: time.Now,
	}
}
