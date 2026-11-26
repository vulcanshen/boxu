// Package store is boxu's own files (tdp E3): its settings, its state, its
// data, where they are and how they are read and written.
package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"

	terminu "github.com/vulcanshen/terminu-go"
	"gopkg.in/yaml.v3"
)

// Dirs are where boxu keeps its files.
type Dirs struct {
	Config string // config.yaml: the app's own options
	State  string // state.yaml: gone, it is back to the defaults
	Data   string // what the user wrote for boxu: contexts added by hand, pins
}

// FindDirs is where the files are for this user (tdp E3): the settings in
// $XDG_CONFIG_HOME/boxu (else ~/.config/boxu), the state beside them, the
// data in ~/.boxu; BOXU__CONFIG, BOXU__STATE and BOXU__DATA move each.
func FindDirs(home string, getenv func(string) string) Dirs {
	config := getenv("BOXU__CONFIG")
	if config == "" {
		base := getenv("XDG_CONFIG_HOME")
		if base == "" {
			base = filepath.Join(home, ".config")
		}
		config = filepath.Join(base, "boxu")
	}
	state := getenv("BOXU__STATE")
	if state == "" {
		state = config
	}
	data := getenv("BOXU__DATA")
	if data == "" {
		data = filepath.Join(home, ".boxu")
	}
	return Dirs{Config: config, State: state, Data: data}
}

func (d Dirs) ConfigFile() string { return filepath.Join(d.Config, "config.yaml") }
func (d Dirs) StateFile() string  { return filepath.Join(d.State, "state.yaml") }

// Config is config.yaml: the app's own options.
type Config struct {
	// InputTabWidth is the family's input_tab_width: the cells a tab in a
	// log is drawn as.
	InputTabWidth int
}

// DefaultTabWidth is input_tab_width when the file does not say.
const DefaultTabWidth = 4

// ConfigFound is what reading config.yaml found besides its values.
type ConfigFound struct {
	Misfits []terminu.Misfit // values boxu cannot use, each with the default used instead
	NotRead []string         // keys boxu does not read: left as they are
}

// ReadConfig reads config.yaml; a file that is not there is the defaults.
// An error is a file that cannot be read (tdp E3): the caller asks to move
// it aside.
func ReadConfig(path string) (Config, ConfigFound, error) {
	config := Config{InputTabWidth: DefaultTabWidth}
	var found ConfigFound
	root, err := readMapping(path)
	if err != nil || root == nil {
		return config, found, err
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		key, value := root.Content[i].Value, root.Content[i+1]
		switch key {
		case "input_tab_width":
			n, err := strconv.Atoi(value.Value)
			if value.Kind != yaml.ScalarNode || err != nil || n < 1 || n > 16 {
				found.Misfits = append(found.Misfits, terminu.Misfit{Key: key, Was: scalarText(value), Now: strconv.Itoa(DefaultTabWidth)})
				continue
			}
			config.InputTabWidth = n
		default:
			found.NotRead = append(found.NotRead, key)
		}
	}
	return config, found, nil
}

// RepairConfig writes config.yaml again with the default in place of each
// value that did not fit, every other key left as it is.
func RepairConfig(path string, misfits []terminu.Misfit) error {
	root, err := readMapping(path)
	if err != nil || root == nil {
		return err
	}
	for _, m := range misfits {
		for i := 0; i+1 < len(root.Content); i += 2 {
			if root.Content[i].Value == m.Key {
				root.Content[i+1] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: m.Now}
			}
		}
	}
	data, err := yaml.Marshal(root)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// readMapping is the file's top mapping, nil for a file that is not there
// or is empty.
func readMapping(path string) (*yaml.Node, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, reason(err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 {
		return nil, nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("line %d: a list of keys and values is expected", root.Line)
	}
	return root, nil
}

func scalarText(n *yaml.Node) string {
	if n.Kind == yaml.ScalarNode {
		return n.Value
	}
	data, _ := yaml.Marshal(n)
	return string(data)
}

// reason is err without the path the caller already names.
func reason(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}

// State is state.yaml: what boxu remembers between runs and can do without.
type State struct {
	// Contexts are the keys of the checked contexts, in the user's order; nil
	// when the user has not chosen yet (the first start checks the local ones).
	Contexts []string `yaml:"contexts"`
	// Lines is where the user moved the lines between panels (tdp screen.9).
	Lines terminu.Lines `yaml:"lines,omitempty"`
	// PerPage is how many logs a page of the Monitor shows, 1 to 4; 0 when
	// the user has not chosen (4).
	PerPage int `yaml:"monitor_per_page,omitempty"`
}

// ReadState reads state.yaml; a file that is not there is an empty state. An
// error is a file that cannot be read (tdp E3).
func ReadState(path string) (State, error) {
	var state State
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, reason(err)
	}
	if err := yaml.Unmarshal(data, &state); err != nil {
		return State{}, err
	}
	return state, nil
}

// WriteState writes state.yaml, making its directory.
func WriteState(path string, state State) error {
	// Contexts not chosen yet (nil) is left out of the file: written as an
	// empty list it would read as nothing checked.
	out := struct {
		Contexts *[]string     `yaml:"contexts,omitempty"`
		Lines    terminu.Lines `yaml:"lines,omitempty"`
		PerPage  int           `yaml:"monitor_per_page,omitempty"`
	}{Lines: state.Lines, PerPage: state.PerPage}
	if state.Contexts != nil {
		out.Contexts = &state.Contexts
	}
	data, err := yaml.Marshal(out)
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
