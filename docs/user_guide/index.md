---
title: "User Guide"
subtitle: "Interacting with ArmadaKV via gRPC"
description: "Learn how to read, write, and delete data in ArmadaKV using the gRPC API."
section: "user_guide"
section_label: "User Guide"
section_order: 2
order: 1
---

# User Guide

The examples in this guide show every operation four ways: with the [`arq`](../operations_guide/cli/arq.md)
CLI, with [gRPCurl](https://github.com/fullstorydev/grpcurl) against the raw gRPC API, and with the
[Go and Java clients](../ecosystem.md). They work against a single Armada leader cluster with one
instance running locally as described in [Quickstart](../quickstart), with the table `armada-test` created.

See [API documentation](../api.md#regatta-proto) for the complete user-facing gRPC API reference.

## Connecting

The Quickstart server listens on `127.0.0.1:8443` without TLS. The examples in this guide assume the
connection set up below.

<!-- tabs -->
```bash title="arq"
# arq connects to http://127.0.0.1:8443 by default; pass the table with -t on every command.
arq -t armada-test get key_1
```
```bash title="grpcurl"
# Keys, values, and table names are bytes, so they are passed base64-encoded.
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "key_1" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/Range
```
```go title="Go"
// go get github.com/armadakv/client/go
import client "github.com/armadakv/client/go"

c, err := client.New(client.WithEndpoints("127.0.0.1:8443"))
if err != nil {
    return err
}
defer c.Close()

ctx := context.Background()
table := c.Table("armada-test")
```
```java title="Java"
// io.armadakv:armada-java-core
import io.armadakv.core.Client;
import io.armadakv.core.KV;
import io.armadakv.core.api.ByteSequence;
import io.grpc.netty.shaded.io.grpc.netty.NegotiationType;

import static io.armadakv.core.api.ByteSequence.fromUtf8String;

try (Client client = Client.builder()
        .target("http://127.0.0.1:8443")
        .negotiationType(NegotiationType.PLAINTEXT)
        .build()) {
    KV kv = client.getKVClient();
    ByteSequence table = fromUtf8String("armada-test");
}
```
<!-- /tabs -->

Against a server with TLS enabled (`--api.cert-filename` and `--api.key-filename`), use an `https`
address and trust the server's CA. The variants below skip verification, which is only suitable for a
local server with a self-signed certificate.

<!-- tabs -->
```bash title="arq"
arq --address https://127.0.0.1:8443 --insecure-skip-verify -t armada-test get key_1
# or trust the CA: arq --address https://127.0.0.1:8443 --ca ca.crt -t armada-test get key_1
```
```bash title="grpcurl"
grpcurl -insecure "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "key_1" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/Range
```
```go title="Go"
c, err := client.New(
    client.WithEndpoints("127.0.0.1:8443"),
    client.WithSecureConfig(&client.SecureConfig{InsecureSkipVerify: true}),
)
```
```java title="Java"
import nl.altindag.ssl.SSLFactory;

Client client = Client.builder()
        .target("https://127.0.0.1:8443")
        .negotiationType(NegotiationType.TLS)
        .sslFactory(SSLFactory.builder().withTrustingAllCertificatesWithoutValidation().build())
        .build();
```
<!-- /tabs -->

In the client examples, keys and values are UTF-8 strings: Go accepts strings directly, and Java wraps them
with `fromUtf8String`. Reads from the clients are linearizable by default; `arq` reads are serializable unless
you pass `--linearizable`.

## Topics

* [Retrieving Records](get.md) — single-key lookup, prefix search, range scans, and the streaming `IterateRange` API
* [Updating Records](put.md) — inserting and updating key-value pairs
* [Deleting Records](delete.md) — deleting single keys, prefix ranges, and bulk deletes
* [Transactions](transactions.md) — atomic if/then/else operations with compare predicates
* [Watching Changes](watch.md) — streaming changes of keys, replaying history, and resuming watches
