---
title: "Deploying to Kubernetes"
description: "How to deploy ArmadaKV leader and follower clusters to Kubernetes using the official Helm Chart."
section: "operations_guide"
order: 2
---

# Deploying Armada to Kubernetes

Armada is deployed with the official [Armada Helm Chart](https://github.com/armadakv/charts), from the
`https://armadakv.github.io/charts` repository.

The gRPC APIs use TLS. For each API the chart can generate a self-signed certificate at install time
(`tls.mode: auto`, the default, not suitable for production), request one from cert-manager
(`tls.mode: certificate` with an `issuerRef`), take a certificate and key from the values (`tls.mode: plaintext`),
or use a secret you create (`tls.mode: none`). Follower clusters must trust the certificate of the leader's
Replication API. See the [API](https://github.com/armadakv/charts/blob/9c97f260955a3608ee24c97db27840d254e60300/charts/armada/values.yaml#L134), [Replication](https://github.com/armadakv/charts/blob/9c97f260955a3608ee24c97db27840d254e60300/charts/armada/values.yaml#L210), and
[Maintenance API](https://github.com/armadakv/charts/blob/9c97f260955a3608ee24c97db27840d254e60300/charts/armada/values.yaml#L282) settings of the chart, and the [`armada leader`](cli/armada.md#leader) and
[`armada follower`](cli/armada.md#follower) commands for reference.

## Deploying Armada leader cluster

To deploy Armada leader cluster, let's specify the following values:

```yaml
# values-leader.yaml

# Create Armada leader cluster with 3 instances.
mode: leader
replicas: 3

replication:
  server:
    # Serve the Replication gRPC API for the follower clusters to connect to.
    enabled: true
    externalDomain: "leader.armada.example.com"
    port: 8444

# Serve the Tables API, to create tables with arctl.
tables:
  enabled: true
```

Then run the following commands in the core cluster where the Armada leader cluster should reside:

```bash
helm repo add armada https://armadakv.github.io/charts
helm repo update
helm install armada-leader armada/armada -f values-leader.yaml
```

This will create an Armada leader cluster with 3 instances with Replication API for the follower clusters
exposed on `leader.armada.example.com:8444`. Create tables with
[`arctl tables create`](tables.md#create-a-table); follower clusters replicate them automatically.

## Connecting follower cluster

Armada follower cluster can be dynamically added to replicate data from the leader cluster without any
intervention done in the leader cluster. Just make sure the leader's Replication gRPC API
is reachable from the edge clusters where the Armada follower clusters will be deployed.

To deploy Armada follower cluster and connect it to the leader cluster, let's specify the following values:

```yaml
# values-follower.yaml
# Values for the Armada follower cluster.

# Create Armada follower cluster with 3 instances.
mode: follower
replicas: 3

replication:
  # Specify the address of the Armada leader cluster to asynchronously replicate data from.
  leaderAddress: "leader.armada.example.com:8444"
```

Then run the following commands in all the edge clusters where the Armada follower clusters should reside:

```bash
helm repo add armada https://armadakv.github.io/charts
helm repo update
helm install armada-follower armada/armada -f values-follower.yaml
```

This will create an Armada follower cluster with 3 instances asynchronously replicating data
from the Armada leader cluster `leader.armada.example.com:8444`. Once the Armada follower cluster is up
and running, it will immediately pull the data from the leader cluster without any manual intervention needed.

The Maintenance API (backup and restore) is disabled by default; enable it with `maintenance.enabled: true`.

> **Important:**
Armada currently supports only static cluster members, therefore the number
of members cannot be changed once the cluster is running. To change the number of members in a cluster
when creating the cluster, see the
[Helm Chart](https://github.com/armadakv/charts/blob/9c97f260955a3608ee24c97db27840d254e60300/charts/armada/values.yaml#L23).
