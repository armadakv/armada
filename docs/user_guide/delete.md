---
title: "Deleting Records"
description: "How to delete key-value records and ranges in ArmadaKV."
section: "user_guide"
order: 4
---

# Deleting Records

See [Delete Range Request API](../api.md#regatta-v1-DeleteRangeRequest) and [Delete Range Response API](../api.md#regatta-v1-DeleteRangeResponse)
for the complete gRPC API documentation for deleting records in Armada.

Delete Range API serves for deleting records in Armada, offering exact key-value pair deletion,
deleting pairs with shared prefix, and range deletion.

## Delete single key

To delete a single key-value pair in a table, set the fields `key` and `table`.

<!-- tabs -->
```bash title="arq"
arq -t armada-test delete 1626783802
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "1626783802" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/DeleteRange
```
```go title="Go"
resp, err := table.Delete(ctx, "1626783802")
```
```java title="Java"
DeleteResponse resp = kv.delete(table, fromUtf8String("1626783802"));
```
<!-- /tabs -->

## Delete keys by prefix

To delete key-value pairs with a shared prefix, supply the `key` and `range_end` fields, where `key` is the prefix
and `range_end = key + 1`. For example, to delete all key-value pairs prefixed with the timestamp `1626783802`,
set `key` to `1626783802` and `range_end` to `1626783803`.

<!-- tabs -->
```bash title="arq"
arq -t armada-test delete --prefix 1626783802
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "1626783802" | base64)\",
    \"range_end\": \"$(echo -n "1626783803" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/DeleteRange
```
```go title="Go"
resp, err := table.Delete(ctx, "1626783802", client.WithPrefix())
```
```java title="Java"
DeleteResponse resp = kv.delete(table, fromUtf8String("1626783802"),
        DeleteOption.builder().isPrefix(true).build());
```
<!-- /tabs -->

## Delete keys range

To delete key-value pairs in a given range, supply the `key` and `range_end` fields. All pairs whose keys belong to the
right-open interval `[key, range_end)` will be deleted.

<!-- tabs -->
```bash title="arq"
arq -t armada-test delete key_1 key_20
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "key_1" | base64)\",
    \"range_end\": \"$(echo -n "key_20" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/DeleteRange
```
```go title="Go"
resp, err := table.Delete(ctx, "key_1", client.WithRange("key_20"))
```
```java title="Java"
DeleteResponse resp = kv.delete(table, fromUtf8String("key_1"),
        DeleteOption.builder().withRange(fromUtf8String("key_20")).build());
```
<!-- /tabs -->

`range_end` set to `\0` deletes every key-value pair with a key greater than or equal to the provided `key`.

<!-- tabs -->
```bash title="arq"
arq -t armada-test delete --from-key key_1
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "key_1" | base64)\",
    \"range_end\": \"$(echo -n "\0" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/DeleteRange
```
```go title="Go"
resp, err := table.Delete(ctx, "key_1", client.WithFromKey())
```
```java title="Java"
ByteSequence nul = ByteSequence.from(new byte[] {0});
DeleteResponse resp = kv.delete(table, fromUtf8String("key_1"),
        DeleteOption.builder().withRange(nul).build());
```
<!-- /tabs -->

`key` set to `\0` deletes every key-value pair with a key smaller than the provided `range_end`. With `arq`, use `--to-key`.

<!-- tabs -->
```bash title="arq"
arq -t armada-test delete --to-key key_1
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "\0" | base64)\",
    \"range_end\": \"$(echo -n "key_1" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/DeleteRange
```
```go title="Go"
resp, err := table.Delete(ctx, "\x00", client.WithRange("key_1"))
```
```java title="Java"
ByteSequence nul = ByteSequence.from(new byte[] {0});
DeleteResponse resp = kv.delete(table, nul,
        DeleteOption.builder().withRange(fromUtf8String("key_1")).build());
```
<!-- /tabs -->

## Delete all keys

When `key` and `range_end` are both set to `\0`, then all key-value pairs are deleted.

<!-- tabs -->
```bash title="arq"
arq -t armada-test delete --all
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "\0" | base64)\",
    \"range_end\": \"$(echo -n "\0" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/DeleteRange
```
```go title="Go"
resp, err := table.Delete(ctx, "", client.WithFromKey())
```
```java title="Java"
ByteSequence nul = ByteSequence.from(new byte[] {0});
DeleteResponse resp = kv.delete(table, nul, DeleteOption.builder().withRange(nul).build());
```
<!-- /tabs -->

Additionally, the field `prev_kv` set to `true` can be supplied.
Armada then responds with the deleted key-value pairs, if any exists.

<!-- tabs -->
```bash title="arq"
arq -t armada-test delete --all --prev-kv
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "\0" | base64)\",
    \"range_end\": \"$(echo -n "\0" | base64)\",
    \"prev_kv\": true}" \
    127.0.0.1:8443 regatta.v1.KV/DeleteRange
```
```go title="Go"
resp, err := table.Delete(ctx, "", client.WithFromKey(), client.WithPrevKV())
if err != nil {
    return err
}
for _, kv := range resp.PrevKvs {
    fmt.Printf("deleted %s = %s\n", kv.Key, kv.Value)
}
```
```java title="Java"
ByteSequence nul = ByteSequence.from(new byte[] {0});
DeleteResponse resp = kv.delete(table, nul,
        DeleteOption.builder().withRange(nul).withPrevKV(true).build());
for (KeyValue pair : resp.prevKv()) {
    System.out.println("deleted " + pair.key() + " = " + pair.value());
}
```
<!-- /tabs -->
