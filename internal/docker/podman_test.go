package docker

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vulcanshen/boxu/internal/box"
)

// Podman answers Docker's API and has pods besides: each container says
// which pod it is in, and a pod is started, stopped and removed by name.
func TestPodman(t *testing.T) {
	routes := map[string]string{
		"/info": `{"ID":"pm","Name":"localhost","ServerVersion":"6.1.0","OperatingSystem":"fedora"}`,
		"/containers/json": `[{"Id":"i1","Names":["/abc-infra"],"State":"running","Status":"Up 3 seconds"},
			{"Id":"c1","Names":["/web"],"Image":"nginx:alpine","State":"running","Status":"Up 3 seconds"},
			{"Id":"c2","Names":["/solo"],"State":"running","Status":"Up 1 second"}]`,
		"/images/json": `[]`,
		"/networks":    `[{"Id":"n1","Name":"podman","Driver":"bridge"}]`,
		"/volumes":     `{"Volumes":[]}`,
		"/v4.0.0/libpod/pods/json": `[{"Id":"p1","Name":"shop","Status":"Running","Created":"2026-11-26T16:53:09.389988879+08:00",
			"Containers":[{"Id":"i1","Names":"abc-infra"},{"Id":"c1","Names":"web"}]}]`,
	}
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			asked = append(asked, r.Method+" "+r.URL.RequestURI())
			return
		}
		body, ok := routes[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	address := "tcp://" + strings.TrimPrefix(server.URL, "http://")
	e, err := OpenPodman(address, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	ctx := context.Background()

	info, err := e.Info(ctx)
	if err != nil || info.Version != "6.1.0" || !info.Features.Pods || !info.Features.Compose {
		t.Fatalf("Info is %+v, %v", info, err)
	}
	snap, err := e.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Pods) != 1 || snap.Pods[0].Name != "shop" || snap.Pods[0].Status != "Running" || snap.Pods[0].Created.IsZero() {
		t.Errorf("the pods are %+v", snap.Pods)
	}
	if snap.Containers[0].Pod != "shop" || snap.Containers[1].Pod != "shop" || snap.Containers[2].Pod != "" {
		t.Errorf("the containers' pods are %q, %q, %q", snap.Containers[0].Pod, snap.Containers[1].Pod, snap.Containers[2].Pod)
	}
	if !snap.Networks[0].Builtin {
		t.Error("Podman's own network can be deleted")
	}
	if err := e.PodDo(ctx, "shop", box.Stop); err != nil {
		t.Error(err)
	}
	if err := e.RemovePod(ctx, "shop"); err != nil {
		t.Error(err)
	}
	if got := strings.Join(asked, ", "); got != "POST /v4.0.0/libpod/pods/shop/stop, DELETE /v4.0.0/libpod/pods/shop?force=true" {
		t.Errorf("the engine was asked %q", got)
	}

	// Docker has no pods.
	d, _ := Open(address)
	if info, _ := d.Info(ctx); info.Features.Pods {
		t.Error("a Docker engine has pods")
	}
	if err := d.PodDo(ctx, "shop", box.Stop); !errors.Is(err, box.ErrUnsupported) {
		t.Errorf("a Docker engine stops a pod: %v", err)
	}
}

// DetectPodman lists podman's connections, the default one first; with none
// it is CONTAINER_HOST, else the user's own socket when it is there.
func TestDetectPodman(t *testing.T) {
	list := []byte(`[
		{"Name":"zeta","URI":"ssh://me@box/run/podman/podman.sock","Identity":"","Default":false},
		{"Name":"podman-machine-default","URI":"ssh://core@127.0.0.1:55340/run/user/501/podman/podman.sock","Identity":"/keys/machine","Default":true},
		{"Name":"","URI":"ssh://nobody"}]`)
	got := DetectPodman(list, env(nil), func(string) bool { return false })
	want := []box.Context{
		{Name: "podman-machine-default", Runtime: box.Podman, Address: "ssh://core@127.0.0.1:55340/run/user/501/podman/podman.sock", Identity: "/keys/machine"},
		{Name: "zeta", Runtime: box.Podman, Address: "ssh://me@box/run/podman/podman.sock"},
	}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("found %+v", got)
	}
	if got := DetectPodman(nil, env(nil), func(string) bool { return false }); got != nil {
		t.Errorf("no podman, and yet %+v", got)
	}
	vars := map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"}
	socket := func(path string) bool { return path == "/run/user/1000/podman/podman.sock" }
	if got := DetectPodman([]byte("[]"), env(vars), socket); len(got) != 1 || got[0].Name != "default" ||
		got[0].Address != "unix:///run/user/1000/podman/podman.sock" || !got[0].Local() {
		t.Errorf("the user's socket: %+v", got)
	}
	vars["CONTAINER_HOST"] = "tcp://box:8080"
	if got := DetectPodman(nil, env(vars), socket); len(got) != 1 || got[0].Address != "tcp://box:8080" {
		t.Errorf("CONTAINER_HOST: %+v", got)
	}
}
