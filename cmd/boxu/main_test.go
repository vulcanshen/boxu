package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/vulcanshen/boxu/internal/version"
)

func run(args ...string) (stdout, stderr string, status int) {
	var out, errs bytes.Buffer
	status = command(args, &out, &errs)
	return out.String(), errs.String(), status
}

func TestVersion(t *testing.T) {
	for _, arg := range []string{"version", "-v", "--version"} {
		out, errs, status := run(arg)
		if out != version.Display()+"\n" || errs != "" || status != 0 {
			t.Errorf("%s: stdout %q, stderr %q, status %d", arg, out, errs, status)
		}
	}
}

func TestHelp(t *testing.T) {
	for _, arg := range []string{"help", "-h", "--help"} {
		out, errs, status := run(arg)
		if out != usage || errs != "" || status != 0 {
			t.Errorf("%s: stdout %q, stderr %q, status %d", arg, out, errs, status)
		}
	}
	for _, cmd := range []string{"version", "help", "update", "iconwidth"} {
		if !strings.Contains(usage, "boxu "+cmd) {
			t.Errorf("the usage leaves out %s", cmd)
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	out, errs, status := run("nope")
	if out != "" || status != 2 || errs != "boxu: Unknown command \"nope\"\n\n"+usage {
		t.Errorf("stdout %q, stderr %q, status %d", out, errs, status)
	}
}

// A build from source cannot update itself: it says so on stderr and
// returns 1 (tdp E1).
func TestUpdateFromSource(t *testing.T) {
	out, errs, status := run("update")
	if status != 1 || out != "" || !strings.HasPrefix(errs, "boxu: ") || !strings.Contains(errs, "git pull && make install") {
		t.Errorf("stdout %q, stderr %q, status %d", out, errs, status)
	}
}

func TestIconWidth(t *testing.T) {
	t.Setenv("BOXU__ICON_WIDTH", "2")
	t.Setenv("BOXU__POWERLINE_WIDTH", "1")
	out, errs, status := run("iconwidth")
	if out != "icon 2 (BOXU__ICON_WIDTH)\npowerline 1 (BOXU__POWERLINE_WIDTH)\n" || errs != "" || status != 0 {
		t.Errorf("stdout %q, stderr %q, status %d", out, errs, status)
	}
}
