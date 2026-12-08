package printer

import (
	"cmp"
	"slices"

	"github.com/easyp-tech/easyp/internal/format/syntax"
)

// canonicalOrder returns the file-level declarations in buf's canonical
// header order (protocompile sortFileDeclsForFormat): syntax or edition,
// package, imports, file options, then everything else in source order.
func canonicalOrder(decls []syntax.Decl) []syntax.Decl {
	sorted := slices.Clone(decls)
	slices.SortStableFunc(sorted, func(a, b syntax.Decl) int {
		return cmp.Compare(rank(a.Kind), rank(b.Kind))
	})
	return sorted
}
