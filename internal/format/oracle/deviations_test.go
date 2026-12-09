package oracle_test

import (
	"cmp"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/easyp-tech/easyp/internal/format"
	"github.com/easyp-tech/easyp/internal/format/syntax"
)

// deviationsDir holds EasyP's expected output for the corpus cases on which
// it fixes a buf defect (deviations 6-9), mirroring the corpus paths.
const deviationsDir = "../testdata/deviations"

// deviation returns the number of the first buf defect that EasyP fixes
// (deviations 6-9 of easyp-tech/easyp#259) found in f, or 0. On such inputs
// EasyP's output differs from the oracle's on purpose.
func deviation(f *syntax.File) int {
	found := 0
	for _, fix := range deviationFixes(f) {
		if found == 0 || fix.deviation < found {
			found = fix.deviation
		}
	}
	return found
}

// fix replaces src[start:end] with text.
type fix struct {
	deviation  int
	start, end int
	text       string
}

// deviationFixes returns, for every fragment of f that hits one of
// deviations 6-9, a rewrite into a form on which buf has no defect: the
// option name without spaces or comments, the literal without the comment
// before its separator, `:` instead of `=` in a message literal field, the
// first string of a compound import path. The fixes do not overlap.
func deviationFixes(f *syntax.File) []fix {
	var fixes []fix
	tokens := func(n, first, last int, text string) {
		start, _ := f.Span(first)
		_, end := f.Span(last)
		fixes = append(fixes, fix{deviation: n, start: start, end: end, text: text})
	}
	var expr func(e *syntax.Expr)
	expr = func(e *syntax.Expr) {
		if e == nil {
			return
		}
		if e.Kind == syntax.ExprDict {
			for i := range e.Elems {
				field := &e.Elems[i]
				if field.Kind == syntax.ExprField && field.Tok >= 0 && f.Is(field.Tok, "=") {
					tokens(8, field.Tok, field.Tok, ":")
				}
				if sep := e.Seps[i]; sep > 0 && f.IsComment(sep-1) {
					first := sep - 1
					for first > 0 && f.IsComment(first-1) {
						first--
					}
					tokens(7, first, sep-1, "")
				}
			}
		}
		expr(e.X)
		expr(e.Y)
		for i := range e.Elems {
			expr(&e.Elems[i])
		}
	}
	var decls func(ds []syntax.Decl, top bool)
	decls = func(ds []syntax.Decl, top bool) {
		for i := range ds {
			d := &ds[i]
			if h := d.Header; h != nil {
				if v := h.Value; top && d.Kind == syntax.DeclImport && v != nil && v.IsCompound() {
					_, end := f.Span(v.Tok)
					_, last := f.Span(v.Last)
					fixes = append(fixes, fix{deviation: 9, start: end, end: last})
				}
				if top && d.Kind == syntax.DeclOption && spacedName(f, h.Name) {
					var name []byte
					for j := h.Name.First(); j <= h.Name.Last(); j++ {
						if !f.IsSkippable(j) {
							name = append(name, f.Text(j)...)
						}
					}
					tokens(6, h.Name.First(), h.Name.Last(), string(name))
				}
				expr(h.Value)
				for j := range h.Ranges {
					expr(&h.Ranges[j])
				}
				if h.Options != nil {
					for j := range h.Options.Entries {
						expr(h.Options.Entries[j].Value)
					}
				}
			}
			if d.Body != nil {
				decls(d.Body.Decls, false)
			}
		}
	}
	decls(f.Decls, true)
	return fixes
}

// applyFixes returns src with fixes applied.
func applyFixes(src []byte, fixes []fix) []byte {
	fixes = slices.Clone(fixes)
	slices.SortFunc(fixes, func(a, b fix) int { return cmp.Compare(a.start, b.start) })
	var out []byte
	at := 0
	for _, fx := range fixes {
		out = append(out, src[at:fx.start]...)
		out = append(out, fx.text...)
		at = fx.end
	}
	return append(out, src[at:]...)
}

// spacedName reports whitespace or a comment between the tokens of an
// option name.
func spacedName(f *syntax.File, name syntax.Path) bool {
	if name.IsZero() {
		return false
	}
	for i := name.First() + 1; i <= name.Last(); i++ {
		if f.IsComment(i) || len(f.Gap(i)) > 0 {
			return true
		}
	}
	return false
}

// TestDeviationDetectsCorpusDeviations checks that deviation recognizes
// every corpus case with a deviation expected output, so the fuzz target
// tells these defects from real mismatches.
func TestDeviationDetectsCorpusDeviations(t *testing.T) {
	t.Parallel()
	found := 0
	err := filepath.WalkDir(deviationsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(deviationsDir, path)
		if err != nil {
			return err
		}
		input := filepath.Join(corpusDir, strings.TrimSuffix(rel, ".golden")+".proto")
		src, err := os.ReadFile(input)
		if err != nil {
			return err
		}
		parsed, err := syntax.Parse(src)
		if err != nil {
			return err
		}
		found++
		assert.NotZero(t, deviation(parsed), "%s: no deviation detected", filepath.ToSlash(rel))
		// Rewriting the deviation fragments leaves an input EasyP
		// formats exactly like the oracle.
		skip, err := compareFixed(src, deviationFixes(parsed), format.Source)
		assert.NoError(t, err, filepath.ToSlash(rel))
		assert.NotContains(t, skip, "deviation", filepath.ToSlash(rel))
		return nil
	})
	require.NoError(t, err)
	assert.NotZero(t, found)
}
