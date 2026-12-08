package oracle_test

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easyp-tech/easyp/internal/format/oracle"
	"github.com/easyp-tech/easyp/internal/format/syntax"
)

const corpusDir = "../testdata/compat"

type corpusCase struct {
	name, input string
	src         []byte
	// stderr is what the pinned buf printed when it rejected the input;
	// golden is its output otherwise.
	stderr, golden string
}

func corpus(t *testing.T) []corpusCase {
	t.Helper()
	var cases []corpusCase
	err := filepath.WalkDir(corpusDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".proto" {
			return err
		}
		name, err := filepath.Rel(corpusDir, path)
		if err != nil {
			return err
		}
		tc := corpusCase{name: filepath.ToSlash(name), input: path}
		if tc.src, err = os.ReadFile(path); err != nil {
			return err
		}
		base := strings.TrimSuffix(path, ".proto")
		if data, err := os.ReadFile(base + ".stderr"); err == nil {
			tc.stderr = string(data)
		} else if data, err := os.ReadFile(base + ".golden"); err == nil {
			tc.golden = string(data)
		} else {
			return fmt.Errorf("%s has no expected output: %w", path, err)
		}
		cases = append(cases, tc)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("empty corpus")
	}
	return cases
}

func parseOracle(t *testing.T, tc corpusCase) oracle.Result {
	t.Helper()
	res, err := oracle.Parse(filepath.Base(tc.input), tc.src)
	if err != nil {
		t.Fatalf("oracle: %v", err)
	}
	return res
}

// TestOracleReproducesReference checks that the oracle is the reference: on
// every corpus case it rejects what the pinned buf rejects, at the same first
// position, and otherwise prints the pinned buf's output.
func TestOracleReproducesReference(t *testing.T) {
	t.Parallel()
	for _, tc := range corpus(t) {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res := parseOracle(t, tc)
			if tc.stderr != "" {
				if !res.Corrupt || len(res.Errors) == 0 {
					t.Fatalf("buf rejects this input, the oracle does not")
				}
				first, _, _ := strings.Cut(tc.stderr, "\n")
				want := fmt.Sprintf("Failure: %s:%d:%d:", filepath.Base(tc.input), res.Errors[0].Line, res.Errors[0].Column)
				if !strings.HasPrefix(first, want) {
					t.Fatalf("buf: %q, oracle: %q", first, want)
				}
				return
			}
			if res.Corrupt {
				t.Fatalf("the oracle rejects an input buf formats")
			}
			if res.Output != tc.golden {
				t.Fatalf("oracle output differs from buf:\n%s\nbuf:\n%s", res.Output, tc.golden)
			}
		})
	}
}

// TestTokenBoundariesMatchOracle checks that EasyP's tokens, easyprotoc's
// with the tree builder's absorption of lexer differences, have the same
// boundaries as protocompile's on every corpus input.
func TestTokenBoundariesMatchOracle(t *testing.T) {
	t.Parallel()
	for _, tc := range corpus(t) {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res := parseOracle(t, tc)
			f, err := syntax.Parse(tc.src)
			if err != nil {
				t.Fatal(err)
			}
			got := spans(f)
			if i := firstDiff(got, res.Tokens); i >= 0 {
				t.Fatalf("token %d: easyp %s, oracle %s", i, span(tc.src, got, i), span(tc.src, res.Tokens, i))
			}
		})
	}
}

func span(src []byte, spans []oracle.Span, i int) string {
	if i >= len(spans) {
		return "none"
	}
	s := spans[i]
	return fmt.Sprintf("[%d,%d) %q", s.Start, s.End, src[s.Start:s.End])
}

// unportedFirstErrors lists corpus inputs buf formats whose first
// protocompile diagnostic comes from a semantic check EasyP does not port
// (package syntax, legalize.go): buf prints no diagnostics for them, so the
// position is not observable. The protocompile message is kept as the
// reason. An input that starts agreeing must be removed from the list.
var unportedFirstErrors = map[string]string{
	"broken/fuzz_braces_in_extension_name.proto":                       "missing option setting value",
	"grammar/angle_semicolons.proto":                                   "cannot use `<...>` for message expression here",
	"grammar/literals.proto":                                           "cannot use `<...>` for message expression here",
	"upstream/protocompile/parser/def/2024.proto":                      "unexpected `export` modifier on message field",
	"upstream/protocompile/parser/expr.proto":                          "unexpected range expression in option setting value",
	"upstream/protocompile/parser/field/any-tag.proto":                 "unexpected range expression in message field tag",
	"upstream/protocompile/parser/field/group.proto":                   "group names must start with an uppercase letter",
	"upstream/protocompile/parser/field/group_proto3.proto":            "group syntax is not supported",
	"upstream/protocompile/parser/field/modifiers/2023.proto":          "unexpected `required`",
	"upstream/protocompile/parser/field/modifiers/proto3.proto":        "unexpected `required`",
	"upstream/protocompile/parser/field/ok.proto":                      "unexpected `required`",
	"upstream/protocompile/parser/field/options.proto":                 "compact options cannot be empty",
	"upstream/protocompile/parser/lists.proto":                         "unexpected array expression in option setting value",
	"upstream/protocompile/parser/method/bad_type.proto":               "unexpected `optional` modifier in method signature",
	"upstream/protocompile/parser/option/bad_path.proto":               "missing option setting path",
	"upstream/protocompile/parser/option/cel_literals.proto":           "invalid digit in decimal integer literal",
	"upstream/protocompile/parser/option/exotic_base.proto":            "unsupported base for integer literal",
	"upstream/protocompile/parser/option/thousands.proto":              "integer literal contains underscores",
	"upstream/protocompile/parser/option/values.proto":                 "unexpected range expression in option setting value",
	"upstream/protocompile/parser/range/escapes.proto":                 "reserved message field name is not a valid identifier",
	"upstream/protocompile/parser/range/extension_names.proto":         "unexpected string literal in extension range",
	"upstream/protocompile/parser/range/invalid_exprs.proto":           "unexpected message expression in extension range",
	"upstream/protocompile/parser/range/options.proto":                 "reserved range cannot specify compact options",
	"upstream/protocompile/parser/range/reserved_default_syntax.proto": "cannot use identifiers in reserved range in syntax mode",
	"upstream/protocompile/parser/range/reserved_edition.proto":        "cannot use string literals in reserved range in editions mode",
	"upstream/protocompile/parser/range/reserved_mixed.proto":          "cannot mix tags and names in reserved range",
	"upstream/protocompile/parser/range/reserved_syntax.proto":         "cannot use identifiers in reserved range in syntax mode",
	"upstream/protocompile/parser/type/generic.proto":                  "unexpected type in map value type",
	"upstream/protocompile/parser/type/ok.proto":                       "unexpected `required`",
	"upstream/protocompile/parser/type/repeated.proto":                 "multiple modifiers on message field type",
}

// TestFirstErrorMatchesOracle checks that EasyP reports its first syntax
// error where protocompile reports its first diagnostic, on every corpus
// input either of them finds an error in, except the listed semantic checks.
func TestFirstErrorMatchesOracle(t *testing.T) {
	t.Parallel()
	for _, tc := range corpus(t) {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res := parseOracle(t, tc)
			f, err := syntax.Parse(tc.src)
			if err != nil {
				t.Fatal(err)
			}
			got, want := "none", "none"
			if errs := f.Errors(); len(errs) > 0 {
				got = fmt.Sprintf("%d:%d %s", errs[0].Line, errs[0].Column, errs[0].Message)
			}
			if len(res.Errors) > 0 {
				want = fmt.Sprintf("%d:%d %s", res.Errors[0].Line, res.Errors[0].Column, res.Errors[0].Message)
			}
			agree := len(f.Errors()) == len(res.Errors) && len(res.Errors) == 0 ||
				len(f.Errors()) > 0 && len(res.Errors) > 0 &&
					f.Errors()[0].Line == res.Errors[0].Line && f.Errors()[0].Column == res.Errors[0].Column
			if reason, ok := unportedFirstErrors[tc.name]; ok {
				if agree {
					t.Fatalf("first error agrees now; remove the case from unportedFirstErrors (%s)", reason)
				}
				if res.Corrupt {
					t.Fatalf("buf rejects this input, so its first error position must match: easyp %s, oracle %s", got, want)
				}
				return
			}
			if !agree {
				t.Fatalf("first error: easyp %s, oracle %s", got, want)
			}
		})
	}
}

// TestCorruptDecisionMatchesOracle checks that EasyP decides like
// protocompile whether a top-level declaration is corrupt, which makes buf
// reject the file, and that a rejected file reports buf's first error
// position.
func TestCorruptDecisionMatchesOracle(t *testing.T) {
	t.Parallel()
	for _, tc := range corpus(t) {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res := parseOracle(t, tc)
			f, err := syntax.Parse(tc.src)
			if err != nil {
				t.Fatal(err)
			}
			if f.Corrupt() != res.Corrupt {
				t.Fatalf("corrupt: easyp %v, oracle %v", f.Corrupt(), res.Corrupt)
			}
			if !res.Corrupt {
				return
			}
			got := f.Errors()[0]
			want := res.Errors[0]
			if got.Line != want.Line || got.Column != want.Column {
				t.Fatalf("first error: easyp %d:%d %s, oracle %d:%d %s", got.Line, got.Column, got.Message, want.Line, want.Column, want.Message)
			}
		})
	}
}

// TestParseReportsPanic checks that a panic protocompile recovers from is
// reported: the parse stops there, so the result is no reference. The
// pinned protocompile panics while diagnosing the unexpected end of file
// after an identifier followed by U+05F4.
func TestParseReportsPanic(t *testing.T) {
	t.Parallel()
	res, err := oracle.Parse("f.proto", []byte("A״"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Panic == "" {
		t.Fatal("protocompile panics on this input; the oracle must report it")
	}
	res, err = oracle.Parse("f.proto", []byte("syntax = \"proto3\";\n"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Panic != "" {
		t.Fatalf("unexpected panic: %s", res.Panic)
	}
}
