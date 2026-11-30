# Fork

This repository is a bugabinga-maintained fork of [PufferPanel](https://github.com/pufferpanel/pufferpanel).
`upstream` is `https://github.com/pufferpanel/pufferpanel.git`, while `origin` is `git@github.com:bugabinga/pufferpanel.git`.
The upstream `LICENSE` remains unchanged.
This document records fork-specific technical behavior rather than an upstream contribution proposal.

## Build and regeneration

The Go module requires Go 1.27.4 in [`go.mod`](../go.mod).
Swagger generation uses the pinned module tool through `go tool swag` in [`Dockerfile`](../Dockerfile).
Frontend workspaces use Yarn Classic 1.22.22 as declared in [`client/package.json`](../client/package.json).
The frontend build stage in [`Dockerfile`](../Dockerfile) pins Node 26.13.1-alpine (tag verified on Docker Hub); the template-tester image keeps Node 26.10.0 from its verified compatibility build.
`yarn clean` in [`client/`](../client/package.json) removes workspace `dist` output and the Vite dependency cache with `rm -rf`; Vite has no `clean` subcommand, and running `vite clean` starts a dev server instead, so that upstream script text is deliberately not used.
[`web/loader.go`](../web/loader.go) and [`web/loader_test.go`](../web/loader_test.go) import the embedded frontend as the `github.com/pufferpanel/pufferpanel/v3/client/frontend/dist` package, which exists only once a build copies [`client/frontend/public/webfiles.go`](../client/frontend/public/webfiles.go) into `client/frontend/dist/`, so run `yarn install` then `yarn build` from `client/` before `go build ./...` or `go test ./web/... ./cmd/...`; without that step those packages fail at setup with `no required module provides package github.com/pufferpanel/pufferpanel/v3/client/frontend/dist`.
The workspaces build in declared order in [`client/package.json`](../client/package.json) (`api` before `frontend`) because the frontend resolves its `pufferpanel` import from the built library in `client/api/dist/`, so building the `frontend` workspace alone fails with a rolldown resolve error while that directory is missing.
From `client/`, run `yarn workspace frontend update:ace` to regenerate vendored Ace assets.
[`client/frontend/scripts/update-ace.sh`](../client/frontend/scripts/update-ace.sh) copies only regular non-symlink source files into regular non-symlink existing destination files and fails when an expected source file is absent.
The Ace source package is pinned to 1.44.0 in [`client/frontend/package.json`](../client/frontend/package.json).
Non-English locale directories under [`client/frontend/src/lang/`](../client/frontend/src/lang/) are Crowdin-managed upstream content; the fork syncs them wholesale from upstream Crowdin updates (currently PR pufferpanel/pufferpanel#1484) instead of hand-editing translations, and every locale file must remain valid JSON for the vue-i18n build.
Vendored Ace assets live in [`client/frontend/public/js/ace/`](../client/frontend/public/js/ace/) and retain their upstream license in [`client/frontend/public/js/ace/LICENSE`](../client/frontend/public/js/ace/LICENSE).
Run Go tests, including race tests, plus frontend test, lint, and build gates after dependency or generated-asset updates.
The frontend workspace runs Node's built-in test runner (`node --test test`, no framework), matching `client/api`; `yarn test` in [`client/`](../client/package.json) runs every workspace.
`cel.dev/cel-go` 0.33 dropped the `(in container '')` suffix from undeclared-reference errors, so the expected string in [`conditions/executor_test.go`](../conditions/executor_test.go) tracks that format; nothing in production code parses the message.

## Runtime and compatibility

Native-image and rootless-container compatibility are outside official upstream support.
Run services under a dedicated runtime user.
Granting that user access to a container socket grants control of every container reachable through that socket.
Backups and uploads are destructive-capable workflows, so stop affected workloads and verify backups before extracting or replacing archive data.
Restore first extracts and validates an archive in an OS-temporary staging directory, then removes live root children and copies staged data through confined file servers.
Missing, corrupt, malformed, traversal, or over-limit archives therefore leave live files unchanged and retain the backup.
File-server writes and archive extraction enforce requested or archived permission bits with an explicit chmod, so server files, extracted archives, and restores keep their modes regardless of the daemon process umask.
A write or out-of-space failure during final replacement can leave a partial live replacement; the backup remains intact.
The archive data writer can leave a partial destination file when a read error occurs.
Current tracks are selected manually and do not update the host automatically.
The hotkey directive resolves its group through `binding.instance.$.proxy`, because Vue hands directive bindings an exposed proxy for script-setup components under the Vite dev server, and that proxy has no `_` or global properties; without the unwrap the frontend fails to mount during dev-server load (upstream PR pufferpanel/pufferpanel#1507, by Lycano; verified against the Vue 3.5 series, a no-op for options components).
Node addresses parse through `net.SplitHostPort`, so IPv6 literals work in `panel.settings.masterUrl` and the `daemon.sftp.host` bind with or without brackets, matching upstream issue #1478; an unbracketed `fc00::1:8080` stays one address rather than splitting at a colon.
Permission edits through `PUT /api/users/{id}/perms` reject changes that would strip the editor's own `login` scope or remove `admin` from the only account holding it, and `DELETE /api/users/{id}` refuses to delete the last admin, so the panel cannot lock itself out through its own API anymore (upstream issue #1505); the check reads current scopes per request and is not serialized across simultaneous edits by two admins, and regressions live in `web/tests/users_test.go` plus `services/permission_test.go`; the user view completes the other half by restoring `login` and `self.edit` when Administrator is unchecked, instead of leaving an empty scope list behind (`client/frontend/src/utils/permissions.js`, tested in `client/frontend/test/permissions.test.mjs`).
Docker `Config.Hostname` in a template resolves `${variable}` tokens against server variables before container creation, so `"Hostname": "${servername}"` names the container after the server instead of passing the literal token to the engine, matching upstream issue #1424.
`utils.SplitArguments` drops empty-string and literal `""` arguments before a command reaches a container (upstream b2723e9c), and returns an empty command instead of panicking when no token survives, because `servers/docker.go` feeds it template-provided command strings; both behaviors are covered in `utils/arguments_test.go`.
`utils.ParsePortMap` returns an error for a port mapping that does not match its `ip:host:port` grammar instead of panicking on the empty regex submatch, because `servers/docker.go` feeds it template-provided port strings whose variables users can edit; regression rows for malformed mappings live in `utils/docker_test.go`.
Renaming a variable in the template editor updates every `groups[].variables` reference to it, so the group no longer points at a deleted `data` key and the editor stops unmounting after a rename (upstream issue #1471); the group list only renders names present in `data`, so templates already saved with stale references load into a working editor instead of a blank one, and a variable name that collides with an existing name is rejected instead of silently overwriting it.
The rename and stale-reference logic lives in [`client/frontend/src/components/template/variables-helpers.js`](../client/frontend/src/components/template/variables-helpers.js) as pure functions, covered by [`client/frontend/test/variables-helpers.test.mjs`](../client/frontend/test/variables-helpers.test.mjs).
`ServerApi.canQuery` reads the HEAD status (202 supported, 204 not) instead of treating every 2xx as supported, so server types without a query protocol no longer poll `/api/servers/{id}/query` every 30 seconds from the stats view; that poller also stops after a failed request instead of repeating it, and renders no error at all, so no translation key can leak; regressions live in `client/api/test/client.test.mjs`, `client/frontend/test/query-helpers.test.mjs`, and the daemon-side status contract in [`web/daemon/query_contract_test.go`](../web/daemon/query_contract_test.go).
Console-cache timestamps are strictly monotonic and every polling epoch returned by `/api/servers/{id}/console` is newer than all previously stored messages, so a log line written in the same microsecond as a poll is delivered by the next poll instead of being dropped (the `time` parameter is Unix microseconds, not milliseconds).
Console writes go through one lock per environment, so process output and `[DAEMON]` lifecycle messages reach the console history and live websocket clients in the same order; the buffer and the tracker were locked independently before, so around start and stop a live console could show an order the polling history never had, and a refresh could quietly rewrite what a user just read; the regression is `TestConsoleSinksAgreeOnWriteOrder` in [`environment_test.go`](../environment_test.go).
Server restarts retry `Start` while the after-exit handler still holds the server running lock during post-execution steps, instead of polling only the environment process state and failing with `server running` when the two disagree; the regression is `TestDoRestartWaitsForPostExecution` in [`web/daemon/restart_test.go`](../web/daemon/restart_test.go).
The unshare workspace that `servers/tty.go` creates under `/tmp` holds an exclusive `flock` for the lifetime of the server process and releases it with the handle on stop, so age-based cleaners such as Debian 13's systemd-tmpfiles skip it instead of deleting live server data (upstream bf2c420a for issue #1509); upstream's version only ever unlocked, so the fork takes the lock it forgot, uses `unix.Open` rather than `Openat2` to keep pre-5.6 kernels working, and closes the descriptor so restarts cannot leak one per run, with both behaviors covered in `servers/tty_test.go`.
The panel's per-server socket route strips route params and the raw query string before proxying to a node, and detects websocket upgrades through `websocket.IsWebSocketUpgrade` instead of gin's header check, so clients cannot forward arbitrary query parameters to the daemon websocket endpoint (upstream bf2c420a).
`github.com/pkg/sftp` is held at v1.13.13, whose request server publishes a handle only after the open request is fully set up, closing the window where a pipelined SFTP request could run against request state still being built; the panel's SFTP users are served through `sftp.NewRequestServer` with [`sftp/requestprefix.go`](../sftp/requestprefix.go), so the fix applies without any local code change.
The template-tester image retains Ubuntu 22.04 because the official Mono packages failed dependency resolution on Ubuntu 26.04.
Its tester binary builds with Go 1.27.4 (`GOVERSION` build argument); Node 26.10.0, Java, Mono, and the 32-bit runtime libraries were verified in that compatibility image.

## Archive behavior

[`files/compression.go`](../files/compression.go) migrated archive handling to `github.com/mholt/archives` and routes every built-in RAR extractor, automatic or forced value or pointer, through a dedicated reader with a 256 MiB dictionary cap.
Forced `archives.Rar` accepts `Password`; its `Name`, `FS`, and `ContinueOnError` options are explicitly unsupported because they would bypass the source `FileServer` or cannot preserve extraction error handling.
Archive extraction has fixed limits rather than operator-sizing settings: 1 GiB compressed input, 4 GiB total extracted data, 1 GiB per file, 100000 paths, 4096-byte paths, a 10-minute deadline, and a 256 MiB RAR dictionary.
The deadline bounds archive-operation context checks but does not guarantee absolute CPU scheduling or interruption of every header parser.
Archive entries with unsafe paths, non-regular types, or link targets are rejected or skipped before writing.
The TAR hardlink regression is covered by `TestExtractSkipsLinks` in [`files/compression_test.go`](../files/compression_test.go).
The tested archive fixtures cover RAR5 and 7z, while ZIPX is recognized from ZIP content rather than its extension.
Raw LZMA compression streams are not supported as archives.
No previously advertised archive extension is silently removed by this migration.
