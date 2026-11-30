// Copyright Armada Contributors

package fsm

import (
	"bytes"
	"context"
	"fmt"
	"iter"
	"math/rand/v2"
	"testing"

	"github.com/armadakv/armada/armadapb"
	sm "github.com/armadakv/armada/raft/statemachine"
	"github.com/cockroachdb/pebble/v2"
	"github.com/stretchr/testify/require"
)

type revisionKV struct {
	key    string
	mod    int64
	create int64
}

type revisionBounds struct {
	minMod, maxMod, minCreate, maxCreate int64
}

func (b revisionBounds) request() *armadapb.RequestOp_Range {
	return &armadapb.RequestOp_Range{
		Key: []byte{0}, RangeEnd: []byte{0},
		MinModRevision: b.minMod, MaxModRevision: b.maxMod,
		MinCreateRevision: b.minCreate, MaxCreateRevision: b.maxCreate,
	}
}

func (b revisionBounds) matches(kv revisionKV) bool {
	return (b.minMod == 0 || kv.mod >= b.minMod) && (b.maxMod == 0 || kv.mod <= b.maxMod) &&
		(b.minCreate == 0 || kv.create >= b.minCreate) && (b.maxCreate == 0 || kv.create <= b.maxCreate)
}

func compactUserKeyspace(t *testing.T, db *pebble.DB) {
	t.Helper()
	require.NoError(t, db.Flush())
	require.NoError(t, db.Compact(context.Background(), minEncodedUserKey,
		incrementRightmostByte(append([]byte(nil), maxEncodedUserKey...)), false))
}

// scanRange runs a range request through FSM.Lookup, the path of Range requests.
func scanRange(t *testing.T, p *FSM, req *armadapb.RequestOp_Range) []revisionKV {
	t.Helper()
	res, err := p.Lookup(req)
	require.NoError(t, err)
	resp := res.(*armadapb.ResponseOp_Range)
	require.False(t, resp.More, "the dataset must fit in one response")
	return revisionKVs(resp)
}

// scanIterator runs the request through FSM.Lookup as an IterateRange does and gathers every chunk.
func scanIterator(t *testing.T, p *FSM, req *armadapb.RequestOp_Range) []revisionKV {
	t.Helper()
	res, err := p.Lookup(IteratorRequest{RangeOp: req})
	require.NoError(t, err)
	out := []revisionKV{}
	for resp := range res.(iter.Seq[*armadapb.ResponseOp_Range]) {
		out = append(out, revisionKVs(resp)...)
	}
	return out
}

func revisionKVs(resp *armadapb.ResponseOp_Range) []revisionKV {
	out := make([]revisionKV, 0, len(resp.Kvs))
	for _, kv := range resp.Kvs {
		out = append(out, revisionKV{key: string(kv.Key), mod: kv.ModRevision, create: kv.CreateRevision})
	}
	return out
}

func within(kvs []revisionKV, b revisionBounds) []revisionKV {
	out := []revisionKV{}
	for _, kv := range kvs {
		if b.matches(kv) {
			out = append(out, kv)
		}
	}
	return out
}

// revisionDataset loads keys, compacts them to the bottom level, then applies rounds of writes,
// each flushed into its own table: random puts, new keys and deletes, then a table holding nothing
// but tombstones, then a round that writes a part of those keys again, so that some keys have a
// tombstone and a new incarnation in tables newer than their original version. It returns the live
// keys with their latest revisions and the last revision used. With compact=false every round stays
// in its own table.
func revisionDataset(t *testing.T, keys, rounds int, compact bool) (*FSM, map[string]revisionKV, int64) {
	t.Helper()
	p, db := newManualCompactionFSM(t)
	value := bytes.Repeat([]byte("v"), 64)
	rnd := rand.New(rand.NewPCG(7, 8))
	name := func(i int) []byte { return fmt.Appendf(nil, "key-%08d", i) }

	live := map[string]revisionKV{}
	var rev int64
	var batch []sm.Entry
	put := func(k []byte) {
		rev++
		batch = append(batch, putEntry(uint64(rev), k, value))
		kv := revisionKV{key: string(k), mod: rev, create: rev} // a new incarnation starts at its own revision
		if cur, ok := live[kv.key]; ok {
			kv.create = cur.create // an update keeps the creation revision
		}
		live[kv.key] = kv
	}
	del := func(k []byte) {
		rev++
		batch = append(batch, deleteEntry(uint64(rev), k))
		delete(live, string(k))
	}
	flush := func() {
		applyEntries(p, batch...)
		batch = batch[:0]
	}

	for i := range keys {
		put(name(i))
		if (i+1)%1000 == 0 {
			flush()
		}
	}
	compactUserKeyspace(t, db) // the bulk of the data sits in the bottom level

	for r := range rounds {
		switch r {
		case 1:
			// Only deletes: a table of tombstones, none of them newer than a put in the same table.
			for i := 100; i < 160; i++ {
				del(name(i))
			}
			for i := 300; i < 340; i++ {
				del(name(i))
			}
		default:
			for range 150 {
				k := name(rnd.IntN(keys + 500))
				if rnd.IntN(5) == 0 {
					del(k)
				} else {
					put(k)
				}
			}
			if r == 2 {
				for i := 100; i < 160; i++ {
					put(name(i)) // a new incarnation of the keys deleted in the second round
				}
			}
		}
		flush()
		require.NoError(t, db.Flush())
	}
	if compact {
		compactUserKeyspace(t, db)
	}
	return p, live, rev
}

// The result of a request with revision bounds must be exactly the unfiltered scan restricted by the
// returned revisions, whatever the physical layout: that is what lets pruning skip work safely.
func TestRangeLookupRevisionBoundsMatchUnfilteredScan(t *testing.T) {
	const keys, rounds = 3000, 3

	for _, compact := range []bool{false, true} {
		t.Run(fmt.Sprintf("compacted=%t", compact), func(t *testing.T) {
			p, live, rev := revisionDataset(t, keys, rounds, compact)
			if !compact {
				require.EqualValues(t, rounds, p.pebble.Load().Metrics().Levels[0].TablesCount, "each round must stay in its own table")
			}
			defer func() { require.NoError(t, p.Close()) }()

			full := scanIterator(t, p, revisionBounds{}.request())
			require.Len(t, full, len(live), "the unfiltered scan must return exactly the live keys")
			for _, kv := range full {
				require.Equal(t, live[kv.key], kv)
			}

			bounds := []revisionBounds{
				{minMod: 1},
				{minMod: keys / 2},
				{minMod: keys},
				{minMod: keys + 1},
				{minMod: rev - 100},
				{minMod: rev},
				{minMod: rev + 1},
				{minMod: keys + 1, maxMod: keys + 300},
				{minMod: keys + 300, maxMod: keys + 600},
				{minMod: rev - 100, maxMod: rev},
				{minMod: 1, maxMod: 1},
				// Upper bounds on their own: a scan that pruned on them would report old versions of
				// keys updated later as current.
				{maxMod: keys},
				{maxMod: keys + 300},
				{maxMod: rev - 100},
				{minMod: keys / 2, maxMod: keys},

				{minCreate: 1},
				{minCreate: keys / 2},
				{minCreate: keys},
				{minCreate: keys + 1},
				{minCreate: rev - 100},
				{minCreate: rev},
				{minCreate: rev + 1},
				{minCreate: keys + 1, maxCreate: rev},
				{maxCreate: keys},
				{maxCreate: keys + 300},
				{minCreate: keys / 2, maxCreate: keys},

				{minMod: keys, minCreate: keys / 2},
				{minCreate: keys + 1, maxMod: keys + 400},
				{minMod: keys + 100, maxCreate: keys + 300},
			}
			for _, b := range bounds {
				want := within(full, b)
				require.Equal(t, want, scanIterator(t, p, b.request()), "IterateRange %+v", b)
				require.Equal(t, want, scanRange(t, p, b.request()), "Range %+v", b)
			}
		})
	}
}

// measureBlockAccesses runs the request and returns the number of block cache lookups it caused and
// how many keys it returned.
func measureBlockAccesses(t *testing.T, p *FSM, req *armadapb.RequestOp_Range) (int64, int) {
	t.Helper()
	db := p.pebble.Load()
	accesses := func() int64 {
		m := db.Metrics()
		return m.BlockCache.Hits + m.BlockCache.Misses
	}
	before := accesses()
	n := len(scanIterator(t, p, req))
	return accesses() - before, n
}

// A min_mod_revision scan must not read what cannot match: with the bulk of the data in an old
// table and a handful of recent updates in a new one, only the new table's blocks are touched.
func TestRangeLookupMinModRevisionSkipsOldTables(t *testing.T) {
	const keys, updates = 20_000, 100
	value := bytes.Repeat([]byte("v"), 64)

	p, db := newManualCompactionFSM(t)
	defer func() { require.NoError(t, p.Close()) }()

	for lo := 0; lo < keys; lo += 2000 {
		batch := make([]sm.Entry, 0, 2000)
		for i := lo; i < lo+2000; i++ {
			batch = append(batch, putEntry(uint64(i+1), fmt.Appendf(nil, "key-%08d", i), value))
		}
		applyEntries(p, batch...)
	}
	compactUserKeyspace(t, db)

	batch := make([]sm.Entry, 0, updates)
	for j := range updates {
		batch = append(batch, putEntry(uint64(keys+1+j), fmt.Appendf(nil, "key-%08d", j*97), value))
	}
	applyEntries(p, batch...)
	require.NoError(t, db.Flush())

	fullAccesses, fullKeys := measureBlockAccesses(t, p, revisionBounds{}.request())
	prunedAccesses, prunedKeys := measureBlockAccesses(t, p, revisionBounds{minMod: keys + 1}.request())

	require.Equal(t, keys, fullKeys)
	require.Equal(t, updates, prunedKeys)
	t.Logf("block cache accesses: full scan %d, min_mod_revision scan %d", fullAccesses, prunedAccesses)
	require.Less(t, prunedAccesses*10, fullAccesses, "the old table must be skipped")
}

// A min_create_revision scan skips tables that hold only updates to old keys: they carry recent
// modification revisions, so the modification revision property cannot rule them out.
func TestRangeLookupMinCreateRevisionSkipsTablesWithOnlyUpdates(t *testing.T) {
	const keys, updated, created = 20_000, 100, 100
	value := bytes.Repeat([]byte("v"), 64)

	p, db := newManualCompactionFSM(t)
	defer func() { require.NoError(t, p.Close()) }()

	for lo := 0; lo < keys; lo += 2000 {
		batch := make([]sm.Entry, 0, 2000)
		for i := lo; i < lo+2000; i++ {
			batch = append(batch, putEntry(uint64(i+1), fmt.Appendf(nil, "key-%08d", i), value))
		}
		applyEntries(p, batch...)
	}
	compactUserKeyspace(t, db)

	// Table A: updates to old keys, recent modification revision, old creation revision.
	batch := make([]sm.Entry, 0, updated)
	for j := range updated {
		batch = append(batch, putEntry(uint64(keys+1+j), fmt.Appendf(nil, "key-%08d", j*97), value))
	}
	applyEntries(p, batch...)
	require.NoError(t, db.Flush())

	// Table B: brand new keys.
	batch = batch[:0]
	for j := range created {
		batch = append(batch, putEntry(uint64(keys+updated+1+j), fmt.Appendf(nil, "key-%08d", keys+j), value))
	}
	applyEntries(p, batch...)
	require.NoError(t, db.Flush())

	fullAccesses, _ := measureBlockAccesses(t, p, revisionBounds{}.request())
	byCreate, createdKeys := measureBlockAccesses(t, p, revisionBounds{minCreate: keys + 1}.request())
	byMod, modifiedKeys := measureBlockAccesses(t, p, revisionBounds{minMod: keys + 1}.request())

	require.Equal(t, created, createdKeys, "updated keys keep their creation revision")
	require.Equal(t, updated+created, modifiedKeys)
	t.Logf("block cache accesses: full scan %d, min_mod_revision %d, min_create_revision %d", fullAccesses, byMod, byCreate)
	require.Less(t, byCreate*10, fullAccesses, "the old table must be skipped")
	require.Less(t, byCreate, byMod, "the table with only updates must be skipped as well")
}

// The pruning tests open their database with automatic compactions disabled; this one checks that
// the production open path records the properties the filters read.
func TestOpenDBRecordsRevisionBlockProperties(t *testing.T) {
	p := emptySM()
	defer func() { require.NoError(t, p.Close()) }()
	db := p.pebble.Load()
	applyEntries(p, putEntry(1, []byte("key"), []byte("value")))
	require.NoError(t, db.Flush())

	tables, err := db.SSTables(pebble.WithProperties())
	require.NoError(t, err)
	n := 0
	for _, level := range tables {
		for _, table := range level {
			n++
			for _, name := range []string{"armada.mvcc.seqno.user", "armada.mvcc.create.user"} {
				require.Contains(t, table.Properties.UserProperties, name, "table %s", table.FileNum)
			}
		}
	}
	require.Positive(t, n)
}
