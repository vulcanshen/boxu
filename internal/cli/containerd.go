package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vulcanshen/boxu/internal/box"
)

// DefaultContainerd is where containerd listens when nothing says otherwise.
const DefaultContainerd = "/run/containerd/containerd.sock"

// Containerd is one namespace of a containerd, read through nerdctl.
type Containerd struct{ engine }

// OpenContainerd makes the engine of a containerd context. It does not
// connect: Info does.
func OpenContainerd(c box.Context) (*Containerd, error) {
	e, err := open(c, "systemctl start containerd")
	if err != nil {
		return nil, err
	}
	return &Containerd{e}, nil
}

// DetectContainerd finds this machine's containerd: a context a namespace,
// as nerdctl lists them. moby is left out when Docker is here, which shows
// it; k8s.io always, which is the kubelet's and shows through the CRI. With
// no list (nerdctl is not there, or the socket is not this user's) it is the
// default namespace alone.
func DetectContainerd(exists func(string) bool, run func(name string, args ...string) ([]byte, error), docker bool) []box.Context {
	if !exists(DefaultContainerd) {
		return nil
	}
	address := "unix://" + DefaultContainerd
	out, err := run("nerdctl", "--address", DefaultContainerd, "namespace", "ls", "-q")
	var contexts []box.Context
	if err == nil {
		for _, ns := range strings.Fields(string(out)) {
			if ns == "k8s.io" || ns == "moby" && docker {
				continue
			}
			contexts = append(contexts, box.Context{Name: ns, Runtime: box.Containerd, Address: address, Namespace: ns})
		}
	}
	if len(contexts) == 0 {
		return []box.Context{{Name: "default", Runtime: box.Containerd, Address: address, Namespace: "default"}}
	}
	sort.SliceStable(contexts, func(i, j int) bool {
		if (contexts[i].Name == "default") != (contexts[j].Name == "default") {
			return contexts[i].Name == "default"
		}
		return contexts[i].Name < contexts[j].Name
	})
	return contexts
}

func (e *Containerd) Info(ctx context.Context) (box.Info, error) {
	out, err := e.do(ctx, "info", "--format", "{{json .}}")
	if err != nil {
		return box.Info{}, box.AsProblem(err)
	}
	var raw struct {
		ID, Name, ServerVersion, OperatingSystem, Architecture string
		NCPU                                                   int
		MemTotal                                               int64
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return box.Info{}, &box.Problem{State: box.Unreachable, Why: "nerdctl info did not answer as JSON", Fix: "Update nerdctl"}
	}
	// A namespace is an engine of its own: two of one containerd are not the
	// same context twice.
	return box.Info{ID: raw.ID + "/" + e.ctx.Namespace, Name: raw.Name, Version: strings.TrimPrefix(raw.ServerVersion, "v"),
		OS: raw.OperatingSystem, Arch: raw.Architecture, CPUs: raw.NCPU, Memory: raw.MemTotal,
		Features: box.Features{Compose: true, Networks: true, Volumes: true}}, nil
}

const containerdSnapshot = `set -e
echo @@containers
ids=$($C ps -aq --no-trunc)
if [ -n "$ids" ]; then $C inspect $ids || true; fi
echo @@images
$C images --no-trunc --format '{{json .}}'
echo @@networks
nets=$($C network ls --format '{{.Name}}')
if [ -n "$nets" ]; then $C network inspect $nets || true; fi
echo @@volumes
$C volume ls --format '{{json .}}'
`

func (e *Containerd) Snapshot(ctx context.Context) (box.Snapshot, error) {
	var snap box.Snapshot
	out, err := e.sh(ctx, containerdSnapshot)
	if err != nil {
		return snap, err
	}
	part := sections(out)

	var containers []struct {
		ID      string `json:"Id"`
		Name    string
		Created time.Time
		Path    string
		Args    []string
		Image   string
		State   struct {
			Status   string
			ExitCode int
		}
		Config struct {
			Image  string
			Labels map[string]string
		}
		Mounts []struct {
			Type, Name, Source, Destination string
		}
		NetworkSettings struct {
			Ports    map[string][]struct{ HostPort string }
			Networks map[string]json.RawMessage
		}
	}
	json.Unmarshal(part["containers"], &containers)
	for _, c := range containers {
		ct := box.Container{ID: c.ID, Name: c.Name, Image: c.Config.Image, ImageID: c.Image, Created: c.Created,
			Command: strings.Join(append([]string{c.Path}, c.Args...), " "), State: c.State.Status, ExitCode: c.State.ExitCode,
			Labels: map[string]string{}}
		switch ct.State {
		case "running":
			ct.Status = "Up"
		case "exited":
			ct.Status = "Exited (" + strconv.Itoa(ct.ExitCode) + ")"
		default:
			ct.Status = ct.State
		}
		for k, v := range c.Config.Labels {
			if !strings.HasPrefix(k, "nerdctl/") { // nerdctl's own notes on the container
				ct.Labels[k] = v
			}
		}
		ct.Project = ct.Labels["com.docker.compose.project"]
		for port, binds := range c.NetworkSettings.Ports {
			number, proto, _ := strings.Cut(port, "/")
			private, _ := strconv.Atoi(number)
			if len(binds) == 0 {
				ct.Ports = append(ct.Ports, box.Port{Private: private, Proto: proto})
			}
			for _, b := range binds {
				public, _ := strconv.Atoi(b.HostPort)
				ct.Ports = append(ct.Ports, box.Port{Public: public, Private: private, Proto: proto})
			}
		}
		for name := range c.NetworkSettings.Networks {
			ct.Networks = append(ct.Networks, name)
		}
		sort.Strings(ct.Networks)
		for _, m := range c.Mounts {
			if m.Type == "bind" && strings.Contains(m.Source, "/nerdctl/") {
				continue // resolv.conf, hostname, hosts: nerdctl's own
			}
			ct.Mounts = append(ct.Mounts, box.Mount{Type: m.Type, Name: m.Name, Source: m.Source, Destination: m.Destination})
			if m.Type == "volume" && m.Name != "" {
				ct.Volumes = append(ct.Volumes, m.Name)
			}
		}
		snap.Containers = append(snap.Containers, ct)
	}
	sort.SliceStable(snap.Containers, func(i, j int) bool { return snap.Containers[i].Name < snap.Containers[j].Name })

	// An image is listed a line a name.
	at := map[string]int{}
	lines(part["images"], func(line []byte) {
		var raw struct{ ID, Name, Repository, Size, CreatedAt string }
		if json.Unmarshal(line, &raw) != nil || raw.ID == "" {
			return
		}
		i, ok := at[raw.ID]
		if !ok {
			i = len(snap.Images)
			at[raw.ID] = i
			created, _ := time.Parse("2006-01-02 15:04:05 -0700 MST", raw.CreatedAt)
			snap.Images = append(snap.Images, box.Image{ID: raw.ID, Size: size(raw.Size), Created: created})
		}
		if raw.Name != "" && raw.Repository != "<none>" {
			snap.Images[i].Tags = append(snap.Images[i].Tags, raw.Name)
		}
	})

	var networks []struct {
		ID     string `json:"Id"`
		Name   string
		Labels map[string]string
		IPAM   struct {
			Config []struct{ Subnet string }
		}
	}
	json.Unmarshal(part["networks"], &networks)
	for _, n := range networks {
		out := box.Network{ID: n.ID, Name: n.Name, Builtin: n.Name == "bridge" || n.Name == "host" || n.Name == "none",
			Project: n.Labels["com.docker.compose.project"]}
		if out.ID == "" {
			out.ID = n.Name
		}
		if out.Name != "host" && out.Name != "none" {
			out.Driver = "bridge"
		}
		if len(n.IPAM.Config) > 0 {
			out.Subnet = n.IPAM.Config[0].Subnet
		}
		snap.Networks = append(snap.Networks, out)
	}

	lines(part["volumes"], func(line []byte) {
		var raw struct{ Name, Driver, Mountpoint, Labels string }
		if json.Unmarshal(line, &raw) == nil && raw.Name != "" {
			v := box.Volume{Name: raw.Name, Driver: raw.Driver, Mountpoint: raw.Mountpoint}
			for _, label := range strings.Split(raw.Labels, ",") { // "a=b,c=d"
				if k, value, _ := strings.Cut(label, "="); k == "com.docker.compose.project" {
					v.Project = value
				}
			}
			snap.Volumes = append(snap.Volumes, v)
		}
	})
	return snap, nil
}

// lines calls each for every line that is not blank.
func lines(data []byte, each func([]byte)) {
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, 4<<20)
	for sc.Scan() {
		if line := bytes.TrimSpace(sc.Bytes()); len(line) > 0 {
			each(line)
		}
	}
}

// size reads a size as nerdctl writes it: "72.78MB", "9.3 KiB".
func size(s string) int64 {
	s = strings.TrimSpace(s)
	i := strings.IndexFunc(s, func(r rune) bool { return !(r >= '0' && r <= '9' || r == '.') })
	if i <= 0 {
		return 0
	}
	n, _ := strconv.ParseFloat(s[:i], 64)
	unit := map[string]float64{"b": 1, "kb": 1e3, "mb": 1e6, "gb": 1e9, "tb": 1e12, "kib": 1 << 10, "mib": 1 << 20, "gib": 1 << 30, "tib": 1 << 40}
	return int64(n * unit[strings.ToLower(strings.TrimSpace(s[i:]))])
}

func (e *Containerd) Logs(ctx context.Context, id string, tail int) (io.ReadCloser, error) {
	return e.logs(ctx, "logs", "-f", "--tail", strconv.Itoa(tail), id)
}

// Usage: nerdctl does not say how much disk the engine's things take.
func (e *Containerd) Usage(context.Context) (box.Usage, error) {
	return box.Usage{}, box.ErrUnsupported
}

func (e *Containerd) run(ctx context.Context, args ...string) error {
	_, err := e.do(ctx, args...)
	return err
}

func (e *Containerd) ContainerDo(ctx context.Context, id string, what box.Verb) error {
	return e.run(ctx, string(what), id)
}
func (e *Containerd) RemoveContainer(ctx context.Context, id string) error {
	return e.run(ctx, "rm", "-f", id)
}
func (e *Containerd) PodDo(context.Context, string, box.Verb) error { return box.ErrUnsupported }
func (e *Containerd) RemovePod(context.Context, string) error       { return box.ErrUnsupported }
func (e *Containerd) PullImage(ctx context.Context, name string) error {
	return e.run(ctx, "pull", "-q", name)
}
func (e *Containerd) RemoveImage(ctx context.Context, name string) error {
	return e.run(ctx, "rmi", name)
}
func (e *Containerd) RemoveNetwork(ctx context.Context, id string) error {
	return e.run(ctx, "network", "rm", id)
}
func (e *Containerd) RemoveVolume(ctx context.Context, name string) error {
	return e.run(ctx, "volume", "rm", name)
}

// prune counts what a prune removed by what is listed before and after: the
// client does not say.
func (e *Containerd) prune(ctx context.Context, list, prune string) (box.Pruned, error) {
	out, err := e.sh(ctx, "set -e\n$C "+list+" | wc -l\n$C "+prune+" >/dev/null\n$C "+list+" | wc -l\n")
	if err != nil {
		return box.Pruned{}, err
	}
	n := strings.Fields(string(out))
	if len(n) != 2 {
		return box.Pruned{}, nil
	}
	before, _ := strconv.Atoi(n[0])
	after, _ := strconv.Atoi(n[1])
	return box.Pruned{Count: max(before-after, 0)}, nil
}

func (e *Containerd) PruneImages(ctx context.Context) (box.Pruned, error) {
	return e.prune(ctx, "images -q --no-trunc", "image prune -f")
}
func (e *Containerd) PruneNetworks(ctx context.Context) (box.Pruned, error) {
	return e.prune(ctx, "network ls -q", "network prune -f")
}
func (e *Containerd) PruneVolumes(ctx context.Context) (box.Pruned, error) {
	return e.prune(ctx, "volume ls -q", "volume prune -a -f")
}
