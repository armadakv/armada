// Copyright JAMF Software, LLC

package pebble

import (
	"math"

	tablekey "github.com/armadakv/armada/storage/table/key"
	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/sstable"
)

const (
	// mvccUserSeqnoPropertyName is the name of the block property that records the [min, max)
	// interval of MVCC seqnos of the user keys in each SST block and table. System keys do not
	// contribute: their seqno 0 would widen the interval of every block and table holding one.
	// The name is persisted in SST metadata and must stay stable.
	mvccUserSeqnoPropertyName = "armada.mvcc.seqno.user"

	// mvccUserCreateSeqnoPropertyName records the [min, max) interval of creation revisions of
	// user keys, to prune scans by min_create_revision. Persisted in SST metadata, must stay stable.
	mvccUserCreateSeqnoPropertyName = "armada.mvcc.create.user"

	// v2KeyVersion is the first byte of a V2 physical key header.
	v2KeyVersion = byte(0x02)

	// v2SeqLen is the number of bytes used to encode the inverted MVCC seqno.
	v2SeqLen       = 8
	v2CreateSeqLen = 8
	v2KindLen      = 1
)

// mapUserKey maps a V2 user key to the half-open interval [v, v+1) where v is picked from the
// decoded key. System keys and keys that are not V2 map to an empty interval.
func mapUserKey(ikey sstable.InternalKey, pick func(tablekey.Key) uint64) (sstable.BlockInterval, error) {
	uk := ikey.UserKey
	if len(uk) < 4+1+1+v2SeqLen+v2CreateSeqLen+v2KindLen || uk[0] != v2KeyVersion {
		return sstable.BlockInterval{}, nil
	}
	decoded, err := tablekey.DecodeBytes(uk)
	if err != nil {
		return sstable.BlockInterval{}, err
	}
	if decoded.KeyType != tablekey.TypeUser {
		return sstable.BlockInterval{}, nil
	}
	v := pick(decoded)
	return sstable.BlockInterval{Lower: v, Upper: v + 1}, nil
}

// mvccUserSeqnoMapper maps every user key to its MVCC seqno. System and non-V2 keys
// map to an empty interval.
type mvccUserSeqnoMapper struct{}

// MapPointKey implements sstable.IntervalMapper.
func (m mvccUserSeqnoMapper) MapPointKey(ikey sstable.InternalKey, _ []byte) (sstable.BlockInterval, error) {
	return mapUserKey(ikey, func(k tablekey.Key) uint64 { return k.Seqno })
}

// MapRangeKeys implements sstable.IntervalMapper.
func (m mvccUserSeqnoMapper) MapRangeKeys(_ sstable.Span) (sstable.BlockInterval, error) {
	return sstable.BlockInterval{}, nil
}

// mvccUserCreateSeqnoMapper maps every user key to its creation revision.
type mvccUserCreateSeqnoMapper struct{}

// MapPointKey implements sstable.IntervalMapper.
func (m mvccUserCreateSeqnoMapper) MapPointKey(ikey sstable.InternalKey, _ []byte) (sstable.BlockInterval, error) {
	return mapUserKey(ikey, func(k tablekey.Key) uint64 { return k.CreateSeqno })
}

// MapRangeKeys implements sstable.IntervalMapper.
func (m mvccUserCreateSeqnoMapper) MapRangeKeys(_ sstable.Span) (sstable.BlockInterval, error) {
	return sstable.BlockInterval{}, nil
}

// NewMVCCUserSeqnoCollector returns a BlockPropertyCollector factory annotating
// each SST block and table with the [min, max) interval of MVCC seqnos of its V2
// user keys. SSTs written before this collector was registered have no such
// property; pebble then reads them in full, so enabling it is safe on an existing DB.
func NewMVCCUserSeqnoCollector() func() pebble.BlockPropertyCollector {
	return func() pebble.BlockPropertyCollector {
		return sstable.NewBlockIntervalCollector(
			mvccUserSeqnoPropertyName,
			mvccUserSeqnoMapper{},
			nil, // no suffix replacement needed
		)
	}
}

// NewMVCCUserSeqnoRangeFilter returns a BlockPropertyFilter that skips blocks and
// tables whose user-key seqno interval does not intersect [lower, upper).
//
// The filter acts on every stored version of a key, while revision bounds apply to
// the newest version only. Pruning is therefore only correct where hiding a
// version can never turn a non-match into a match: use it for a lower bound, see
// NewMinModRevisionFilter. With an upper bound it can hide the newest version of
// a key and make an older one look current.
func NewMVCCUserSeqnoRangeFilter(lower, upper uint64) pebble.BlockPropertyFilter {
	return sstable.NewBlockIntervalFilter(mvccUserSeqnoPropertyName, lower, upper, nil)
}

// NewMinModRevisionFilter returns a filter that skips every block and table whose
// user keys are all older than minRevision, for use in IterOptions.PointKeyFilters
// when scanning for keys whose latest modification revision is >= minRevision.
//
// This is safe: a skipped block holds only versions below minRevision, so the
// newest version of a matching key is never hidden, and when the newest version of
// a non-matching key is hidden, the older version that surfaces fails the bound too.
func NewMinModRevisionFilter(minRevision uint64) pebble.BlockPropertyFilter {
	return NewMVCCUserSeqnoRangeFilter(minRevision, math.MaxUint64)
}

// NewMVCCUserCreateSeqnoCollector returns a BlockPropertyCollector factory annotating each SST
// block and table with the [min, max) interval of creation revisions of its V2 user keys. As with
// the seqno property, SSTs written before it was registered carry no such property and are read
// in full.
func NewMVCCUserCreateSeqnoCollector() func() pebble.BlockPropertyCollector {
	return func() pebble.BlockPropertyCollector {
		return sstable.NewBlockIntervalCollector(
			mvccUserCreateSeqnoPropertyName,
			mvccUserCreateSeqnoMapper{},
			nil, // no suffix replacement needed
		)
	}
}

// NewMVCCUserCreateSeqnoRangeFilter returns a BlockPropertyFilter that skips blocks and tables
// whose user-key creation revisions do not intersect [lower, upper). Like the seqno filter it acts
// on every stored version of a key, while revision bounds apply to the newest one. Only a lower
// bound is used and verified, see NewMinCreateRevisionFilter.
func NewMVCCUserCreateSeqnoRangeFilter(lower, upper uint64) pebble.BlockPropertyFilter {
	return sstable.NewBlockIntervalFilter(mvccUserCreateSeqnoPropertyName, lower, upper, nil)
}

// NewMinCreateRevisionFilter returns a filter that skips every block and table whose user keys
// were all created before minRevision, for use in IterOptions.PointKeyFilters when scanning for keys
// whose latest version has a creation revision >= minRevision.
//
// It relies on the creation revision never decreasing along the versions of a key, oldest to
// newest, tombstones included. A put on a live key keeps its creation revision, a put on an absent
// or deleted key starts a new one at its own revision, and a delete keeps the creation revision of
// the incarnation it ends, so this holds for every write. Then a skipped block hides only
// versions created before minRevision, and when the newest version of a key is hidden, the older
// one that surfaces was created even earlier and fails the bound too.
func NewMinCreateRevisionFilter(minRevision uint64) pebble.BlockPropertyFilter {
	return NewMVCCUserCreateSeqnoRangeFilter(minRevision, math.MaxUint64)
}

// MVCCBlockPropertyCollectors returns the block property collectors of the table databases.
func MVCCBlockPropertyCollectors() []func() pebble.BlockPropertyCollector {
	return []func() pebble.BlockPropertyCollector{
		NewMVCCUserSeqnoCollector(),
		NewMVCCUserCreateSeqnoCollector(),
	}
}

// WithMVCCBlockPropertyCollector adds the MVCC block property collectors to the pebble options,
// enabling per-block revision range tracking in all SSTs written by this database instance.
func WithMVCCBlockPropertyCollector() Option {
	return &funcOption{func(options *pebble.Options) {
		options.BlockPropertyCollectors = append(options.BlockPropertyCollectors, MVCCBlockPropertyCollectors()...)
	}}
}
