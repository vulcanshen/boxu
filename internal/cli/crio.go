package cli

import (
	"context"
	"encoding/json"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vulcanshen/boxu/internal/box"
)

// DefaultCRIO is where CRI-O listens when nothing says otherwise.
const DefaultCRIO = "/var/run/crio/crio.sock"

// CRIO is a CRI-O, read through crictl. It is the kubelet's: boxu looks and
// does not touch.
type CRIO struct{ engine }

// OpenCRIO makes the engine of a CRI-O context. It does not connect: Info
// does.
func OpenCRIO(c box.Context) (*CRIO, error) {
	e, err := open(c, "systemctl start crio")
	if err != nil {
		return nil, err
	}
	return &CRIO{e}, nil
}

// DetectCRIO finds this machine's CRI-O: the runtime-endpoint of
// /etc/crictl.yaml when it is a CRI-O's, else the default socket when it is
// there.
func DetectCRIO(exists func(string) bool, read func(string) ([]byte, error)) []box.Context {
	if data, err := read("/etc/crictl.yaml"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			key, value, _ := strings.Cut(line, ":")
			value = strings.Trim(strings.TrimSpace(value), `"'`)
			if strings.TrimSpace(key) == "runtime-endpoint" && strings.Contains(value, "crio") && strings.HasPrefix(value, "unix://") {
				return []box.Context{{Name: "crio", Runtime: box.CRIO, Address: value}}
			}
		}
	}
	if exists(DefaultCRIO) {
		return []box.Context{{Name: "crio", Runtime: box.CRIO, Address: "unix://" + DefaultCRIO}}
	}
	return nil
}

func (e *CRIO) Info(ctx context.Context) (box.Info, error) {
	out, err := e.do(ctx, "version")
	if err != nil {
		return box.Info{}, box.AsProblem(err)
	}
	info := box.Info{Features: box.Features{Pods: true, ReadOnly: true}}
	for _, line := range strings.Split(string(out), "\n") {
		key, value, _ := strings.Cut(line, ":")
		switch value = strings.TrimSpace(value); strings.TrimSpace(key) {
		case "RuntimeName":
			info.Name = value
		case "RuntimeVersion":
			info.Version = value
		}
	}
	return info, nil
}

const crioSnapshot = `set -e
echo @@pods
$C pods -o json
echo @@containers
$C ps -a -o json
echo @@images
$C images -o json
`

// stamp reads a time as the CRI writes it: nanoseconds, in a string.
func stamp(s string) time.Time {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}

func (e *CRIO) Snapshot(ctx context.Context) (box.Snapshot, error) {
	var snap box.Snapshot
	out, err := e.sh(ctx, crioSnapshot)
	if err != nil {
		return snap, err
	}
	part := sections(out)

	var pods struct {
		Items []struct {
			ID        string
			Metadata  struct{ Name, Namespace string }
			State     string
			CreatedAt string
		}
	}
	json.Unmarshal(part["pods"], &pods)
	names := map[string]string{}
	for _, p := range pods.Items {
		// As kubectl names it: two namespaces may each have a pod of one name.
		name := p.Metadata.Name
		if p.Metadata.Namespace != "" {
			name = p.Metadata.Namespace + "/" + name
		}
		names[p.ID] = name
		status := "NotReady"
		if p.State == "SANDBOX_READY" {
			status = "Ready"
		}
		snap.Pods = append(snap.Pods, box.Pod{ID: p.ID, Name: name, Status: status, Created: stamp(p.CreatedAt)})
	}
	sort.SliceStable(snap.Pods, func(i, j int) bool { return snap.Pods[i].Name < snap.Pods[j].Name })

	var containers struct {
		Containers []struct {
			ID           string
			PodSandboxID string
			Metadata     struct{ Name string }
			Image        struct{ Image string }
			ImageID      string
			State        string
			CreatedAt    string
			Labels       map[string]string
		}
	}
	json.Unmarshal(part["containers"], &containers)
	for _, c := range containers.Containers {
		ct := box.Container{ID: c.ID, Name: c.Metadata.Name, Image: c.Image.Image, ImageID: c.ImageID, Created: stamp(c.CreatedAt),
			Labels: c.Labels, Pod: names[c.PodSandboxID]}
		switch c.State {
		case "CONTAINER_RUNNING":
			ct.State, ct.Status = "running", "Up"
		case "CONTAINER_EXITED":
			ct.State, ct.Status = "exited", "Exited"
		case "CONTAINER_CREATED":
			ct.State, ct.Status = "created", "Created"
		default:
			ct.State, ct.Status = "unknown", "Unknown"
		}
		snap.Containers = append(snap.Containers, ct)
	}
	sort.SliceStable(snap.Containers, func(i, j int) bool { return snap.Containers[i].Name < snap.Containers[j].Name })

	var images struct {
		Images []struct {
			ID       string
			RepoTags []string
			Size     string
		}
	}
	json.Unmarshal(part["images"], &images)
	for _, i := range images.Images {
		n, _ := strconv.ParseInt(i.Size, 10, 64)
		snap.Images = append(snap.Images, box.Image{ID: i.ID, Tags: i.RepoTags, Size: n})
	}
	return snap, nil
}

func (e *CRIO) Logs(ctx context.Context, id string, tail int) (io.ReadCloser, error) {
	return e.logs(ctx, "logs", "-f", "--tail", strconv.Itoa(tail), id)
}

func (e *CRIO) Usage(context.Context) (box.Usage, error) { return box.Usage{}, box.ErrUnsupported }

// What changes the engine: not boxu's to do here, the kubelet would put it
// back.
func (e *CRIO) ContainerDo(context.Context, string, box.Verb) error { return box.ErrUnsupported }
func (e *CRIO) RemoveContainer(context.Context, string) error       { return box.ErrUnsupported }
func (e *CRIO) PodDo(context.Context, string, box.Verb) error       { return box.ErrUnsupported }
func (e *CRIO) RemovePod(context.Context, string) error             { return box.ErrUnsupported }
func (e *CRIO) PullImage(context.Context, string) error             { return box.ErrUnsupported }
func (e *CRIO) RemoveImage(context.Context, string) error           { return box.ErrUnsupported }
func (e *CRIO) PruneImages(context.Context) (box.Pruned, error) {
	return box.Pruned{}, box.ErrUnsupported
}
func (e *CRIO) RemoveNetwork(context.Context, string) error { return box.ErrUnsupported }
func (e *CRIO) PruneNetworks(context.Context) (box.Pruned, error) {
	return box.Pruned{}, box.ErrUnsupported
}
func (e *CRIO) RemoveVolume(context.Context, string) error { return box.ErrUnsupported }
func (e *CRIO) PruneVolumes(context.Context) (box.Pruned, error) {
	return box.Pruned{}, box.ErrUnsupported
}
