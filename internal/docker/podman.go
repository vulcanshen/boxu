package docker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"time"

	"github.com/vulcanshen/boxu/internal/box"
)

// libpod is where Podman's own API is, beside the one it shares with Docker.
const libpod = "/v4.0.0/libpod"

// OpenPodman makes the Podman engine at address; identity is the ssh key of
// an ssh:// connection that has one.
func OpenPodman(address, identity string) (*Engine, error) { return open(address, true, identity) }

// pods reads the engine's pods into the snapshot and writes on each
// container the pod it is in.
func (e *Engine) pods(ctx context.Context, snap *box.Snapshot) error {
	var pods []struct {
		ID         string `json:"Id"`
		Name       string
		Status     string
		Created    time.Time
		Containers []struct {
			ID string `json:"Id"`
		}
	}
	if err := e.get(ctx, libpod+"/pods/json", &pods); err != nil {
		return err
	}
	in := map[string]string{}
	for _, p := range pods {
		snap.Pods = append(snap.Pods, box.Pod{ID: p.ID, Name: p.Name, Status: p.Status, Created: p.Created})
		for _, c := range p.Containers {
			in[c.ID] = p.Name
		}
	}
	for i := range snap.Containers {
		if name := in[snap.Containers[i].ID]; name != "" {
			snap.Containers[i].Pod = name
		}
	}
	return nil
}

func (e *Engine) PodDo(ctx context.Context, name string, what box.Verb) error {
	if !e.podman {
		return box.ErrUnsupported
	}
	return e.do(ctx, http.MethodPost, libpod+"/pods/"+url.PathEscape(name)+"/"+string(what), nil)
}

func (e *Engine) RemovePod(ctx context.Context, name string) error {
	if !e.podman {
		return box.ErrUnsupported
	}
	return e.do(ctx, http.MethodDelete, libpod+"/pods/"+url.PathEscape(name)+"?force=true", nil)
}

// DetectPodman finds Podman's contexts: its connections, as list (the output
// of `podman system connection list --format json`, nil when podman is not
// there) has them, the default one first, the others by name. With no
// connection it is CONTAINER_HOST, else the socket of the user's own Podman
// when it is there ($XDG_RUNTIME_DIR/podman/podman.sock), as "default".
func DetectPodman(list []byte, getenv func(string) string, exists func(string) bool) []box.Context {
	var conns []struct {
		Name, URI, Identity string
		Default             bool
	}
	json.Unmarshal(list, &conns)
	var contexts []box.Context
	first := ""
	for _, c := range conns {
		if c.Name == "" || c.URI == "" {
			continue
		}
		if c.Default {
			first = c.Name
		}
		contexts = append(contexts, box.Context{Name: c.Name, Runtime: box.Podman, Address: c.URI, Identity: c.Identity})
	}
	sort.SliceStable(contexts, func(i, j int) bool {
		if (contexts[i].Name == first) != (contexts[j].Name == first) {
			return contexts[i].Name == first
		}
		return contexts[i].Name < contexts[j].Name
	})
	if len(contexts) > 0 {
		return contexts
	}
	if host := getenv("CONTAINER_HOST"); host != "" {
		return []box.Context{{Name: "default", Runtime: box.Podman, Address: host}}
	}
	if dir := getenv("XDG_RUNTIME_DIR"); dir != "" && exists(dir+"/podman/podman.sock") {
		return []box.Context{{Name: "default", Runtime: box.Podman, Address: "unix://" + dir + "/podman/podman.sock"}}
	}
	return nil
}
