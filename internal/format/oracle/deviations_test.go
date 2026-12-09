package oracle_test

import (
	"bytes"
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

// deviations describes the fragments of a source that hit the buf defects
// EasyP fixes (deviations 6-9 of easyp-tech/easyp#259). On such inputs
// EasyP's output differs from the oracle's on purpose, but only in those
// fragments: mask hides them in both outputs.
type deviations struct {
	// found holds the numbers of the deviations the source hits.
	found map[int]bool
	// comments are the comments next to a message literal separator
	// (deviation 7) in source order; buf drops them.
	comments [][]byte
}

// first returns the lowest deviation number found, 0 for none.
func (d deviations) first() int {
	first := 0
	for n := range d.found {
		if first == 0 || n < first {
			first = n
		}
	}
	return first
}

// findDeviations finds the fragments of f that hit deviations 6-9: an option
// name with spaces or comments, a comment before a message literal
// separator, `=` in a message literal field, a compound import path.
func findDeviations(f *syntax.File) deviations {
	d := deviations{found: map[int]bool{}}
	walkDeviations(f, func(n, tok int) {
		d.found[n] = true
		if n == 7 {
			d.comments = append(d.comments, f.Text(tok))
		}
	})
	return d
}

// walkDeviations calls visit for every deviation fragment of f: for
// deviation 6 with the first token of the option name, for 7 with each
// comment before a separator, for 8 with the `=` token, for 9 with the
// first string of the import path.
func walkDeviations(f *syntax.File, visit func(n, tok int)) {
	walkDicts(f, func(e *syntax.Expr) {
		for i := range e.Elems {
			field := &e.Elems[i]
			if field.Kind == syntax.ExprField && field.Tok >= 0 && f.Is(field.Tok, "=") {
				visit(8, field.Tok)
			}
			// Comments before an explicit separator, also with
			// unrecognized bytes between them, which are not printed.
			if sep := e.Seps[i]; sep > 0 {
				for c := sep - 1; c > 0 && f.IsSkippable(c); c-- {
					if f.IsComment(c) {
						visit(7, c)
					}
				}
			}
		}
	})
	for i := range f.Decls {
		d := &f.Decls[i]
		h := d.Header
		if h == nil {
			continue
		}
		if v := h.Value; d.Kind == syntax.DeclImport && v != nil && v.IsCompound() {
			visit(9, v.Tok)
		}
		if d.Kind == syntax.DeclOption && spacedName(f, h.Name) {
			visit(6, h.Name.First())
		}
	}
}

// walkDicts calls visit for every message literal of f, outer ones first.
func walkDicts(f *syntax.File, visit func(e *syntax.Expr)) {
	var expr func(e *syntax.Expr)
	expr = func(e *syntax.Expr) {
		if e == nil {
			return
		}
		if e.Kind == syntax.ExprDict {
			visit(e)
		}
		expr(e.X)
		expr(e.Y)
		for i := range e.Elems {
			expr(&e.Elems[i])
		}
	}
	var decls func(ds []syntax.Decl)
	decls = func(ds []syntax.Decl) {
		for i := range ds {
			d := &ds[i]
			if h := d.Header; h != nil {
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
				decls(d.Body.Decls)
			}
		}
	}
	decls(f.Decls)
}

// span is a byte range [start, end) of a formatted output.
type byteRange struct{ start, end int }

// mask returns a formatted output with the fragments of d hidden, so that
// EasyP's and the oracle's outputs of the same source can be compared
// outside them: the space before `=` in message literal fields
// (deviation 8), a compound import path with the comments in it
// (deviation 9), the comments buf drops and the space before
// comments in message literals (deviation 7), and the order of adjacent
// top-level options (deviation 6). An output that does not parse is
// returned as is.
func (d deviations) mask(out []byte) []byte {
	f, err := syntax.Parse(out)
	if err != nil {
		return out
	}
	var cut []byteRange
	walkDeviations(f, func(n, tok int) {
		switch {
		case n == 8 && d.found[8]:
			_, end := f.Span(tok - 1)
			start, _ := f.Span(tok)
			cut = append(cut, byteRange{end, start})
		case n == 9 && d.found[9]:
			// The whole path with the comments in it: buf breaks
			// the line before every string and EasyP rewrites `//`
			// comments.
			before := tok - 1
			for before > 0 && f.IsSkippable(before) {
				before--
			}
			_, start := f.Span(before)
			_, end := f.Span(f.Decls[declOf(f, tok)].Header.Value.Last)
			cut = append(cut, byteRange{start, end})
		}
	})
	if d.found[7] {
		cut = append(cut, d.droppedComments(f)...)
	}
	masked := remove(out, cut)
	if d.found[6] {
		masked = sortOptions(masked)
	}
	return masked
}

// declOf returns the index of the top-level declaration holding tok.
func declOf(f *syntax.File, tok int) int {
	for i, d := range f.Decls {
		if d.Start <= tok && tok < d.End {
			return i
		}
	}
	return -1
}

// droppedComments returns the ranges to cut from the message literals of f
// for deviation 7: the comments of d, matched by text, each with the space
// before it, and the space before every other comment, which EasyP moves to
// its own line when a dropped comment precedes it.
func (d deviations) droppedComments(f *syntax.File) []byteRange {
	var cut []byteRange
	dropped := map[string]int{}
	for _, c := range d.comments {
		dropped[string(c)]++
	}
	walkDicts(f, func(e *syntax.Expr) {
		if e.Close < 0 {
			return
		}
		for i := e.Tok + 1; i < e.Close; i++ {
			if !f.IsComment(i) {
				continue
			}
			_, start := f.Span(i - 1)
			end, _ := f.Span(i)
			if text := string(f.Text(i)); dropped[text] > 0 {
				_, end = f.Span(i)
				dropped[text]--
			}
			cut = append(cut, byteRange{start, end})
		}
	})
	return cut
}

// remove returns out without the given non-overlapping ranges.
func remove(out []byte, cut []byteRange) []byte {
	cut = slices.Clone(cut)
	slices.SortFunc(cut, func(a, b byteRange) int { return cmp.Compare(a.start, b.start) })
	var masked []byte
	at := 0
	for _, c := range cut {
		if c.start < at {
			continue
		}
		masked = append(masked, out[at:c.start]...)
		at = c.end
	}
	return append(masked, out[at:]...)
}

// sortOptions sorts every run of adjacent top-level options of out by their
// text. An option runs from its `option` line, with the comment lines right
// before it, to the next line that is not indented; options are found by
// line because an option name broken by a syntax error may not parse back.
func sortOptions(out []byte) []byte {
	lines := bytes.SplitAfter(out, []byte("\n"))
	var masked []byte
	for i := 0; i < len(lines); {
		chunk := optionChunk(lines, i)
		if chunk == 0 {
			masked = append(masked, lines[i]...)
			i++
			continue
		}
		var run [][]byte
		for chunk > 0 {
			run = append(run, bytes.Join(lines[i:i+chunk], nil))
			i += chunk
			chunk = optionChunk(lines, i)
		}
		slices.SortFunc(run, bytes.Compare)
		for _, text := range run {
			masked = append(masked, text...)
		}
	}
	return masked
}

// optionChunk returns the number of lines of the top-level option starting
// at lines[i], with its leading comment lines, or 0.
func optionChunk(lines [][]byte, i int) int {
	j := i
	for j < len(lines) && (bytes.HasPrefix(lines[j], []byte("//")) || bytes.HasPrefix(lines[j], []byte("/*"))) {
		j++
	}
	if j == len(lines) || !bytes.HasPrefix(lines[j], []byte("option ")) {
		return 0
	}
	j++
	for j < len(lines) && len(lines[j]) > 0 && (lines[j][0] == ' ' || lines[j][0] == '\t' || lines[j][0] == '}') {
		j++
	}
	return j - i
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

// TestDeviationDetectsCorpusDeviations checks that findDeviations recognizes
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
		assert.NotZero(t, findDeviations(parsed).first(), "%s: no deviation detected", filepath.ToSlash(rel))
		// With the deviation fragments masked, EasyP's output equals
		// the oracle's.
		skip, err := compareWithOracle(src, format.Source)
		assert.NoError(t, err, filepath.ToSlash(rel))
		assert.Empty(t, skip, filepath.ToSlash(rel))
		return nil
	})
	require.NoError(t, err)
	assert.NotZero(t, found)
}
