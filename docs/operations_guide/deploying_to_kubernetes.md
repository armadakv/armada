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
Replication API, see [Replication TLS](#replication-tls). See the [API](https://github.com/armadakv/charts/blob/9c97f260955a3608ee24c97db27840d254e60300/charts/armada/values.yaml#L134), [Replication](https://github.com/armadakv/charts/blob/9c97f260955a3608ee24c97db27840d254e60300/charts/armada/values.yaml#L210), and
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
  tls:
    # Get the replication certificate from cert-manager; see "Replication TLS" below.
    mode: certificate
    issuerRef:
      kind: ClusterIssuer
      name: armada-replication-ca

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
  tls:
    # Same issuer as the leader, so the follower trusts the leader's certificate.
    mode: certificate
    issuerRef:
      kind: ClusterIssuer
      name: armada-replication-ca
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

The Maintenance API is disabled by default; enable it with `maintenance.enabled: true`. On a leader cluster it
serves [backup and restore](backups.md); on a follower cluster it only serves the reset of tables, and backups are
taken from the leader.

## Replication TLS

Follower clusters connect to the leader's Replication API over TLS and verify its certificate, so the leader and
every follower must use certificates issued by the same CA, and the leader's certificate must cover its
`replication.server.externalDomain`. The default `replication.tls.mode: auto` does not meet either: each
installation generates its own CA, and the certificate only names the in-cluster service. Use it only when the
leader and followers run in one Kubernetes cluster for testing.

With [cert-manager](https://cert-manager.io), create in every cluster a CA `ClusterIssuer` backed by the same CA
certificate and key (the secret must be in cert-manager's namespace), and set `replication.tls.mode: certificate`
with that issuer, as in the values above. The chart then requests a certificate that covers the `externalDomain`,
and each cluster trusts the shared CA:

```yaml
apiVersion: cert-manager.io/v1
kind: ClusterIssuer
metadata:
  name: armada-replication-ca
spec:
  ca:
    # A secret with tls.crt and tls.key of the shared CA, the same in every cluster.
    secretName: armada-replication-ca
```

Without cert-manager, set `replication.tls.mode: plaintext` and supply `replication.tls.ca` (the shared CA) with a
`cert` and `key` in each cluster; the leader's certificate must include the `externalDomain`. Or use
`replication.tls.mode: none` and create the `armada-replication-cert` secret (`ca.crt`, `tls.crt`, `tls.key`)
yourself (`<nameOverride>-replication-cert` when `nameOverride` is set).

> **Important:**
Armada currently supports only static cluster members, therefore the number
of members cannot be changed once the cluster is running. To change the number of members in a cluster
when creating the cluster, see the
[Helm Chart](https://github.com/armadakv/charts/blob/9c97f260955a3608ee24c97db27840d254e60300/charts/armada/values.yaml#L23).
