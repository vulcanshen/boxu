package docker

import (
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vulcanshen/boxu/internal/box"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func env(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

// Detect finds "default" and the contexts under ~/.docker, the current one
// first, the others by name.
func TestDetect(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, ".docker", "config.json"), `{"currentContext":"orbstack"}`)
	write(t, filepath.Join(home, ".docker", "contexts", "meta", "aaa", "meta.json"),
		`{"Name":"orbstack","Endpoints":{"docker":{"Host":"unix:///Users/me/.orbstack/run/docker.sock"}}}`)
	write(t, filepath.Join(home, ".docker", "contexts", "meta", "bbb", "meta.json"),
		`{"Name":"box","Endpoints":{"docker":{"Host":"ssh://me@box"}}}`)
	write(t, filepath.Join(home, ".docker", "contexts", "meta", "ccc", "meta.json"), `not json`)

	got := Detect(home, env(nil))
	want := []box.Context{
		{Name: "orbstack", Runtime: box.Docker, Address: "unix:///Users/me/.orbstack/run/docker.sock"},
		{Name: "box", Runtime: box.Docker, Address: "ssh://me@box"},
		{Name: "default", Runtime: box.Docker, Address: DefaultSocket},
	}
	if len(got) != len(want) {
		t.Fatalf("found %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("context %d is %v, want %v", i, got[i], want[i])
		}
	}
	if !got[0].Local() || got[1].Local() {
		t.Error("a unix socket is local, ssh is not")
	}
}

// DOCKER_HOST is the default context's address, and makes it the current
// one; DOCKER_CONFIG moves docker's directory.
func TestDetectEnvironment(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, "elsewhere", "contexts", "meta", "aaa", "meta.json"),
		`{"Name":"colima","Endpoints":{"docker":{"Host":"unix:///tmp/colima.sock"}}}`)
	got := Detect(home, env(map[string]string{"DOCKER_HOST": "tcp://10.0.0.5:2375", "DOCKER_CONFIG": filepath.Join(home, "elsewhere")}))
	if len(got) != 2 || got[0].Name != "default" || got[0].Address != "tcp://10.0.0.5:2375" || got[1].Name != "colima" {
		t.Errorf("found %v", got)
	}
}

// engine is an Engine talking to a server of the test's own.
func engine(t *testing.T, routes map[string]string) *Engine {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := routes[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"message":"no such thing"}`)
			return
		}
		io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	e, err := Open("tcp://" + strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e
}

func TestInfoAndSnapshot(t *testing.T) {
	e := engine(t, map[string]string{
		"/info": `{"ID":"abc","Name":"box","ServerVersion":"29.8.2","OperatingSystem":"OrbStack","Architecture":"aarch64","NCPU":8,"MemTotal":1024}`,
		"/containers/json": `[{"Id":"c1","Names":["/shop-web-1"],"Image":"shop/web:dev","ImageID":"sha256:i1","Created":1700000000,
			"State":"exited","Status":"Exited (137) 2 minutes ago",
			"Ports":[{"IP":"0.0.0.0","PrivatePort":80,"PublicPort":8080,"Type":"tcp"},{"IP":"::","PrivatePort":80,"PublicPort":8080,"Type":"tcp"},{"PrivatePort":9000,"Type":"udp"}],
			"Labels":{"com.docker.compose.project":"shop"},
			"NetworkSettings":{"Networks":{"shop_default":{},"bridge":{}}},
			"Mounts":[{"Type":"volume","Name":"data","Destination":"/data"},{"Type":"bind","Source":"/src","Destination":"/app"}]}]`,
		"/images/json": `[{"Id":"sha256:i1","RepoTags":["shop/web:dev"],"Created":1700000000,"Size":1234},{"Id":"sha256:i2","RepoTags":["<none>:<none>"],"Size":5}]`,
		"/networks":    `[{"Id":"n1","Name":"bridge","Driver":"bridge","IPAM":{"Config":[{"Subnet":"172.17.0.0/16"}]}},{"Id":"n2","Name":"shop_default","Driver":"bridge","IPAM":{"Config":null}}]`,
		"/volumes":     `{"Volumes":[{"Name":"data","Driver":"local","Mountpoint":"/var/lib/docker/volumes/data/_data","CreatedAt":"2026-11-01T10:00:00Z"}]}`,
	})
	info, err := e.Info(context.Background())
	if err != nil || info.ID != "abc" || info.Version != "29.8.2" || info.OS != "OrbStack" || !info.Features.Compose {
		t.Fatalf("Info is %+v, %v", info, err)
	}
	snap, err := e.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c := snap.Containers[0]
	if c.Name != "shop-web-1" || c.ExitCode != 137 || c.Project != "shop" || c.PortsText() != "8080→80 9000/udp" ||
		strings.Join(c.Networks, ",") != "bridge,shop_default" || strings.Join(c.Volumes, ",") != "data" || len(c.Mounts) != 2 {
		t.Errorf("the container is %+v (ports %q)", c, c.PortsText())
	}
	if len(snap.Images) != 2 || len(snap.Images[1].Tags) != 0 || snap.Images[0].Size != 1234 {
		t.Errorf("the images are %+v", snap.Images)
	}
	if !snap.Networks[0].Builtin || snap.Networks[0].Subnet != "172.17.0.0/16" || snap.Networks[1].Builtin {
		t.Errorf("the networks are %+v", snap.Networks)
	}
	if snap.Volumes[0].Name != "data" || snap.Volumes[0].Created.IsZero() {
		t.Errorf("the volumes are %+v", snap.Volumes)
	}
}

// An engine that is not there, and one that refuses: each a Problem with its
// state and what to do.
func TestProblems(t *testing.T) {
	e, err := Open("unix://" + filepath.Join(t.TempDir(), "no.sock"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.Info(context.Background())
	if p := box.AsProblem(err); err == nil || p.State != box.NotRunning || p.Fix == "" {
		t.Errorf("a socket that is not there is %+v", p)
	}
	if _, err := Open("ftp://x"); err == nil || box.AsProblem(err).State != box.Unreachable {
		t.Errorf("an address boxu cannot reach is %v", err)
	}
	refused := engine(t, nil)
	if _, err := refused.Info(context.Background()); err == nil || err.Error() != "no such thing" {
		t.Errorf("the engine's own message is %v", err)
	}
}

// Events sends for a change and not for what a container does by itself.
func TestEvents(t *testing.T) {
	e := engine(t, map[string]string{"/events": `{"Type":"container","Action":"exec_start: sh"}` + "\n" + `{"Type":"container","Action":"start"}` + "\n"})
	ch, err := e.Events(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	timeout := time.After(3 * time.Second)
	for open := true; open; {
		select {
		case _, open = <-ch:
			if open {
				n++
			}
		case <-timeout:
			t.Fatal("the stream did not end")
		}
	}
	if n != 1 {
		t.Errorf("%d changes, want 1", n)
	}
}

// Logs of a container with no TTY come in frames; Logs gives the text.
func TestLogsDemux(t *testing.T) {
	frame := func(text string) string {
		header := make([]byte, 8)
		header[0] = 1
		binary.BigEndian.PutUint32(header[4:], uint32(len(text)))
		return string(header) + text
	}
	e := engine(t, map[string]string{
		"/containers/c1/json": `{"Config":{"Tty":false}}`,
		"/containers/c1/logs": frame("GET /api 200\n") + frame("GET /cart 500\n"),
		"/containers/c2/json": `{"Config":{"Tty":true}}`,
		"/containers/c2/logs": "raw\n",
	})
	for id, want := range map[string]string{"c1": "GET /api 200\nGET /cart 500\n", "c2": "raw\n"} {
		r, err := e.Logs(context.Background(), id, 200)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(r)
		r.Close()
		if string(got) != want {
			t.Errorf("%s: the log is %q, want %q", id, got, want)
		}
	}
}
