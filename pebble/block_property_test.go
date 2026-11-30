// Copyright Armada Contributors

package pebble

import (
	"bytes"
	"fmt"
	"math"
	"testing"

	tablekey "github.com/armadakv/armada/storage/table/key"
	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/sstable"
	"github.com/cockroachdb/pebble/v2/vfs"
	"github.com/stretchr/testify/require"
)

func encodeKey(t testing.TB, k tablekey.Key) []byte {
	t.Helper()
	var buf bytes.Buffer
	_, err := tablekey.NewEncoder(&buf).Encode(&k)
	require.NoError(t, err)
	return buf.Bytes()
}

func userKey(t testing.TB, name string, seqno uint64) []byte {
	return userKeyCreated(t, name, seqno, 1)
}

func userKeyCreated(t testing.TB, name string, seqno, create uint64) []byte {
	return encodeKey(t, tablekey.Key{KeyType: tablekey.TypeUser, Key: []byte(name), Seqno: seqno, CreateSeqno: create, Kind: tablekey.KindValue})
}

func TestMVCCUserSeqnoMapper(t *testing.T) {
	m := mvccUserSeqnoMapper{}

	t.Run("a user key maps to its seqno", func(t *testing.T) {
		got, err := m.MapPointKey(sstable.InternalKey{UserKey: userKey(t, "key", 7)}, nil)
		require.NoError(t, err)
		require.Equal(t, sstable.BlockInterval{Lower: 7, Upper: 8}, got)
	})

	t.Run("a system key does not contribute", func(t *testing.T) {
		raw := encodeKey(t, tablekey.Key{KeyType: tablekey.TypeSystem, Key: []byte("system-key"), Kind: tablekey.KindValue})
		got, err := m.MapPointKey(sstable.InternalKey{UserKey: raw}, nil)
		require.NoError(t, err)
		require.True(t, got.IsEmpty(), "a system key must not widen the interval, got %+v", got)
	})

	t.Run("a key that is not V2 does not contribute", func(t *testing.T) {
		got, err := m.MapPointKey(sstable.InternalKey{UserKey: []byte("not-a-v2-key-at-all-just-some-bytes")}, nil)
		require.NoError(t, err)
		require.True(t, got.IsEmpty())
	})
}

func TestMVCCUserCreateSeqnoMapper(t *testing.T) {
	m := mvccUserCreateSeqnoMapper{}

	t.Run("a user key maps to its creation revision, not its seqno", func(t *testing.T) {
		got, err := m.MapPointKey(sstable.InternalKey{UserKey: userKeyCreated(t, "key", 9, 3)}, nil)
		require.NoError(t, err)
		require.Equal(t, sstable.BlockInterval{Lower: 3, Upper: 4}, got)
	})

	t.Run("a tombstone maps to the creation revision it carries", func(t *testing.T) {
		raw := encodeKey(t, tablekey.Key{KeyType: tablekey.TypeUser, Key: []byte("key"), Seqno: 9, CreateSeqno: 3, Kind: tablekey.KindTombstone})
		got, err := m.MapPointKey(sstable.InternalKey{UserKey: raw}, nil)
		require.NoError(t, err)
		require.Equal(t, sstable.BlockInterval{Lower: 3, Upper: 4}, got)
	})

	t.Run("a system key does not contribute", func(t *testing.T) {
		raw := encodeKey(t, tablekey.Key{KeyType: tablekey.TypeSystem, Key: []byte("system-key"), Kind: tablekey.KindValue})
		got, err := m.MapPointKey(sstable.InternalKey{UserKey: raw}, nil)
		require.NoError(t, err)
		require.True(t, got.IsEmpty(), "a system key must not widen the interval, got %+v", got)
	})

	t.Run("a key that is not V2 does not contribute", func(t *testing.T) {
		got, err := m.MapPointKey(sstable.InternalKey{UserKey: []byte("not-a-v2-key-at-all-just-some-bytes")}, nil)
		require.NoError(t, err)
		require.True(t, got.IsEmpty())
	})
}

// The new property is added to existing databases: SSTs written before it existed carry
// no such property, and the filter must read them in full rather than skip them.
func TestUserSeqnoFilterReadsSSTsWithoutTheProperty(t *testing.T) {
	fs := vfs.NewMem()
	put := func(db *pebble.DB, from, to uint64) {
		for i := from; i <= to; i++ {
			require.NoError(t, db.Set(userKeyCreated(t, fmt.Sprintf("key-%04d", i), i, i), []byte("v"), pebble.NoSync))
		}
		require.NoError(t, db.Flush())
	}
	scan := func(db *pebble.DB, f pebble.BlockPropertyFilter) int {
		it, err := db.NewIter(&pebble.IterOptions{PointKeyFilters: []pebble.BlockPropertyFilter{f}})
		require.NoError(t, err)
		defer func() { require.NoError(t, it.Close()) }()
		n := 0
		for valid := it.First(); valid; valid = it.Next() {
			n++
		}
		return n
	}

	// Old data: written by a database without any block property collector.
	db, err := OpenDB("db", WithFS(fs))
	require.NoError(t, err)
	put(db, 1, 50)
	require.NoError(t, db.Close())

	// New data: written after the collectors were registered.
	db, err = OpenDB("db", WithFS(fs), WithMVCCBlockPropertyCollector())
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	put(db, 101, 110)

	// The new table is kept (its seqnos intersect), the old one has no property and is read in full.
	require.Equal(t, 60, scan(db, NewMinModRevisionFilter(101)))
	// Only the table that has the property can be skipped: all 10 new keys are older than 1000.
	require.Equal(t, 50, scan(db, NewMinModRevisionFilter(1000)))
	require.Equal(t, 60, scan(db, NewMVCCUserSeqnoRangeFilter(0, math.MaxUint64)))

	// The creation revision property behaves the same way.
	require.Equal(t, 60, scan(db, NewMinCreateRevisionFilter(101)))
	require.Equal(t, 50, scan(db, NewMinCreateRevisionFilter(1000)))
}
