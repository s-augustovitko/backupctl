# AI Instructions

This file is the source of truth for any AI assistant working in this repository.
Every rule below MUST always be followed.

## Main focus

The code must be very easy to read and as simple as possible.
The same coding patterns are used everywhere, so any part of the code reads like the rest.

## Writing code

- Follow the KISS principle (Keep It Stupid Simple): write the simplest code that works.
- Use the same coding patterns that already exist in the codebase.
- Do not add an interface, generic or new package unless the code or its tests need it now.
- Every file has one clear purpose and stays short: under 300 lines, not counting tests. When a
  file grows past that, split it by topic into another file of `package main`.
- Do not create tight coupling between files. `main.go` only wires the cobra commands and the
  terminal prompts together; the logic lives in the other files.
- Variable and function names must be self-descriptive.
- Only add a comment when the code cannot express something on its own.
  Every comment must be short and concise. Every function has a doc comment.

## Go

- Write idiomatic Go for the version in `mise.toml`.
- Return errors instead of panicking, and add context when passing them up:
  `fmt.Errorf("publishing new backup: %w", err)`.
- Never use `panic`, `fmt.Print*` or `print`: write output to an explicit writer
  (`fmt.Fprintf(os.Stdout, ...)`, or the `Out` writer a function receives).
- Pass side effects in from `main.go` (passphrase prompts, confirmations, output writers), as
  `RunBackup` and `RunRestore` do, so the logic can be tested without a terminal.
- Keep side effects (files, terminal, env vars) at the edges of the code.

## Linting

- Strict lints and formatters are configured in `.golangci.yml`. Never silence a lint with
  `//nolint`; change the code instead. If a lint makes the code harder to read, ask the
  developer before changing `.golangci.yml`.

## Testing

- Every change comes with unit tests. Cover the happy path, edge cases and error scenarios.
- Tests live next to the code they test: `backup.go` is tested in `backup_test.go`.
- Prefer table-driven tests when several cases check the same behavior.
- Tests never touch the real world: use `t.TempDir()` for `$HOME` and the backup directory,
  and pass fake passphrase and confirm functions instead of reading the terminal.
- Test names describe the behavior they check, like `TestRunBackupKeepsOldBackupOnFailure`.

## Before implementing

- Check if another part of the code already does the same thing. If it does, reuse it.
- Check the installed modules in `go.mod` before implementing something yourself.
- Never add a module without asking first, and never use one without reading its documentation.

## After implementing

- All of these must pass (`mise install` provides the tools):

  ```sh
  make lint
  make test
  make build
  ```

- Run the app and check the change works, including edge cases. Use a temporary `config.yaml`
  and `--backup-dir`, never your real backup drive.

## Never invent

- Never invent anything that was not explicitly asked for.
- If something is not clear or not specified, ask the developer.
