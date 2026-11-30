// Copyright Armada Contributors

package fsm

import (
	"bytes"
	"context"
	"fmt"
	"math/rand/v2"
	"testing"

	sm "github.com/armadakv/armada/raft/statemachine"
	"github.com/stretchr/testify/require"
)

// gcModelVersion is one stored version of a key in gcModel.
type gcModelVersion struct {
	seqno     uint64
	tombstone bool
	value     []byte
}

// gcModel is an independent model of the versions stored for each key, oldest first.
type gcModel map[string][]gcModelVersion

// collect applies the documented GC rule at horizon h: versions at or above h are kept; below h,
// only the newest version is kept, and only if it is live and the key has no version at or above h.
func (m gcModel) collect(h uint64) {
	for k, versions := range m {
		var below, above []gcModelVersion
		for _, v := range versions {
			if v.seqno >= h {
				above = append(above, v)
			} else {
				below = append(below, v)
			}
		}
		kept := above
		if len(above) == 0 && len(below) > 0 && !below[len(below)-1].tombstone {
			kept = []gcModelVersion{below[len(below)-1]}
		}
		if len(kept) == 0 {
			delete(m, k)
			continue
		}
		m[k] = kept
	}
}

// straddling counts the keys that have versions both below and at or above h.
func (m gcModel) straddling(h uint64) int {
	n := 0
	for _, versions := range m {
		if len(versions) > 1 && versions[0].seqno < h && versions[len(versions)-1].seqno >= h {
			n++
		}
	}
	return n
}

// visible is the value a current read returns for k, nil when the key is absent.
func (m gcModel) visible(k string) []byte {
	versions := m[k]
	if len(versions) == 0 || versions[len(versions)-1].tombstone {
		return nil
	}
	return versions[len(versions)-1].value
}

// Randomized differential test of runGC: random puts and deletes, random flushes and compactions,
// and repeated sweeps with a rising horizon, as in production. After every sweep every key must have
// exactly the versions the GC rule keeps, and every read must return what it returned before.
func TestRunGC_MatchesModelAcrossLayouts(t *testing.T) {
	const keyspace, ops = 400, 6000
	for seed := uint64(1); seed <= 8; seed++ {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			p, db := newManualCompactionFSM(t)
			defer func() { require.NoError(t, p.Close()) }()
			rnd := rand.New(rand.NewPCG(seed, seed*31))
			model := gcModel{}
			name := func(i int) []byte { return fmt.Appendf(nil, "key-%05d", i) }
			padding := bytes.Repeat([]byte("p"), 200)

			var (
				rev        uint64
				horizon    uint64
				batch      []sm.Entry
				sweeps     int
				straddling int // keys with versions on both sides of the horizon, summed over sweeps
			)
			apply := func() {
				if len(batch) > 0 {
					applyEntries(p, batch...)
					batch = batch[:0]
				}
			}
			for range ops {
				rev++
				k := name(rnd.IntN(keyspace))
				if rnd.IntN(4) == 0 {
					// A delete of an absent key writes nothing.
					if v := model[string(k)]; len(v) > 0 && !v[len(v)-1].tombstone {
						batch = append(batch, deleteEntry(rev, k))
						model[string(k)] = append(v, gcModelVersion{seqno: rev, tombstone: true})
					}
				} else {
					// Values large enough that a flushed table spans several blocks, so that some
					// blocks hold nothing but versions above the horizon.
					val := append(fmt.Appendf(nil, "v-%d-", rev), padding...)
					batch = append(batch, putEntry(rev, k, val))
					model[string(k)] = append(model[string(k)], gcModelVersion{seqno: rev, value: val})
				}

				switch r := rnd.IntN(1000); {
				case r < 15:
					apply()
					require.NoError(t, db.Flush())
				case r < 18:
					apply()
					require.NoError(t, db.Flush())
					require.NoError(t, db.Compact(context.Background(), minEncodedUserKey,
						incrementRightmostByte(append([]byte(nil), maxEncodedUserKey...)), false))
				case r < 30:
					apply()
					// The horizon trails the applied index by up to 300 revisions and never moves back.
					if lag := uint64(rnd.IntN(300)); rev > lag && rev-lag > horizon {
						horizon = rev - lag
					}
					if horizon == 0 {
						continue
					}
					straddling += model.straddling(horizon)
					require.NoError(t, p.runGC(db, horizon))
					model.collect(horizon)
					sweeps++
					requireMatchesModel(t, p, model, keyspace, name)
				}
			}
			apply()
			horizon = rev + 1
			require.NoError(t, p.runGC(db, horizon))
			model.collect(horizon)
			requireMatchesModel(t, p, model, keyspace, name)
			require.Positive(t, sweeps)
			// Without keys that have versions on both sides of the horizon the sweep never takes the
			// path that depends on seeing newer versions, and the test would prove nothing about it.
			require.Greater(t, straddling, 10*sweeps, "too few keys straddle the horizon")
		})
	}
}

func requireMatchesModel(t *testing.T, p *FSM, model gcModel, keyspace int, name func(int) []byte) {
	t.Helper()
	db := p.pebble.Load()
	for i := range keyspace {
		k := name(i)
		require.Equal(t, len(model[string(k)]), physicalVersionCount(db, k), "stored versions of %s", k)
		if want := model.visible(string(k)); want == nil {
			require.Nil(t, lookupVisible(t, p, k), "%s must be absent", k)
		} else {
			require.True(t, bytes.Equal(want, lookupVisible(t, p, k)), "visible value of %s", k)
		}
	}
}
