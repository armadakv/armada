// Copyright Armada Contributors

package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/armadakv/armada/armadapb"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestParseTxn(t *testing.T) {
	input := `
# only update pending records
cmp
value("status key") = "pending value"
value("owner") != "nobody"
then
put "status key" ready
get "status key"
else
delete "status key"
`
	request, err := parseTxn(strings.NewReader(input), "users")
	require.NoError(t, err)
	require.Equal(t, []byte("users"), request.GetTable())
	require.Len(t, request.GetCompare(), 2)
	require.Equal(t, []byte("status key"), request.GetCompare()[0].GetKey())
	require.Equal(t, []byte("pending value"), request.GetCompare()[0].GetValue())
	require.Equal(t, armadapb.Compare_NOT_EQUAL, request.GetCompare()[1].GetResult())
	require.Len(t, request.GetSuccess(), 2)
	require.Equal(t, []byte("ready"), request.GetSuccess()[0].GetRequestPut().GetValue())
	require.Equal(t, []byte("status key"), request.GetSuccess()[1].GetRequestRange().GetKey())
	require.Len(t, request.GetFailure(), 1)
	require.Equal(t, []byte("status key"), request.GetFailure()[0].GetRequestDeleteRange().GetKey())
	require.True(t, request.GetFailure()[0].GetRequestDeleteRange().GetCount())
}

func TestParseTxnAllowsEmptyCompareAndFailure(t *testing.T) {
	request, err := parseTxn(strings.NewReader("cmp\nthen\nput key value\nelse\n"), "table")
	require.NoError(t, err)
	require.Empty(t, request.GetCompare())
	require.Len(t, request.GetSuccess(), 1)
	require.Empty(t, request.GetFailure())
}

func TestParseComparison(t *testing.T) {
	tests := []struct {
		line string
		want *armadapb.Compare
	}{
		{line: `value("k") = "v"`, want: &armadapb.Compare{Key: []byte("k"), Target: armadapb.Compare_VALUE, Result: armadapb.Compare_EQUAL, TargetUnion: &armadapb.Compare_Value{Value: []byte("v")}}},
		{line: `value("k") == ""`, want: &armadapb.Compare{Key: []byte("k"), Target: armadapb.Compare_VALUE, Result: armadapb.Compare_EQUAL, TargetUnion: &armadapb.Compare_Value{Value: []byte{}}}},
		{line: `value("a", "b") > "x"`, want: &armadapb.Compare{Key: []byte("a"), RangeEnd: []byte("b"), Target: armadapb.Compare_VALUE, Result: armadapb.Compare_GREATER, TargetUnion: &armadapb.Compare_Value{Value: []byte("x")}}},
		{line: `create("k") = 0`, want: &armadapb.Compare{Key: []byte("k"), Target: armadapb.Compare_CREATE, Result: armadapb.Compare_EQUAL, TargetUnion: &armadapb.Compare_CreateRevision{CreateRevision: 0}}},
		{line: `mod("k") != "42"`, want: &armadapb.Compare{Key: []byte("k"), Target: armadapb.Compare_MOD, Result: armadapb.Compare_NOT_EQUAL, TargetUnion: &armadapb.Compare_ModRevision{ModRevision: 42}}},
		{line: `MOD(k, l) < 7`, want: &armadapb.Compare{Key: []byte("k"), RangeEnd: []byte("l"), Target: armadapb.Compare_MOD, Result: armadapb.Compare_LESS, TargetUnion: &armadapb.Compare_ModRevision{ModRevision: 7}}},
		{line: `exists("john")`, want: &armadapb.Compare{Key: []byte("john"), Target: armadapb.Compare_VALUE, Result: armadapb.Compare_EQUAL}},
		{line: `exists("jack", "john")`, want: &armadapb.Compare{Key: []byte("jack"), RangeEnd: []byte("john"), Target: armadapb.Compare_VALUE, Result: armadapb.Compare_EQUAL}},
		{line: `value("a,(b)") = "c)"`, want: &armadapb.Compare{Key: []byte("a,(b)"), Target: armadapb.Compare_VALUE, Result: armadapb.Compare_EQUAL, TargetUnion: &armadapb.Compare_Value{Value: []byte("c)")}}},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			got, err := parseComparison(tt.line)
			require.NoError(t, err)
			require.True(t, proto.Equal(tt.want, got), "got %v", got)
		})
	}
}

func TestParseComparisonErrors(t *testing.T) {
	tests := []struct{ line, want string }{
		{line: `version("k") = 1`, want: "unsupported comparison"},
		{line: `mod("k") = abc`, want: "invalid revision"},
		{line: `exists("k") = "v"`, want: "takes no operator"},
		{line: `value() = "v"`, want: "needs a key"},
		{line: `value("a", "b", "c") = "v"`, want: "needs a key"},
		{line: `value("k" = "v"`, want: "invalid comparison"},
		{line: `value("k") ~ "v"`, want: "invalid comparison"},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			_, err := parseComparison(tt.line)
			require.ErrorContains(t, err, tt.want)
		})
	}
}

func TestParseTxnOperationOptions(t *testing.T) {
	op, err := parseTxnOperation(`put --prev-kv "jane" doe`)
	require.NoError(t, err)
	require.True(t, op.GetRequestPut().GetPrevKv())
	require.Equal(t, []byte("jane"), op.GetRequestPut().GetKey())

	op, err = parseTxnOperation(`get --count-only jack john`)
	require.NoError(t, err)
	require.True(t, op.GetRequestRange().GetCountOnly())
	require.Equal(t, []byte("john"), op.GetRequestRange().GetRangeEnd())

	op, err = parseTxnOperation(`get --prefix --keys-only brba:`)
	require.NoError(t, err)
	require.True(t, op.GetRequestRange().GetKeysOnly())
	require.Equal(t, []byte("brba;"), op.GetRequestRange().GetRangeEnd())

	op, err = parseTxnOperation(`get --to-key key_1`)
	require.NoError(t, err)
	require.Equal(t, []byte{0}, op.GetRequestRange().GetKey())
	require.Equal(t, []byte("key_1"), op.GetRequestRange().GetRangeEnd())

	op, err = parseTxnOperation(`delete --from-key --prev-kv k`)
	require.NoError(t, err)
	require.Equal(t, []byte{0}, op.GetRequestDeleteRange().GetRangeEnd())
	require.True(t, op.GetRequestDeleteRange().GetPrevKv())

	for line, want := range map[string]string{
		`put --count-only k v`:           "unsupported option",
		`get --keys-only --count-only k`: "cannot be used together",
		`get --prefix k l`:               "explicit range-end",
		`delete --prefix --from-key k`:   "only one of",
		`get --keys-only`:                "requires KEY",
	} {
		_, err := parseTxnOperation(line)
		require.ErrorContains(t, err, want, line)
	}
}

func TestWriteTxnSimpleCountOnly(t *testing.T) {
	request := &armadapb.TxnRequest{Success: []*armadapb.RequestOp{
		{Request: &armadapb.RequestOp_RequestRange{RequestRange: &armadapb.RequestOp_Range{Key: []byte("a"), CountOnly: true}}},
	}, Failure: []*armadapb.RequestOp{
		{Request: &armadapb.RequestOp_RequestRange{RequestRange: &armadapb.RequestOp_Range{Key: []byte("a"), KeysOnly: true}}},
	}}
	var output bytes.Buffer
	require.NoError(t, writeTxnSimple(&output, request, &armadapb.TxnResponse{Succeeded: true, Responses: []*armadapb.ResponseOp{
		{Response: &armadapb.ResponseOp_ResponseRange{ResponseRange: &armadapb.ResponseOp_Range{Count: 3}}},
	}}))
	require.Equal(t, "SUCCESS\n3\n", output.String())

	output.Reset()
	require.NoError(t, writeTxnSimple(&output, request, &armadapb.TxnResponse{Responses: []*armadapb.ResponseOp{
		{Response: &armadapb.ResponseOp_ResponseRange{ResponseRange: &armadapb.ResponseOp_Range{Kvs: []*armadapb.KeyValue{{Key: []byte("a")}}}}},
	}}))
	require.Equal(t, "FAILURE\na\n", output.String())
}

func TestParseTxnErrors(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "missing cmp", input: "then\nget key\n", want: "then section is out of order"},
		{name: "missing then", input: "cmp\nvalue(key) = value\n", want: "missing then"},
		{name: "bad comparison", input: "cmp\nkey = value\nthen\n", want: "invalid comparison"},
		{name: "bad operation", input: "cmp\nthen\nwatch key\n", want: "unsupported operation"},
		{name: "unterminated quote", input: "cmp\nthen\nput key \"value\n", want: "unterminated quote"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseTxn(strings.NewReader(tt.input), "table")
			require.ErrorContains(t, err, tt.want)
		})
	}
}

func TestWriteTxnSimple(t *testing.T) {
	response := &armadapb.TxnResponse{
		Succeeded: true,
		Responses: []*armadapb.ResponseOp{
			{Response: &armadapb.ResponseOp_ResponseRange{ResponseRange: &armadapb.ResponseOp_Range{Kvs: []*armadapb.KeyValue{{Key: []byte("key"), Value: []byte("value")}}}}},
			{Response: &armadapb.ResponseOp_ResponseDeleteRange{ResponseDeleteRange: &armadapb.ResponseOp_DeleteRange{Deleted: 2}}},
		},
	}
	request := &armadapb.TxnRequest{Success: []*armadapb.RequestOp{
		{Request: &armadapb.RequestOp_RequestRange{RequestRange: &armadapb.RequestOp_Range{Key: []byte("key")}}},
		{Request: &armadapb.RequestOp_RequestDeleteRange{RequestDeleteRange: &armadapb.RequestOp_DeleteRange{Key: []byte("key")}}},
	}}
	var output bytes.Buffer
	require.NoError(t, writeTxnSimple(&output, request, response))
	require.Equal(t, "SUCCESS\nkey\nvalue\n2\n", output.String())
}
