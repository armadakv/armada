---
title: "Ecosystem"
description: "Libraries, SDKs, and community projects built around ArmadaKV."
section: "overview"
order: 5
---

# Ecosystem
Here you can find libraries, projects and SDKs related to the Armada project.

The `regatta` names that remain, such as the `regatta.v1` gRPC package, are a legacy of Armada's origins as a
fork of the Regatta project. See [Regatta and Armada](regatta.md) for the full story.

## CLIs
Armada ships two official client CLIs:

* [`arctl`](operations_guide/cli/arctl.md) for control-plane maintenance and administration workflows such as backup, restore, and table management.
* [`arq`](operations_guide/cli/arq.md) for querying and modifying key-value data.

Install them with the install script, see [Installation](operations_guide/cli/index.md#installation).

Community tools include:

* [regatta-client](https://github.com/Tantalor93/regatta-client) — unofficial CLI for querying and manipulating the Armada store.

## UI consoles
* [console](https://github.com/armadakv/console) — official web UI for querying, monitoring, and administration of an Armada cluster.
  Deploy it with the `armada/armada-console` Helm chart, see [Deploying to Kubernetes](operations_guide/deploying_to_kubernetes.md#deploying-the-console).

## Client libraries
The official client libraries live in the [armadakv/client](https://github.com/armadakv/client) monorepo. The Go and
JVM SDKs are released together under one version and tested against Armada release images by a shared conformance suite.

* [Go](https://github.com/armadakv/client/tree/main/go) — `github.com/armadakv/client/go`, with optional plugins for
  Prometheus metrics, OpenTelemetry tracing, and zap or logrus logging
  (`github.com/armadakv/client/go/plugin/{arprom,arotel,arzap,arlogrus}`).
* [Java / JVM](https://github.com/armadakv/client/tree/main/java) — published to Maven Central under `io.armadakv`:
  `armada-java-core` (client), `armada-java-spring-data` (Spring Data KeyValue integration), `armada-java-test`
  (JUnit and Testcontainers helpers), and `armada-java-grpc` (generated stubs).

The [User Guide](user_guide/index.md) shows every operation with both clients, next to `arq` and grpcurl.
