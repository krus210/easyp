package printer

import (
	"bytes"
	"cmp"
	"slices"

	"github.com/easyp-tech/easyprotoc/lexer"

	"github.com/easyp-tech/easyp/internal/format/syntax"
)

// canonicalOrder returns the file-level declarations in buf's canonical
// header order (protocompile sortFileDeclsForFormat): syntax or edition,
// package, imports, file options, then everything else in source order.
// Imports are sorted by path with `import option` last, options by name with
// plain names before extensions; the sort is stable, so duplicates keep their
// source order.
func canonicalOrder(f *syntax.File) []syntax.Decl {
	sorted := slices.Clone(f.Decls)
	slices.SortStableFunc(sorted, func(a, b syntax.Decl) int {
		if c := cmp.Compare(rank(a.Kind), rank(b.Kind)); c != 0 {
			return c
		}
		switch a.Kind {
		case syntax.DeclImport:
			return compareImports(f, &a, &b)
		case syntax.DeclOption:
			return bytes.Compare(optionSortName(f, &a), optionSortName(f, &b))
		}
		return 0
	})
	return sorted
}

// compareImports orders non-option imports before `import option` ones, then
// by the raw text of the path literal, quotes included.
func compareImports(f *syntax.File, a, b *syntax.Decl) int {
	if c := cmp.Compare(isImportOption(f, a), isImportOption(f, b)); c != 0 {
		return c
	}
	return bytes.Compare(importPath(f, a), importPath(f, b))
}

// isImportOption returns 1 for an edition `import option` declaration and 0
// for any other import, so that it compares after them.
func isImportOption(f *syntax.File, d *syntax.Decl) int {
	for i := d.Start + 1; i < d.End; i++ {
		if !f.IsComment(i) {
			if f.Is(i, "option") {
				return 1
			}
			return 0
		}
	}
	return 0
}

// importPath returns the first string literal of an import declaration, or
// nil when it has none.
func importPath(f *syntax.File, d *syntax.Decl) []byte {
	for i := d.Start; i < d.End; i++ {
		if f.Kind(i) == lexer.KindString {
			return f.Text(i)
		}
	}
	return nil
}

// optionSortName mirrors protocompile's optionSortName: "0" for a plain option
// or "1" for an extension option (its name starts with `(`), followed by the
// canonical option name.
//
// A name written without whitespace or comments is its own canonical form.
// Otherwise protocompile's Path.Canonicalized keeps the identifiers and
// separators outside parentheses and drops every parenthesized extension
// component, so ( foo . bar ).baz sorts as ".baz".
func optionSortName(f *syntax.File, d *syntax.Decl) []byte {
	start := d.Start + 1
	for start < d.End && f.IsComment(start) {
		start++
	}
	end := start
	for end < d.End && !f.Is(end, "=") && !f.Is(end, ";") {
		end++
	}
	for end > start && f.IsComment(end-1) {
		end--
	}

	name := []byte{'0'}
	if f.Is(start, "(") {
		name[0] = '1'
	}
	tight := true
	for i := start + 1; i < end; i++ {
		if f.IsComment(i) || len(f.Gap(i)) > 0 {
			tight = false
			break
		}
	}
	depth := 0
	for i := start; i < end; i++ {
		switch {
		case tight:
			name = append(name, f.Text(i)...)
		case f.IsComment(i):
		case f.Is(i, "("):
			depth++
		case f.Is(i, ")"):
			depth--
		case depth == 0:
			name = append(name, f.Text(i)...)
		}
	}
	return name
}
