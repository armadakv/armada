// Copyright JAMF Software, LLC

package fsm

import (
	"bytes"
	"iter"

	"github.com/armadakv/armada/armadapb"
	rp "github.com/armadakv/armada/pebble"
	"github.com/armadakv/armada/storage/table/key"
	"github.com/cockroachdb/pebble/v2"
)

// iterNextUserKey advances piter past all MVCC versions of the current user key,
// positioning it on the first entry of the next distinct user key (or exhausting it).
// This is equivalent to NextPrefix but works even when NextPrefix is disallowed
// (e.g. when an upper bound is a versioned MVCC key).
//
// V2 keys are advanced with NextPrefix; any other key has a single version, so
// Next is enough. The iterator is only moved here, nothing is allocated.
func iterNextUserKey(piter *pebble.Iterator) bool {
	if piter.Key()[0] != key.V2 {
		return piter.Next()
	}
	return piter.NextPrefix()
}

// iterate until the provided pebble.Iterator is no longer valid or the limit is reached.
// Apply a function on the key/value pair in every iteration filling proto.RangeResponse.
func iterate(reader pebble.Reader, req *armadapb.RequestOp_Range) (iter.Seq[*armadapb.ResponseOp_Range], error) { //nolint:gocognit
	if err := validateRangeRevisionBounds(req); err != nil {
		return nil, err
	}
	opts, err := iterOptionsForBounds(req.Key, req.RangeEnd)
	if err != nil {
		return nil, err
	}
	// Skip blocks and tables whose keys are all older than a lower bound. Safe for lower bounds
	// only, see NewMinModRevisionFilter and NewMinCreateRevisionFilter: max bounds are not pruned.
	if req.MinModRevision > 0 {
		opts.PointKeyFilters = append(opts.PointKeyFilters, rp.NewMinModRevisionFilter(uint64(req.MinModRevision)))
	}
	if req.MinCreateRevision > 0 {
		opts.PointKeyFilters = append(opts.PointKeyFilters, rp.NewMinCreateRevisionFilter(uint64(req.MinCreateRevision)))
	}
	fill, sf := iterFuncsFromReq(req)
	limit := int(req.Limit)

	return func(yield func(*armadapb.ResponseOp_Range) bool) {
		piter, err := reader.NewIter(opts)
		if err != nil {
			return
		}
		defer func() {
			_ = piter.Close()
		}()
		response := &armadapb.ResponseOp_Range{}
		// If no results found yield and end immediately.
		if !piter.First() {
			yield(response)
			return
		}
		i := 0
		var responseSize uint64
		for {
			k, err := key.DecodeBytes(piter.Key())
			if err != nil {
				panic(err)
			}
			// Skip tombstoned keys — they represent MVCC deletes and must not
			// appear in range query results.
			if isTombstone(k) {
				if !iterNextUserKey(piter) {
					yield(response)
					return
				}
				continue
			}
			if err := validateRevision(k.CreateSeqno); err != nil {
				panic(err)
			}
			if err := validateRevision(k.Seqno); err != nil {
				panic(err)
			}
			if !matchesRevisionBounds(k, req) {
				if !iterNextUserKey(piter) {
					yield(response)
					return
				}
				continue
			}
			if i == limit && limit != 0 {
				response.More = true
				yield(response)
				return
			}
			// Track response size incrementally to avoid calling SizeVT() on every
			// iteration, which re-walks all accumulated KV pairs and makes large
			// range scans O(n²).
			entrySize := sf(k.Key, piter.ValueAndErr, k.CreateSeqno, k.Seqno)
			if responseSize+entrySize >= maxRangeSize {
				response.More = true
				if !yield(response) {
					return
				}
				response = &armadapb.ResponseOp_Range{}
				responseSize = 0
			}
			i++
			responseSize += entrySize
			fill(k.Key, piter.ValueAndErr, k.CreateSeqno, k.Seqno, response)
			// iterNextUserKey skips all older MVCC versions of the same user key,
			// positioning the iterator on the first entry of the next distinct
			// user key prefix.  This works even when NextPrefix is disallowed
			// by pebble (e.g. when the upper bound is a versioned MVCC key).
			if !iterNextUserKey(piter) {
				yield(response)
				return
			}
		}
	}, nil
}

func iterOptionsForBounds(low, high []byte) (*pebble.IterOptions, error) { //nolint:unparam
	lowBuf := bufferPool.Get()
	defer bufferPool.Put(lowBuf)
	if err := encodeUserKeyPrefix(lowBuf, low); err != nil {
		return nil, err
	}
	lowBuf.Truncate(lowBuf.Len() - key.V2SuffixLen)
	iterOptions := &pebble.IterOptions{
		LowerBound: make([]byte, lowBuf.Len()),
	}
	copy(iterOptions.LowerBound, lowBuf.Bytes())

	if bytes.Equal(high, wildcard) {
		iterOptions.UpperBound = append([]byte(nil), maxEncodedUserKey[:len(maxEncodedUserKey)-key.V2SuffixLen]...)
		iterOptions.UpperBound[len(iterOptions.UpperBound)-1] = 1
	} else {
		highBuf := bufferPool.Get()
		defer bufferPool.Put(highBuf)

		// Use MaxUint64 seqno so the upper bound starts at the latest version of the high key,
		// making the range exclusive of the high key's latest version and all older versions.
		if err := encodeUserKeyPrefix(highBuf, high); err != nil {
			return nil, err
		}
		highBuf.Truncate(highBuf.Len() - key.V2SuffixLen)
		iterOptions.UpperBound = make([]byte, highBuf.Len())
		copy(iterOptions.UpperBound, highBuf.Bytes())
	}

	return iterOptions, nil
}

type lazyValueOrErr func() ([]byte, error)

// fillEntriesFunc fills proto.RangeResponse response.
type fillEntriesFunc func(key []byte, value lazyValueOrErr, createSeqno, modSeqno uint64, response *armadapb.ResponseOp_Range)

// sizeEntriesFunc estimates entry size.
type sizeEntriesFunc func(key []byte, value lazyValueOrErr, createSeqno, modSeqno uint64) uint64

func iterFuncsFromReq(req *armadapb.RequestOp_Range) (fillEntriesFunc, sizeEntriesFunc) {
	switch {
	case req.KeysOnly:
		return addKeyOnly, sizeKeyOnly
	case req.CountOnly:
		return addCountOnly, sizeCountOnly
	default:
		return addKVPair, sizeKVPair
	}
}

// addKVPair adds a key/value pair from the provided iterator to the proto.RangeResponse.
func addKVPair(key []byte, value lazyValueOrErr, createSeqno, modSeqno uint64, response *armadapb.ResponseOp_Range) {
	val, _ := value()
	kv := &armadapb.KeyValue{
		Key:            make([]byte, len(key)),
		Value:          make([]byte, len(val)),
		CreateRevision: int64(createSeqno),
		ModRevision:    int64(modSeqno),
	}
	copy(kv.Key, key)
	copy(kv.Value, val)
	response.Kvs = append(response.Kvs, kv)
	response.Count = int64(len(response.Kvs))
}

// sizeKVPair returns the encoded protobuf size contribution for one KV pair
// in ResponseOp_Range, including both KeyValue and repeated-field framing.
func sizeKVPair(key []byte, value lazyValueOrErr, createSeqno, modSeqno uint64) uint64 {
	val, _ := value()
	return sizeRangeResponseKVEntry(len(key), len(val), createSeqno, modSeqno)
}

// addKeyOnly adds a key from the provided iterator to the proto.RangeResponse.
func addKeyOnly(key []byte, _ lazyValueOrErr, createSeqno, modSeqno uint64, response *armadapb.ResponseOp_Range) {
	kv := &armadapb.KeyValue{
		Key:            make([]byte, len(key)),
		CreateRevision: int64(createSeqno),
		ModRevision:    int64(modSeqno),
	}
	copy(kv.Key, key)
	response.Kvs = append(response.Kvs, kv)
	response.Count++
}

// sizeKeyOnly returns the encoded protobuf size contribution for one key-only
// KeyValue in ResponseOp_Range, including repeated-field framing.
func sizeKeyOnly(key []byte, _ lazyValueOrErr, createSeqno, modSeqno uint64) uint64 {
	return sizeRangeResponseKVEntry(len(key), 0, createSeqno, modSeqno)
}

// addCountOnly increments number of keys from the provided iterator to the proto.RangeResponse.
func addCountOnly(_ []byte, _ lazyValueOrErr, _, _ uint64, response *armadapb.ResponseOp_Range) {
	response.Count++
}

// sizeCountOnly for count the size remains constant.
func sizeCountOnly(_ []byte, _ lazyValueOrErr, _, _ uint64) uint64 {
	return uint64(0)
}

func sizeRangeResponseKVEntry(keyLen, valueLen int, createSeqno, modSeqno uint64) uint64 {
	kvSize := uint64(0)
	if keyLen > 0 {
		kvSize += 1 + uint64(keyLen) + sizeOfVarint(uint64(keyLen))
	}
	if valueLen > 0 {
		kvSize += 1 + uint64(valueLen) + sizeOfVarint(uint64(valueLen))
	}
	if createSeqno != 0 {
		kvSize += 1 + sizeOfVarint(createSeqno)
	}
	if modSeqno != 0 {
		kvSize += 1 + sizeOfVarint(modSeqno)
	}
	return 1 + kvSize + sizeOfVarint(kvSize)
}

func sizeOfVarint(x uint64) uint64 {
	n := uint64(1)
	for x >= 0x80 {
		x >>= 7
		n++
	}
	return n
}
