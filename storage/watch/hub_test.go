// Copyright Armada Contributors

package watch

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/armadakv/armada/armadapb"
	serrors "github.com/armadakv/armada/storage/errors"
	"github.com/armadakv/armada/storage/table/fsm"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
)

const testTable = "t"

type testResolver struct {
	mu     sync.Mutex
	shards map[string]uint64
}

func (r *testResolver) resolve(table string) (uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id, ok := r.shards[table]; ok {
		return id, nil
	}
	return 0, serrors.ErrTableNotFound
}

func (r *testResolver) set(table string, shard uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if shard == 0 {
		delete(r.shards, table)
		return
	}
	r.shards[table] = shard
}

// testStore plays the MVCC store: it keeps every committed event.
type testStore struct {
	mu       sync.Mutex
	events   []*armadapb.Event
	floor    uint64
	requests []fsm.WatchScanRequest
}

func (s *testStore) add(events ...*armadapb.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, events...)
}

func (s *testStore) scan(_ uint64, req fsm.WatchScanRequest) (*fsm.WatchScanResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, req)
	if req.From <= s.floor {
		return &fsm.WatchScanResponse{Floor: s.floor, Compacted: true}, nil
	}
	w := &Watcher{key: req.Key, rangeEnd: req.RangeEnd}
	res := &fsm.WatchScanResponse{Floor: s.floor, Through: req.To}
	for _, ev := range s.events {
		rev := uint64(ev.Kv.ModRevision)
		if rev >= req.From && rev <= req.To && w.contains(ev.Kv.Key) {
			res.Events = append(res.Events, ev)
		}
	}
	return res, nil
}

var testStores sync.Map

func storeOf(r *Registry) *testStore {
	s, _ := testStores.Load(r)
	return s.(*testStore)
}

// newTestHub returns a registry with an open hub for shard 1 at revision rev.
func newTestHub(t *testing.T, rev uint64) (*Registry, *Hub, *testResolver) {
	t.Helper()
	res := &testResolver{shards: map[string]uint64{testTable: 1}}
	st := &testStore{}
	r := NewRegistry(res.resolve, st.scan)
	testStores.Store(r, st)
	t.Cleanup(r.Close)
	h := r.Observer(1, testTable).(*Hub)
	h.Committed(fsm.Commit{Revision: rev})
	require.Eventually(t, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.open && h.revision == rev
	}, time.Second, time.Millisecond)
	return r, h, res
}

func put(k, v string, create, mod int64) *armadapb.Event {
	return &armadapb.Event{Type: armadapb.Event_PUT, Kv: &armadapb.KeyValue{Key: []byte(k), Value: []byte(v), CreateRevision: create, ModRevision: mod}}
}

func del(k string, create, mod int64) *armadapb.Event {
	return &armadapb.Event{Type: armadapb.Event_DELETE, Kv: &armadapb.KeyValue{Key: []byte(k), CreateRevision: create, ModRevision: mod}}
}

func commit(rev uint64, events ...*armadapb.Event) fsm.Commit {
	return fsm.Commit{Revision: rev, Captured: true, Events: events}
}

// received holds messages taken from a sink but not yet returned by next.
var received sync.Map

// next returns the next message from the sink, draining it the way a stream does.
func next(t *testing.T, s *Sink) Message {
	t.Helper()
	if v, ok := received.Load(s); ok {
		if q := v.([]Message); len(q) > 0 {
			received.Store(s, q[1:])
			return q[0]
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	q, err := s.Next(ctx)
	if err != nil {
		t.Fatalf("no message received: %v", err)
	}
	received.Store(s, q[1:])
	return q[0]
}

func requireNoMessage(t *testing.T, s *Sink) {
	t.Helper()
	time.Sleep(20 * time.Millisecond)
	if v, ok := received.Load(s); ok {
		require.Empty(t, v.([]Message))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	require.Empty(t, s.queue)
}

func keys(m Message) []string {
	var res []string
	for _, ev := range m.Events {
		res = append(res, string(ev.Kv.Key))
	}
	return res
}

func watchOn(t *testing.T, r *Registry, opts Options) (*Watcher, *Sink) {
	t.Helper()
	s := NewSink(0)
	opts.Table = testTable
	w, err := r.Watch(opts, s)
	require.NoError(t, err)
	m := next(t, s)
	require.True(t, m.Created)
	require.Equal(t, opts.ID, m.WatchID)
	return w, s
}

func TestHub_LiveDelivery(t *testing.T) {
	r, h, _ := newTestHub(t, 5)
	_, single := watchOn(t, r, Options{ID: 1, Key: []byte("a")})
	_, prefix := watchOn(t, r, Options{ID: 2, Key: []byte("k"), RangeEnd: []byte("l")})
	_, all := watchOn(t, r, Options{ID: 3, Key: []byte{0}, RangeEnd: []byte{0}})

	h.Committed(commit(7, put("a", "1", 6, 6), put("k1", "1", 6, 6), put("k2", "1", 7, 7), put("z", "1", 7, 7)))

	m := next(t, single)
	require.Equal(t, []string{"a"}, keys(m))
	require.Equal(t, uint64(7), m.Revision)
	require.Equal(t, uint64(1), m.ShardID)
	require.Equal(t, []string{"k1", "k2"}, keys(next(t, prefix)))
	require.Equal(t, []string{"a", "k1", "k2", "z"}, keys(next(t, all)))
}

func TestHub_FiltersAndPrevKV(t *testing.T) {
	r, h, _ := newTestHub(t, 1)
	_, noPut := watchOn(t, r, Options{ID: 1, Key: []byte("a"), NoPut: true})
	_, noDel := watchOn(t, r, Options{ID: 2, Key: []byte("a"), NoDelete: true})
	_, withPrev := watchOn(t, r, Options{ID: 3, Key: []byte("a"), PrevKV: true})
	_, noPrev := watchOn(t, r, Options{ID: 4, Key: []byte("a")})

	p := put("a", "2", 1, 2)
	p.PrevKv = &armadapb.KeyValue{Key: []byte("a"), Value: []byte("1"), CreateRevision: 1, ModRevision: 1}
	h.Committed(commit(2, p))
	h.Committed(commit(3, del("a", 1, 3)))

	m := next(t, noPut)
	require.Equal(t, armadapb.Event_DELETE, m.Events[0].Type)
	m = next(t, noDel)
	require.Equal(t, armadapb.Event_PUT, m.Events[0].Type)
	requireNoMessage(t, noDel)
	require.NotNil(t, next(t, withPrev).Events[0].PrevKv)
	require.Nil(t, next(t, noPrev).Events[0].PrevKv)
	require.NotNil(t, p.PrevKv, "shared events are not modified")
}

func TestHub_StartRevision(t *testing.T) {
	r, h, _ := newTestHub(t, 5)
	_, future := watchOn(t, r, Options{ID: 1, Key: []byte("a"), StartRevision: 8})

	h.Committed(commit(7, put("a", "1", 7, 7)))
	h.Committed(commit(8, put("a", "2", 7, 8)))
	m := next(t, future)
	require.Len(t, m.Events, 1)
	require.Equal(t, int64(8), m.Events[0].Kv.ModRevision)
}

func TestHub_HistoricalStartRevision(t *testing.T) {
	r, h, _ := newTestHub(t, 1)
	for rev := uint64(2); rev <= 10; rev++ {
		commitTo(r, h, true, rev, put("a", "v", 2, int64(rev)))
	}
	require.Eventually(t, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.revision == 10
	}, time.Second, time.Millisecond)

	// History is read from the store, then the watcher continues live.
	_, s := watchOn(t, r, Options{ID: 1, Key: []byte("a"), StartRevision: 4})
	require.Equal(t, seq(4, 10), collect(t, s, 7))
	commitTo(r, h, true, 11, put("a", "v", 2, 11))
	require.Equal(t, []int64{11}, collect(t, s, 1))
	requireNoMessage(t, s)
}

func TestHub_CompactedStartRevision(t *testing.T) {
	r, h, _ := newTestHub(t, 1)
	h.Committed(fsm.Commit{Revision: 20, Captured: true, Floor: 12})
	require.Eventually(t, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.revision == 20
	}, time.Second, time.Millisecond)

	_, err := r.Watch(Options{Table: testTable, Key: []byte("a"), StartRevision: 12}, NewSink(0))
	var compacted *CompactedError
	require.ErrorAs(t, err, &compacted)
	require.Equal(t, uint64(13), compacted.CompactRevision)
	require.ErrorIs(t, err, serrors.ErrCompacted)

	// The store is authoritative: when the revisions are not in memory and
	// the store's floor moved past them, catch-up cancels the watcher.
	st := storeOf(r)
	st.mu.Lock()
	st.floor = 15
	st.mu.Unlock()
	h.Committed(fsm.Commit{Revision: 25, Floor: 12})
	require.Eventually(t, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.revision == 25
	}, time.Second, time.Millisecond)
	_, s := watchOn(t, r, Options{ID: 2, Key: []byte("a"), StartRevision: 14})
	m := next(t, s)
	require.True(t, m.Canceled)
	require.Equal(t, uint64(16), m.CompactRevision)
}

func TestHub_Cancel(t *testing.T) {
	r, h, _ := newTestHub(t, 1)
	w, s := watchOn(t, r, Options{ID: 9, Key: []byte("a")})
	w.Cancel()
	m := next(t, s)
	require.True(t, m.Canceled)
	require.Equal(t, int64(9), m.WatchID)
	w.Cancel()
	h.Committed(commit(2, put("a", "1", 2, 2)))
	requireNoMessage(t, s)
}

func TestHub_CancelOnRewrite(t *testing.T) {
	r, h, _ := newTestHub(t, 10)
	_, s := watchOn(t, r, Options{ID: 1, Key: []byte("a")})
	h.Committed(fsm.Commit{Revision: 20, Rewritten: true, Floor: 20})
	m := next(t, s)
	require.True(t, m.Canceled)
	require.Equal(t, reasonRewritten, m.Reason)
	require.Equal(t, uint64(21), m.CompactRevision)

	// A revision that goes backwards is a rewrite as well.
	_, s = watchOn(t, r, Options{ID: 2, Key: []byte("a")})
	h.Committed(commit(15))
	require.Equal(t, reasonRewritten, next(t, s).Reason)
}

// commitTo stores the events and reports the commit to the hub, captured or not.
func commitTo(r *Registry, h *Hub, captured bool, rev uint64, events ...*armadapb.Event) {
	storeOf(r).add(events...)
	c := fsm.Commit{Revision: rev, Captured: captured}
	if captured {
		c.Events = events
	}
	h.Committed(c)
}

// collect reads event messages until n events arrived and returns their revisions.
func collect(t *testing.T, s *Sink, n int) []int64 {
	t.Helper()
	var revs []int64
	for len(revs) < n {
		m := next(t, s)
		require.False(t, m.Canceled, "unexpected cancel: %s", m.Reason)
		for _, ev := range m.Events {
			revs = append(revs, ev.Kv.ModRevision)
		}
	}
	return revs
}

func seq(from, to int64) []int64 {
	var res []int64
	for r := from; r <= to; r++ {
		res = append(res, r)
	}
	return res
}

func TestHub_CatchUpMissedRevisions(t *testing.T) {
	r, h, _ := newTestHub(t, 10)
	_, s := watchOn(t, r, Options{ID: 1, Key: []byte("a")})
	_, future := watchOn(t, r, Options{ID: 2, Key: []byte("a"), StartRevision: 100})

	commitTo(r, h, true, 11, put("a", "1", 11, 11))
	// Revisions 12 and 13 were not recorded: the watcher reads them from the store.
	commitTo(r, h, false, 13, put("a", "2", 11, 12), put("b", "1", 13, 13), put("a", "3", 11, 13))
	commitTo(r, h, true, 14, put("a", "4", 11, 14))

	require.Equal(t, seq(11, 14), collect(t, s, 4))
	requireNoMessage(t, s)
	requireNoMessage(t, future)
}

func TestHub_CatchUpSlowConsumer(t *testing.T) {
	r, h, _ := newTestHub(t, 1)
	s := NewSink(1)
	_, err := r.Watch(Options{ID: 1, Table: testTable, Key: []byte("a")}, s)
	require.NoError(t, err)
	require.True(t, next(t, s).Created)

	// The sink holds one message: the rest is read back from the store as
	// the stream drains.
	for rev := uint64(2); rev <= 40; rev++ {
		commitTo(r, h, true, rev, put("a", "v", 2, int64(rev)))
	}
	require.Equal(t, seq(2, 40), collect(t, s, 39))

	// Once caught up, the watcher is live again.
	commitTo(r, h, true, 41, put("a", "v", 2, 41))
	require.Equal(t, []int64{41}, collect(t, s, 1))
	requireNoMessage(t, s)
}

func TestHub_CatchUpCompacted(t *testing.T) {
	r, h, _ := newTestHub(t, 10)
	_, s := watchOn(t, r, Options{ID: 1, Key: []byte("a")})
	storeOf(r).floor = 30
	commitTo(r, h, false, 40, put("a", "1", 40, 40))
	m := next(t, s)
	require.True(t, m.Canceled)
	require.Equal(t, reasonCompacted, m.Reason)
	require.Equal(t, uint64(31), m.CompactRevision)
}

func TestHub_Capturing(t *testing.T) {
	r, h, _ := newTestHub(t, 1)
	require.False(t, h.Capturing(), "nothing is recorded without watchers")
	w, s := watchOn(t, r, Options{ID: 1, Key: []byte("a")})
	require.True(t, h.Capturing())
	w.Cancel()
	require.True(t, next(t, s).Canceled)
	require.False(t, h.Capturing())
}

func TestHub_Closed(t *testing.T) {
	r, h, _ := newTestHub(t, 1)
	_, s := watchOn(t, r, Options{ID: 1, Key: []byte("a")})
	h.Closed()
	m := next(t, s)
	require.True(t, m.Canceled)
	require.Equal(t, reasonClosed, m.Reason)

	_, err := r.Watch(Options{Table: testTable, Key: []byte("a")}, NewSink(0))
	require.ErrorIs(t, err, ErrNotServed)

	// A restarted state machine gets a new hub.
	h2 := r.Observer(1, testTable).(*Hub)
	require.NotSame(t, h, h2)
	h2.Committed(fsm.Commit{Revision: 1})
	require.Eventually(t, func() bool {
		_, err := r.Watch(Options{Table: testTable, Key: []byte("a")}, NewSink(0))
		return err == nil
	}, time.Second, time.Millisecond)
}

func TestRegistry_CheckServing(t *testing.T) {
	r, _, res := newTestHub(t, 1)
	_, s := watchOn(t, r, Options{ID: 1, Key: []byte("a")})

	res.set(testTable, 2)
	r.checkServing()
	m := next(t, s)
	require.True(t, m.Canceled)
	require.Equal(t, reasonReplaced, m.Reason)

	res.set(testTable, 1)
	_, s = watchOn(t, r, Options{ID: 2, Key: []byte("a")})
	res.set(testTable, 0)
	r.checkServing()
	require.Equal(t, reasonDeleted, next(t, s).Reason)
}

func TestRegistry_NotServed(t *testing.T) {
	r, _, res := newTestHub(t, 1)
	res.set("other", 7)
	_, err := r.Watch(Options{Table: "other", Key: []byte("a")}, NewSink(0))
	require.ErrorIs(t, err, ErrNotServed)
	_, err = r.Watch(Options{Table: "missing", Key: []byte("a")}, NewSink(0))
	require.ErrorIs(t, err, serrors.ErrTableNotFound)
}

func TestRegistry_Close(t *testing.T) {
	r, _, _ := newTestHub(t, 1)
	_, s := watchOn(t, r, Options{ID: 1, Key: []byte("a")})
	r.Close()
	require.Equal(t, reasonShutdown, next(t, s).Reason)
	_, err := r.Watch(Options{Table: testTable, Key: []byte("a")}, NewSink(0))
	require.ErrorIs(t, err, ErrClosed)
	require.Nil(t, r.Observer(1, testTable))
}

func TestHub_Overflow(t *testing.T) {
	r, h, _ := newTestHub(t, 1)
	_, s := watchOn(t, r, Options{ID: 1, Key: []byte("a")})

	// Block the loop on the hub lock right after it took the first commit, so
	// that the following commits fill the queue and then overflow.
	h.mu.Lock()
	commitTo(r, h, true, 2, put("a", "v", 2, 2))
	require.Eventually(t, func() bool {
		h.qmu.Lock()
		defer h.qmu.Unlock()
		return len(h.pending) == 0
	}, time.Second, time.Millisecond)
	last := uint64(maxPendingCommits + 12)
	for rev := uint64(3); rev <= last; rev++ {
		commitTo(r, h, true, rev, put("a", "v", 2, int64(rev)))
	}
	h.qmu.Lock()
	require.True(t, h.overflow)
	h.qmu.Unlock()
	h.mu.Unlock()

	// Queued commits are delivered live, the overflowed ones from the store.
	require.Equal(t, seq(2, int64(last)), collect(t, s, int(last-1)))
	requireNoMessage(t, s)
}

// A start-now watcher starts after commits handed over but not processed yet.
func TestHub_StartAfterHandedOverCommit(t *testing.T) {
	r, h, _ := newTestHub(t, 5)
	// Simulate a commit at revision 8 that is queued but not processed.
	h.committed.Store(8)

	w := NewSink(0)
	_, err := r.Watch(Options{ID: 1, Table: testTable, Key: []byte("a")}, w)
	require.NoError(t, err)
	m := next(t, w)
	require.True(t, m.Created)
	require.Equal(t, uint64(8), m.Revision)

	h.Committed(commit(8, put("a", "1", 8, 8)))
	requireNoMessage(t, w)
	h.Committed(commit(9, put("a", "2", 8, 9)))
	m = next(t, w)
	require.Len(t, m.Events, 1)
	require.Equal(t, int64(9), m.Events[0].Kv.ModRevision)
}

// Every watcher on a stream shares its sink. A drain must wake all of them,
// not only one: a woken watcher may have nothing to queue.
func TestSink_RoomWakesEveryWaiter(t *testing.T) {
	s := NewSink(0)
	require.True(t, s.offer(Message{WatchID: 1, Events: []*armadapb.Event{put("a", "v", 1, 1)}}, 100))
	woken := make(chan bool, 3)
	for range 3 {
		go func() { woken <- s.waitRoom(make(chan struct{})) }()
	}
	time.Sleep(20 * time.Millisecond)
	_, err := s.Next(context.Background())
	require.NoError(t, err)
	for range 3 {
		select {
		case ok := <-woken:
			require.True(t, ok)
		case <-time.After(time.Second):
			t.Fatal("a waiter was not woken by the drain")
		}
	}
	s.Close()
	s.Close()
}

// A byte-bounded scan can stop inside a captured commit that spans several
// revisions. Switching to the ring must not replay the revisions the scan
// already delivered.
func TestHub_PromoteFromInsideACommit(t *testing.T) {
	r, h, _ := newTestHub(t, 10)
	w, s := watchOn(t, r, Options{ID: 1, Key: []byte{0}, RangeEnd: []byte{0}})

	var events []*armadapb.Event
	for rev := int64(11); rev <= 20; rev++ {
		events = append(events, put(fmt.Sprintf("k%d", rev), "v", rev, rev))
	}
	h.mu.Lock()
	h.ring = []fsm.Commit{commit(20, events...)}
	h.ringBase = 10
	h.revision = 20
	w.state = stateUnsynced
	w.next = 16
	w.catchingUp = true
	require.True(t, h.promoteLocked(w))
	h.mu.Unlock()

	require.Equal(t, seq(16, 20), collect(t, s, 5))
	requireNoMessage(t, s)
}

// Catch-up reads bounded windows of revisions, so a long backlog is not
// re-sized from its start on every step.
func TestHub_CatchUpWindows(t *testing.T) {
	r, h, _ := newTestHub(t, 1)
	_, s := watchOn(t, r, Options{ID: 1, Key: []byte("a")})
	const last = 3 * catchUpWindow
	commitTo(r, h, false, last, put("a", "1", 100, 100), put("a", "2", 100, last))
	require.Equal(t, []int64{100, last}, collect(t, s, 2))

	st := storeOf(r)
	st.mu.Lock()
	defer st.mu.Unlock()
	require.Greater(t, len(st.requests), 1, "the backlog is read in several windows")
	require.LessOrEqual(t, st.requests[0].To-st.requests[0].From+1, uint64(catchUpWindow))
	for i := 1; i < len(st.requests); i++ {
		require.Equal(t, st.requests[i-1].To+1, st.requests[i].From, "windows are contiguous")
	}
}

// An overflow keeps the floor of the commits it folds: a replay that overflowed
// still cancels watchers with the replay floor, and later watchers cannot
// start below it.
func TestHub_OverflowKeepsFloor(t *testing.T) {
	r, h, _ := newTestHub(t, 1)
	_, s := watchOn(t, r, Options{ID: 1, Key: []byte("a")})

	h.mu.Lock()
	h.Committed(commit(2))
	require.Eventually(t, func() bool {
		h.qmu.Lock()
		defer h.qmu.Unlock()
		return len(h.pending) == 0
	}, time.Second, time.Millisecond)
	for rev := uint64(3); rev <= maxPendingCommits+10; rev++ {
		h.Committed(commit(rev))
	}
	// The replay overflows: it is folded into the overflow marker.
	h.Committed(fsm.Commit{Revision: 2000, Rewritten: true, Floor: 1900})
	h.qmu.Lock()
	require.True(t, h.overflow)
	h.qmu.Unlock()
	h.mu.Unlock()

	m := next(t, s)
	require.True(t, m.Canceled)
	require.Equal(t, uint64(1901), m.CompactRevision)

	_, err := r.Watch(Options{Table: testTable, Key: []byte("a"), StartRevision: 1500}, NewSink(0))
	var compacted *CompactedError
	require.ErrorAs(t, err, &compacted)
	require.Equal(t, uint64(1901), compacted.CompactRevision)
}

func TestHub_Progress(t *testing.T) {
	r, h, _ := newTestHub(t, 1)
	_, quiet := watchOn(t, r, Options{ID: 1, Key: []byte("a"), ProgressNotify: true})
	_, busy := watchOn(t, r, Options{ID: 2, Key: []byte("b"), ProgressNotify: true})
	_, silent := watchOn(t, r, Options{ID: 3, Key: []byte("a")})

	commitTo(r, h, true, 5, put("b", "1", 5, 5))
	require.Len(t, next(t, busy).Events, 1)
	h.notifyProgress()

	// Only the watcher that asked for progress and saw no events gets one.
	m := next(t, quiet)
	require.Empty(t, m.Events)
	require.False(t, m.Created || m.Canceled)
	require.Equal(t, uint64(5), m.Revision)
	requireNoMessage(t, busy)
	requireNoMessage(t, silent)

	// The next tick reaches the busy watcher too.
	h.notifyProgress()
	require.Equal(t, uint64(5), next(t, busy).Revision)
}

func TestHub_RequestProgress(t *testing.T) {
	r, h, _ := newTestHub(t, 1)
	for rev := uint64(2); rev <= 6; rev++ {
		commitTo(r, h, true, rev, put("a", "v", 2, int64(rev)))
	}
	require.Eventually(t, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.revision == 6
	}, time.Second, time.Millisecond)

	w, s := watchOn(t, r, Options{ID: 1, Key: []byte("a")})
	w.RequestProgress()
	m := next(t, s)
	require.Empty(t, m.Events)
	require.Equal(t, uint64(6), m.Revision)

	// A watcher still reading history answers once it has caught up, so the
	// progress revision never runs ahead of its events.
	commitTo(r, h, false, 8, put("a", "v", 2, 8))
	require.Eventually(t, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.revision == 8
	}, time.Second, time.Millisecond)
	hist, hs := watchOn(t, r, Options{ID: 2, Key: []byte("a"), StartRevision: 3})
	hist.RequestProgress()
	var revs []int64
	for {
		m := next(t, hs)
		if len(m.Events) == 0 {
			require.Equal(t, uint64(8), m.Revision)
			break
		}
		for _, ev := range m.Events {
			revs = append(revs, ev.Kv.ModRevision)
		}
	}
	require.Equal(t, []int64{3, 4, 5, 6, 8}, revs)
}

func TestRegistry_Metrics(t *testing.T) {
	r, h, _ := newTestHub(t, 1)
	gauge := func(state string) float64 {
		return testutil.ToFloat64(r.metrics.watchers.WithLabelValues(state))
	}
	w, s := watchOn(t, r, Options{ID: 1, Key: []byte("a")})
	require.InDelta(t, 1, gauge("synced"), 0)
	commitTo(r, h, true, 2, put("a", "v", 2, 2))
	next(t, s)
	require.InDelta(t, 1, testutil.ToFloat64(r.metrics.events), 0)

	w.Cancel()
	next(t, s)
	require.InDelta(t, 0, gauge("synced"), 0)
	require.InDelta(t, 1, testutil.ToFloat64(r.metrics.canceled.WithLabelValues("client")), 0)
	require.Positive(t, testutil.CollectAndCount(r))
}
