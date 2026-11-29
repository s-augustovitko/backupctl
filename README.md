# backupctl

`backupctl` copies the files listed in `config.yaml` from `$HOME` to a backup
directory, and back again on a new machine.

## Build and use

Requires [mise](https://mise.jdx.dev): run `mise install` once to get the pinned Go and
golangci-lint from `mise.toml`. From this directory:

```sh
make build           # builds ../backupctl (the drive root, sibling to this directory)
backupctl backup     # $HOME -> backup dir (on the old machine)
backupctl restore    # backup dir -> $HOME (on the new machine)
```

Other useful targets: `make test`, `make lint` (runs `go vet`, `golangci-lint run`,
`golangci-lint fmt`), `make deps` (`go mod tidy`), `make clean` (removes the built binary),
`make help` (lists all of the above).

Both subcommands accept `--config <path>` (default `config.yaml`) and
`--backup-dir <path>` to override `backup_dir` from the config. `backup_dir`
is resolved relative to the **current working directory**, so run
`backupctl` from the directory holding `config.yaml` (the drive root, not
here).

`backup` builds the new backup in a temporary directory and only publishes it
over the previous one if at least one item succeeded and none failed — a
failed or empty run leaves the last good backup untouched. `restore` prints
everything it is about to do and requires you to type `restore` before it
changes anything. Symlinks are skipped rather than copied.

## Item types in `config.yaml`

Each item has a `name`, a `type`, and a `path` relative to `$HOME`:

* **`file`** — copies a single file, keeping its path under `$HOME`.
* **`dir`** — copies a directory recursively; supports `exclude`, a list of
  glob patterns matched against the basename at any depth (`node_modules`,
  `.venv`, ...).
* **`archive`** — tars and gzips a directory into `<name>.tar.gz`.
* **`secret`** — encrypts a file or directory with `age` and stores only the
  encrypted blob: a directory is tarred first, into `<name>.tar.age`; a
  file is encrypted directly, into `<name>.age`. Restoring forces `0600` on
  files and `0700` on directories.

`disabled: true` keeps an item defined without running it.

## Two things to know before your first backup

**The passphrase cannot be recovered.** `type: secret` items are encrypted
with a passphrase prompted at backup time (entered twice, to catch typos).
There is no key file, no escrow, and no recovery path: if you forget it, the
encrypted blob is permanently unreadable, and you will not find out until you
try to restore on the new machine. Put it in a password manager.

**`file` and `dir` items do not preserve Unix permissions.** The backup drive
is typically vfat/exFAT, which cannot store the permission bits and reports
every file as `0644`; `backupctl` copies that mode through on restore, so a
`0600` file comes back world-readable. Only `type: secret` restores correct
permissions, because it forces them explicitly.
