# catalyst-gnmi

catalyst-gnmi is a gNMI gateway for Cisco Catalyst switches running classic IOS 15.2(7)E, measured on a WS-C3560CX-8PC-S. These switches are configured only through their CLI; the gateway presents their configuration as a YANG-modelled tree and turns changes to that tree into CLI commands over SSH.

The configuration language is described once, as a grammar (`ios/`), beside the dialect of the CLI. The engine (`cli/conf` of gnxi-kit) parses configuration text into a tree with it, renders a tree back into text, and generates the YANG module (`yang/`). What gateways for switches configured through a CLI share lives in gnxi-kit; this repository holds what is IOS alone.

A change runs under the switch's own rollback: `configure terminal revert timer` saves the configuration and returns to it unless `configure confirm` follows. The gateway never adds or removes `aaa new-model`, and manages no switch in VTP server mode, whose VLANs no rollback reaches.

`KNOWN_ISSUES.md` lists open bugs, accepted limits and cleanup work.

## What not to write

- **No documentation** beyond `README.md`, which is not extended unless asked. No specs, plans or task files in the repository. Never commit `.superpowers/`.
- `KNOWN_ISSUES.md` is the one exception: when you find or defer a problem, add a short entry; when you fix one, remove its entry.

## Comments

Keep comments terse, in the present tense. Say what the code is; explain an algorithm or a non-obvious constraint. Nothing about how the code came to be. Measured facts about the switch, with its model and version, are welcome.

## Before writing code

- **Look in the shared layer first**: gnxi-kit's `cli` is the engine and knows no command; `ios/` is the grammar and the dialect and holds no engine logic. What two kinds of switches need goes into gnxi-kit. Never copy code from a sibling.
- **No compatibility code.** Change the grammar, the YANG module and wire contracts directly; no shims, upgrade paths or fallbacks for older builds.
- Fixtures under `testdata` are captures of the switch with every name, address, serial and digest replaced.

## Go

- Format with `gofmt`. Errors: wrap with `%w` and context, return them, handle each once. Log with `log/slog` through the logger you were handed.
- Pass `context.Context` first; every goroutine has an owner that stops it.
- Tests are table-driven where cases share a shape. No test hooks as mutable package variables.
- Export only what another package uses. One name for one fact: constants defined once, never string literals at the use site.
- A `main` only parses flags and calls into a package.
- The same situation behaves the same for every command. A deliberate difference gets a comment that says why.

## Build

Bazel builds and tests the repository (`.bazelversion`, through bazelisk); it is also a Go module, so `go build ./...` and `go test ./...` work. `bazel build //:catalyst-gnmi` is the gateway; `//:catalyst-gnmi_linux_amd64` and `//:catalyst-gnmi_linux_arm64` are it for Linux, static and stamped with the commit.

## Checks before you call it done

- `gofmt -l .`, `bazel run //tools/lint`, `bazel test //...`. A `//nolint` needs a reason on the same line.
- After a change of Go imports or packages: `bazel run //:gazelle`, and the BUILD files it writes are committed with it.
- After a change of the grammar or of an area of state: `bazel run //:generate`, and the diff of the modules under `yang/` is committed with it.
