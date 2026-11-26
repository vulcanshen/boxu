package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	terminu "github.com/vulcanshen/terminu-go"
	"gopkg.in/yaml.v3"
)

// Pin is a container pinned to the Monitor: its context and its name, not
// its ID, so that the one a compose project makes again under the same name
// is back in its place.
type Pin struct {
	Context string `yaml:"context"` // the context's key
	Name    string `yaml:"name"`
}

// PinsFile is the pins, in the data directory: what the user chose to
// follow, in the order they put them (tdp E3: a list the user wrote for the
// app is data).
func (d Dirs) PinsFile() string { return filepath.Join(d.Data, "pins.yaml") }

type pinsFile struct {
	Pins []Pin `yaml:"pins"`
}

// ReadPins reads pins.yaml; a file that is not there is no pin. An entry
// with no context or no name, or one already there, does not fit: it is left
// out and reported. An error is a file that cannot be read (tdp E3).
func ReadPins(path string) ([]Pin, []terminu.Misfit, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, reason(err)
	}
	var file pinsFile
	if err := yaml.Unmarshal(data, &file); err != nil {
		return nil, nil, err
	}
	var pins []Pin
	var misfits []terminu.Misfit
	seen := map[Pin]bool{}
	for i, p := range file.Pins {
		switch {
		case p.Context == "" || p.Name == "":
			misfits = append(misfits, terminu.Misfit{Key: fmt.Sprintf("pin %d (context %q, name %q)", i+1, p.Context, p.Name), Was: "no context or no name"})
		case seen[p]:
			misfits = append(misfits, terminu.Misfit{Key: fmt.Sprintf("pin %d (context %q, name %q)", i+1, p.Context, p.Name), Was: "there twice"})
		default:
			seen[p] = true
			pins = append(pins, p)
		}
	}
	return pins, misfits, nil
}

// WritePins writes pins.yaml, making its directory.
func WritePins(path string, pins []Pin) error {
	if pins == nil {
		pins = []Pin{}
	}
	data, err := yaml.Marshal(pinsFile{Pins: pins})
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
