// Copyright Armada Contributors

package fsm

import (
	"bytes"
	"context"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"testing"

	rp "github.com/armadakv/armada/pebble"
	sm "github.com/armadakv/armada/raft/statemachine"
	"github.com/cockroachdb/pebble/v2"
	"github.com/stretchr/testify/require"
)

// newManualCompactionFSM returns an FSM backed by an empty database with automatic compactions
// disabled, so the tables a test flushes stay exactly as they are until the test compacts them.
func newManualCompactionFSM(t *testing.T) (*FSM, *pebble.DB) {
	t.Helper()
	p := emptySM()
	require.NoError(t, p.pebble.Load().Close())

	opts := rp.DefaultOptions()
	opts.FS = p.fs
	opts.DisableAutomaticCompactions = true
	opts.BlockPropertyCollectors = append(opts.BlockPropertyCollectors, rp.MVCCBlockPropertyCollectors()...)
	db, err := pebble.Open(filepath.Join(p.dirname, "manual-compactions"), opts)
	require.NoError(t, err)
	p.pebble.Store(db)
	return p, db
}

func countUserEntries(t *testing.T, db *pebble.DB) int {
	t.Helper()
	snap := db.NewSnapshot()
	defer snap.Close()
	iter, err := snap.NewIter(&pebble.IterOptions{
		LowerBound: minEncodedUserKey,
		UpperBound: incrementRightmostByte(append([]byte(nil), maxEncodedUserKey...)),
	})
	require.NoError(t, err)
	defer func() { require.NoError(t, iter.Close()) }()
	n := 0
	for valid := iter.First(); valid; valid = iter.Next() {
		n++
	}
	return n
}

// The versions above the horizon are what makes the older ones obsolete, so the sweep has to see
// them wherever they are stored. With the old versions compacted into the bottom level and the
// updates in a table of their own, a sweep that skipped blocks holding only versions above the
// horizon kept most of the old versions.
func TestRunGC_DeletesObsoleteVersionsWhenNewerOnesAreInAnotherTable(t *testing.T) {
	const keys, updates = 3000, 600
	value := bytes.Repeat([]byte("v"), 64)

	p, db := newManualCompactionFSM(t)
	defer func() { require.NoError(t, p.Close()) }()

	name := func(i int) []byte { return fmt.Appendf(nil, "key-%08d", i) }
	var batch []sm.Entry
	for i := range keys {
		batch = append(batch, putEntry(uint64(i+1), name(i), value))
	}
	applyEntries(p, batch...)
	require.NoError(t, db.Flush())
	require.NoError(t, db.Compact(context.Background(), minEncodedUserKey,
		incrementRightmostByte(append([]byte(nil), maxEncodedUserKey...)), false))

	batch = batch[:0]
	updated := rand.New(rand.NewPCG(1, 2)).Perm(keys)[:updates]
	for j, i := range updated {
		batch = append(batch, putEntry(uint64(keys+1+j), name(i), value))
	}
	applyEntries(p, batch...)
	require.NoError(t, db.Flush())
	require.EqualValues(t, 1, db.Metrics().Levels[0].TablesCount, "the updates must be in a table of their own")
	require.Equal(t, keys+updates, countUserEntries(t, db))

	// The horizon sits between the old versions and the updates.
	require.NoError(t, p.runGC(db, keys+1))

	require.Equal(t, keys, countUserEntries(t, db), "every obsolete version must be gone")
	for _, i := range updated {
		require.Equal(t, 1, physicalVersionCount(db, name(i)), "key %d", i)
	}
}
