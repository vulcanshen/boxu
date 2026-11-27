package cli

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vulcanshen/boxu/internal/box"
)

// program puts a client of the test's own on PATH: a shell script that
// answers as the real one does.
func program(t *testing.T, name, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

const nerdctl = `
shift 2 # --address <socket>
[ "$1" = --namespace ] && { ns=$2; shift 2; }
case "$*" in
"info --format {{json .}}") echo '{"ID":"8f0c","Name":"box","ServerVersion":"v2.4.2","OperatingSystem":"Ubuntu 24.04.5 LTS","Architecture":"aarch64","NCPU":2,"MemTotal":4091039744}' ;;
"ps -aq --no-trunc") echo c1; echo c2 ;;
"inspect c1 c2") cat <<'J'
[{"Id":"c1","Created":"2026-11-26T09:16:12.127290884Z","Path":"/docker-entrypoint.sh","Args":["nginx","-g","daemon off;"],
  "State":{"Status":"running","ExitCode":0},"Image":"sha256:i1","Name":"shop-web-1",
  "Mounts":[{"Type":"volume","Name":"shop_data","Source":"/var/lib/nerdctl/1935db59/volumes/default/shop_data/_data","Destination":"/data"},
            {"Type":"bind","Source":"/var/lib/nerdctl/1935db59/containers/default/c1/resolv.conf","Destination":"/etc/resolv.conf"}],
  "Config":{"Image":"docker.io/library/nginx:alpine","Labels":{"com.docker.compose.project":"shop","nerdctl/name":"shop-web-1"}},
  "NetworkSettings":{"Ports":{"80/tcp":[{"HostIp":"0.0.0.0","HostPort":"18080"}]},"Networks":{"shop_default":{}}}},
 {"Id":"c2","Created":"2026-11-26T09:16:13Z","Path":"sleep","Args":["9999"],"State":{"Status":"exited","ExitCode":137},
  "Image":"sha256:i2","Name":"solo","Config":{"Image":"docker.io/library/alpine:latest","Labels":{}},"NetworkSettings":{"Ports":{},"Networks":{"bridge":{}}}}]
J
;;
"images --no-trunc --format {{json .}}")
  echo '{"CreatedAt":"2026-11-26 17:16:12 +0800 CST","ID":"sha256:i2","Repository":"alpine","Tag":"latest","Name":"docker.io/library/alpine:latest","Size":"9.31MB"}'
  echo '{"CreatedAt":"2026-11-26 17:16:12 +0800 CST","ID":"sha256:i2","Repository":"mine","Tag":"1","Name":"docker.io/library/mine:1","Size":"9.31MB"}'
  echo '{"CreatedAt":"2026-11-26 17:16:08 +0800 CST","ID":"sha256:i3","Repository":"<none>","Tag":"<none>","Name":"","Size":"1.5 KiB"}' ;;
"network ls --format {{.Name}}") echo shop_default; echo bridge; echo host ;;
"network inspect shop_default bridge host") echo '[{"Name":"shop_default","Id":"4aec","Labels":{"com.docker.compose.network":"default","com.docker.compose.project":"shop"},"IPAM":{"Config":[{"Subnet":"10.4.1.0/24"}]}},{"Name":"bridge","Id":"17f2","IPAM":{"Config":[{"Subnet":"10.4.0.0/24"}]}},{"Name":"host","Id":""}]' ;;
"volume ls --format {{json .}}") echo '{"Driver":"local","Labels":"com.docker.compose.project=shop,com.docker.compose.volume=data","Mountpoint":"/var/lib/nerdctl/1935db59/volumes/default/shop_data/_data","Name":"shop_data"}' ;;
"namespace ls -q") echo other; echo k8s.io; echo moby; echo default ;;
"stop c2"|"rm -f c2"|"rmi docker.io/library/mine:1") echo "$ns $*" >> "$BOXU_TEST_ASKED" ;;
"volume ls -q") [ -f "$BOXU_TEST_ASKED.pruned" ] && echo a || { echo a; echo b; echo c; } ;;
"volume prune -a -f") touch "$BOXU_TEST_ASKED.pruned" ;;
"logs -f --tail 5 c1") echo one; echo two >&2 ;;
*) echo "time=\"2026-11-26T17:16:16+08:00\" level=fatal msg=\"no such container: $*\"" >&2; exit 1 ;;
esac
`

func TestContainerd(t *testing.T) {
	program(t, "nerdctl", nerdctl)
	asked := filepath.Join(t.TempDir(), "asked")
	t.Setenv("BOXU_TEST_ASKED", asked)
	e, err := OpenContainerd(box.Context{Name: "other", Runtime: box.Containerd, Address: "unix:///run/containerd/containerd.sock", Namespace: "other"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	info, err := e.Info(ctx)
	if err != nil || info.ID != "8f0c/other" || info.Version != "2.4.2" || info.OS != "Ubuntu 24.04.5 LTS" || !info.Features.Compose || info.Features.Pods {
		t.Fatalf("Info is %+v, %v", info, err)
	}
	snap, err := e.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Containers) != 2 {
		t.Fatalf("the containers are %+v", snap.Containers)
	}
	web, solo := snap.Containers[0], snap.Containers[1]
	if web.Name != "shop-web-1" || web.Project != "shop" || web.Image != "docker.io/library/nginx:alpine" || web.ImageID != "sha256:i1" ||
		web.PortsText() != "18080→80" || web.Command != "/docker-entrypoint.sh nginx -g daemon off;" || web.Status != "Up" ||
		strings.Join(web.Networks, ",") != "shop_default" || strings.Join(web.Volumes, ",") != "shop_data" || len(web.Mounts) != 1 ||
		len(web.Labels) != 1 || web.Created.IsZero() {
		t.Errorf("the container is %+v", web)
	}
	if solo.State != "exited" || solo.ExitCode != 137 || solo.Status != "Exited (137)" {
		t.Errorf("the one that ended is %+v", solo)
	}
	if len(snap.Images) != 2 || strings.Join(snap.Images[0].Tags, ",") != "docker.io/library/alpine:latest,docker.io/library/mine:1" ||
		snap.Images[0].Size != 9310000 || snap.Images[0].Created.IsZero() || len(snap.Images[1].Tags) != 0 || snap.Images[1].Size != 1536 {
		t.Errorf("the images are %+v", snap.Images)
	}
	if len(snap.Networks) != 3 || snap.Networks[0].Subnet != "10.4.1.0/24" || snap.Networks[0].Builtin || !snap.Networks[1].Builtin ||
		snap.Networks[2].ID != "host" {
		t.Errorf("the networks are %+v", snap.Networks)
	}
	if snap.Networks[0].Project != "shop" || snap.Networks[1].Project != "" || snap.Volumes[0].Project != "shop" {
		t.Errorf("the compose project of the network or the volume is not read: %+v %+v", snap.Networks, snap.Volumes)
	}
	if len(snap.Volumes) != 1 || snap.Volumes[0].Name != "shop_data" {
		t.Errorf("the volumes are %+v", snap.Volumes)
	}

	if ch, err := e.Events(ctx); ch != nil || err != nil {
		t.Error("containerd has an event stream")
	}
	for _, err := range []error{e.ContainerDo(ctx, "c2", box.Stop), e.RemoveContainer(ctx, "c2"), e.RemoveImage(ctx, "docker.io/library/mine:1")} {
		if err != nil {
			t.Error(err)
		}
	}
	if got, _ := os.ReadFile(asked); string(got) != "other stop c2\nother rm -f c2\nother rmi docker.io/library/mine:1\n" {
		t.Errorf("nerdctl was asked %q", got)
	}
	if pruned, err := e.PruneVolumes(ctx); err != nil || pruned.Count != 2 {
		t.Errorf("the prune removed %+v, %v", pruned, err)
	}
	if err := e.PodDo(ctx, "p", box.Stop); !errors.Is(err, box.ErrUnsupported) {
		t.Error("containerd has pods")
	}
	// What nerdctl says when it refuses, without its time and level.
	if err := e.ContainerDo(ctx, "gone", box.Start); err == nil || err.Error() != "no such container: start gone" {
		t.Errorf("a refusal reads %v", err)
	}

	log, err := e.Logs(ctx, "c1", 5)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	sc := bufio.NewScanner(log)
	var got []string
	for sc.Scan() {
		got = append(got, sc.Text())
	}
	if strings.Join(got, ",") != "one,two" {
		t.Errorf("the log is %q", got)
	}
}

const crictl = `
shift 2 # --runtime-endpoint <socket>
case "$*" in
version) printf 'Version:  0.1.0\nRuntimeName:  cri-o\nRuntimeVersion:  1.34.15\nRuntimeApiVersion:  v1\n' ;;
"pods -o json") echo '{"items":[{"id":"p1","metadata":{"name":"web","namespace":"shop"},"state":"SANDBOX_READY","createdAt":"1795684656108450301"},
  {"id":"p2","metadata":{"name":"old","namespace":"shop"},"state":"SANDBOX_NOTREADY","createdAt":"1795684656108450301"}]}' ;;
"ps -a -o json") echo '{"containers":[{"id":"c1","podSandboxId":"p1","metadata":{"name":"tick"},"image":{"image":"docker.io/library/alpine:latest"},
  "state":"CONTAINER_RUNNING","createdAt":"1795684656306372682","labels":{"a":"b"},"imageId":"abbc"},
  {"id":"c2","podSandboxId":"p2","metadata":{"name":"done"},"image":{"image":"x"},"state":"CONTAINER_EXITED","createdAt":"0"}]}' ;;
"images -o json") echo '{"images":[{"id":"abbc","repoTags":["docker.io/library/alpine:latest"],"size":"8950903"}]}' ;;
*) exit 1 ;;
esac
`

func TestCRIO(t *testing.T) {
	program(t, "crictl", crictl)
	e, err := OpenCRIO(box.Context{Name: "crio", Runtime: box.CRIO, Address: "unix:///var/run/crio/crio.sock"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	info, err := e.Info(ctx)
	if err != nil || info.Name != "cri-o" || info.Version != "1.34.15" || !info.Features.Pods || !info.Features.ReadOnly {
		t.Fatalf("Info is %+v, %v", info, err)
	}
	snap, err := e.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Pods) != 2 || snap.Pods[0].Name != "shop/old" || snap.Pods[0].Status != "NotReady" || snap.Pods[1].Name != "shop/web" ||
		snap.Pods[1].Status != "Ready" || snap.Pods[1].Created.IsZero() {
		t.Errorf("the pods are %+v", snap.Pods)
	}
	if len(snap.Containers) != 2 || snap.Containers[0].Name != "done" || snap.Containers[0].State != "exited" || !snap.Containers[0].Created.IsZero() ||
		snap.Containers[1].Pod != "shop/web" || !snap.Containers[1].Running() || snap.Containers[1].Image != "docker.io/library/alpine:latest" {
		t.Errorf("the containers are %+v", snap.Containers)
	}
	if len(snap.Images) != 1 || snap.Images[0].Size != 8950903 {
		t.Errorf("the images are %+v", snap.Images)
	}
	if err := e.ContainerDo(ctx, "c1", box.Stop); !errors.Is(err, box.ErrUnsupported) {
		t.Error("boxu stops a container of the kubelet's")
	}
}

// An engine that is not there, a client that is not there, a socket that
// is someone else's: each a Problem with what to do.
func TestProblems(t *testing.T) {
	ctx := context.Background()
	c := box.Context{Name: "default", Runtime: box.Containerd, Address: "unix:///run/containerd/containerd.sock", Namespace: "default"}
	for script, want := range map[string]box.Problem{
		`echo 'level=fatal msg="cannot access containerd socket \"/run/containerd/containerd.sock\": no such file or directory"' >&2; exit 1`: {
			State: box.NotRunning, Why: "nothing answers at /run/containerd/containerd.sock on this machine", Fix: "Start the engine (`systemctl start containerd`)"},
		`echo 'level=fatal msg="rootless containerd not running? (hint: use containerd-rootless-setuptool.sh): permission denied"' >&2; exit 1`: {
			State: box.Denied, Why: "no permission to use /run/containerd/containerd.sock on this machine", Fix: "Run boxu with sudo"},
		`exit 127`: {State: box.Unreachable, Why: "nerdctl is not on this machine", Fix: "Install nerdctl there: boxu reads the engine through it"},
	} {
		program(t, "nerdctl", script)
		e, _ := OpenContainerd(c)
		_, err := e.Info(ctx)
		if p := box.AsProblem(err); err == nil || *p != want {
			t.Errorf("%s:\n got %+v\nwant %+v", script, *p, want)
		}
	}
	if _, err := OpenContainerd(box.Context{Address: "tcp://box:2375"}); err == nil {
		t.Error("containerd over tcp is opened")
	}
}

// The client runs where the engine is: over ssh the whole command is one
// word for the far shell.
func TestArgv(t *testing.T) {
	for want, got := range map[string][]string{
		"nerdctl --address /run/containerd/containerd.sock --namespace buildkit exec -it c1 sh": Argv(
			box.Context{Runtime: box.Containerd, Address: "unix:///run/containerd/containerd.sock", Namespace: "buildkit"}, true, "exec", "-it", "c1", "sh"),
		"crictl --runtime-endpoint unix:///var/run/crio/crio.sock exec -it c1 sh": Argv(
			box.Context{Runtime: box.CRIO, Address: "unix:///var/run/crio/crio.sock"}, true, "exec", "-it", "c1", "sh"),
		"ssh -o BatchMode=yes -o ConnectTimeout=10 -p 2222 -t -o SendEnv=LC_TERMINU_ICON_WIDTH LC_TERMINU_POWERLINE_WIDTH -- me@box|nerdctl --address /run/c.sock exec -it c1 sh -c 'a && b'": Argv(
			box.Context{Runtime: box.Containerd, Address: "ssh://me@box:2222/run/c.sock"}, true, "exec", "-it", "c1", "sh", "-c", "a && b"),
		"ssh -o BatchMode=yes -o ConnectTimeout=10 -- box|crictl --runtime-endpoint unix:///var/run/crio/crio.sock ps": Argv(
			box.Context{Runtime: box.CRIO, Address: "ssh://box/var/run/crio/crio.sock"}, false, "ps"),
	} {
		words := want
		if at := strings.Index(want, "|"); at >= 0 {
			if got[len(got)-1] != want[at+1:] {
				t.Errorf("the far command is %q, want %q", got[len(got)-1], want[at+1:])
			}
			words, got = want[:at], got[:len(got)-1]
		}
		if strings.Join(got, " ") != words {
			t.Errorf("the command is %q, want %q", strings.Join(got, " "), words)
		}
	}
	if quote("it's") != `'it'\''s'` || quote("") != "''" || quote("a/b:c") != "a/b:c" {
		t.Error("quote does not make one word")
	}
}

// containerd is a context a namespace, default first, without the kubelet's
// and (beside Docker) Docker's; CRI-O is the endpoint crictl is set to, else
// its socket.
func TestDetect(t *testing.T) {
	there := func(paths ...string) func(string) bool {
		return func(p string) bool {
			for _, have := range paths {
				if p == have {
					return true
				}
			}
			return false
		}
	}
	list := func(string, ...string) ([]byte, error) { return []byte("other\nk8s.io\nmoby\ndefault\n"), nil }
	if got := DetectContainerd(there(), list, false); got != nil {
		t.Errorf("no socket, and yet %+v", got)
	}
	names := func(cs []box.Context) string {
		var out []string
		for _, c := range cs {
			out = append(out, c.Name+"="+c.Namespace)
		}
		return strings.Join(out, " ")
	}
	got := DetectContainerd(there(DefaultContainerd), list, true)
	if names(got) != "default=default other=other" || got[0].Address != "unix:///run/containerd/containerd.sock" || got[0].Runtime != box.Containerd {
		t.Errorf("beside Docker: %+v", got)
	}
	if got := DetectContainerd(there(DefaultContainerd), list, false); names(got) != "default=default moby=moby other=other" {
		t.Errorf("without Docker: %+v", got)
	}
	none := func(string, ...string) ([]byte, error) { return nil, errors.New("not found") }
	if got := DetectContainerd(there(DefaultContainerd), none, false); names(got) != "default=default" {
		t.Errorf("without nerdctl: %+v", got)
	}

	file := func(text string) func(string) ([]byte, error) {
		return func(string) ([]byte, error) {
			if text == "" {
				return nil, os.ErrNotExist
			}
			return []byte(text), nil
		}
	}
	if got := DetectCRIO(there(), file("runtime-endpoint: \"unix:///run/crio/crio.sock\"\ntimeout: 0\n")); len(got) != 1 ||
		got[0].Address != "unix:///run/crio/crio.sock" || got[0].Name != "crio" || got[0].Runtime != box.CRIO {
		t.Errorf("crictl.yaml: %+v", got)
	}
	if got := DetectCRIO(there(DefaultCRIO), file("runtime-endpoint: unix:///run/containerd/containerd.sock\n")); len(got) != 1 ||
		got[0].Address != "unix:///var/run/crio/crio.sock" {
		t.Errorf("the socket: %+v", got)
	}
	if got := DetectCRIO(there(), file("")); got != nil {
		t.Errorf("no CRI-O, and yet %+v", got)
	}
}

// A stand-in for Apple's container client: what the real one prints,
// cut down (1.7.1).
const appleClient = `
case "$*" in
"system status --format json")
  [ -n "$BOXU_TEST_STOPPED" ] && { echo '{"status":"unregistered"}'; exit 0; }
  echo '{"host":{"architecture":"arm64","cpus":11,"operatingSystem":"Version 27.2.1 (Build 26B131)"},"paths":{"appRoot":"/Users/me/Library/Application Support/com.apple.container/"},"server":{"version":"1.7.1"},"status":"running"}' ;;
"list --all --format json") cat <<'J'
[{"id":"web","status":{"state":"running"},"configuration":{"creationDate":"2026-11-27T01:26:55Z",
  "image":{"reference":"docker.io/library/alpine:latest","descriptor":{"digest":"sha256:a183"}},
  "initProcess":{"executable":"sleep","arguments":["9999"]},"labels":{"tier":"front"},
  "mounts":[{"destination":"/data","source":"/vols/data/volume.img","type":{"volume":{"name":"data","format":"ext4"}}},
            {"destination":"/src","source":"/Users/me/src","type":{"virtiofs":{}}}],
  "networks":[{"network":"mine"}],
  "publishedPorts":[{"containerPort":80,"hostPort":18081,"proto":"tcp"}]}},
 {"id":"job","status":{"state":"stopped"},"configuration":{"creationDate":"2026-11-27T01:26:56Z",
  "image":{"reference":"docker.io/library/alpine:latest","descriptor":{"digest":"sha256:a183"}},
  "initProcess":{"executable":"true","arguments":[]},"labels":{},"mounts":[],"networks":[{"network":"default"}],"publishedPorts":[]}}]
J
;;
"image list --format json") echo '[{"id":"a183","configuration":{"name":"docker.io/library/alpine:latest","creationDate":"2026-11-05T18:00:31Z"},"variants":[{"platform":{"architecture":"s390x"},"size":111},{"platform":{"architecture":"'"$BOXU_TEST_ARCH"'"},"size":8940035}]}]' ;;
"network list --format json") echo '[{"id":"mine","configuration":{"name":"mine","mode":"nat","labels":{}},"status":{"ipv4Subnet":"192.168.65.0/24"}},{"id":"default","configuration":{"name":"default","mode":"nat","labels":{"com.apple.container.resource.role":"builtin"}},"status":{"ipv4Subnet":"192.168.64.0/24"}}]' ;;
"volume list --format json") echo '[{"id":"data","configuration":{"name":"data","driver":"local","source":"/vols/data/volume.img","creationDate":"2026-11-27T01:26:55Z"}}]' ;;
"system df --format json") echo '{"containers":{"sizeInBytes":474726400},"images":{"sizeInBytes":310956032},"volumes":{"sizeInBytes":39882752}}' ;;
"stop web"|"start web"|"delete --force job"|"image delete docker.io/library/alpine:latest"|"network delete mine"|"volume delete data") echo "$*" >> "$BOXU_TEST_ASKED" ;;
"volume list --quiet") [ -f "$BOXU_TEST_ASKED.pruned" ] && echo a || { echo a; echo b; } ;;
"volume prune") touch "$BOXU_TEST_ASKED.pruned" ;;
"logs --follow -n 5 web") echo one; echo two ;;
*) echo "Error: no such thing: $*" >&2; exit 1 ;;
esac
`

// Apple's container, read through its client: who it is, what it holds,
// what boxu asks it to do, and the services not running.
func TestApple(t *testing.T) {
	program(t, "container", appleClient)
	asked := filepath.Join(t.TempDir(), "asked")
	t.Setenv("BOXU_TEST_ASKED", asked)
	t.Setenv("BOXU_TEST_ARCH", runtime.GOARCH)
	e, err := OpenApple(box.Context{Name: "apple", Runtime: box.Apple})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	info, err := e.Info(ctx)
	if err != nil || info.Version != "1.7.1" || info.OS != "macOS 27.2.1 (Build 26B131)" || info.CPUs != 11 || !info.Features.Networks || !info.Features.Volumes ||
		info.Features.Compose || info.Features.Pods {
		t.Fatalf("Info is %+v, %v", info, err)
	}
	snap, err := e.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Containers) != 2 {
		t.Fatalf("the containers are %+v", snap.Containers)
	}
	job, web := snap.Containers[0], snap.Containers[1]
	if web.Name != "web" || !web.Running() || web.Status != "Up" || web.Image != "docker.io/library/alpine:latest" || web.ImageID != "a183" ||
		web.Command != "sleep 9999" || len(web.Ports) != 1 || web.Ports[0] != (box.Port{Public: 18081, Private: 80, Proto: "tcp"}) ||
		strings.Join(web.Networks, ",") != "mine" || strings.Join(web.Volumes, ",") != "data" || len(web.Mounts) != 2 ||
		web.Mounts[0] != (box.Mount{Type: "volume", Name: "data", Source: "/vols/data/volume.img", Destination: "/data"}) || web.Mounts[1].Type != "virtiofs" ||
		web.Labels["tier"] != "front" {
		t.Errorf("web is %+v", web)
	}
	if job.Running() || job.State != "stopped" || job.Status != "Stopped" || job.Command != "true" {
		t.Errorf("job is %+v", job)
	}
	if len(snap.Images) != 1 || snap.Images[0].ID != "a183" || snap.Images[0].Size != 8940035 || strings.Join(snap.Images[0].Tags, ",") != "docker.io/library/alpine:latest" {
		t.Errorf("the images are %+v", snap.Images)
	}
	if len(snap.Networks) != 2 || snap.Networks[0].Subnet != "192.168.65.0/24" || snap.Networks[0].Driver != "nat" || snap.Networks[0].Builtin || !snap.Networks[1].Builtin {
		t.Errorf("the networks are %+v", snap.Networks)
	}
	if len(snap.Volumes) != 1 || snap.Volumes[0].Name != "data" || snap.Volumes[0].Mountpoint != "/vols/data/volume.img" {
		t.Errorf("the volumes are %+v", snap.Volumes)
	}
	usage, err := e.Usage(ctx)
	if err != nil || usage.Images != 310956032 || usage.Containers != 474726400 || usage.Volumes != 39882752 {
		t.Errorf("Usage is %+v, %v", usage, err)
	}

	// It has no restart: a stop, then a start.
	for _, do := range []error{e.ContainerDo(ctx, "web", box.Restart), e.RemoveContainer(ctx, "job"), e.RemoveImage(ctx, "docker.io/library/alpine:latest"),
		e.RemoveNetwork(ctx, "mine"), e.RemoveVolume(ctx, "data")} {
		if do != nil {
			t.Error(do)
		}
	}
	got, _ := os.ReadFile(asked)
	if string(got) != "stop web\nstart web\ndelete --force job\nimage delete docker.io/library/alpine:latest\nnetwork delete mine\nvolume delete data\n" {
		t.Errorf("the client was asked %q", got)
	}
	if pruned, err := e.PruneVolumes(ctx); err != nil || pruned.Count != 1 {
		t.Errorf("PruneVolumes is %+v, %v", pruned, err)
	}
	if err := e.ContainerDo(ctx, "gone", box.Stop); err == nil || !strings.Contains(err.Error(), "no such thing") {
		t.Errorf("a refusal is %v", err)
	}
	if e.PodDo(ctx, "p", box.Stop) != box.ErrUnsupported {
		t.Error("a pod of Apple container can be stopped")
	}
	r, err := e.Logs(ctx, "web", 5)
	if err != nil {
		t.Fatal(err)
	}
	log, _ := io.ReadAll(r)
	r.Close()
	if string(log) != "one\ntwo\n" {
		t.Errorf("the log is %q", log)
	}

	// The services not started: not running, with the command that starts them.
	t.Setenv("BOXU_TEST_STOPPED", "1")
	_, err = e.Info(ctx)
	if p := box.AsProblem(err); err == nil || p.State != box.NotRunning || p.Fix != "Start them (`container system start`)" {
		t.Errorf("stopped: %+v", err)
	}

	// Found when its client is on PATH, with no address.
	found := DetectApple(func(name string) bool { return name == "container" })
	if len(found) != 1 || found[0] != (box.Context{Name: "apple", Runtime: box.Apple}) || len(DetectApple(func(string) bool { return false })) != 0 {
		t.Errorf("DetectApple is %+v", found)
	}
}
