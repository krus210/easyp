// Package printer prints a syntax tree in the Legacy style of the reference
// buf format (protocompile experimental/ast/printer with printer.Legacy()):
// two-space indentation, one declaration per line, non-empty bodies always
// broken and unlimited line width.
package printer

import (
	"github.com/easyp-tech/easyprotoc/lexer"

	"github.com/easyp-tech/easyp/internal/format/syntax"
)

const indentUnit = "  "

// Print appends the formatted file to dst and returns the extended buffer.
// The output is empty for a file without declarations and otherwise ends
// with exactly one newline.
func Print(dst []byte, f *syntax.File) []byte {
	p := printer{f: f, out: dst}
	if p.scope(canonicalOrder(f.Decls), 0, true) {
		p.out = append(p.out, '\n')
	}
	return p.out
}

type printer struct {
	f   *syntax.File
	out []byte
}

// rank orders file-level declarations the way buf's canonical header does;
// declarations of a lower rank precede those of a higher one.
func rank(k syntax.DeclKind) int {
	switch k {
	case syntax.DeclSyntax, syntax.DeclEdition:
		return 0
	case syntax.DeclPackage:
		return 1
	case syntax.DeclImport:
		return 2
	case syntax.DeclOption:
		return 3
	default:
		return 4
	}
}

// scope prints the declarations of a file (fileScope) or of a body at the
// given indentation level, each on its own line without the final newline,
// and reports whether it printed anything.
func (p *printer) scope(decls []syntax.Decl, level int, fileScope bool) bool {
	var prev *syntax.Decl
	for i := range decls {
		d := &decls[i]
		if d.Kind == syntax.DeclEmpty {
			continue
		}
		if prev != nil || !fileScope {
			p.out = append(p.out, '\n')
		}
		if prev != nil && p.blankBefore(prev, d, fileScope) {
			p.out = append(p.out, '\n')
		}
		for range level {
			p.out = append(p.out, indentUnit...)
		}
		p.decl(d, level)
		prev = d
	}
	return prev != nil
}

// blankBefore mirrors protocompile's declGap: in the file header a blank line
// separates the syntax declaration from anything but package and precedes the
// first import and the first option, imports and options are never separated,
// and elsewhere a blank line is kept iff the source had one.
func (p *printer) blankBefore(prev, curr *syntax.Decl, fileScope bool) bool {
	if fileScope {
		prevRank, currRank := rank(prev.Kind), rank(curr.Kind)
		switch {
		case currRank != prevRank && (curr.Kind == syntax.DeclImport || curr.Kind == syntax.DeclOption):
			return true
		case prevRank == 0 && curr.Kind != syntax.DeclPackage:
			return true
		case currRank == prevRank && (curr.Kind == syntax.DeclImport || curr.Kind == syntax.DeclOption):
			return false
		}
	}
	// The first declaration of the source has nothing before it, even when
	// sorting moved it down.
	if fileScope && curr.Start == p.f.Decls[0].Start {
		return false
	}
	return p.f.NewlinesBefore(curr.Start) >= 2
}

func (p *printer) decl(d *syntax.Decl, level int) {
	end := d.End
	if d.Body != nil {
		end = d.Body.Open
	}
	prev := -1
	for i := d.Start; i < end; i++ {
		if p.f.IsComment(i) {
			continue
		}
		if prev >= 0 && p.spaceBetween(d, prev, i) {
			p.out = append(p.out, ' ')
		}
		p.out = append(p.out, p.f.Text(i)...)
		prev = i
	}
	if d.Body != nil {
		p.body(d.Body, level)
	}
}

func (p *printer) body(b *syntax.Body, level int) {
	p.out = append(p.out, " {"...)
	if p.scope(b.Decls, level+1, false) {
		p.out = append(p.out, '\n')
		for range level {
			p.out = append(p.out, indentUnit...)
		}
	}
	p.out = append(p.out, '}')
}

// typePrefixes are keywords that may be followed by a fully qualified type
// name starting with `.`.
var typePrefixes = map[string]bool{
	"optional": true,
	"repeated": true,
	"required": true,
	"stream":   true,
	"extend":   true,
}

// spaceBetween reports whether a space separates tokens a and b of a
// declaration header. Tokens are separated by one space except around
// punctuation that buf prints tight.
func (p *printer) spaceBetween(d *syntax.Decl, a, b int) bool {
	f := p.f
	switch {
	case f.Is(b, ";"), f.Is(b, ","), f.Is(b, ")"), f.Is(b, "]"), f.Is(b, ">"):
		return false
	case f.Is(a, "."), f.Is(a, "("), f.Is(a, "["), f.Is(a, "<"), f.Is(a, "-"):
		return false
	case f.Is(b, "."):
		// `.` continues a path after an identifier or `)`, but starts a fully
		// qualified type after a label such as `repeated`.
		pathContinues := f.Is(a, ")") || f.Kind(a) == lexer.KindIdent && !typePrefixes[string(f.Text(a))]
		return !pathContinues
	case f.Is(b, "<"):
		return !f.Is(a, "map")
	case f.Is(b, "("):
		// The method name and its input list are tight: `rpc Name(Req)`.
		methodName := f.Is(d.Start, "rpc") && a == p.nextCode(d.Start)
		return !methodName
	}
	return true
}

// nextCode returns the first non-comment token after i.
func (p *printer) nextCode(i int) int {
	i++
	for i < p.f.Len() && p.f.IsComment(i) {
		i++
	}
	return i
}
