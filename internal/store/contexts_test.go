package store

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vulcanshen/boxu/internal/box"
)

func TestContexts(t *testing.T) {
	if got := FindDirs("/home/me", env(nil)).ContextsFile(); got != "/home/me/.boxu/contexts.yaml" {
		t.Errorf("the contexts are in %s", got)
	}
	path := filepath.Join(t.TempDir(), "data", "contexts.yaml")
	if contexts, misfits, err := ReadContexts(path); err != nil || contexts != nil || misfits != nil {
		t.Errorf("no file: %v, %v, %v", contexts, misfits, err)
	}
	want := []box.Context{
		{Name: "staging", Runtime: box.Docker, Address: "tcp://10.0.0.9:2375", Manual: true},
		{Name: "build", Runtime: box.Containerd, Address: "unix:///run/containerd/containerd.sock", Namespace: "buildkit", Manual: true},
	}
	if err := WriteContexts(path, want); err != nil {
		t.Fatal(err)
	}
	got, misfits, err := ReadContexts(path)
	if err != nil || len(misfits) != 0 || len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("read back %v, %v, %v", got, misfits, err)
	}
	os.WriteFile(path, []byte(`contexts:
  - {name: a, runtime: docker, address: "tcp://a:1"}
  - {name: a, runtime: docker, address: "tcp://b:1"}
  - {name: a, runtime: podman, address: "tcp://c:1"}
  - {runtime: docker, address: "tcp://d:1"}
  - {name: e, runtime: container, address: "x"}
  - {name: f, runtime: docker}
`), 0o644)
	got, misfits, err = ReadContexts(path)
	if err != nil || len(got) != 2 || got[1].Runtime != box.Podman || len(misfits) != 4 {
		t.Errorf("entries that do not fit: %v, %v, %v", got, misfits, err)
	}
	os.WriteFile(path, []byte("contexts: 3\n"), 0o644)
	if _, _, err := ReadContexts(path); err == nil {
		t.Error("contexts that are not a list are read")
	}
}
