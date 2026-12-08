---
title: "CLI Reference"
subtitle: "Command-line interface documentation"
description: "Complete reference for the ArmadaKV server, control-plane, and data-plane CLIs."
section: "operations_guide"
subsection: "cli"
subsection_label: "CLI Reference"
subsection_order: 1
order: 1
---

# CLI Reference

Armada ships three CLIs:

* `armada` — the server binary used to start and run ArmadaKV nodes.
* [`arctl`](arctl.md) — the control-plane and maintenance CLI used for backup, restore, and table administration.
* [`arq`](arq.md) — the data-plane CLI used to query and modify key-value data.

## Installation

Install `arq` and `arctl` from the latest release with the install script. It downloads prebuilt binaries for
Linux and macOS on amd64 and arm64, verifies the download against the release's `checksums.txt`, and installs to
`/usr/local/bin` (using `sudo` if that directory is not writable):

```bash
curl -sSfL https://raw.githubusercontent.com/armadakv/armada/master/install.sh | sh
```

Pass options after `sh -s --`: `-b` sets the install directory, `-v` a release tag, `-s` builds from source, and
naming tools installs only those (`arq`, `arctl`, or `armada` for the server):

```bash
curl -sSfL https://raw.githubusercontent.com/armadakv/armada/master/install.sh | sh -s -- -b ~/.local/bin -v v0.5.1 arq
```

On platforms without prebuilt binaries, such as Windows (run the script in Git Bash, MSYS2, or Cygwin) or other
architectures, the script warns and builds the tools with `go install` instead, which needs Go on the `PATH`. You
can also run it yourself, e.g. `go install github.com/armadakv/armada/cmd/arq@latest`.

To install by hand, download `armada-<os>-<arch>.tar.gz` from the
[releases page](https://github.com/armadakv/armada/releases) and extract it; it contains `armada`, `arctl`, and
`arq`. The linux/amd64 binaries need glibc (on Alpine, install `gcompat`).

## `armada` Commands

| Command | Description |
|---------|-------------|
| [armada](armada.md) | Root command |
| [armada leader](armada.md#leader) | Start Armada in leader mode |
| [armada follower](armada.md#follower) | Start Armada in follower mode |
| [armada version](armada.md#version) | Print current version |

## `arctl` Commands

| Command | Description |
|---------|-------------|
| [arctl](arctl.md) | Control-plane and maintenance CLI |
| [arctl backup](arctl.md#backup) | Backup Armada to local files |
| [arctl restore](arctl.md#restore) | Restore Armada from local files |
| [arctl tables](arctl.md#tables) | Create, list, and delete tables |

## `arq` Commands

| Command | Description |
|---------|-------------|
| [arq](arq.md) | Query and data-plane CLI |
| [arq get](arq.md#get-query) | Get a key or range of keys |
| [arq put](arq.md#put) | Put a key-value pair |
| [arq delete](arq.md#delete-del-rm) | Delete a key or range of keys |
| [arq txn](arq.md#txn) | Execute an atomic transaction |
