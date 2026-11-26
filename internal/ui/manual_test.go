package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/vulcanshen/boxu/internal/box"
	"github.com/vulcanshen/terminu-go/tdptest"
)

func (f *fakeWorld) contextsFile() string { return f.dir + "/data/contexts.yaml" }

// onContexts starts boxu with the focus on the Contexts list.
func onContexts(t *testing.T, f *fakeWorld) *tdptest.Driver {
	t.Helper()
	_, d := startBoxu(t, f, 120, 40, "shop-web-1")
	d.Press("G", "Enter")
	return d
}

// A adds a context by hand with a form: name, runtime, address, namespace;
// Test connects once with what is filled in, Save keeps it in contexts.yaml
// and puts the cursor on it (tdp form, K3).
func TestAddContext(t *testing.T) {
	tdptest.EachIconWidth(t, func(t *testing.T) {
		f := shop(t.TempDir())
		f.engines["docker/staging"] = &fakeEngine{info: box.Info{ID: "stg", Version: "27.1.0"}}
		d := onContexts(t, f)
		d.Press("Space")
		if !d.Has("[A]dd") || !d.Has("[T]est connection") || !d.Has("[e]dit") || !d.Has("[x] Delete") {
			t.Fatal("the Space menu of Contexts leaves out an action")
		}
		d.Press("A")
		for _, part := range []string{"NEW CONTEXT", "Name", "Runtime", "docker", "podman", "containerd", "cri-o", "Address", "Namespace", "Test", "Save"} {
			if !d.Has(part) {
				t.Fatalf("the form leaves out %q", part)
			}
		}
		d.Press("Tab", "Enter") // Save with nothing filled in
		if !d.Has("e:error") || !d.Has("NEW CONTEXT") {
			t.Fatal("Save took a context with no name and no address")
		}
		d.Press("Enter", "Enter") // the focus is on the first field that is wrong, Name: Enter on it empty is held (tdp K3)
		if !d.Has("A context needs a name") || !d.Has("Enter:set") {
			t.Fatal("an empty name got past its input popup")
		}
		d.Type("staging")
		d.Press("Enter", "j", "j", "j", "j", "j", "Enter") // past the four runtimes to Address
		d.Type("10.0.0.9")
		d.Press("Enter") // not an address: held in the input popup (tdp form.16)
		if !d.Has("An address starts with unix://, tcp:// or ssh://") || !d.Has("ADDRESS") {
			t.Fatal("an address with no scheme got past its input popup")
		}
		for range "10.0.0.9" {
			d.Press("Backspace")
		}
		d.Type("tcp://10.0.0.9:2375")
		d.Press("Enter", "Tab", "h", "Enter") // Test, left of Save
		waitFor(t, d, "staging answers: docker 27.1.0")
		d.Press("l", "Enter") // Save
		waitFor(t, d, "Added context staging")
		if row(d, "staging", "docker", "tcp://10.0.0.9:2375", "manual") == "" || !d.Has("INFO: staging") {
			t.Error("the new context is not in the list with the cursor on it")
		}
		if got := readFile(t, f.contextsFile()); !strings.Contains(got, "name: staging") || !strings.Contains(got, "runtime: docker") ||
			!strings.Contains(got, "address: tcp://10.0.0.9:2375") {
			t.Errorf("contexts.yaml is %q", got)
		}

		_, again := startBoxu(t, f, 120, 40, "shop-web-1")
		again.Press("G")
		if row(again, "staging", "manual") == "" {
			t.Error("the next start does not have the context added by hand")
		}
	})
}

// A context found on the machine cannot be edited or deleted; one added by
// hand can: e opens the form on it, x deletes it after asking.
func TestEditAndDeleteContext(t *testing.T) {
	f := shop(t.TempDir())
	writeFile(t, f.contextsFile(), "contexts:\n  - {name: staging, runtime: docker, address: 'tcp://10.0.0.9:2375'}\n")
	d := onContexts(t, f)
	d.Press("e", "x") // orbstack is the machine's
	d.Advance(time.Second)
	if d.Has("EDIT") || d.Has("DELETE") {
		t.Fatal("a context of the machine can be edited or deleted")
	}
	d.Press("G", "e")
	if !d.Has("EDIT: staging") || !d.Has("tcp://10.0.0.9:2375") {
		t.Fatal("e did not open the form on the context")
	}
	d.Press("Enter", "Tab") // Name; Tab takes the name it has
	d.Type("-eu")
	d.Press("Enter", "Tab", "Enter")
	waitFor(t, d, "Saved context staging-eu")
	if got := readFile(t, f.contextsFile()); !strings.Contains(got, "name: staging-eu") || strings.Count(got, "name:") != 1 {
		t.Errorf("contexts.yaml is %q", got)
	}
	d.Advance(5 * time.Second)
	d.Press("x")
	if !d.Has("Delete context staging-eu?") || !d.Has("boxu forgets it. What its engine holds stays.") {
		t.Fatal("x did not ask before deleting the context")
	}
	d.Press("Enter")
	waitFor(t, d, "Deleted context staging-eu")
	if got := readFile(t, f.contextsFile()); strings.Contains(got, "staging") {
		t.Errorf("contexts.yaml still has it: %q", got)
	}
}

// T connects to a context once and says who answers, or why none does.
func TestTestConnection(t *testing.T) {
	d := onContexts(t, shop(t.TempDir()))
	d.Press("T")
	waitFor(t, d, "orbstack answers: docker 29.8.2")
	d.Press("j", "T") // prod: nothing answers
	waitFor(t, d, "Cannot connect to prod: nothing answers at ssh://deploy@prod")
}

// An entry of contexts.yaml that does not fit is taken out, the file kept
// aside (tdp E3).
func TestContextsThatDoNotFit(t *testing.T) {
	f := shop(t.TempDir())
	writeFile(t, f.contextsFile(), "contexts:\n  - {name: ok, runtime: docker, address: 'tcp://a:1'}\n  - {name: odd, runtime: lxc, address: 'tcp://b:1'}\n")
	_, d := startBoxu(t, f, 120, 40, "did not fit")
	if got := readFile(t, f.contextsFile()); strings.Contains(got, "odd") || !strings.Contains(got, "name: ok") {
		t.Errorf("contexts.yaml is %q", got)
	}
	if got := readFile(t, f.contextsFile()+".bak"); !strings.Contains(got, "odd") {
		t.Errorf("contexts.yaml.bak is %q", got)
	}
	d.Press("G")
	if row(d, "ok", "docker", "manual") == "" {
		t.Error("the entry that fits is not listed")
	}
}
