package cli

import (
	"context"
	"encoding/json"
	"io"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vulcanshen/boxu/internal/box"
)

// Apple is Apple's container, read through its own client, `container`. It
// is one engine a machine, on this machine only, with no socket to name: the
// context has no address.
type Apple struct{ engine }

// OpenApple makes the engine of the Apple container context. It does not
// connect: Info does.
func OpenApple(c box.Context) (*Apple, error) {
	return &Apple{engine{ctx: c, host: host{address: "container", socket: "container"}, client: "container", start: "container system start"}}, nil
}

// DetectApple finds Apple's container: its client is on PATH. Whether its
// services run is asked as the context connects.
func DetectApple(has func(string) bool) []box.Context {
	if !has("container") {
		return nil
	}
	return []box.Context{{Name: "apple", Runtime: box.Apple}}
}

// notRunning is the services not started: the client is there, nothing
// answers it.
func (e *Apple) notRunning() error {
	return &box.Problem{State: box.NotRunning, Why: "the container services are not running", Fix: "Start them (`container system start`)"}
}

func (e *Apple) Info(ctx context.Context) (box.Info, error) {
	out, err := e.do(ctx, "system", "status", "--format", "json")
	var raw struct {
		Status string
		Host   struct {
			Architecture, OperatingSystem string
			CPUs                          int `json:"cpus"`
		}
		Paths  struct{ AppRoot string }
		Server struct{ Version string }
	}
	if json.Unmarshal(out, &raw) != nil || raw.Status != "running" {
		if p, ok := err.(*box.Problem); ok && p.State == box.Unreachable && strings.Contains(p.Why, "is not on") {
			return box.Info{}, p // the client is gone
		}
		return box.Info{}, e.notRunning()
	}
	return box.Info{ID: "apple:" + raw.Paths.AppRoot, Name: "container", Version: raw.Server.Version, OS: "macOS " + strings.TrimPrefix(raw.Host.OperatingSystem, "Version "),
		Arch: raw.Host.Architecture, RootDir: raw.Paths.AppRoot, CPUs: raw.Host.CPUs,
		Features: box.Features{Networks: true, Volumes: true}}, nil
}

const appleSnapshot = `set -e
echo @@containers
$C list --all --format json
echo @@images
$C image list --format json
echo @@networks
$C network list --format json
echo @@volumes
$C volume list --format json
`

func (e *Apple) Snapshot(ctx context.Context) (box.Snapshot, error) {
	var snap box.Snapshot
	out, err := e.sh(ctx, appleSnapshot)
	if err != nil {
		return snap, err
	}
	part := sections(out)

	var containers []struct {
		ID            string
		Configuration struct {
			CreationDate time.Time
			Image        struct {
				Reference  string
				Descriptor struct{ Digest string }
			}
			InitProcess struct {
				Executable string
				Arguments  []string
			}
			Labels map[string]string
			Mounts []struct {
				Source, Destination string
				Type                map[string]struct{ Name string }
			}
			Networks       []struct{ Network string }
			PublishedPorts []struct {
				ContainerPort, HostPort int
				Proto                   string
			}
		}
		Status struct{ State string }
	}
	json.Unmarshal(part["containers"], &containers)
	for _, c := range containers {
		cf := c.Configuration
		ct := box.Container{ID: c.ID, Name: c.ID, Image: cf.Image.Reference, ImageID: strings.TrimPrefix(cf.Image.Descriptor.Digest, "sha256:"),
			Created: cf.CreationDate, Command: strings.Join(append([]string{cf.InitProcess.Executable}, cf.InitProcess.Arguments...), " "),
			State: c.Status.State, Labels: cf.Labels}
		// It says running or stopped, and keeps no exit code.
		ct.Status = "Stopped"
		if ct.Running() {
			ct.Status = "Up"
		}
		for _, p := range cf.PublishedPorts {
			ct.Ports = append(ct.Ports, box.Port{Public: p.HostPort, Private: p.ContainerPort, Proto: p.Proto})
		}
		for _, n := range cf.Networks {
			ct.Networks = append(ct.Networks, n.Network)
		}
		sort.Strings(ct.Networks)
		for _, m := range cf.Mounts {
			mount := box.Mount{Source: m.Source, Destination: m.Destination}
			for kind, of := range m.Type { // one key: volume, virtiofs, tmpfs
				mount.Type, mount.Name = kind, of.Name
			}
			ct.Mounts = append(ct.Mounts, mount)
			if mount.Type == "volume" && mount.Name != "" {
				ct.Volumes = append(ct.Volumes, mount.Name)
			}
		}
		snap.Containers = append(snap.Containers, ct)
	}
	sort.SliceStable(snap.Containers, func(i, j int) bool { return snap.Containers[i].Name < snap.Containers[j].Name })

	var images []struct {
		ID            string
		Configuration struct {
			Name         string
			CreationDate time.Time
		}
		Variants []struct {
			Platform struct{ Architecture string }
			Size     int64
		}
	}
	json.Unmarshal(part["images"], &images)
	for _, im := range images {
		image := box.Image{ID: im.ID, Created: im.Configuration.CreationDate}
		if im.Configuration.Name != "" {
			image.Tags = []string{im.Configuration.Name}
		}
		// The size of the variant this machine runs, else of the first.
		for i, v := range im.Variants {
			if i == 0 || v.Platform.Architecture == runtime.GOARCH {
				image.Size = v.Size
			}
			if v.Platform.Architecture == runtime.GOARCH {
				break
			}
		}
		snap.Images = append(snap.Images, image)
	}

	var networks []struct {
		ID            string
		Configuration struct {
			Name, Mode string
			Labels     map[string]string
		}
		Status struct {
			IPv4Subnet string `json:"ipv4Subnet"`
		}
	}
	json.Unmarshal(part["networks"], &networks)
	for _, n := range networks {
		snap.Networks = append(snap.Networks, box.Network{ID: n.ID, Name: n.Configuration.Name, Driver: n.Configuration.Mode, Subnet: n.Status.IPv4Subnet,
			Builtin: n.Configuration.Labels["com.apple.container.resource.role"] == "builtin"})
	}

	var volumes []struct {
		Configuration struct {
			Name, Driver, Source string
			CreationDate         time.Time
		}
	}
	json.Unmarshal(part["volumes"], &volumes)
	for _, v := range volumes {
		snap.Volumes = append(snap.Volumes, box.Volume{Name: v.Configuration.Name, Driver: v.Configuration.Driver, Mountpoint: v.Configuration.Source,
			Created: v.Configuration.CreationDate})
	}
	return snap, nil
}

func (e *Apple) Logs(ctx context.Context, id string, tail int) (io.ReadCloser, error) {
	return e.logs(ctx, "logs", "--follow", "-n", strconv.Itoa(tail), id)
}

// Usage: what the images, the containers and the volumes take, each as a
// whole; it does not say a volume's own.
func (e *Apple) Usage(ctx context.Context) (box.Usage, error) {
	out, err := e.do(ctx, "system", "df", "--format", "json")
	if err != nil {
		return box.Usage{}, err
	}
	var raw struct {
		Images, Containers, Volumes struct{ SizeInBytes int64 }
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return box.Usage{}, err
	}
	return box.Usage{Images: raw.Images.SizeInBytes, Containers: raw.Containers.SizeInBytes, Volumes: raw.Volumes.SizeInBytes}, nil
}

func (e *Apple) run(ctx context.Context, args ...string) error {
	_, err := e.do(ctx, args...)
	return err
}

// ContainerDo: it has no restart of its own, so that is a stop and a start.
func (e *Apple) ContainerDo(ctx context.Context, id string, what box.Verb) error {
	if what == box.Restart {
		if err := e.run(ctx, "stop", id); err != nil {
			return err
		}
		what = box.Start
	}
	return e.run(ctx, string(what), id)
}
func (e *Apple) RemoveContainer(ctx context.Context, id string) error {
	return e.run(ctx, "delete", "--force", id)
}
func (e *Apple) PodDo(context.Context, string, box.Verb) error { return box.ErrUnsupported }
func (e *Apple) RemovePod(context.Context, string) error       { return box.ErrUnsupported }
func (e *Apple) PullImage(ctx context.Context, name string) error {
	return e.run(ctx, "image", "pull", name)
}
func (e *Apple) RemoveImage(ctx context.Context, name string) error {
	return e.run(ctx, "image", "delete", name)
}
func (e *Apple) RemoveNetwork(ctx context.Context, id string) error {
	return e.run(ctx, "network", "delete", id)
}
func (e *Apple) RemoveVolume(ctx context.Context, name string) error {
	return e.run(ctx, "volume", "delete", name)
}

// prune counts what a prune removed by what is listed before and after.
func (e *Apple) prune(ctx context.Context, list, prune string) (box.Pruned, error) {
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

func (e *Apple) PruneImages(ctx context.Context) (box.Pruned, error) {
	return e.prune(ctx, "image list --quiet", "image prune")
}
func (e *Apple) PruneNetworks(ctx context.Context) (box.Pruned, error) {
	return e.prune(ctx, "network list --quiet", "network prune")
}
func (e *Apple) PruneVolumes(ctx context.Context) (box.Pruned, error) {
	return e.prune(ctx, "volume list --quiet", "volume prune")
}
