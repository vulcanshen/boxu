# Changelog

Each release names the version of terminu design (tdp) it follows.

## Unreleased

- Apple's `container`: found when its client is on `PATH`; its containers, images, networks and volumes, their logs,
  start, stop, restart, delete, a shell, and prune. It has no compose projects and no pods.
- A failure of work done in the background (a compose action, the browser) is told in a toast, not an error popup.
- The README shows the icon under its title.

## v0.1.0 — tdp v1.3.8

- The first screens: Browse, with the kinds, the list of the kind under the cursor and its details, and Monitor.
- Docker: boxu finds its contexts, connects to the checked ones (`C`), lists their compose projects, containers, images,
  networks and volumes, and follows each engine's events.
- The details of the item under the cursor: a container's log, its relatives (`Enter` goes to one, `Esc` comes back) and
  its info; `Enter` on a compose project goes into its containers; `z` zooms the focused panel.
- Actions: start, stop, restart and delete a container, a shell in it, its port in the browser; compose up, down,
  restart and pull; pull and delete an image; delete a network or a volume nothing uses; prune what nothing uses.
- Monitor: the logs of the pinned containers, one to four to a page (`L`); `p` pins a container, or all of a compose
  project's; move among the logs with `h|l` and `j|k`, turn the pages with `PgUp|PgDn`, `gg|G` and the digits, zoom one,
  open it, drag it, move it to the start, unpin one (`p`) or all (`P`).
- Podman: its connections are found, pods can be opened, started, stopped and deleted.
- containerd, a context a namespace, through `nerdctl`; CRI-O through `crictl`, to look at only. Either on this machine
  or on another over ssh.
- The first start checks every context that is found and answers.
- A compose project of containerd is restarted and taken down by what carries its label: `nerdctl compose` cannot find
  a project without its compose file.
- Contexts: add one by hand with a form, edit it, delete it, test a connection.
- `boxu version`, `boxu help`, `boxu update` and `boxu iconwidth`.
