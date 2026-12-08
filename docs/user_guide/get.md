---
title: "Retrieving Records"
description: "How to perform exact lookups, prefix searches, and range queries in ArmadaKV."
section: "user_guide"
order: 2
---

# Retrieving Records

See [Range Request API](../api.md#regatta-v1-RangeRequest) and [Range Response API](../api.md#regatta-v1-RangeResponse)
for the complete gRPC API documentation for retrieving records from Armada.

Range API serves for the retrieval of data, offering exact key-value pair lookups,
prefix searches, and range searches.

## Exact key-value pair lookup

To query a single key-value pair, just set the `table` and `key` fields in the payload.

<!-- tabs -->
```bash title="arq"
arq -t armada-test get key_1
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "key_1" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/Range
```
```go title="Go"
resp, err := table.Get(ctx, "key_1")
if err != nil {
    return err
}
for _, kv := range resp.Kvs {
    fmt.Printf("%s = %s\n", kv.Key, kv.Value)
}
```
```java title="Java"
GetResponse resp = kv.get(table, fromUtf8String("key_1"));
for (KeyValue pair : resp.kvs()) {
    System.out.println(pair.key() + " = " + pair.value());
}
```
<!-- /tabs -->

## Prefix search

To query key-value pairs with a shared prefix, supply the `key` and `range_end` fields,
where `key` is the prefix and `range_end = key + 1`.
For example, to find all key-value pairs prefixed with the timestamp `1626783802`,
set `key` to `1626783802` and `range_end` to `1626783803`.

<!-- tabs -->
```bash title="arq"
arq -t armada-test get --prefix 1626783802
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "1626783802" | base64)\",
    \"range_end\": \"$(echo -n "1626783803" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/Range
```
```go title="Go"
resp, err := table.Get(ctx, "1626783802", client.WithPrefix())
```
```java title="Java"
GetResponse resp = kv.get(table, fromUtf8String("1626783802"),
        GetOption.builder().isPrefix(true).build());
```
<!-- /tabs -->

## Range search

To query key-value pairs in a given range, supply the `key` and `range_end` fields.
All pairs whose keys belong to the right-open interval `[key, range_end)` will be returned.

> **Note:** `Range` collects the entire result set in a single response. It has a default maximum
> response size of 4 MB. For tables or ranges larger than that, use `IterateRange` instead —
> it is a server-streaming RPC that pages the results back in chunks, making it suitable for
> arbitrarily large datasets.

If table is smaller than 4MB in size:

<!-- tabs -->
```bash title="arq"
arq -t armada-test get key_1 key_20
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "key_1" | base64)\",
    \"range_end\": \"$(echo -n "key_20" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/Range
```
```go title="Go"
resp, err := table.Get(ctx, "key_1", client.WithRange("key_20"))
```
```java title="Java"
GetResponse resp = kv.get(table, fromUtf8String("key_1"),
        GetOption.builder().withRange(fromUtf8String("key_20")).build());
```
<!-- /tabs -->

For the larger tables use a streaming method:

<!-- tabs -->
```bash title="arq"
arq -t armada-test get --stream key_1 key_20
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "key_1" | base64)\",
    \"range_end\": \"$(echo -n "key_20" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/IterateRange
```
```go title="Go"
it, err := table.Iterate(ctx, "key_1", client.WithRange("key_20"))
if err != nil {
    return err
}
for page, err := range it {
    if err != nil {
        return err
    }
    for _, kv := range page.Kvs {
        fmt.Printf("%s = %s\n", kv.Key, kv.Value)
    }
}
```
```java title="Java"
try (Stream<GetResponse> pages = kv.iterate(table, fromUtf8String("key_1"),
        GetOption.builder().withRange(fromUtf8String("key_20")).build())) {
    pages.flatMap(page -> page.kvs().stream())
            .forEach(pair -> System.out.println(pair.key() + " = " + pair.value()));
}
```
<!-- /tabs -->

`range_end` set to `\0` lists every key-value pair with a key greater than or equal to the provided `key`.

If table is smaller than 4MB in size:

<!-- tabs -->
```bash title="arq"
arq -t armada-test get --from-key key_1
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "key_1" | base64)\",
    \"range_end\": \"$(echo -n "\0" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/Range
```
```go title="Go"
resp, err := table.Get(ctx, "key_1", client.WithFromKey())
```
```java title="Java"
ByteSequence nul = ByteSequence.from(new byte[] {0});
GetResponse resp = kv.get(table, fromUtf8String("key_1"),
        GetOption.builder().withRange(nul).build());
```
<!-- /tabs -->

For the larger tables use a streaming method:

<!-- tabs -->
```bash title="arq"
arq -t armada-test get --stream --from-key key_1
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "key_1" | base64)\",
    \"range_end\": \"$(echo -n "\0" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/IterateRange
```
```go title="Go"
it, err := table.Iterate(ctx, "key_1", client.WithFromKey())
if err != nil {
    return err
}
for page, err := range it {
    if err != nil {
        return err
    }
    for _, kv := range page.Kvs {
        fmt.Printf("%s = %s\n", kv.Key, kv.Value)
    }
}
```
```java title="Java"
ByteSequence nul = ByteSequence.from(new byte[] {0});
try (Stream<GetResponse> pages = kv.iterate(table, fromUtf8String("key_1"),
        GetOption.builder().withRange(nul).build())) {
    pages.flatMap(page -> page.kvs().stream())
            .forEach(pair -> System.out.println(pair.key() + " = " + pair.value()));
}
```
<!-- /tabs -->

`key` set to `\0` lists every key-value pair with a key smaller than the provided `range_end`. With `arq`, use `--to-key`.

If table is smaller than 4MB in size:

<!-- tabs -->
```bash title="arq"
arq -t armada-test get --to-key key_1
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "\0" | base64)\",
    \"range_end\": \"$(echo -n "key_1" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/Range
```
```go title="Go"
resp, err := table.Get(ctx, "\x00", client.WithRange("key_1"))
```
```java title="Java"
ByteSequence nul = ByteSequence.from(new byte[] {0});
GetResponse resp = kv.get(table, nul,
        GetOption.builder().withRange(fromUtf8String("key_1")).build());
```
<!-- /tabs -->

For the larger tables use a streaming method:

<!-- tabs -->
```bash title="arq"
arq -t armada-test get --stream --to-key key_1
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "\0" | base64)\",
    \"range_end\": \"$(echo -n "key_1" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/IterateRange
```
```go title="Go"
it, err := table.Iterate(ctx, "\x00", client.WithRange("key_1"))
if err != nil {
    return err
}
for page, err := range it {
    if err != nil {
        return err
    }
    for _, kv := range page.Kvs {
        fmt.Printf("%s = %s\n", kv.Key, kv.Value)
    }
}
```
```java title="Java"
ByteSequence nul = ByteSequence.from(new byte[] {0});
try (Stream<GetResponse> pages = kv.iterate(table, nul,
        GetOption.builder().withRange(fromUtf8String("key_1")).build())) {
    pages.flatMap(page -> page.kvs().stream())
            .forEach(pair -> System.out.println(pair.key() + " = " + pair.value()));
}
```
<!-- /tabs -->

## List all key-value pairs

When `key` and `range_end` are both set to `\0`, then all key-value pairs are returned.

If table is smaller than 4MB in size:

<!-- tabs -->
```bash title="arq"
arq -t armada-test get --all
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "\0" | base64)\",
    \"range_end\": \"$(echo -n "\0" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/Range
```
```go title="Go"
resp, err := table.Get(ctx, "", client.WithFromKey())
```
```java title="Java"
ByteSequence nul = ByteSequence.from(new byte[] {0});
GetResponse resp = kv.get(table, nul, GetOption.builder().withRange(nul).build());
```
<!-- /tabs -->

For the larger tables use a streaming method:

<!-- tabs -->
```bash title="arq"
arq -t armada-test get --stream --all
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "\0" | base64)\",
    \"range_end\": \"$(echo -n "\0" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/IterateRange
```
```go title="Go"
it, err := table.Iterate(ctx, "", client.WithFromKey())
if err != nil {
    return err
}
for page, err := range it {
    if err != nil {
        return err
    }
    for _, kv := range page.Kvs {
        fmt.Printf("%s = %s\n", kv.Key, kv.Value)
    }
}
```
```java title="Java"
ByteSequence nul = ByteSequence.from(new byte[] {0});
try (Stream<GetResponse> pages = kv.iterate(table, nul, GetOption.builder().withRange(nul).build())) {
    pages.flatMap(page -> page.kvs().stream())
            .forEach(pair -> System.out.println(pair.key() + " = " + pair.value()));
}
```
<!-- /tabs -->

## Get keys only

List keys in the range `[key, range_end)` with the `keys_only` option.

<!-- tabs -->
```bash title="arq"
arq -t armada-test get --keys-only key_1 key_20
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "key_1" | base64)\",
    \"range_end\": \"$(echo -n "key_20" | base64)\",
    \"keys_only\": true}" \
    127.0.0.1:8443 regatta.v1.KV/Range
```
```go title="Go"
resp, err := table.Get(ctx, "key_1", client.WithRange("key_20"), client.WithKeysOnly())
```
```java title="Java"
GetResponse resp = kv.get(table, fromUtf8String("key_1"),
        GetOption.builder().withRange(fromUtf8String("key_20")).withKeysOnly(true).build());
```
<!-- /tabs -->

## Get key count only

Get only the number of keys in the range `[key, range_end)` with the `count_only` option.
This can also be used without the `range_end` field to test the existence of `key`.

<!-- tabs -->
```bash title="arq"
arq -t armada-test get --count-only key_1 key_20
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "key_1" | base64)\",
    \"range_end\": \"$(echo -n "key_20" | base64)\",
    \"count_only\": true}" \
    127.0.0.1:8443 regatta.v1.KV/Range
```
```go title="Go"
resp, err := table.Get(ctx, "key_1", client.WithRange("key_20"), client.WithCountOnly())
fmt.Println(resp.Count)
```
```java title="Java"
GetResponse resp = kv.get(table, fromUtf8String("key_1"),
        GetOption.builder().withRange(fromUtf8String("key_20")).withCountOnly(true).build());
System.out.println(resp.count());
```
<!-- /tabs -->

## Filter by creation revision

Use `min_create_revision` and `max_create_revision` to filter the current live
incarnation of each key by its inclusive creation-revision bounds. A value of
`0` leaves that bound unbounded. Updates keep the incarnation's creation
revision; deleting and recreating a key assigns a new one. The response
includes both `create_revision` and `mod_revision`, including for key-only and
previous-key responses. Creation filters also apply to transaction Range
operations.

<!-- tabs -->
```bash title="arq"
arq -t armada-test get --min-create-rev 100 --max-create-rev 200 --keys-only key_1 key_20
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "key_1" | base64)\",
    \"range_end\": \"$(echo -n "key_20" | base64)\",
    \"min_create_revision\": 100,
    \"max_create_revision\": 200,
    \"keys_only\": true}" \
    127.0.0.1:8443 regatta.v1.KV/Range
```
```go title="Go"
resp, err := table.Get(ctx, "key_1", client.WithRange("key_20"),
    client.WithMinCreateRev(100), client.WithMaxCreateRev(200), client.WithKeysOnly())
```
```java title="Java"
GetResponse resp = kv.get(table, fromUtf8String("key_1"), GetOption.builder()
        .withRange(fromUtf8String("key_20"))
        .withMinCreateRevision(100).withMaxCreateRevision(200)
        .withKeysOnly(true)
        .build());
```
<!-- /tabs -->

## Filter by modification revision

Use `min_mod_revision` and `max_mod_revision` to select live keys whose latest
modification revision is within the inclusive bounds. `0` means unbounded;
negative bounds or a nonzero minimum greater than a nonzero maximum are invalid.
These filters work with exact lookups, ranges, `IterateRange`, and transaction
Range operations. They can be combined with creation-revision filters; all
specified bounds must match.

Filtering happens before counting, limiting, or returning values. Deleted keys
are excluded, and rejecting a key's latest version does not return an older
version. This is not a historical read or a change feed: deletions and intermediate
updates are not returned.

For example, find current keys last modified between revisions 100 and 200:

<!-- tabs -->
```bash title="arq"
arq -t armada-test get --min-mod-rev 100 --max-mod-rev 200 key_1 key_20
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "key_1" | base64)\",
    \"range_end\": \"$(echo -n "key_20" | base64)\",
    \"min_mod_revision\": 100,
    \"max_mod_revision\": 200}" \
    127.0.0.1:8443 regatta.v1.KV/Range
```
```go title="Go"
resp, err := table.Get(ctx, "key_1", client.WithRange("key_20"),
    client.WithMinModRev(100), client.WithMaxModRev(200))
```
```java title="Java"
GetResponse resp = kv.get(table, fromUtf8String("key_1"), GetOption.builder()
        .withRange(fromUtf8String("key_20"))
        .withMinModRevision(100).withMaxModRevision(200)
        .build());
```
<!-- /tabs -->
