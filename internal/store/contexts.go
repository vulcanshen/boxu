package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/vulcanshen/boxu/internal/box"
	terminu "github.com/vulcanshen/terminu-go"
	"gopkg.in/yaml.v3"
)

// ContextsFile is the contexts the user added by hand, in the data
// directory (tdp E3: a list the user wrote for the app is data).
func (d Dirs) ContextsFile() string { return filepath.Join(d.Data, "contexts.yaml") }

type contextEntry struct {
	Name      string `yaml:"name"`
	Runtime   string `yaml:"runtime"`
	Address   string `yaml:"address"`
	Namespace string `yaml:"namespace,omitempty"`
}

type contextsFile struct {
	Contexts []contextEntry `yaml:"contexts"`
}

// Addable are the runtimes of a context added by hand; Apple container has
// no socket to point at.
var Addable = []box.Runtime{box.Docker, box.Podman, box.Containerd, box.CRIO}

// ReadContexts reads contexts.yaml; a file that is not there is none. An
// entry with no name, no address, a runtime boxu does not know, or the name
// of an earlier one of the same runtime does not fit: it is left out and
// reported. An error is a file that cannot be read (tdp E3).
func ReadContexts(path string) ([]box.Context, []terminu.Misfit, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, reason(err)
	}
	var file contextsFile
	if err := yaml.Unmarshal(data, &file); err != nil {
		return nil, nil, err
	}
	var contexts []box.Context
	var misfits []terminu.Misfit
	seen := map[string]bool{}
	for i, e := range file.Contexts {
		c := box.Context{Name: e.Name, Runtime: box.Runtime(e.Runtime), Address: e.Address, Namespace: e.Namespace, Manual: true}
		why := ""
		switch {
		case e.Name == "":
			why = "no name"
		case e.Address == "":
			why = "no address"
		case !addable(c.Runtime):
			why = "runtime " + e.Runtime
		case seen[c.Key()]:
			why = "there twice"
		}
		if why != "" {
			misfits = append(misfits, terminu.Misfit{Key: fmt.Sprintf("context %d (name %q)", i+1, e.Name), Was: why})
			continue
		}
		seen[c.Key()] = true
		contexts = append(contexts, c)
	}
	return contexts, misfits, nil
}

func addable(r box.Runtime) bool {
	for _, have := range Addable {
		if have == r {
			return true
		}
	}
	return false
}

// WriteContexts writes contexts.yaml, making its directory.
func WriteContexts(path string, contexts []box.Context) error {
	file := contextsFile{Contexts: []contextEntry{}}
	for _, c := range contexts {
		file.Contexts = append(file.Contexts, contextEntry{Name: c.Name, Runtime: string(c.Runtime), Address: c.Address, Namespace: c.Namespace})
	}
	data, err := yaml.Marshal(file)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return reason(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return reason(err)
	}
	return nil
}
