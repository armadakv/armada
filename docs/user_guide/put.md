---
title: "Updating Records"
description: "How to insert and update key-value records in ArmadaKV using the Put API."
section: "user_guide"
order: 3
---

# Updating Records

See [Put Request API](../api.md#regatta-v1-PutRequest) and [Put Response API](../api.md#regatta-v1-PutResponse)
for the complete gRPC API documentation for inserting and updating records from Armada.

Put API serves for inserting and modifying records in Armada.

To insert a record into a table, a `key`, a `value`, and a `table` fields must be set.

<!-- tabs -->
```bash title="arq"
arq -t armada-test put key_1 value
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "key_1" | base64)\",
    \"value\": \"$(echo -n "value" | base64)\"}" \
    127.0.0.1:8443 regatta.v1.KV/Put
```
```go title="Go"
resp, err := table.Put(ctx, "key_1", "value")
if err != nil {
    return err
}
fmt.Println(resp.Header.Revision)
```
```java title="Java"
PutResponse resp = kv.put(table, fromUtf8String("key_1"), fromUtf8String("value"));
System.out.println(resp.header().getRevision());
```
<!-- /tabs -->

Expected response:

```json
{
  "header": {
    "shardId": "10001",
    "replicaId": "1",
    "revision": "3",
    "raftTerm": "2",
    "raftLeaderId": "1"
  }
}
```

Additionally, the field `prev_kv` set to `true` can be supplied. Armada then responds with
the previous key-value pair upserted with the request, if any exists.

<!-- tabs -->
```bash title="arq"
arq -t armada-test put --prev-kv key_1 value
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"key\": \"$(echo -n "key_1" | base64)\",
    \"value\": \"$(echo -n "value" | base64)\",
    \"prev_kv\": true}" \
    127.0.0.1:8443 regatta.v1.KV/Put
```
```go title="Go"
resp, err := table.Put(ctx, "key_1", "value", client.WithPrevKV())
if err != nil {
    return err
}
if resp.PrevKv != nil {
    fmt.Printf("previous value: %s\n", resp.PrevKv.Value)
}
```
```java title="Java"
PutResponse resp = kv.put(table, fromUtf8String("key_1"), fromUtf8String("value"),
        PutOption.builder().withPrevKV().build());
if (resp.prev() != null) {
    System.out.println("previous value: " + resp.prev().value());
}
```
<!-- /tabs -->

Expected response if the record with key `key_1` previously existed
and `prev_kv` was set to true:

```json
{
  "header": {
    "shardId": "10001",
    "replicaId": "1",
    "revision": "4",
    "raftTerm": "2",
    "raftLeaderId": "1"
  },
  "prevKv": {
    "key": "a2V5XzE=",
    "value": "dmFsdWU="
  }
}
```
