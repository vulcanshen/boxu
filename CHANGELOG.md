# Changelog

Each release names the version of terminu design (tdp) it follows.

## Unreleased

- The first screens: Browse, with the kinds, the list of the kind under the cursor and its details, and Monitor.
- Docker: boxu finds its contexts, connects to the checked ones (`C`), lists their compose projects, containers, images,
  networks and volumes, and follows each engine's events.
- The details of the item under the cursor: its info, its relatives (`Enter` goes to one, `Esc` comes back) and a
  container's log; `Enter` on a compose project goes into its containers; `z` zooms the focused panel.
- Actions: start, stop, restart and delete a container, a shell in it, its port in the browser; compose up, down,
  restart and pull; pull and delete an image; delete a network or a volume nothing uses; prune what nothing uses.
- `boxu version`, `boxu help`, `boxu update` and `boxu iconwidth`.
