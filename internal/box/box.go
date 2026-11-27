// Package box is what boxu shows, whatever engine it comes from: contexts,
// and the containers, images, networks, volumes and groups an engine holds.
package box

import (
	"context"
	"errors"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Runtime is a kind of container engine.
type Runtime string

const (
	Docker     Runtime = "docker"
	Podman     Runtime = "podman"
	Containerd Runtime = "containerd"
	CRIO       Runtime = "cri-o"
	Apple      Runtime = "container"
)

// Context is an endpoint boxu can connect to; its runtime is a property of
// it.
type Context struct {
	Name      string
	Runtime   Runtime
	Address   string // unix://, tcp://, ssh://
	Namespace string // containerd only
	Manual    bool   // added by the user in boxu, not found on the machine
	Identity  string // the ssh key of a Podman connection that has one
}

// Key names the context among all of them: two runtimes may each have a
// "default".
func (c Context) Key() string { return string(c.Runtime) + "/" + c.Name }

// Local reports whether the endpoint is on this machine.
func (c Context) Local() bool {
	return c.Address == "" || strings.HasPrefix(c.Address, "unix://") || strings.HasPrefix(c.Address, "npipe://")
}

// State is how a connection to a context is.
type State int

const (
	Connecting State = iota
	Connected
	NotRunning  // the engine is not there to answer
	Denied      // the socket is there, not for this user
	Unreachable // anything else
)

func (s State) String() string {
	return [...]string{"connecting", "connected", "not running", "no permission", "unreachable"}[s]
}

// Problem is why a context is not connected and what to do about it.
type Problem struct {
	State State
	Why   string // the error, one line
	Fix   string // what the user can do
}

func (p *Problem) Error() string { return p.Why }

// AsProblem is err as a Problem: its own, or an Unreachable one.
func AsProblem(err error) *Problem {
	if p, ok := errors.AsType[*Problem](err); ok {
		return p
	}
	return &Problem{State: Unreachable, Why: firstLine(err.Error())}
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	return s
}

// Info is what an engine says about itself.
type Info struct {
	ID       string // the engine's own ID: two contexts with the same one are one engine
	Name     string
	Version  string
	OS       string
	Arch     string
	RootDir  string
	CPUs     int
	Memory   int64
	Features Features
}

// Features are the kinds an engine has.
type Features struct {
	Compose, Pods, Networks, Volumes bool
	ReadOnly                         bool // managed by something else (the kubelet): look, don't touch
}

// Features are the kinds a runtime has, whatever the engine: what [1] dims
// when no checked context has them.
func (r Runtime) Features() Features {
	switch r {
	case Docker:
		return Features{Compose: true, Networks: true, Volumes: true}
	case Podman:
		return Features{Compose: true, Pods: true, Networks: true, Volumes: true}
	case Containerd:
		return Features{Compose: true, Networks: true, Volumes: true}
	case CRIO:
		return Features{Pods: true, ReadOnly: true}
	case Apple:
		return Features{Networks: true, Volumes: true}
	}
	return Features{}
}

// Port is a container's port; Public 0 when it is not published.
type Port struct {
	Public, Private int
	Proto           string
}

// Container is one container.
type Container struct {
	ID       string
	Name     string
	Image    string
	ImageID  string
	Command  string
	State    string // running, exited, paused, created, restarting, dead
	Status   string // the engine's own words: "Up 2 hours", "Exited (1) 3 minutes ago"
	ExitCode int
	Created  time.Time
	Ports    []Port
	Networks []string
	Volumes  []string // the names of the volumes it mounts
	Mounts   []Mount
	Labels   map[string]string
	Project  string // the compose project it belongs to
	Pod      string // the pod it belongs to
}

// Mount is something mounted in a container.
type Mount struct {
	Type, Name, Source, Destination string
}

// Running reports whether the container is running.
func (c Container) Running() bool { return c.State == "running" }

// Owner is the compose project or pod the container belongs to.
func (c Container) Owner() string {
	if c.Project != "" {
		return c.Project
	}
	return c.Pod
}

// PortsText is the container's ports as its list shows them: "8080→80" for a
// published one, "5432" for one that is not; each once, sorted.
func (c Container) PortsText() string {
	seen := map[string]bool{}
	var out []string
	ports := append([]Port(nil), c.Ports...)
	sort.Slice(ports, func(i, j int) bool {
		if ports[i].Private != ports[j].Private {
			return ports[i].Private < ports[j].Private
		}
		return ports[i].Public < ports[j].Public
	})
	published := map[int]bool{}
	for _, p := range ports {
		if p.Public != 0 {
			published[p.Private] = true
		}
	}
	for _, p := range ports {
		var s string
		switch {
		case p.Public != 0:
			s = strconv.Itoa(p.Public) + "→" + strconv.Itoa(p.Private)
		case published[p.Private]:
			continue
		default:
			s = strconv.Itoa(p.Private)
		}
		if p.Proto != "" && p.Proto != "tcp" {
			s += "/" + p.Proto
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return strings.Join(out, " ")
}

// Image is one image; one with no tag is dangling.
type Image struct {
	ID      string
	Tags    []string
	Size    int64
	Created time.Time
}

// Network is one network.
type Network struct {
	ID      string
	Name    string
	Driver  string
	Subnet  string
	Builtin bool   // the engine's own (bridge, host, none): never removed
	Project string // the compose project it was made for, where the engine says
}

// Volume is one volume.
type Volume struct {
	Name       string
	Driver     string
	Mountpoint string
	Created    time.Time
	Project    string // the compose project it was made for, where the engine says
}

// Pod is one pod.
type Pod struct {
	ID      string
	Name    string
	Status  string
	Created time.Time
}

// Snapshot is everything an engine holds at one moment.
type Snapshot struct {
	Containers []Container
	Images     []Image
	Networks   []Network
	Volumes    []Volume
	Pods       []Pod
}

// Usage is how much disk what an engine holds takes.
type Usage struct {
	Images, Containers, Volumes, BuildCache int64
	Volume                                  map[string]int64 // each volume's size, by name
}

// Verb is something done to a container or a pod.
type Verb string

const (
	Start   Verb = "start"
	Stop    Verb = "stop"
	Restart Verb = "restart"
)

// Pruned is what a prune removed.
type Pruned struct {
	Count int
	Bytes int64
}

// ErrUnsupported is what an engine answers for something its runtime does
// not have.
var ErrUnsupported = errors.New("this runtime cannot do that")

// Engine is a connection to one context.
type Engine interface {
	// Info asks the engine who it is; an error is a *Problem.
	Info(ctx context.Context) (Info, error)
	// Snapshot reads everything the engine holds.
	Snapshot(ctx context.Context) (Snapshot, error)
	// Events sends on the channel each time something changed in the engine,
	// until ctx is done or the stream breaks, then closes it. A nil channel
	// with no error means the engine has no event stream: read it again on a
	// timer.
	Events(ctx context.Context) (<-chan struct{}, error)
	// Logs is the container's log from its last tail lines on, following it
	// until ctx is done.
	Logs(ctx context.Context, id string, tail int) (io.ReadCloser, error)
	// Usage is how much disk what the engine holds takes; it may take a
	// while.
	Usage(ctx context.Context) (Usage, error)
	// ContainerDo does one thing to a container; RemoveContainer removes it,
	// stopping it first when it runs.
	ContainerDo(ctx context.Context, id string, what Verb) error
	RemoveContainer(ctx context.Context, id string) error
	// PodDo does one thing to a pod and its containers; RemovePod removes it.
	PodDo(ctx context.Context, id string, what Verb) error
	RemovePod(ctx context.Context, id string) error
	// PullImage pulls an image again by its name; RemoveImage removes one
	// name of an image, the image with its last; PruneImages removes the
	// images with no name.
	PullImage(ctx context.Context, name string) error
	RemoveImage(ctx context.Context, name string) error
	PruneImages(ctx context.Context) (Pruned, error)
	// RemoveNetwork and RemoveVolume remove one nothing uses; the prunes
	// remove every one nothing uses.
	RemoveNetwork(ctx context.Context, id string) error
	PruneNetworks(ctx context.Context) (Pruned, error)
	RemoveVolume(ctx context.Context, name string) error
	PruneVolumes(ctx context.Context) (Pruned, error)
	// Close ends the connection.
	Close() error
}

// HumanSize is n bytes as a list shows it: "12.3 MB".
func HumanSize(n int64) string {
	const unit = 1000
	if n < unit {
		return strconv.FormatInt(n, 10) + " B"
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return strconv.FormatFloat(float64(n)/float64(div), 'f', 1, 64) + " " + string("kMGTPE"[exp]) + "B"
}

// Age is how long ago t was, as a list shows it: "3d", "2h", "5m", "now".
func Age(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + "h"
	case d < 365*24*time.Hour:
		return strconv.Itoa(int(d/(24*time.Hour))) + "d"
	}
	return strconv.Itoa(int(d/(365*24*time.Hour))) + "y"
}
