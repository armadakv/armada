---
title: "Metrics and Observability"
description: "How to monitor ArmadaKV with Prometheus metrics and observe cluster health."
section: "operations_guide"
order: 4
---

## Metrics

Armada exposes metrics for Prometheus, available via the `/metrics` endpoint in the REST API (default port 8079).
Go runtime statistics, gRPC statistics, and [Dragonboat](https://github.com/lni/dragonboat) statistics,
which is the underlying framework used for Raft clusters, are exposed. Some exposed metrics:

* `dragonboat_raftnode_has_leader{shardid="1000",replicaid="1"}` --
  Raft leader for the table with shard ID `1000` is instance `1`.
* `grpc_server_handled_total{grpc_code="OK",grpc_method="Range",grpc_service="regatta.v1.KV",grpc_type="unary"}` --
  total number of served `Range` requests.
* `regatta_table_storage_cache_hits{clusterID="10001",table="armada-test",type="block"}` --
  Armada table storage block cache hits
* `regatta_table_storage_cache_misses{clusterID="10001",table="armada-test",type="block"}` --
  Armada table storage block cache misses
* `regatta_table_storage_read_amp{clusterID="10001",table="armada-test"}` -- Armada table storage read amplification
* `regatta_table_storage_disk_usage_bytes{clusterID="10001",table="armada-test"}` -- Disk usage metrics added for the improved GC algorithm.
* `regatta_table_storage_range_scan_bytes{clusterID="10001",table="armada-test"}` -- Incremental range-scan response size tracking.

The gRPC service names and many metric prefixes still use the legacy `regatta` naming.

## Alerts

Prometheus alerting rules can be found in the
[Helm Chart](https://github.com/armadakv/charts/blob/9c97f260955a3608ee24c97db27840d254e60300/charts/armada/values.yaml#L447) (`prometheusRules`).

## Debugging

Armada also exposes the `/debug` endpoint in the REST API for runtime profiling via
[pprof](https://github.com/google/pprof).
