---
title: "Backups"
description: "How to create and restore ArmadaKV backups using the Maintenance gRPC API and built-in CLI commands."
section: "operations_guide"
order: 3
---

# Backups

Armada supports creating backups and restoring from them through the [Maintenance gRPC API](../api.md#maintenanceproto)
and the [`arctl`](cli/arctl.md) `backup` and `restore` commands.


> **Important:**
Backing up and restoring can be done only in a leader cluster.

To interact with Armada's Maintenance API, use the `arctl` binary, which can be
downloaded from the [Releases GitHub page](https://github.com/armadakv/armada/releases)
or use the [Docker Image](https://github.com/armadakv/armada/pkgs/container/armada).

## Create backup

To create backups, Maintenance API must be enabled during Armada startup.
With the Helm chart, set `maintenance.enabled: true` (see the [Maintenance API settings](https://github.com/armadakv/charts/blob/9c97f260955a3608ee24c97db27840d254e60300/charts/armada/values.yaml#L282));
otherwise see the [CLI documentation](cli/armada.md#leader) for reference.

Additionally, a *token* must be provided during Armada startup which
is then provided to the `arctl backup` command:

```bash
arctl backup \
      --address=https://127.0.0.1:8443 \
      --token=$(BACKUP_TOKEN) \
      --ca=ca.crt \
      --dir=/backup \
      --json=true
```

The command then creates binary file for each table and a human-readable JSON manifest
from Armada leader cluster running on `127.0.0.1:8443`.

### Periodically backing up to S3 Bucket

The [`armada-backup` Helm chart](https://github.com/armadakv/charts/tree/master/charts/armada-backup) runs a CronJob
that periodically creates a backup and pushes it to an S3 bucket. It is published in the same
`https://armadakv.github.io/charts` repository as `armada/armada-backup`:

```bash
helm install armada-backup armada/armada-backup \
  --set source.address=armada-api:8443 \
  --set source.token.secretKind=ref \
  --set source.token.value=armada-maintenance-token \
  --set source.ca.secretKind=ref \
  --set source.ca.value=armada-api-cert \
  --set sink.bucket=s3://my-bucket/armada
```

The leader must run with `maintenance.enabled: true`; the job reads its token from the `armada-maintenance-token`
secret and uploads each backup to `<sink.bucket>/<yy-mm-dd-HH-MM>/`. The job needs S3 credentials: annotate the
ServiceAccount the chart creates with `serviceAccount.annotations` (e.g. `eks.amazonaws.com/role-arn` for IRSA), or
use an existing one with `serviceAccount.create: false` and `serviceAccount.name` (chart 0.1.2 and later).

### Shared-Store Snapshot Exporter

Armada includes a shared-store snapshot exporter that can continuously or periodically push snapshots to an object store (e.g., S3). This capability, along with HTTP live fallback, provides a resilient and resumable path for snapshot queries and recovery without overloading the leader cluster's local disks or RPC network during large restores.

### Incremental Snapshots

In addition to full cluster backups, Armada supports **Incremental Snapshots**. This allows taking backups of only the differences (deltas) since the last full snapshot, significantly reducing backup sizes and the network footprint required to transfer them.

## Restore from backup

> **Warning:**
Restoring from backups is a destructive operation and should be used only as a part of a break-glass procedure.

To restore from backups, Maintenance API must be enabled during Armada startup and a *token* and a directory
containing binary backups and the JSON manifest must be provided to the `arctl restore` command.
All tables present in the manifest are then restored.

```bash
arctl restore \
      --address=https://127.0.0.1:8443 \
      --token=$(BACKUP_TOKEN) \
      --ca=ca.crt \
      --dir=./backup \
      --json=true
```

This command overwrites all the tables specified in the `backup` directory in an Armada leader cluster
running on `127.0.0.1:8443`.

## Resetting a follower cluster

Data in the follower cluster can also be wiped completely, forcing the follower to reload all the data directly from
the leader. See the [Reset method in the Maintenance gRPC API documentation](../api.md#service-maintenance) for more information.
