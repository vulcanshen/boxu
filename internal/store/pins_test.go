package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPins(t *testing.T) {
	d := FindDirs("/home/me", env(nil))
	if d.PinsFile() != "/home/me/.boxu/pins.yaml" {
		t.Errorf("the pins are in %s", d.PinsFile())
	}
	path := filepath.Join(t.TempDir(), "data", "pins.yaml")
	pins, misfits, err := ReadPins(path)
	if err != nil || pins != nil || misfits != nil {
		t.Errorf("no file: %v, %v, %v", pins, misfits, err)
	}
	want := []Pin{{Context: "docker/orbstack", Name: "shop-web-1"}, {Context: "podman/machine", Name: "api"}}
	if err := WritePins(path, want); err != nil {
		t.Fatal(err)
	}
	pins, misfits, err = ReadPins(path)
	if err != nil || len(misfits) != 0 || len(pins) != 2 || pins[0] != want[0] || pins[1] != want[1] {
		t.Errorf("read back %v, %v, %v", pins, misfits, err)
	}
	os.WriteFile(path, []byte("pins:\n  - {context: a, name: x}\n  - {context: a, name: x}\n  - {name: y}\n  - {context: b, name: x}\n"), 0o644)
	pins, misfits, err = ReadPins(path)
	if err != nil || len(pins) != 2 || pins[1] != (Pin{Context: "b", Name: "x"}) || len(misfits) != 2 {
		t.Errorf("entries that do not fit: %v, %v, %v", pins, misfits, err)
	}
	os.WriteFile(path, []byte("pins: nope\n"), 0o644)
	if _, _, err := ReadPins(path); err == nil {
		t.Error("pins that are not a list are read")
	}
}
