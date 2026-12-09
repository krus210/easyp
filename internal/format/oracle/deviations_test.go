package oracle_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
	note := func(n int) {
		if found == 0 || n < found {
			found = n
		}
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
					note(8)
				}
				if sep := e.Seps[i]; sep > 0 && f.IsComment(sep-1) {
					note(7)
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
				if top && d.Kind == syntax.DeclImport && h.Value != nil && h.Value.IsCompound() {
					note(9)
				}
				if top && d.Kind == syntax.DeclOption && len(f.Errors()) == 0 && spacedName(f, h.Name) {
					note(6)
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
	return found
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
		return nil
	})
	require.NoError(t, err)
	assert.NotZero(t, found)
}
