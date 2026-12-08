---
title: "Watching Changes"
description: "How to stream changes of keys in ArmadaKV with the Watch API."
section: "user_guide"
order: 6
---

# Watching Changes

See [Watch Request API](../api.md#watchrequest) and [Watch Response API](../api.md#watchresponse)
for the complete gRPC API documentation of the Watch API.

The Watch API streams the changes of a key or key range of one table. Each change is an
event: a `PUT` carries the new value, a `DELETE` the deleted key. Every event carries the
key's `create_revision` and the `mod_revision` of the change.

`Watch` is a bidirectional stream. The client sends requests to create and cancel watchers,
and the server sends the events of every watcher on the stream. Responses carry the
`watch_id` of their watcher.

## Ordering and revisions

* Events arrive in revision order, and all events of one revision arrive before any event
  of a later revision.
* There is at most one event per key per revision. A transaction that changes a key twice
  produces one event with the final state.
* Revisions are sparse: not every revision produces an event.
* Revisions are the same on every node and cluster. A watch is served by the node it was
  created on and is never forwarded, so a client that loses its connection can resume on any
  node, including one in a follower cluster, from the revision after the last one it received
  completely. With `fragment`, a revision is complete only once the part without `fragment`
  arrives; see [Large revisions](#large-revisions).

## Watch a key

<!-- tabs -->
```bash title="arq"
arq -t armada-test watch key_1
```
```bash title="grpcurl"
grpcurl -plaintext -d @ 127.0.0.1:8443 regatta.v1.Watch/Watch <<EOF
{"create_request": {
    "table": "$(echo -n "armada-test" | base64)",
    "key": "$(echo -n "key_1" | base64)"}}
EOF
```
```go title="Go"
for resp, err := range table.Watch(ctx, "key_1") {
    if err != nil {
        return err
    }
    for _, ev := range resp.Events {
        fmt.Printf("%s %s = %s (revision %d)\n", ev.Type, ev.Kv.Key, ev.Kv.Value, ev.Kv.ModRevision)
    }
}
```
```java title="Java"
try (var watcher = client.getWatchClient().watch(table, fromUtf8String("key_1"))) {
    while (watcher.hasNext()) {
        for (WatchEvent event : watcher.next().events()) {
            System.out.println(event.type() + " " + event.kv().key() + " = " + event.kv().value()
                    + " (revision " + event.kv().modRevision() + ")");
        }
    }
}
```
<!-- /tabs -->

The first response has `created` set and carries the `watch_id`. Further responses carry
events until the stream is closed or the watcher is canceled. The Go client yields only the
responses with events (and progress notifications); the Java watcher blocks in `hasNext()` until
the next response arrives, and `close()` cancels the watch.

## Watch a range or prefix

`key` and `range_end` select keys the same way as in [Range](get.md): the right-open
interval `[key, range_end)`, `range_end = key + 1` for a prefix, and `range_end` set to `\0`
for every key greater than or equal to `key`.

<!-- tabs -->
```bash title="arq"
arq -t armada-test watch --prefix 1626783802
arq -t armada-test watch --all
```
```bash title="grpcurl"
grpcurl -plaintext -d @ 127.0.0.1:8443 regatta.v1.Watch/Watch <<EOF
{"create_request": {
    "table": "$(echo -n "armada-test" | base64)",
    "key": "$(echo -n "1626783802" | base64)",
    "range_end": "$(echo -n "1626783803" | base64)"}}
EOF
```
```go title="Go"
// Consume these like the watch on a single key above.
prefix := table.Watch(ctx, "1626783802", client.WithPrefix())

// Every key in the table.
all := table.Watch(ctx, "", client.WithFromKey())
```
```java title="Java"
// Consume these like the watcher on a single key above, and close them when done.
var watch = client.getWatchClient();
var prefix = watch.watch(table, fromUtf8String("1626783802"), WatchOption.builder().isPrefix(true).build());

// Every key in the table; the key is ignored.
var all = watch.watch(table, fromUtf8String(""), WatchOption.builder().isAll(true).build());
```
<!-- /tabs -->

## Replay from a revision

Set `start_revision` to receive the history from that revision on, followed by live
events. Without it, only the changes made after the watcher was created are sent.

<!-- tabs -->
```bash title="arq"
arq -t armada-test watch --rev 100 key_1
```
```bash title="grpcurl"
grpcurl -plaintext -d @ 127.0.0.1:8443 regatta.v1.Watch/Watch <<EOF
{"create_request": {
    "table": "$(echo -n "armada-test" | base64)",
    "key": "$(echo -n "key_1" | base64)",
    "start_revision": 100}}
EOF
```
```go title="Go"
for resp, err := range table.Watch(ctx, "key_1", client.WithRev(100)) {
    if err != nil {
        return err
    }
    for _, ev := range resp.Events {
        fmt.Printf("%s %s = %s (revision %d)\n", ev.Type, ev.Kv.Key, ev.Kv.Value, ev.Kv.ModRevision)
    }
}
```
```java title="Java"
try (var watcher = client.getWatchClient().watch(table, fromUtf8String("key_1"),
        WatchOption.builder().withStartRevision(100).build())) {
    while (watcher.hasNext()) {
        for (WatchEvent event : watcher.next().events()) {
            System.out.println(event.type() + " " + event.kv().key() + " = " + event.kv().value()
                    + " (revision " + event.kv().modRevision() + ")");
        }
    }
}
```
<!-- /tabs -->

History is available from the revision after the table's history floor, which follows the
compaction of the Raft log. When a cross-cluster recovery rebuilds a table from a snapshot,
the floor moves to the snapshot's revision, because a snapshot holds only the latest version
of each key. A watcher that needs a revision at or below the floor is canceled with
`compact_revision` set to the first available revision, the floor + 1. The client should read the current
state with Range and start a new watch from a recent revision.

The clients report this as an error that carries the first available revision:

<!-- tabs -->
```go title="Go"
for resp, err := range table.Watch(ctx, "key_1", client.WithRev(100)) {
    var compacted *client.CompactedError
    if errors.As(err, &compacted) {
        // History before compacted.CompactRevision is gone: re-read with Get, then watch again.
        return resync(ctx, compacted.CompactRevision)
    }
    if err != nil {
        return err
    }
    process(resp.Events)
}
```
```java title="Java"
try (var watcher = client.getWatchClient().watch(table, fromUtf8String("key_1"),
        WatchOption.builder().withStartRevision(100).build())) {
    while (watcher.hasNext()) {
        process(watcher.next().events());
    }
} catch (CompactedException e) {
    // History before e.getCompactRevision() is gone: re-read with get, then watch again.
    resync(e.getCompactRevision());
}
```
<!-- /tabs -->

## Previous values

Set `prev_kv` to receive the previous key-value pair with each event. It is unset for a
`PUT` that creates a key, which has no previous value. Otherwise it is always present for
live events. For replayed history it is best-effort: it is left out when garbage collection
has already removed the previous version.

## Filters

`filters` drops events before they are sent: `NOPUT` drops `PUT` events and `NODELETE`
drops `DELETE` events.

## Progress

A response without events that has neither `created` nor `canceled` set is a progress
notification: the watcher has received every event up to `header.revision`, so a client can
resume from `header.revision + 1`. A `created` response is not: a watcher replaying history
has not received it yet.

* Set `progress_notify` on a watcher to get a notification periodically while it receives
  no events. The interval is configured with `--watch.progress-interval`.
* Send a `progress_request` to get one notification per watcher on the stream as soon as
  each has caught up.

## Large revisions

Responses are kept below `--watch.max-response-size-bytes`, splitting between revisions.
A single revision that is larger can only be sent in parts: set `fragment` on the watcher,
and the server marks every part but the last with `fragment`. Without it, the watcher is
canceled when such a revision occurs.

## Cancellation

The server cancels a watcher, setting `canceled` and `cancel_reason`, when:

* the client sends a `cancel_request`;
* the table is deleted, recreated, or replaced by a recovery;
* a recovery rewrites the table's history, in which case `compact_revision` is set;
* the node stops serving the table.

A slow client does not silently lose events: while it falls behind, its watchers read the
missed events back from the store, and continue live once they catch up. If the history it
needs is compacted first, the watcher is canceled with `compact_revision` set, and the client
should re-read the state with Range and start a new watch.

## Access

Watching a table needs the same access as reading it with Range. Each watcher watches
one table; a client that needs several tables creates one watcher per table, on the same
stream if it likes.
