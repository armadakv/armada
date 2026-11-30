// Copyright JAMF Software, LLC

package pebble

import (
	tablekey "github.com/armadakv/armada/storage/table/key"
	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/sstable"
)

const (
	// mvccSeqnoPropertyName is the name of the block property that records the
	// [min, max) interval of MVCC seqnos present in each SST block and table.
	// This name must be stable — it is persisted in SST metadata.
	mvccSeqnoPropertyName = "armada.mvcc.seqno"

	// v2KeyVersion is the first byte of a V2 physical key header.
	v2KeyVersion = byte(0x02)

	// v2SeqLen is the number of bytes used to encode the inverted MVCC seqno.
	v2SeqLen       = 8
	v2CreateSeqLen = 8
	v2KindLen      = 1
)

// mvccSeqnoMapper implements sstable.IntervalMapper. For every V2 user key it
// decodes the MVCC seqno before the creation metadata and record kind and
// maps it to the half-open interval [seqno, seqno+1). System keys and
// non-V2 keys are ignored (empty interval).
type mvccSeqnoMapper struct{}

// MapPointKey implements sstable.IntervalMapper.
func (m mvccSeqnoMapper) MapPointKey(ikey sstable.InternalKey, _ []byte) (sstable.BlockInterval, error) {
	uk := ikey.UserKey
	// Minimum meaningful V2 key includes its complete metadata suffix.
	if len(uk) < 4+1+1+v2SeqLen+v2CreateSeqLen+v2KindLen || uk[0] != v2KeyVersion {
		return sstable.BlockInterval{}, nil
	}
	decoded, err := tablekey.DecodeBytes(uk)
	if err != nil {
		return sstable.BlockInterval{}, err
	}
	return sstable.BlockInterval{Lower: decoded.Seqno, Upper: decoded.Seqno + 1}, nil
}

// MapRangeKeys implements sstable.IntervalMapper. Range keys are not MVCC
// versioned in our schema, so we return an empty interval.
func (m mvccSeqnoMapper) MapRangeKeys(_ sstable.Span) (sstable.BlockInterval, error) {
	return sstable.BlockInterval{}, nil
}

// NewMVCCSeqnoCollector returns a BlockPropertyCollector factory function
// suitable for use in pebble.Options.BlockPropertyCollectors. Each SST block
// and table will be annotated with the [min, max) interval of MVCC seqnos
// present in its V2 user keys.
func NewMVCCSeqnoCollector() func() pebble.BlockPropertyCollector {
	return func() pebble.BlockPropertyCollector {
		return sstable.NewBlockIntervalCollector(
			mvccSeqnoPropertyName,
			mvccSeqnoMapper{},
			nil, // no suffix replacement needed
		)
	}
}

// WithMVCCBlockPropertyCollector adds the MVCC seqno block property collector
// to the pebble options, enabling per-block seqno range tracking in all SSTs
// written by this database instance.
func WithMVCCBlockPropertyCollector() Option {
	return &funcOption{func(options *pebble.Options) {
		options.BlockPropertyCollectors = append(
			options.BlockPropertyCollectors,
			NewMVCCSeqnoCollector(),
		)
	}}
}
