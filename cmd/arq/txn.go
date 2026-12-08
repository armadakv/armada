// Copyright Armada Contributors

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/armadakv/armada/armadapb"
	"github.com/urfave/cli/v3"
)

var comparisonOperandPattern = regexp.MustCompile(`^(==|=|!=|>|<)\s*(.*)$`)

const txnDocumentation = `

# TRANSACTION INPUT

Transactions contain ordered ` + "`cmp`" + `, ` + "`then`" + `, and optional ` + "`else`" + ` sections:

` + "```text" + `
cmp
value("status") = "pending"
mod("status") = 42
then
put --prev-kv "status" "ready"
get "status"
else
get "status"
` + "```" + `

Comparisons (all must hold for ` + "`then`" + ` to run, otherwise ` + "`else`" + ` runs):

- ` + "`value(KEY) OP VALUE`" + ` compares the key's value.
- ` + "`create(KEY) OP REVISION`" + ` compares the key's creation revision; ` + "`create(KEY) = 0`" + ` holds when the key is absent.
- ` + "`mod(KEY) OP REVISION`" + ` compares the key's last modification revision, e.g. for compare-and-swap.
- ` + "`exists(KEY)`" + ` holds when the key exists.

` + "`OP`" + ` is ` + "`=`" + ` (or ` + "`==`" + `), ` + "`!=`" + `, ` + "`>`" + `, or ` + "`<`" + `. Every comparison also takes a range end, ` + "`value(KEY, RANGE_END)`" + `,
to compare every key in ` + "`[KEY, RANGE_END)`" + `; ` + "`exists(KEY, RANGE_END)`" + ` holds when any key in the range exists.
A missing key has creation and modification revision 0.

Operations, with their options before the key:

- ` + "`get [--prefix | --from-key] [--keys-only | --count-only] KEY [RANGE_END]`" + `
- ` + "`put [--prev-kv] KEY VALUE`" + `
- ` + "`delete [--prefix | --from-key] [--prev-kv] KEY [RANGE_END]`" + `

Quote keys and values containing whitespace, commas, or parentheses. Lines beginning with ` + "`#`" + ` and blank lines are ignored.
`

var txnCmd = &cli.Command{
	Name:  "txn",
	Usage: "Execute an atomic transaction.",
	Description: `Read an etcd-style transaction from stdin or --file. Input is split into cmp, then,
and else sections. Each section starts with its name on a line by itself. Comparisons are
value(KEY) OP VALUE, create(KEY) OP REVISION, mod(KEY) OP REVISION, and exists(KEY), where OP is
=, !=, >, or <; each also accepts a range end, e.g. exists(KEY, RANGE_END). Operations are
get [--prefix|--from-key] [--keys-only|--count-only] KEY [RANGE_END], put [--prev-kv] KEY VALUE,
and delete [--prefix|--from-key] [--prev-kv] KEY [RANGE_END]. Empty cmp and else sections are allowed.

Example:
  cmp
  value("status") = "pending"
  then
  put --prev-kv "status" "ready"
  get "status"
  else
  get "status"`,
	Flags: []cli.Flag{
		&cli.StringFlag{Name: "file", Aliases: []string{"f"}, Usage: "Read the transaction from a file instead of stdin; use - for stdin."},
	},
	Action: func(ctx context.Context, c *cli.Command) error {
		if k.String("table") == "" {
			return cli.Exit("--table must be provided", 1)
		}
		if c.Args().Len() != 0 {
			return cli.Exit("txn does not accept positional arguments; use --file", 1)
		}

		input := io.Reader(os.Stdin)
		var file *os.File
		if path := c.String("file"); path != "" && path != "-" {
			var err error
			file, err = os.Open(path)
			if err != nil {
				return err
			}
			defer file.Close()
			input = file
		} else if path == "" {
			if info, err := os.Stdin.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
				fmt.Fprintln(os.Stderr, "Enter cmp, then, and else sections; press Ctrl-D when finished:")
			}
		}

		request, err := parseTxn(input, k.String("table"))
		if err != nil {
			return cli.Exit(err.Error(), 1)
		}
		conn, err := dial()
		if err != nil {
			return err
		}
		defer conn.Close()
		requestCtx, cancel := commandContext(ctx)
		defer cancel()
		response, err := armadapb.NewKVClient(conn).Txn(requestCtx, request)
		if err != nil {
			return err
		}
		if k.String("write-out") == "json" {
			return writeJSON(os.Stdout, response)
		}
		return writeTxnSimple(os.Stdout, request, response)
	},
}

type txnSection uint8

const (
	txnSectionNone txnSection = iota
	txnSectionCompare
	txnSectionSuccess
	txnSectionFailure
)

func parseTxn(r io.Reader, table string) (*armadapb.TxnRequest, error) {
	request := &armadapb.TxnRequest{Table: []byte(table)}
	section := txnSectionNone
	seenCompare := false
	seenSuccess := false
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for lineNumber := 1; scanner.Scan(); lineNumber++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		switch strings.ToLower(line) {
		case "cmp", "compare":
			if seenCompare || seenSuccess {
				return nil, fmt.Errorf("line %d: cmp section is out of order", lineNumber)
			}
			seenCompare = true
			section = txnSectionCompare
			continue
		case "then", "success":
			if !seenCompare || seenSuccess {
				return nil, fmt.Errorf("line %d: then section is out of order", lineNumber)
			}
			seenSuccess = true
			section = txnSectionSuccess
			continue
		case "else", "failure":
			if !seenSuccess || section == txnSectionFailure {
				return nil, fmt.Errorf("line %d: else section is out of order", lineNumber)
			}
			section = txnSectionFailure
			continue
		}

		switch section {
		case txnSectionCompare:
			comparison, err := parseComparison(line)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", lineNumber, err)
			}
			request.Compare = append(request.Compare, comparison)
		case txnSectionSuccess, txnSectionFailure:
			op, err := parseTxnOperation(line)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", lineNumber, err)
			}
			if section == txnSectionSuccess {
				request.Success = append(request.Success, op)
			} else {
				request.Failure = append(request.Failure, op)
			}
		default:
			return nil, fmt.Errorf("line %d: expected cmp section", lineNumber)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if !seenCompare {
		return nil, fmt.Errorf("transaction is missing cmp section")
	}
	if !seenSuccess {
		return nil, fmt.Errorf("transaction is missing then section")
	}
	return request, nil
}

func parseComparison(line string) (*armadapb.Compare, error) {
	open := strings.IndexByte(line, '(')
	closing := closingParen(line, open)
	if open <= 0 || closing < 0 {
		return nil, fmt.Errorf("invalid comparison %q", line)
	}
	target := strings.ToLower(strings.TrimSpace(line[:open]))
	args, err := splitArguments(line[open+1 : closing])
	if err != nil {
		return nil, fmt.Errorf("invalid comparison %q: %w", line, err)
	}
	if len(args) < 1 || len(args) > 2 || args[0] == "" {
		return nil, fmt.Errorf("comparison %q needs a key and an optional range end", line)
	}
	compare := &armadapb.Compare{Key: []byte(args[0])}
	if len(args) == 2 {
		compare.RangeEnd = []byte(args[1])
	}
	rest := strings.TrimSpace(line[closing+1:])

	if target == "exists" {
		if rest != "" {
			return nil, fmt.Errorf("exists(...) takes no operator: %q", line)
		}
		// A VALUE comparison without a value is the server's existence check.
		compare.Target = armadapb.Compare_VALUE
		compare.Result = armadapb.Compare_EQUAL
		return compare, nil
	}

	matches := comparisonOperandPattern.FindStringSubmatch(rest)
	if matches == nil {
		return nil, fmt.Errorf("invalid comparison %q", line)
	}
	switch matches[1] {
	case "=", "==":
		compare.Result = armadapb.Compare_EQUAL
	case "!=":
		compare.Result = armadapb.Compare_NOT_EQUAL
	case ">":
		compare.Result = armadapb.Compare_GREATER
	case "<":
		compare.Result = armadapb.Compare_LESS
	}
	operand, err := parseSingleValue(matches[2])
	if err != nil {
		return nil, fmt.Errorf("invalid comparison value: %w", err)
	}
	switch target {
	case "value":
		compare.Target = armadapb.Compare_VALUE
		compare.TargetUnion = &armadapb.Compare_Value{Value: []byte(operand)}
	case "create", "mod":
		revision, err := strconv.ParseInt(operand, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid revision %q in %q", operand, line)
		}
		if target == "create" {
			compare.Target = armadapb.Compare_CREATE
			compare.TargetUnion = &armadapb.Compare_CreateRevision{CreateRevision: revision}
		} else {
			compare.Target = armadapb.Compare_MOD
			compare.TargetUnion = &armadapb.Compare_ModRevision{ModRevision: revision}
		}
	default:
		return nil, fmt.Errorf("unsupported comparison %q; use value, create, mod, or exists", target)
	}
	return compare, nil
}

// closingParen returns the index of the parenthesis closing the one at open, skipping quoted text,
// or -1.
func closingParen(line string, open int) int {
	if open < 0 {
		return -1
	}
	var quote rune
	escaped := false
	for i, r := range line[open+1:] {
		switch {
		case escaped:
			escaped = false
		case r == '\\':
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ')':
			return open + 1 + i
		}
	}
	return -1
}

// splitArguments splits comparison arguments on commas outside quotes and unquotes each.
func splitArguments(input string) ([]string, error) {
	if strings.TrimSpace(input) == "" {
		return nil, nil
	}
	var parts []string
	var quote rune
	escaped := false
	start := 0
	for i, r := range input {
		switch {
		case escaped:
			escaped = false
		case r == '\\':
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ',':
			parts = append(parts, input[start:i])
			start = i + 1
		}
	}
	parts = append(parts, input[start:])
	args := make([]string, 0, len(parts))
	for _, part := range parts {
		arg, err := parseSingleValue(part)
		if err != nil {
			return nil, err
		}
		args = append(args, arg)
	}
	return args, nil
}

func parseSingleValue(input string) (string, error) {
	words, err := splitWords(strings.TrimSpace(input))
	if err != nil {
		return "", err
	}
	if len(words) != 1 {
		return "", fmt.Errorf("expected one value")
	}
	return words[0], nil
}

// operationOptions splits the leading --options of an operation from its arguments.
func operationOptions(words []string, allowed ...string) (map[string]bool, []string, error) {
	options := map[string]bool{}
	i := 0
	for ; i < len(words) && strings.HasPrefix(words[i], "--"); i++ {
		if words[i] == "--" {
			return options, words[i+1:], nil
		}
		name := strings.TrimPrefix(words[i], "--")
		if !slices.Contains(allowed, name) {
			return nil, nil, fmt.Errorf("unsupported option %q", words[i])
		}
		options[name] = true
	}
	return options, words[i:], nil
}

// operationRangeEnd resolves the range end of a get or delete operation from its arguments and
// --prefix/--from-key options.
func operationRangeEnd(name string, args []string, options map[string]bool) ([]byte, error) {
	if len(args) < 1 || len(args) > 2 || args[0] == "" {
		return nil, fmt.Errorf("%s requires KEY and optional RANGE_END", name)
	}
	if options["prefix"] && options["from-key"] {
		return nil, fmt.Errorf("%s: only one of --prefix and --from-key may be used", name)
	}
	switch {
	case len(args) == 2:
		if options["prefix"] || options["from-key"] {
			return nil, fmt.Errorf("%s: an explicit RANGE_END cannot be used with --prefix or --from-key", name)
		}
		return []byte(args[1]), nil
	case options["prefix"]:
		return prefixRangeEnd([]byte(args[0])), nil
	case options["from-key"]:
		return []byte{0}, nil
	}
	return nil, nil
}

func parseTxnOperation(line string) (*armadapb.RequestOp, error) {
	words, err := splitWords(line)
	if err != nil {
		return nil, err
	}
	if len(words) == 0 {
		return nil, fmt.Errorf("operation must not be empty")
	}
	name := strings.ToLower(words[0])
	switch name {
	case "get", "query":
		options, args, err := operationOptions(words[1:], "prefix", "from-key", "keys-only", "count-only")
		if err != nil {
			return nil, err
		}
		if options["keys-only"] && options["count-only"] {
			return nil, fmt.Errorf("get: --keys-only and --count-only cannot be used together")
		}
		rangeEnd, err := operationRangeEnd("get", args, options)
		if err != nil {
			return nil, err
		}
		op := &armadapb.RequestOp_Range{
			Key:       []byte(args[0]),
			RangeEnd:  rangeEnd,
			KeysOnly:  options["keys-only"],
			CountOnly: options["count-only"],
		}
		return &armadapb.RequestOp{Request: &armadapb.RequestOp_RequestRange{RequestRange: op}}, nil
	case "put":
		options, args, err := operationOptions(words[1:], "prev-kv")
		if err != nil {
			return nil, err
		}
		if len(args) != 2 || args[0] == "" {
			return nil, fmt.Errorf("put requires KEY and VALUE")
		}
		op := &armadapb.RequestOp_Put{Key: []byte(args[0]), Value: []byte(args[1]), PrevKv: options["prev-kv"]}
		return &armadapb.RequestOp{Request: &armadapb.RequestOp_RequestPut{RequestPut: op}}, nil
	case "delete", "del", "rm":
		options, args, err := operationOptions(words[1:], "prefix", "from-key", "prev-kv")
		if err != nil {
			return nil, err
		}
		rangeEnd, err := operationRangeEnd("delete", args, options)
		if err != nil {
			return nil, err
		}
		op := &armadapb.RequestOp_DeleteRange{Key: []byte(args[0]), RangeEnd: rangeEnd, Count: true, PrevKv: options["prev-kv"]}
		return &armadapb.RequestOp{Request: &armadapb.RequestOp_RequestDeleteRange{RequestDeleteRange: op}}, nil
	default:
		return nil, fmt.Errorf("unsupported operation %q", words[0])
	}
}

func splitWords(input string) ([]string, error) {
	var words []string
	var word strings.Builder
	var quote rune
	escaped := false
	started := false
	flush := func() {
		if started {
			words = append(words, word.String())
			word.Reset()
			started = false
		}
	}
	for _, r := range input {
		if escaped {
			word.WriteRune(r)
			escaped = false
			started = true
			continue
		}
		if r == '\\' {
			escaped = true
			started = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				word.WriteRune(r)
			}
			started = true
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
			started = true
		case ' ', '\t', '\r', '\n':
			flush()
		default:
			word.WriteRune(r)
			started = true
		}
	}
	if escaped {
		return nil, fmt.Errorf("trailing escape")
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote")
	}
	flush()
	return words, nil
}

// writeTxnSimple writes the responses of the branch that ran. Each response belongs to the operation at the
// same position in that branch, whose options decide how a range result is printed.
func writeTxnSimple(w io.Writer, request *armadapb.TxnRequest, response *armadapb.TxnResponse) error {
	ops := request.GetFailure()
	if response.GetSucceeded() {
		ops = request.GetSuccess()
	}
	if response.GetSucceeded() {
		if _, err := fmt.Fprintln(w, "SUCCESS"); err != nil {
			return err
		}
	} else if _, err := fmt.Fprintln(w, "FAILURE"); err != nil {
		return err
	}
	for i, op := range response.GetResponses() {
		if result := op.GetResponseRange(); result != nil {
			var get *armadapb.RequestOp_Range
			if i < len(ops) {
				get = ops[i].GetRequestRange()
			}
			if err := writeRangeSimple(w, &armadapb.RangeResponse{Kvs: result.GetKvs(), More: result.GetMore(), Count: result.GetCount()}, get.GetKeysOnly(), get.GetCountOnly(), false); err != nil {
				return err
			}
			continue
		}
		if result := op.GetResponsePut(); result != nil {
			if result.GetPrevKv() != nil {
				if err := writePreviousKVs(w, []*armadapb.KeyValue{result.GetPrevKv()}); err != nil {
					return err
				}
			}
			continue
		}
		if result := op.GetResponseDeleteRange(); result != nil {
			if err := writePreviousKVs(w, result.GetPrevKvs()); err != nil {
				return err
			}
			if _, err := fmt.Fprintln(w, result.GetDeleted()); err != nil {
				return err
			}
		}
	}
	return nil
}
