package docker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"

	"github.com/vulcanshen/boxu/internal/box"
)

// DefaultSocket is where a Docker engine listens when nothing says otherwise.
const DefaultSocket = "unix:///var/run/docker.sock"

// Detect finds Docker's contexts in the standard places: the "default" one
// (DOCKER_HOST, else the default socket) and those docker keeps under its
// config directory (DOCKER_CONFIG, else ~/.docker). The one docker itself
// has current comes first, the others by name.
func Detect(home string, getenv func(string) string) []box.Context {
	dir := getenv("DOCKER_CONFIG")
	if dir == "" {
		dir = filepath.Join(home, ".docker")
	}
	def := getenv("DOCKER_HOST")
	if def == "" {
		def = DefaultSocket
	}
	contexts := []box.Context{{Name: "default", Runtime: box.Docker, Address: def}}

	metas, _ := filepath.Glob(filepath.Join(dir, "contexts", "meta", "*", "meta.json"))
	for _, path := range metas {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var meta struct {
			Name      string
			Endpoints map[string]struct{ Host string }
		}
		if json.Unmarshal(data, &meta) != nil || meta.Name == "" || meta.Name == "default" {
			continue
		}
		if host := meta.Endpoints["docker"].Host; host != "" {
			contexts = append(contexts, box.Context{Name: meta.Name, Runtime: box.Docker, Address: host})
		}
	}

	current := getenv("DOCKER_CONTEXT")
	if current == "" && getenv("DOCKER_HOST") == "" {
		var config struct {
			CurrentContext string `json:"currentContext"`
		}
		if data, err := os.ReadFile(filepath.Join(dir, "config.json")); err == nil {
			json.Unmarshal(data, &config)
		}
		current = config.CurrentContext
	}
	if current == "" {
		current = "default"
	}
	sort.SliceStable(contexts, func(i, j int) bool {
		if (contexts[i].Name == current) != (contexts[j].Name == current) {
			return contexts[i].Name == current
		}
		return contexts[i].Name < contexts[j].Name
	})
	return contexts
}
