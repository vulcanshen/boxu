package ui

import (
	"testing"

	terminu "github.com/vulcanshen/terminu-go"
	"github.com/vulcanshen/terminu-go/tdptest"
)

// TestFirstLaunch launches boxu as for the first time on many terminal sizes
// and icon widths, and walks what every family app has on each screen and
// panel: the Space menu, the global operation popup, the App Log and the key
// reference; then a terminal under the least size and back (tdptest.Check).
func TestFirstLaunch(t *testing.T) {
	tdptest.Check(t, tdptest.App{Name: "boxu", New: func() *terminu.App {
		// A machine of the test's own, so the launch does not depend on
		// the engines of the machine the test runs on.
		return newBoxu(shop(t.TempDir()).world()).a
	}})
}
