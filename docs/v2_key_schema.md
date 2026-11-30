---
title: "V2 Key Schema"
description: "Details about Armada's V2 Key Schema for MVCC and high-performance range scans."
section: "overview"
order: 5
---

# V2 Key Schema

Armada's storage engine leverages a custom key schema (V2) to support Multi-Version Concurrency Control (MVCC) and to optimize data locality and range scan efficiency. This document outlines the design and reasoning behind the V2 Key Schema.

## Overview

In previous versions of the storage engine (V1), only the latest version of a key was kept in the state machine. Every update physically overwrote the prior value. This made features like Multi-Version Concurrency Control (MVCC) and incremental snapshots fundamentally impossible because the historical states were immediately lost.

The **V2 Key Schema** completely redesigns how keys are encoded physically inside the Pebble LSM-tree. The primary goal of this schema is to persist the **user key** alongside its **MVCC sequence number (seqno)**. By retaining historical versions of the data, Armada now unlocks full MVCC capabilities, point-in-time reads, and efficient incremental snapshotting without sacrificing point lookup or range scan performance.

The V2 physical key layout looks like this:

`[ Header 4B ] [ KeyType 1B ] [ UserKey ] [ 0x00 Separator 1B ] [ Inverted modification seqno 8B ] [ Creation seqno 8B ] [ Record kind 1B ]`

### Structure Breakdown

1. **Header (4 bytes):** The first byte indicates the schema version (`0x02` for V2). The remaining 3 bytes are reserved.
2. **KeyType (1 byte):** Denotes whether this is a `User` key or a `System` key.
3. **UserKey (variable length):** The actual key string provided by the user.
4. **Separator (1 byte):** A single null byte (`0x00`) that separates the user key from the sequence number. This ensures correct lexicographical ordering between keys where one user key is a prefix of another.
5. **Modification seqno (8 bytes):** The MVCC sequence number (or source leader index).
6. **Creation seqno (8 bytes):** The source sequence that created the current logical key incarnation.
7. **Record kind (1 byte):** `0` is a live value and `1` is a tombstone. Deletion state is not inferred from value bytes.

## MVCC and Seqno Encoding

Armada is an MVCC-capable database. Every write operation gets a monotonically increasing sequence number (seqno), allowing the database to keep multiple versions of the same key.

To ensure that the *latest* version of a key sorts first during Pebble iterators, the modification sequence is encoded as **big-endian with every bit inverted**. Creation sequence is ordinary big-endian and record kind sorts after both sequences.

For example:
* A modification `seqno` of `0` becomes `[FF FF FF FF FF FF FF FF]`.
* A modification `seqno` of `1` becomes `[FF FF FF FF FF FF FF FE]`.

By sorting the inverted sequence numbers lexicographically, Pebble natively surfaces the most recent write for a given `UserKey` before any of its older revisions.

## Pebble Integration

The V2 schema deeply integrates with Pebble's internal structures to optimize reads:

* **Prefix Extraction:** Armada configures Pebble's `Split` function to separate the prefix (everything up to and including the null separator) from the 17-byte metadata suffix. Bare scan bounds use the same unsuffixed prefix, allowing `NextPrefix()` to skip older versions of a user key.
* **Block Properties:** Two Pebble block property collectors record, for each SST block and table, the `[min, max)` interval of the modification seqnos (`armada.mvcc.seqno.user`) and of the creation revisions (`armada.mvcc.create.user`) of its user keys. System keys do not contribute. Range scans with `min_mod_revision` or `min_create_revision` use them to skip blocks and tables whose keys are all older than the bound. Only lower bounds are pruned: the filters act on every stored version, so with an upper bound a skipped block could hide the newest version of a key and make an older one look current.

## Benefits

* **Faster Reads:** The inverted seqno and prefix extraction allow immediate access to the latest version of a key without scanning through old revisions.
* **Efficient Range Scans:** Range scans can efficiently skip unneeded data, and the null byte separator prevents prefix collision edge cases.
