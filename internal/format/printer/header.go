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
// Imports are sorted by path with `import option` last; the sort is stable,
// so duplicates keep their source order.
func canonicalOrder(f *syntax.File) []syntax.Decl {
	sorted := slices.Clone(f.Decls)
	slices.SortStableFunc(sorted, func(a, b syntax.Decl) int {
		if c := cmp.Compare(rank(a.Kind), rank(b.Kind)); c != 0 {
			return c
		}
		if a.Kind == syntax.DeclImport {
			return compareImports(f, &a, &b)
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
