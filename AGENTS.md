# Working on Hearth

Hearth is a small home hub: one Go server, and one web app written in Go with MyGo and compiled to WebAssembly.

## Rules

- `nix develop -c go test ./...`, `nix develop -c go vet ./...` and `nix fmt` must pass. `nix flake check -L` runs everything.
- After a change to the screens or the browser client: `nix develop -c sh -c 'make && python3 nix/checks/app.py'`. `HEARTH_PICTURES=<folder> go test
  ./internal/ui -run Pictures` draws every screen; look at them.
- **Drivers know no screen, screens know no driver.** A driver publishes `home.State`; `internal/view` chooses every word
  about the home; `internal/ui` draws it, and has only the fixed captions of its own.
  `cmd/hearth/imports_test.go` lists which package may import which.
- **Adding a device or service:** a package with a `home.Kind`, a test that runs `drivertest`, and one line in `cmd/hearth/drivers.go`.
- A device's state is only what it reported, never what it was asked for. Unknown is not zero.
- Keep the original error and add to it. Never put a key, token or device id in a log or an error.
- The history is for good: never change its files or their format in place. A new format gets a new folder.
- A change of behaviour changes `docs/` too. A test checks every config block there.
- Nothing about a real home belongs in this repository: examples use invented names and addresses from `192.0.2.0/24`.
- Dependencies: `BurntSushi/toml` in the server, `egoist/mygo` in the screens. Ask before adding one.
- Comments say why, not what. Files stay under about 600 lines.
- Tests never contact a real device or account; every protocol has a fake.
