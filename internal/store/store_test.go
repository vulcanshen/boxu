package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	terminu "github.com/vulcanshen/terminu-go"
)

func env(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

// Where the files are (tdp E3), and what moves them (tdp E2).
func TestFindDirs(t *testing.T) {
	d := FindDirs("/home/me", env(nil))
	if d.Config != "/home/me/.config/boxu" || d.State != "/home/me/.config/boxu" || d.Data != "/home/me/.boxu" {
		t.Errorf("the defaults are %+v", d)
	}
	if d.ConfigFile() != "/home/me/.config/boxu/config.yaml" || d.StateFile() != "/home/me/.config/boxu/state.yaml" {
		t.Errorf("the files are %s and %s", d.ConfigFile(), d.StateFile())
	}
	d = FindDirs("/home/me", env(map[string]string{"XDG_CONFIG_HOME": "/xdg"}))
	if d.Config != "/xdg/boxu" || d.State != "/xdg/boxu" {
		t.Errorf("with XDG_CONFIG_HOME: %+v", d)
	}
	d = FindDirs("/home/me", env(map[string]string{"BOXU__CONFIG": "/c", "BOXU__STATE": "/s", "BOXU__DATA": "/d", "XDG_CONFIG_HOME": "/xdg"}))
	if d.Config != "/c" || d.State != "/s" || d.Data != "/d" {
		t.Errorf("with boxu's own variables: %+v", d)
	}
}

func TestConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	config, found, err := ReadConfig(path)
	if err != nil || config.InputTabWidth != 4 || len(found.Misfits)+len(found.NotRead) != 0 {
		t.Errorf("no file: %+v, %+v, %v", config, found, err)
	}
	os.WriteFile(path, []byte("# mine\ninput_tab_width: 2\n"), 0o644)
	if config, _, _ := ReadConfig(path); config.InputTabWidth != 2 {
		t.Errorf("input_tab_width is %d, want 2", config.InputTabWidth)
	}
	os.WriteFile(path, []byte("# mine\ninput_tab_width: 0\nrefesh: 5\n"), 0o644)
	config, found, err = ReadConfig(path)
	if err != nil || config.InputTabWidth != 4 || len(found.Misfits) != 1 || found.Misfits[0] != (terminu.Misfit{Key: "input_tab_width", Was: "0", Now: "4"}) ||
		len(found.NotRead) != 1 || found.NotRead[0] != "refesh" {
		t.Errorf("a value that does not fit: %+v, %+v, %v", config, found, err)
	}
	if err := RepairConfig(path, found.Misfits); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if got := string(data); !strings.Contains(got, "input_tab_width: 4") || !strings.Contains(got, "refesh: 5") || !strings.Contains(got, "# mine") {
		t.Errorf("the repaired file is %q", got)
	}
	os.WriteFile(path, []byte("- a\n- b\n"), 0o644)
	if _, _, err := ReadConfig(path); err == nil {
		t.Error("a list is read as settings")
	}
	os.WriteFile(path, []byte("input_tab_width: [\n"), 0o644)
	if _, _, err := ReadConfig(path); err == nil {
		t.Error("broken YAML is read as settings")
	}
}

func TestState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deep", "state.yaml")
	state, err := ReadState(path)
	if err != nil || state.Contexts != nil {
		t.Errorf("no file: %+v, %v", state, err)
	}
	state.Contexts = []string{"docker/orbstack"}
	state.Lines = terminu.Lines{"Browse": {Widths: map[int]map[string]int{100: {"23": 27}}}}
	if err := WriteState(path, state); err != nil {
		t.Fatal(err)
	}
	got, err := ReadState(path)
	if err != nil || len(got.Contexts) != 1 || got.Contexts[0] != "docker/orbstack" || got.Lines["Browse"].Widths[100]["23"] != 27 {
		t.Errorf("read back %+v, %v", got, err)
	}
	// No context checked is not the same as never chosen, either way.
	if err := WriteState(path, State{Contexts: []string{}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := ReadState(path); got.Contexts == nil {
		t.Error("an empty set of contexts reads back as never chosen")
	}
	if err := WriteState(path, State{PerPage: 2}); err != nil {
		t.Fatal(err)
	}
	if got, _ := ReadState(path); got.Contexts != nil || got.PerPage != 2 {
		t.Errorf("contexts never chosen, 2 logs a page reads back %+v", got)
	}
	os.WriteFile(path, []byte("contexts: {a: b}\n"), 0o644)
	if _, err := ReadState(path); err == nil {
		t.Error("contexts that are not a list are read")
	}
}
