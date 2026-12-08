---
title: "Changelog"
description: "Release notes and version history for ArmadaKV."
section: "overview"
order: 6
---

# Changelog

Release sections are generated from merged pull request titles when a release is tagged, see
[Contributing](contributing.md#release-notes). The same notes become the body of the GitHub release,
where the maintainer adds the highlights and upgrade notes by hand.

## v0.5.2 - 2026-12-08

### About this release

v0.5.2 gives every Armada metric the `armada_` prefix, extends `arq` with revision filters, richer transactions and `--to-key`, and adds an install script for the CLIs with checksums for every release.

### Highlights
- **All metrics use the `armada_` prefix.** Metrics were a mix of `regatta_*`, unprefixed `raftnode_*` and `transport_*`, and newer `armada_*` names. They are now `armada_applied_index`, `armada_table_storage_*`, `armada_replication_*`, `armada_memberlist_*`, `armada_raftnode_*` and `armada_transport_*`, next to the existing `armada_watch_*` and `armada_storage_*_disk_bytes`. The standard `go_*`, `process_*` and `grpc_*` families keep their names.
- **`arq get` filters by revision.** `--min-mod-rev`, `--max-mod-rev`, `--min-create-rev` and `--max-create-rev` select live keys by their last modification or creation revision, also with `--stream`.
- **`arq txn` covers more of the Txn API.** Comparisons add `create(KEY) OP REVISION` (`create(KEY) = 0` for insert-if-absent), `mod(KEY) OP REVISION` for compare-and-swap, `exists(KEY)`, and a range end on every comparison, e.g. `exists("jack", "john")`. Operations take options before the key: `put --prev-kv`, `get --keys-only`/`--count-only`, and `--prefix`, `--from-key` or `--to-key` on `get` and `delete`.
- **`arq get --to-key` and `arq delete --to-key`** select every key smaller than the given key, a range that previously had no `arq` form because it needs a NUL key.
- **Install script for the CLIs.** `curl -sSfL https://raw.githubusercontent.com/armadakv/armada/master/install.sh | sh` installs `arq` and `arctl` (or `armada`) from a release on Linux and macOS, verifying the download against the release's new `checksums.txt`. On other platforms, such as Windows under Git Bash, it falls back to `go install`.
- **Documentation:** examples show `arq`, grpcurl, and the Go and Java clients side by side; the Helm instructions use the current `armada/armada` chart from `https://armadakv.github.io/charts` (the previous repository URL no longer works); and the Kubernetes guide describes the TLS setup replication across clusters needs.

### Upgrade notes
- **Update dashboards and alerting rules for the new metric names**: replace `regatta_` with `armada_`, and prefix `raftnode_` and `transport_` with `armada_`. Helm chart 0.5.2 ships its alerting rules with the new names. Nothing else changes for the server: rolling upgrades are safe, the protocol and server flags are unchanged, and clients are unaffected.
- **`arq txn` input is backward compatible.** Existing `value(...)` comparisons and `get`/`put`/`delete` operations keep working; a key that starts with `--` needs a `--` before it, e.g. `put -- --key value`.
- **Helm users on the old repository** should switch to `helm repo add armada https://armadakv.github.io/charts` and the `armada/armada` chart.

### Breaking changes

- use the armada_ prefix for all metrics ([#224](https://github.com/armadakv/armada/pull/224))
  Prometheus metric names changed; update dashboards and alerting rules.

### Features

- add missing arq rev comparisons functionallity ([#218](https://github.com/armadakv/armada/pull/218))
- **arq:** add --to-key and document read consistency ([#220](https://github.com/armadakv/armada/pull/220))
- add an install script for the CLIs and release checksums ([#222](https://github.com/armadakv/armada/pull/222))

### Documentation

- add support for doc tabs and improve example docs ([#219](https://github.com/armadakv/armada/pull/219))
- **arq:** scope linearizable reads to the connected cluster ([#221](https://github.com/armadakv/armada/pull/221))
- fix stale Helm, client, and image references ([#223](https://github.com/armadakv/armada/pull/223))

<details markdown="1">
<summary>Other commits (1)</summary>

Commits that are part of a merged PR but not named by its title, for example commits of stacked PRs.

- support ---prefixed keys in transaction operations ([ea2c8b5](https://github.com/armadakv/armada/commit/ea2c8b5a2c3d5dbe4372b24ca80f0f0c1a923f64))

</details>

## v0.5.1 - 2026-12-04

### About this release

v0.5.1 fixes a connection leak in the cluster gossip transport that made every replica's memory and goroutine count grow without bound, and builds the container images with cgo.

### Highlights
- **Gossip no longer leaks QUIC connections.** Every memberlist push-pull (every 30 seconds) dialled a new QUIC connection and left it open: keep-alives stopped it from ever idling out, so both ends kept it, with its goroutines and buffers, until the process restarted. After a day a replica held about 4,000 such connections and 13,000 goroutines, and its heap grew by about 6 MB an hour. Push-pull streams now use the connection already pooled for each peer, so a replica keeps one connection per peer in each direction.
- **Container images are built with cgo.** Since the first Armada release (v0.1.0) the Docker build disabled cgo, so Pebble kept its block cache on the Go heap instead of allocating it with C `malloc`. Images now build with cgo and run on `gcr.io/distroless/base-debian13`, which provides glibc. The linux/amd64 release binary was already built with cgo and is unchanged.

### Upgrade notes
- **Complete the rolling upgrade promptly.** An upgraded replica reuses one connection to each peer, and a v0.5.0 peer does not release the streams on it. After about 100 push-pulls from one replica to the same v0.5.0 peer (one to two hours in a three-replica cluster), push-pulls to that peer start timing out. A normal rolling upgrade takes minutes; do not leave a cluster partly upgraded.
- **The runtime image changed** from `distroless/static-debian13` to `distroless/base-debian13`. It still runs as the `nonroot` user and has no shell.
- **Expect memory to stay flat** instead of growing with uptime. Memory accumulated by the leak is released when the replica restarts with v0.5.1.

### Bug fixes

- QUIC connection leak ([#214](https://github.com/armadakv/armada/pull/214))
- build the Docker image with cgo ([#215](https://github.com/armadakv/armada/pull/215))

## v0.5.0 - 2026-12-03

### About this release

v0.5.0 adds the Watch API: an etcd-style stream of key changes that every replica serves, on leader and follower clusters alike. It also makes range scans with revision lower bounds skip data that cannot match, and fixes garbage collection keeping obsolete versions.

### Highlights
- **Watch API.** `regatta.v1.Watch/Watch` streams the PUT and DELETE events of a key or key range of one table. A watch starts after the current revision or replays history from a past revision, read back from the MVCC store. Revisions are the source leader sequence, the same on every node and cluster, so a client can resume a watch on any replica, including one in a follower cluster. When the requested revision is below the history floor, the watcher is canceled as compacted with the first available revision, and the client re-lists with Range and watches again. Watchers can filter out PUT or DELETE events and ask for progress notifications, previous key-values (best effort for replayed history) and fragmented responses. See [Watching Changes](user_guide/watch.md).
- **`arq watch`.** Watch a key, a prefix (`--prefix`), all keys (`--all`) or a range from a key (`--from-key`), optionally from a past revision (`--rev`).
- **Range scans with `min_mod_revision` or `min_create_revision` skip old data.** Two new block properties record the modification and creation revisions of the user keys in every SST block and table, and range scans with a revision lower bound skip blocks and tables whose keys are all older. Upper bounds are not pruned.
- **Garbage collection removes every obsolete version.** The GC sweep skipped blocks holding only versions above the GC horizon, so when a key's newer versions sat in another block than its older ones, it kept an old version it should have removed. The sweep now reads every block.
- **Range scans no longer copy every key.** A per-key copy that was never read made up most of the allocations of range-heavy workloads.

### Upgrade notes
- **Rolling upgrades are safe.** The protobuf changes only add the Watch service and its messages, and no server flag was removed. Replicas still running v0.4.0 answer Watch with `Unimplemented`, so point watch clients at upgraded replicas, or retry, until the rollout is complete.
- **New server flags** with these defaults: `--watch.max-response-size-bytes` (4 MiB), `--watch.max-watchers-per-stream` (1000), `--watch.stream-buffer-bytes` (16 MiB) and `--watch.progress-interval` (10m).
- **Revision pruning becomes effective as compaction rewrites SSTs.** SSTs written by earlier versions carry no revision properties and are read in full, which is safe but not faster. The old `armada.mvcc.seqno` block property is no longer written or read.
- **Expect a one-time drop in disk usage** on replicas whose GC kept obsolete versions: the first sweep after the upgrade removes them.

### Features

- add Watch API protobuf definitions ([#194](https://github.com/armadakv/armada/pull/194))
- deliver live watch events from the table state machine ([#195](https://github.com/armadakv/armada/pull/195))
- add watch progress, response fragments, limits and metrics ([#198](https://github.com/armadakv/armada/pull/198))
- add arq watch and document the Watch API ([#199](https://github.com/armadakv/armada/pull/199))

### Bug fixes

- do not skip blocks during the GC sweep, drop the seqno block property ([#208](https://github.com/armadakv/armada/pull/208))
- stop watch streams on shutdown and close two watcher registration races ([#211](https://github.com/armadakv/armada/pull/211))

### Performance

- improve iter memory allocations ([#207](https://github.com/armadakv/armada/pull/207))

### Documentation

- mark the Watch API as implemented ([#212](https://github.com/armadakv/armada/pull/212))

### Internal

- watch across leader and follower clusters ([#200](https://github.com/armadakv/armada/pull/200))

<details markdown="1">
<summary>Other commits (11)</summary>

Commits that are part of a merged PR but not named by its title, for example commits of stacked PRs.

- remove the unused GC block property filter ([d62b88e](https://github.com/armadakv/armada/commit/d62b88e8218bd6a5d6c2f7263e3851df2c44ff73))
- remove the MVCC seqno block property collector ([06f3197](https://github.com/armadakv/armada/commit/06f31972e0e9a9a0c91500b95ade54829c0660ef))
- prune range scans by min revision with user-key block properties ([cb35ce4](https://github.com/armadakv/armada/commit/cb35ce40147d4ed46407017b9ecd42b077e4300d))
- register the user-key block property collectors ([990406a](https://github.com/armadakv/armada/commit/990406a5f713d62722a97e2a561b3af4da1713ed))
- clarify the first available watch revision ([63aecaa](https://github.com/armadakv/armada/commit/63aecaac91b863e5d2e410e15f325f92daa4c165))
- bound the graceful stop of the gRPC server ([aaec9ee](https://github.com/armadakv/armada/commit/aaec9ee6d9f279fd89ed87e253d2f6b40368b4da))
- catch up watchers from the MVCC store ([f353928](https://github.com/armadakv/armada/commit/f3539289d98a445e4673ed24149f0343b363f90c))
- address review findings in watch catch-up ([f0ef39e](https://github.com/armadakv/armada/commit/f0ef39e081dee2e6c9b5e53bebd54ba5c263c370))
- track the watch history floor across snapshot replays ([e1b8d02](https://github.com/armadakv/armada/commit/e1b8d0211ae3c5d2856d6a108407fc543d862d7b))
- keep the history floor when watch commits overflow ([31d9e72](https://github.com/armadakv/armada/commit/31d9e72b1f020dc7fb5fea5a148569825824bd2a))
- keep watch responses within the size limit and cancel unbound oversized watchers ([b6597f2](https://github.com/armadakv/armada/commit/b6597f278233841adfa871e9ef5baa5396d37c7d))

</details>

## v0.4.0 - 2026-11-27

### About this release

v0.4.0 fixes two correctness bugs, in follower clusters and in restored tables, and removes the legacy in-cluster snapshot recovery type. It is the last release before the Watch API.

### Highlights
- **Follower clusters keep the leader's history and garbage-collect continuously.** Previously a GC command could overwrite the source index that replication resumes from, sending followers back to entries they had already applied and, when those were below the leader's GC horizon, into a full snapshot recovery they did not need. Followers also took the GC entry's own index as their horizon, swept nothing while running, and then removed nearly all history in one pass after a restart. GC now leaves the source index alone, carries the leader's horizon to followers in a new `gc_horizon` field, wakes the sweeper on followers, and never moves the horizon back.
- **Tables restored from a backup take new writes.** An operator restore loaded the backup's records with the revisions of the old shard, above the revisions the new shard gives later writes, so writes after a restore were accepted but never visible, and followers could not recover from the restored table. Restored records now get revisions of the new shard.
- **Only checkpoint snapshots between replicas.** The legacy `snapshot` recovery type and the `--raft.snapshot-recovery-type` flag are removed; replicas of a shard always exchange Pebble checkpoints.

### Upgrade notes
- **Remove `--raft.snapshot-recovery-type`** from the configuration before upgrading: a node started with it fails on the unknown flag. With Helm, use a chart version that no longer sets `raft.snapshotRecoveryType`. A cluster still running with `snapshot` must switch every node to `checkpoint` first, because a v0.4.0 node cannot recover from a legacy snapshot sent by an older peer.
- **Rolling upgrades are safe.** Older binaries ignore the new `gc_horizon` field and keep their previous GC behaviour until upgraded.
- **Expect a cleanup on follower clusters.** The first GC sweep after the upgrade removes the versions accumulated since the follower's last restart, so disk usage drops once and then stays at the leader's level.
- **Tables restored with an earlier version stay affected after the upgrade**: their restored records keep the old revisions, so writes to those keys remain invisible until the shard's log passes the backup's tip. To fix such a table, take a backup of it and restore that backup with v0.4.0. Writes made to restored keys since the earlier restore were never visible and are not recovered: the new backup holds the restored values for those keys.

### Breaking changes

- remove legacy snapshot recovery type ([#191](https://github.com/armadakv/armada/pull/191))

### Bug fixes

- stop GC from corrupting follower replication and GC state ([#202](https://github.com/armadakv/armada/pull/202))
- assign new revisions to records restored from a backup ([#203](https://github.com/armadakv/armada/pull/203))

### Refactoring

- remove legacy snapshot recovery type ([#191](https://github.com/armadakv/armada/pull/191))

### Documentation

- proposal of Watch API ([#193](https://github.com/armadakv/armada/pull/193))

### Internal

- bump dependencies ([#192](https://github.com/armadakv/armada/pull/192))

<details markdown="1">
<summary>Other commits (2)</summary>

Commits that are part of a merged PR but not named by its title, for example commits of stacked PRs.

- clarify the leader index bookkeeping in the apply context ([88affb5](https://github.com/armadakv/armada/commit/88affb5272b3a8d9862da3461544657f58dcf103))
- keep applying the terminal marker of a restored backup ([0c687ce](https://github.com/armadakv/armada/commit/0c687ce85e3df701ad1621dc56e02afc24dd453f))

</details>

## v0.3.2 - 2026-11-25

### About this release

v0.3.2 is a bugfix release that removes runaway memory and CPU use caused by MVCC garbage collection.

### Highlights
- GC sweeps no longer write a range tombstone for every unchanged key. Previously each sweep (every 10 minutes) added one tombstone per live key that had nothing to delete, and Pebble kept a delete-compaction hint in memory for each of them. On an affected leader this was over half of the in-use heap and over 60% of all allocations.
- Tombstones are now written only for keys that actually have older versions, so a sweep over unchanged data writes none.

### Upgrade notes
- Upgrade leaders and followers to v0.3.2. This change introduces no compatibility break.
- Tombstones written by earlier versions are not removed immediately; memory used for their compaction hints is released as compaction processes them.

### Bug fixes

- do not write GC tombstones for unchanged keys ([#189](https://github.com/armadakv/armada/pull/189))

## v0.3.1 - 2026-11-25

### About this release

v0.3.1 is a bugfix release for follower live-snapshot recovery.

### Highlights
- Followers in proxy mode can now complete full recovery when the leader has no shared store (`shared-store.backend=none`), instead of retrying indefinitely.
- Live snapshots no longer acquire download leases. Shared-store snapshot artifacts still require leases.

### Upgrade notes
- Upgrade affected v0.3.0 followers to v0.3.1 to receive this recovery fix. This change introduces no compatibility break.

### Bug fixes

- do not take a download lease for live snapshots ([#187](https://github.com/armadakv/armada/pull/187))

## v0.3.0 - 2026-11-24

### Highlights

- **Query keys by creation and modification revision.** `Range`, `IterateRange` and transaction ranges now accept inclusive `min_create_revision` / `max_create_revision` and `min_mod_revision` / `max_mod_revision` bounds, with zero meaning unbounded. Filters apply to the current live key and are evaluated before any value is read.
- **Revision targets in transaction comparisons.** `Compare` supports the `CREATE` and `MOD` targets with `create_revision` / `mod_revision` operands. Semantics follow etcd: a missing or deleted key compares as revision `0`, and a range matches only if every live key in it matches.
- **Durable, resumable follower recovery.** Recovery now survives restarts and power loss and resumes instead of starting over. Downloads continue from fsynced checkpoints and are verified by size and sha256. Leaders publish recoverable full and incremental snapshots to the shared store, and a completed recovery is no longer repeated after a restart.

### Features

- add durable learner-first table recovery ([#154](https://github.com/armadakv/armada/pull/154))
- publish and select recoverable snapshot artifacts ([#155](https://github.com/armadakv/armada/pull/155))
- resume follower recovery from durable downloads ([#156](https://github.com/armadakv/armada/pull/156))
- define key creation revision query contract ([#175](https://github.com/armadakv/armada/pull/175))
- expose creation revision filters in the KV API ([#177](https://github.com/armadakv/armada/pull/177))
- compare creation and modification revisions in transactions ([#180](https://github.com/armadakv/armada/pull/180))
- automated release notes ([#185](https://github.com/armadakv/armada/pull/185))

### Bug fixes

- raft correctness fixes ([#145](https://github.com/armadakv/armada/pull/145))
- fix some subtle replication issues ([#148](https://github.com/armadakv/armada/pull/148))
- improve lease handling of replication routines ([#149](https://github.com/armadakv/armada/pull/149))
- stabilize transport tests and table error codes ([#153](https://github.com/armadakv/armada/pull/153))
- acknowledge completed follower recovery durably ([#174](https://github.com/armadakv/armada/pull/174))
- harden snapshot and transaction validation ([#181](https://github.com/armadakv/armada/pull/181))
- improve CI and test stability ([#183](https://github.com/armadakv/armada/pull/183))
- README badges ([#184](https://github.com/armadakv/armada/pull/184))

### Internal

- add isolated recovery integration harness ([#157](https://github.com/armadakv/armada/pull/157))

<details markdown="1">
<summary>Other commits (12)</summary>

Commits that are part of a merged PR but not named by its title, for example commits of stacked PRs.

- snapshot correctness error fixes ([278601c](https://github.com/armadakv/armada/commit/278601cfb8fe92053a432a448194a2b4f4d284cd))
- decoupling and coalescing engine events ([9d34e52](https://github.com/armadakv/armada/commit/9d34e529cc306dab430681a7e2e18269e9f54159))
- striped locks for snapshots ([2cac8fe](https://github.com/armadakv/armada/commit/2cac8fe6a52d7b51f81293b40beb63e92d6286a8))
- bound max quic frame size ([937086e](https://github.com/armadakv/armada/commit/937086eb729b213f1a918c0a0036dfd86bc2779c))
- sort out backup stream compatibility ([d3bf9d0](https://github.com/armadakv/armada/commit/d3bf9d0f094b1befc76c6e04667e4d73ed948759))
- address recovery harness review feedback ([f4dc0d0](https://github.com/armadakv/armada/commit/f4dc0d09984878a937d31e0b9a507c1c6da861e3))
- document snapshot path validation for gosec ([3b0c8fc](https://github.com/armadakv/armada/commit/3b0c8fc6d71e25b54c8f55c44ba0e66a03106b83))
- persist and query MVCC key creation revisions ([08edf09](https://github.com/armadakv/armada/commit/08edf0940447bd0f5a8385a7110ea67e734670f2))
- support modification revision query filters ([62ca161](https://github.com/armadakv/armada/commit/62ca161134b920bfc10af91510eee8b14592333e))
- defense in-depth for malformed snapshots ([9d2ad44](https://github.com/armadakv/armada/commit/9d2ad44faf109920ba715d92d8e823226b459613))
- optimise fetching values ([195ced3](https://github.com/armadakv/armada/commit/195ced31197fa64a6f75419d01625148844b738a))
- improve txn compare perf ([6a3d801](https://github.com/armadakv/armada/commit/6a3d801d6fa18047bf18dbe5dbff4a63768efa5d))

</details>

<details markdown="1">
<summary>Dependency updates (5)</summary>

- **deps:** bump github/codeql-action from 4.37.4 to 4.37.9 ([#147](https://github.com/armadakv/armada/pull/147))
- **deps:** bump the gomod group with 5 updates ([#146](https://github.com/armadakv/armada/pull/146))
- **deps:** bump github.com/go-jose/go-jose/v4 from 4.1.4 to 4.1.6 ([#169](https://github.com/armadakv/armada/pull/169))
- **deps:** bump the gomod group across 1 directory with 21 updates ([#171](https://github.com/armadakv/armada/pull/171))
- **deps:** bump the gomod group with 5 updates ([#182](https://github.com/armadakv/armada/pull/182))

</details>

## Earlier releases

Releases `v0.1.0` to `v0.2.1` are documented on the
[GitHub Releases](https://github.com/armadakv/armada/releases) page.

## Regatta history (pre-Armada)

Armada continues the Regatta project. The entries below are kept as they were written and are not generated.
Their version numbers belong to Regatta, not to Armada.

## v0.5.2 (unreleased)

### Bugfixes
* Fix `regatta.v1.KV/IterateRange` without `range_end` returning 0 results.
---
## v0.5.1

### Improvements
* API server will now by default use fixed number of pre-created worker go routines for stream handling. The behaviour could be overridden by setting `api.stream-workers` config value.
* regatta.v1.KV/IterateRange now uses coroutine instead of full goroutine.

### Security
* API server max number of concurrent connections can be set by `api.max-concurrent-connections` config value.
* API server max number of concurrent streams can be set by `api.max-concurrent-streams` config value.

### Bugfixes
* Fix storage compaction metrics.
---
## v0.5.0

### Highlights
#### Follower to leader replication
* The write API (Put, DeleteRange, Txn) is now available on leader cluster nodes as well.
* The API provides read after write guarantee by relying on backpropagation from the leader.

#### Dynamic tables management
* Tables now could be managed dynamically during the runtime of the server using newly provided `regatta.v1.Tables` API.
* Tables API could be secured by an API token using `tables.token` configuration value.

### Security
* API port now supports mTLS
* API port mTLS can verify Hostname or CN in presented certificate.
* Follower to Leader mTLS can now verify Hostname or CN in presented certificate.

### Improvements
* Improve on API allocations when deserializing gRPC messages.
* Support `zstd` API compression.
* Removed obsolete table manager cache that could have caused hard to debug race conditions.
* Bump to Go 1.22.

### Deprecations
* `tables.names` and `tables.delete` configuration values were deprecated and will be removed in future releases.

### Bugfixes
* Proper authentication of `maintenance.v1.Backup/Restore` API endpoint.
* When table is deleted in the leader cluster the followers will gracefully handle the situation by deleting the table locally and stopping the replication.
* Fixed potential Engine deadlock when shutting down the server.
---
## v0.4.1

### Improvements
* Server now reports transient errors for requests that could be potentially retried as `codes.Unavailable`.

### Bugfixes
* Fixed the default timeout of `KV/IterateRange` operation.

---
## v0.4.0

### Breaking changes
* Remove maintenance server port, the API is now available on standard API port. It could still though be secured by a separate API token.
* Replaced `clusterID` with `shard_id` in metric label names.

### Features
* Added new `regatta.v1.KV/IterateRange` API.
* Added option to get the server configuration via the `regatta.v1.Cluster/Status` API.
* Added `memberlist.cluster-name` and `memberlist.node-name` options.
  * Both help identifying cluster and nodes in CLuster API responses.
  * Cluster name setting prevents accidental pairing of multiple clusters running in the same network. (with different cluster name setting)
* Added `api.advertise-address` option to split address advertised to clients from the listen address.
* Removed `maintenance.address` config option.
* Removed `maintenance.cert-filename` config option.
* Removed `maintenance.key-filename` config option.

### Bugfixes
* Fix `KV/DeleteRange` `Count` erroneously returning `1` if no key was deleted.
* Fix `KV/DeleteRange` `PrevKV` panicking when previous key did not exist.

---
## v0.3.2
A bugfix release, fixes critical issue in replication server TLS handling.

### Bugfixes
* Fix replication server TLS.

---
## v0.3.1
A bugfix release, with small improvements.

### Improvements
* Improve startup logging and failure reporting.

### Bugfixes
* Fix `rest.address` handling.
* Fix race-conditions in Raft events handling.

---
## v0.3.0
Release brings a brand-new Cluster API as well as ability to listen over plain or unix socket connection.

### Breaking changes
* Semantics of `api.address` `replication.address` and `maintenance.address` changed. The protocol is now mandatory could be one of `http|https|unix|unixs`.
* Removed `api.reflection-api` configuration.

### Features
* Armada could now serve its api on unix sockets.
* Support for serving over plain (non-TLS) gRPC added.
* Added `regatta.v1.Cluster` api.

### Improvements
* Improve `version` command output.
* Follower can connect to leader over plain connection or via unix socket.

### Bugfixes
* Fix cluster member node registration.

---
## v0.2.3
Release with profile guided optimization.

### Improvements
* Removal of few obsolete dependencies.
* Set toolchain in go.mod file.
* Enable profile guided optimizations.

---
## v0.2.2
Minor release with just updated dependencies.

---
## v0.2.1
Release focuses on stability and performance of the leader-follower replication.

### Breaking changes
* Leader `replication.logCacheSize` now defaults to 0.

### Features
* Add `replication.keepalive-time` config option for follower. Sets how often the keepalive should be sent.
* Add `replication.keepalive-timeout` config option for follower. Sets how long to wait for an ack of the keepalive message.

### Improvements
* Improve follower replication throughput and latency.
* Snapshot recovery type could be switched on a running cluster safely.
* Bump to Go 1.21.
* Keepalive for replication connection to tackle misbehaving LBs.

### Bugfixes
* Fix release image cosign.
* Fix off by one replication error.

---
## v0.2.0
Release is mostly focused on tidying up the docs and code base and on resource consumption improvements.
- New way of producing table snapshots is introduced that should lead to quicker and more efficient process of recovering shards in a Raft cluster.
- Experimental Tan logdb feature was promoted to a regular and made a default choice.
- Gossip based cluster registry was added, the necessary migration is handled automatically by the new version of the `armadakv/armada-helm` helm chart. If you want to know more refer to the documentation of `memberlist` flags.

### Breaking changes
* Removal of `--experimental.tanlogdb` flag.
* Addition of gossip based cluster registry.
* `regatta.v1.KV/Range` now returns empty response instead of `NOT_FOUND` error if result of the query is an empty range. Implements proposal #001.

### Features
* New `--raft.logdb` flag (defaults to Tan).
* Added `--memberlist.address`, `--memberlist.advertise-address` and  `--memberlist.members` flags to configure cluster registry.
* Added a raft cluster snapshot mode option `--raft.snapshot-recovery-type` which defaults to new `checkpoint` mode.
* Added a flag for configuring shared table cache size `--storage.table-cache-size` which defaults to `1024`.
* Added support for `gzip`, and `snappy` compression for API calls.

### Improvements
* Compressed Log replication messages to lower API bandwidth usage.
* Bump to Go 1.20.
* Pebble instances table cache is now shared.
* Single key lookups now utilise bloom filters optimizing the "key not present" case.
* Added compaction metrics of pebble instances.

### Bugfixes
* Removing kafka package leftovers.
* Improving logreader tests.
* Fixed raft header returned from non-leader cluster nodes.
* Fixed value of `Deleted` field of the `DeleteRange` response.
* Fixed potential DOS by limiting the storage iterator with max RPC size.

---
## v0.1.0

Initial Armada v0.1.0 Release

This release was made possible thanks to the contributions of @jizi @martinvizvary @jojand @mrackoa and @juldou :rocket::tada:

Special shout-out to @coufalja for his efforts!
