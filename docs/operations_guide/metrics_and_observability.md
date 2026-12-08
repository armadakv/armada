---
title: "Metrics and Observability"
description: "How to monitor ArmadaKV with Prometheus metrics and observe cluster health."
section: "operations_guide"
order: 4
---

## Metrics

Armada exposes metrics for Prometheus, available via the `/metrics` endpoint in the REST API (default port 8079).
Armada's own metrics use the `armada_` prefix; Go runtime (`go_*`, `process_*`) and gRPC (`grpc_*`) statistics use
their standard names. The metric families are:

* `armada_applied_index` and `armada_table_storage_*` — per table (`shard_id`, `table`): the applied Raft index and
  storage engine statistics such as block and table cache hits and misses, disk usage, read and write amplification,
  and compaction progress.
* `armada_replication_index` (`role`, `table`) and `armada_replication_leased` (`table`) — replication progress on
  follower clusters.
* `armada_watch_*` — Watch API activity: events sent, catch-ups, and stream queue overflows.
* `armada_storage_*_disk_bytes` — disk usage of the table, Raft, and WAL directories.
* `armada_raftnode_*` (`shardid`, `replicaid`) — Raft state per shard replica: leader presence, term, elections, and
  rejected or dropped messages.
* `armada_transport_*` — Raft transport connections and messages.
* `armada_memberlist_*` — cluster membership gossip.

For example:

* `armada_raftnode_has_leader{shardid="10001",replicaid="1"}` — `1` when the shard `10001` replica `1` sees a Raft leader.
* `armada_table_storage_cache_hits{shard_id="10001",table="armada-test",type="block"}` — block cache hits of the
  table `armada-test`.
* `armada_replication_index{role="follower",table="armada-test"}` — the leader index a follower cluster has replicated.
* `grpc_server_handled_total{grpc_code="OK",grpc_method="Range",grpc_service="regatta.v1.KV",grpc_type="unary"}` —
  total number of served `Range` requests.

The gRPC service names still use the legacy `regatta` naming; metric names before v0.5.2 used the `regatta_` prefix
(and `raftnode_` and `transport_` without a prefix).

## Alerts

Prometheus alerting rules can be found in the
[Helm Chart](https://github.com/armadakv/charts/blob/9c97f260955a3608ee24c97db27840d254e60300/charts/armada/values.yaml#L447) (`prometheusRules`).

## Debugging

Armada also exposes the `/debug` endpoint in the REST API for runtime profiling via
[pprof](https://github.com/google/pprof).
