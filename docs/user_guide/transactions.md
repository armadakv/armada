---
title: "Transactions"
description: "How to use compare-and-swap and multi-key atomic operations in ArmadaKV."
section: "user_guide"
order: 5
---

# Transactions

See [Txn Request API](../api.md#regatta-v1-TxnRequest) and [Txn Response API](../api.md#regatta-v1-TxnResponse)
for the complete gRPC API documentation for retrieving records from Armada.

An Armada transaction is an atomic *if/then/else* construct over the key-value store.
It provides a primitive grouping of requests whose execution is guarded,
**supporting the protection of data from concurrent modification**.

Transactions consist of two parts - `RequestOp` operations and `Compare`
predicates. Conditional execution of transactions is
also supported.

To gain a better understanding of how to use the transaction API, see [examples](#examples).

## Retrieving or Modifying Data With Transactions

Transactions can be invoked by sending `TxnRequest` message via the
[`Txn` remote procedure call](../api.md#regatta-v1-KV), `regatta.v1.KV/Txn`, which returns `TxnResponse` message.

`TxnRequest` consists of `Compare` predicates, `RequestOp` operations to be executed
depending on the evaluation of the predicates, and the name of a table in which the transaction
will be executed.

`TxnResponse` consists of a `ResponseHeader`, `ResponseOp` responses, and a `succeeded`
field denoting whether the `Compare` predicates evaluated to true
(i.e. `TxnResponse.succeeded == true`) or not.

`RequestOp` messages are the basic building blocks of transactions.
These are the operations used to retrieve data from the data store or to
modify it. A `RequestOp` is one of `Range`, `Put`, or `DeleteRange` messages.
They can be guarded with predicates, as described in
[the next section](#conditional-execution).
More detailed description and their features of the individual operations can be
found in the [API documentation](../api.md#requestop).

`RequestOp` messages are used in the `success` and `failure` repeated fields in
the `Txn` messages. This is the "execution body" of the if/then/else construct of
conditional execution described [below](#conditional-execution). If a conditional
execution of transactions is not desired, supplement the `RequestOp` operations
only in the `success` field and leave the rest empty.

`ResponseOp` messages are the results of the operations in a given transaction.
A `ResponseOp` is one of `Range`, `Put`, or `DeleteRange` messages, depending on the
type of the corresponding `RequestOp` operation provided in the transaction.
An *n*-th `ResponseOp` message maps to an *n*-th `RequestOp` message in the transaction.
See the [API documentation](../api.md#mvcc-v1-ResponseOp) for more details.

## Conditional Execution

Operations in transactions can be executed conditionally, after supplying a list of
predicates representing a logical conjunction of terms to be evaluated on the data
in Armada. This is the repeated `compare` field in the `Txn` protobuf message.
Depending on the result of the conjunction of the terms, either `success`
or `failure` operations are executed. If all of the `compare` terms evaluate
to true, then the `success` operations are executed. Otherwise, `failure`
operations are executed.

**The predicates and the operations themselves form a single, non-divisible transaction.**

This is the current Protobuf definition of the `Compare` message
(see the [API documentation of `Compare`](../api.md#mvcc-v1-Compare)),
representing a single term in a given conjunction:

```protobuf
message Compare {
  enum CompareResult {
    EQUAL = 0;
    GREATER = 1;
    LESS = 2;
    NOT_EQUAL = 3;
  }
  enum CompareTarget {
    VALUE = 0;
    CREATE = 2;
    MOD = 3;
  }
  
  // result is logical comparison operation for this comparison.
  CompareResult result = 1;
  // target is the key-value field to inspect for the comparison.
  CompareTarget target = 2;
  // key is the subject key for the comparison operation.
  bytes key = 3;
  oneof target_union {
    // value is the value of the given key, in bytes.
    bytes value = 4;
    int64 create_revision = 5;
    int64 mod_revision = 6;
  }

  // range_end compares the given target to all keys in the range [key, range_end).
  // See RangeRequest for more details on key ranges.
  bytes range_end = 64;
}
```

* `CompareResult` - logical operation to be performed on the `CompareTarget`.
    It must be one of `EQUAL`, `GREATER`, `LESS`, or `NOT_EQUAL`. Testing for existence of a
    given key is described in [Testing Existence of Key](#testing-existence-of-key) and testing
    for existence of a key within range is described in
    [Testing Existence of Key Within Range](#testing-existence-of-key-within-range).
* `CompareTarget` - field to compare: `VALUE`, `CREATE` (creation revision), or
   `MOD` (modification revision). Use the matching `value`, `create_revision`, or
   `mod_revision` operand.

### Comparing Revisions

`CREATE` and `MOD` support `EQUAL`, `NOT_EQUAL`, `LESS`, and `GREATER`, with the
stored revision on the left-hand side, as in etcd. An omitted revision operand
defaults to `0`. Revision operands are signed integers, not range-filter bounds.

Comparisons inspect the latest live version of each key. A missing or deleted
key has creation and modification revision `0`. A range comparison must hold
for every live key in `[key, range_end)`; if the range has no live keys, the
revision comparison is evaluated once against `0`. Deleted and older versions
are never compared. `VALUE` comparisons on missing keys or empty ranges fail.

Use `CREATE EQUAL 0` to insert only if a key is absent, `CREATE GREATER 0` to
test existence, or `MOD EQUAL <revision from a previous read>` for optimistic
compare-and-swap. Updates preserve `CREATE`, while deleting and recreating a key
changes it. Both revision targets use source leader revisions on followers.

For example, replace a value only if it has not changed since revision `42`:

<!-- tabs -->
```bash title="arq"
arq -t armada-test txn <<'EOF'
cmp
mod("key_1") = 42
then
put key_1 updated
EOF
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"compare\": [{
      \"key\": \"$(echo -n "key_1" | base64)\",
      \"target\": \"MOD\",
      \"result\": \"EQUAL\",
      \"mod_revision\": 42
    }],
    \"success\": [{
      \"request_put\": {
        \"key\": \"$(echo -n "key_1" | base64)\",
        \"value\": \"$(echo -n "updated" | base64)\"
      }
    }]
}" 127.0.0.1:8443 regatta.v1.KV/Txn
```
```go title="Go"
resp, err := table.Txn(ctx).
    If(client.Compare(client.ModRevision("key_1"), "=", 42)).
    Then(client.OpPut("key_1", "updated")).
    Commit()
```
```java title="Java"
TxnResponse resp = kv.txn(table)
        .If(new Cmp(fromUtf8String("key_1"), Cmp.Op.EQUAL, CmpTarget.modRevision(42)))
        .Then(Op.put(fromUtf8String("key_1"), fromUtf8String("updated"), PutOption.DEFAULT))
        .commit();
```
<!-- /tabs -->

Armada retains its existing key-only existence predicates below. The revision
comparison semantics match etcd, but Armada's protobuf numeric tags are not
etcd wire-compatible. Upgrade all replicas before using the new targets.

### Testing Existence of Key

A predicate testing for the existence of a given key can also be created.
To do so, supply only the `key` in the `Compare` message. An example of a such
predicate can be found [here](#predicate-testing-existence-of-key).

### Testing Existence of Key Within Range

To test the existence of some keys within a given range, supply only the
`key` and `range_end` in the `Compare` message. An example of a such predicate
can be found [here](#predicate-testing-existence-of-key-within-range).
Note that the predicate evaluates to false if and only if no key exists
in the provided range. Also, `key` and `range_end` form a right-open interval `[key, range_end)`.

## Examples

Transactions are executed via the `regatta.v1.KV/Txn` remote procedure call.
The examples show every transaction with [`arq txn`](../operations_guide/cli/arq.md), which reads it from a
text description, as the gRPC request with grpcurl, and with the Go and Java clients.

### Transaction With No Predicates

Suppose we wish to atomically insert multiple records into table `armada-test`,
and list them back. We could achieve this by defining multiple `PUT` operations,
one for each record, and a `RANGE` operation, listing the inserted records,
all in the `success` branch.

<!-- tabs -->
```bash title="arq"
arq -t armada-test txn <<'EOF'
cmp
then
put brba:walter white
put brba:jessie pinkman
put brba:hank schrader
get --count-only brba: brbb:
EOF
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"success\": [{
      \"request_put\": {
        \"key\": \"$(echo -n "brba:walter" | base64)\",
        \"value\": \"$(echo -n "white" | base64)\"
      }
    }, {
      \"request_put\": {
        \"key\": \"$(echo -n "brba:jessie" | base64)\",
        \"value\": \"$(echo -n "pinkman" | base64)\"
      }
    }, {
      \"request_put\": {
        \"key\": \"$(echo -n "brba:hank" | base64)\",
        \"value\": \"$(echo -n "schrader" | base64)\"
      }
    }, {
      \"request_range\": {
        \"key\": \"$(echo -n "brba:" | base64)\",
        \"range_end\": \"$(echo -n "brbb:" | base64)\",
        \"count_only\": \"true\"
      }
    }]
}" 127.0.0.1:8443 regatta.v1.KV/Txn
```
```go title="Go"
resp, err := table.Txn(ctx).
    Then(
        client.OpPut("brba:walter", "white"),
        client.OpPut("brba:jessie", "pinkman"),
        client.OpPut("brba:hank", "schrader"),
        client.OpGet("brba:", client.WithRange("brbb:"), client.WithCountOnly()),
    ).
    Commit()
if err != nil {
    return err
}
fmt.Println(resp.Responses[3].Get().Count)
```
```java title="Java"
TxnResponse resp = kv.txn(table)
        .Then(
                Op.put(fromUtf8String("brba:walter"), fromUtf8String("white"), PutOption.DEFAULT),
                Op.put(fromUtf8String("brba:jessie"), fromUtf8String("pinkman"), PutOption.DEFAULT),
                Op.put(fromUtf8String("brba:hank"), fromUtf8String("schrader"), PutOption.DEFAULT),
                Op.get(fromUtf8String("brba:"), GetOption.builder()
                        .withRange(fromUtf8String("brbb:")).withCountOnly(true).build()))
        .commit();
System.out.println(resp.responses().get(3).getResponseRange().getCount());
```
<!-- /tabs -->

This would be the expected response:

```json
{
  "header": {
    "shardId": "10001",
    "replicaId": "1",
    "revision": "8",
    "raftTerm": "2",
    "raftLeaderId": "1"
  },
  "succeeded": true,
  "responses": [
    {
      "responsePut": {

      }
    },
    {
      "responsePut": {

      }
    },
    {
      "responsePut": {

      }
    },
    {
      "responseRange": {
        "count": "3"
      }
    }
  ]
}
```

### Transaction With Predicates

The following transaction checks whether there's a key-value pair
`john:doe` in table `armada-test`. If such a key-value pair
exists, a new record `jane:doe` is upserted in a compare-swap fashion,
as defined in the `success` branch. We also wish to retrieve the previous
key-value of the newly upserted record, as stated in `success[0].request_put.prev_kv = true`.
Mind the upper case `EQUAL` and `VALUE` special values for `compare[0].result` and
`compare[0].target`, respectively. The two records are then listed.

<!-- tabs -->
```bash title="arq"
arq -t armada-test txn <<'EOF'
cmp
value("john") = "doe"
then
put --prev-kv jane doe
get jane
get john
EOF
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"compare\": [{
      \"result\": \"EQUAL\",
      \"target\": \"VALUE\",
      \"key\": \"$(echo -n "john" | base64)\",
      \"value\": \"$(echo -n "doe" | base64)\"
    }],
    \"success\": [{
      \"request_put\": {
        \"key\": \"$(echo -n "jane" | base64)\",
        \"value\": \"$(echo -n "doe" | base64)\",
        \"prev_kv\": \"true\"
      }
    }, {
      \"request_range\": {
        \"key\": \"$(echo -n "jane" | base64)\"
      }
    }, {
      \"request_range\": {
        \"key\": \"$(echo -n "john" | base64)\"
      }
    }]
}" 127.0.0.1:8443 regatta.v1.KV/Txn
```
```go title="Go"
resp, err := table.Txn(ctx).
    If(client.Compare(client.Value("john"), "=", "doe")).
    Then(
        client.OpPut("jane", "doe", client.WithPrevKV()),
        client.OpGet("jane"),
        client.OpGet("john"),
    ).
    Commit()
if err != nil {
    return err
}
fmt.Println(resp.Succeeded)
```
```java title="Java"
TxnResponse resp = kv.txn(table)
        .If(new Cmp(fromUtf8String("john"), Cmp.Op.EQUAL, CmpTarget.value(fromUtf8String("doe"))))
        .Then(
                Op.put(fromUtf8String("jane"), fromUtf8String("doe"), PutOption.builder().withPrevKV().build()),
                Op.get(fromUtf8String("jane"), GetOption.DEFAULT),
                Op.get(fromUtf8String("john"), GetOption.DEFAULT))
        .commit();
System.out.println(resp.succeeded());
```
<!-- /tabs -->

This would be one of the possible responses if the record `john:doe` existed when the transaction was issued:

```json
{
  "header": {
    "shardId": "10001",
    "replicaId": "1",
    "revision": "12",
    "raftTerm": "2",
    "raftLeaderId": "1"
  },
  "succeeded": true,
  "responses": [
    {
      "responsePut": {

      }
    },
    {
      "responseRange": {
        "kvs": [
          {
            "key": "amFuZQ==",
            "value": "ZG9l"
          }
        ],
        "count": "1"
      }
    },
    {
      "responseRange": {
        "kvs": [
          {
            "key": "am9obg==",
            "value": "ZG9l"
          }
        ],
        "count": "1"
      }
    }
  ]
}
```

Response if the record `john:doe` did not exist:

```json
{
  "header": {
    "shardId": "10001",
    "replicaId": "1",
    "revision": "11",
    "raftTerm": "2",
    "raftLeaderId": "1"
  }
}
```

Additional operations can be provided in the `failure` branch,
which will execute when any of the predicates in `compare` evaluate
to false. Let's extend the previous example by inserting a different
record if the record `john:doe` is not found.

<!-- tabs -->
```bash title="arq"
arq -t armada-test txn <<'EOF'
cmp
value("john") = "doe"
then
put --prev-kv jane doe
get jane
get john
else
put foo bar
EOF
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"compare\": [{
      \"result\": \"EQUAL\",
      \"target\": \"VALUE\",
      \"key\": \"$(echo -n "john" | base64)\",
      \"value\": \"$(echo -n "doe" | base64)\"
    }],
    \"success\": [{
      \"request_put\": {
        \"key\": \"$(echo -n "jane" | base64)\",
        \"value\": \"$(echo -n "doe" | base64)\",
        \"prev_kv\": \"true\"
      }
    }, {
      \"request_range\": {
        \"key\": \"$(echo -n "jane" | base64)\"
      }
    }, {
      \"request_range\": {
        \"key\": \"$(echo -n "john" | base64)\"
      }
    }],
    \"failure\": [{
      \"request_put\": {
        \"key\": \"$(echo -n "foo" | base64)\",
        \"value\": \"$(echo -n "bar" | base64)\"
      }
    }]
}" 127.0.0.1:8443 regatta.v1.KV/Txn
```
```go title="Go"
resp, err := table.Txn(ctx).
    If(client.Compare(client.Value("john"), "=", "doe")).
    Then(
        client.OpPut("jane", "doe", client.WithPrevKV()),
        client.OpGet("jane"),
        client.OpGet("john"),
    ).
    Else(client.OpPut("foo", "bar")).
    Commit()
```
```java title="Java"
TxnResponse resp = kv.txn(table)
        .If(new Cmp(fromUtf8String("john"), Cmp.Op.EQUAL, CmpTarget.value(fromUtf8String("doe"))))
        .Then(
                Op.put(fromUtf8String("jane"), fromUtf8String("doe"), PutOption.builder().withPrevKV().build()),
                Op.get(fromUtf8String("jane"), GetOption.DEFAULT),
                Op.get(fromUtf8String("john"), GetOption.DEFAULT))
        .Else(Op.put(fromUtf8String("foo"), fromUtf8String("bar"), PutOption.DEFAULT))
        .commit();
```
<!-- /tabs -->

Before executing this transaction, delete the `john:doe`
record in the database to enforce execution of the `failure` branch.
This would then be the expected response:

```json
{
  "header": {
    "shardId": "10001",
    "replicaId": "1",
    "revision": "14",
    "raftTerm": "2",
    "raftLeaderId": "1"
  },
  "responses": [
    {
      "responsePut": {

      }
    }
  ]
}
```

### Predicate Testing Existence of Key

The following predicate evaluates to true if a key-value pair with the key
`john` exists. If so, the success operations are then executed.

<!-- tabs -->
```bash title="arq"
arq -t armada-test txn <<'EOF'
cmp
exists("john")
then
put jane doe
EOF
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"compare\": [{
      \"key\": \"$(echo -n "john" | base64)\"
    }],
    \"success\": [{
      \"request_put\": {
        \"key\": \"$(echo -n "jane" | base64)\",
        \"value\": \"$(echo -n "doe" | base64)\"
      }
    }]
}" 127.0.0.1:8443 regatta.v1.KV/Txn
```
```go title="Go"
// A value comparison without a value tests that the key exists.
resp, err := table.Txn(ctx).
    If(client.Value("john")).
    Then(client.OpPut("jane", "doe")).
    Commit()
```
```java title="Java"
TxnResponse resp = kv.txn(table)
        .If(Cmp.exists(fromUtf8String("john")))
        .Then(Op.put(fromUtf8String("jane"), fromUtf8String("doe"), PutOption.DEFAULT))
        .commit();
```
<!-- /tabs -->

Suppose a key-value pair with the key `john` exists,
this would be the expected response:

```json
{
  "header": {
    "shardId": "10001",
    "replicaId": "1",
    "revision": "17",
    "raftTerm": "2",
    "raftLeaderId": "1"
  },
  "succeeded": true,
  "responses": [
    {
      "responsePut": {

      }
    }
  ]
}
```

Otherwise, such response would be returned:

```json
{
  "header": {
    "shardId": "10001",
    "replicaId": "1",
    "raftTerm": "2",
    "raftLeaderId": "1"
  }
}
```

### Predicate Testing Existence of Key Within Range

To test if there is any key-value pair between the keys `jack`
and `john`, excluding the key-value pair with the key `john`,
we supply `jack` and `john` as the `key` and `range_end` in
the predicate. If such pair exists, a count of such key-value
pairs is retrieved.

<!-- tabs -->
```bash title="arq"
arq -t armada-test txn <<'EOF'
cmp
exists("jack", "john")
then
get --count-only jack john
EOF
```
```bash title="grpcurl"
grpcurl -plaintext "-d={
    \"table\": \"$(echo -n "armada-test" | base64)\",
    \"compare\": [{
      \"key\": \"$(echo -n "jack" | base64)\",
      \"range_end\": \"$(echo -n "john" | base64)\"
    }],
    \"success\": [{
      \"request_range\": {
        \"key\": \"$(echo -n "jack" | base64)\",
        \"range_end\": \"$(echo -n "john" | base64)\",
        \"count_only\": "true"
      }
    }]
}" 127.0.0.1:8443 regatta.v1.KV/Txn
```
```go title="Go"
resp, err := table.Txn(ctx).
    If(client.Value("jack").WithRange("john")).
    Then(client.OpGet("jack", client.WithRange("john"), client.WithCountOnly())).
    Commit()
```
```java title="Java"
TxnResponse resp = kv.txn(table)
        .If(Cmp.exists(fromUtf8String("jack"), fromUtf8String("john")))
        .Then(Op.get(fromUtf8String("jack"), GetOption.builder()
                .withRange(fromUtf8String("john")).withCountOnly(true).build()))
        .commit();
```
<!-- /tabs -->

Suppose records with the keys `alex`, `jack`, `jim`, `john`, and `pete` exist.
This would be the expected response:

```json
{
  "header": {
    "shardId": "10001",
    "replicaId": "1",
    "raftTerm": "2",
    "raftLeaderId": "1"
  },
  "succeeded": true,
  "responses": [
    {
      "responseRange": {
        "count": "2"
      }
    }
  ]
}
```

> Note that `key` and `range_end` form a right-open interval (`[key, range_end)`), hence the response
> does not contain the pair with `john` as a key.

If only keys `alex`, `john`, and `pete` exist, such response would be returned:

```json
{
  "header": {
    "shardId": "10001",
    "replicaId": "1",
    "raftTerm": "2",
    "raftLeaderId": "1"
  }
}
```
