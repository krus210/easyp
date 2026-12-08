// Package printer prints a syntax tree in the Legacy style of the reference
// buf format (protocompile experimental/ast/printer with printer.Legacy()):
// two-space indentation, one declaration per line, non-empty bodies always
// broken and unlimited line width. Comments keep their position relative to
// the code they are attached to (see trivia.go) and are normalized like buf
// does (see comments.go).
package printer

import (
	"github.com/easyp-tech/easyprotoc/lexer"

	"github.com/easyp-tech/easyp/internal/format/syntax"
)

const indentUnit = "  "

// Print appends the formatted file to dst and returns the extended buffer.
// The output is empty for a file without declarations and comments and
// otherwise ends with a newline.
func Print(dst []byte, f *syntax.File) []byte {
	tr := newTrivia(f)
	if len(f.Decls) == 0 && !tr.file.hasComments() {
		return dst
	}
	p := printer{f: f, tr: tr, w: writer{out: dst}}
	start := len(dst)
	p.scope(tr.file, canonicalOrder(f), true)

	endGap := gapNone
	if len(f.Decls) > 0 || p.pendingHasComments() {
		endGap = gapNewline
		if tr.file.blankBeforeClose && p.pendingHasComments() {
			endGap = gapBlankline
		}
	}
	p.emitTrivia(endGap)
	if len(p.w.out) == start || p.w.out[len(p.w.out)-1] != '\n' {
		p.w.out = append(p.w.out, '\n')
	}
	return p.w.out
}

type printer struct {
	f       *syntax.File
	tr      *trivia
	w       writer
	pending []item
	ctx     context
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

// scope prints the declarations of the file (fileScope) or of a body,
// leaving the trivia after the last declaration pending.
//
// Detached trivia stays at its source position when sorting reorders the
// file's declarations, like protocompile's printScopeDecls: before each
// declaration the slots of all source elements up to it are flushed.
func (p *printer) scope(s *scope, decls []syntax.Decl, fileScope bool) {
	next := 0
	for i := range decls {
		if fileScope {
			start := int32(decls[i].Start)
			for ; next < len(s.starts) && s.starts[next] <= start; next++ {
				p.appendPending(s.slots[next])
				delete(p.tr.slotOf, s.starts[next])
			}
		}
		p.decl(&decls[i], p.declGap(decls, i, fileScope))
	}
	for ; fileScope && next < len(s.starts); next++ {
		p.appendPending(s.slots[next])
	}
	p.appendPending(s.endSlot())
}

// declGap mirrors protocompile's declGap: in the file header a blank line
// separates the syntax declaration from anything but package and precedes
// the first import and the first option, imports and options are never
// separated, and elsewhere a blank line is kept iff the source had one.
func (p *printer) declGap(decls []syntax.Decl, i int, fileScope bool) gapStyle {
	if i == 0 {
		if fileScope {
			return gapNone
		}
		return gapNewline
	}
	curr := &decls[i]
	if fileScope {
		prevRank, currRank := rank(decls[i-1].Kind), rank(curr.Kind)
		switch {
		case prevRank != currRank && (curr.Kind == syntax.DeclImport || curr.Kind == syntax.DeclOption):
			return gapBlankline
		case prevRank == 0 && curr.Kind != syntax.DeclPackage:
			return gapBlankline
		case curr.Kind == syntax.DeclImport || curr.Kind == syntax.DeclOption:
			return gapNewline
		}
	}
	if p.tr.blankOf[int32(curr.Start)] {
		return gapBlankline
	}
	return gapNewline
}

// printToken prints code token i after its pending trivia, then its
// trailing comments.
func (p *printer) printToken(i int, gap gapStyle) {
	slot, leading := p.tr.leading(i)
	p.appendPending(slot)
	p.appendPending(leading)
	p.emitTrivia(gap)
	p.w.text(p.f.Text(i))
	p.emitTrailing(p.tr.trailing(i))
}

func (p *printer) decl(d *syntax.Decl, gap gapStyle) {
	if d.Kind == syntax.DeclEmpty {
		// The `;` is dropped but its comments are kept.
		slot, leading := p.tr.leading(d.Start)
		p.appendPending(slot)
		p.appendPending(leading)
		p.emitTrivia(gap)
		p.emitTrailing(p.tr.trailing(d.Start))
		return
	}
	end := d.End
	if d.Body != nil {
		end = d.Body.Open
	}
	h := newHeader(p.f, d, end)
	for k := 0; k < len(h.toks); k++ {
		if k > 0 {
			gap = h.gap(k)
		}
		p.headerToken(h, k, gap)
		if h.signature[k] && p.f.Is(h.toks[k], "(") {
			k = p.signatureList(h, k)
		}
	}
	if d.Body != nil {
		p.body(d.Body)
	}
}

// headerToken prints the k-th header token with its trivia.
func (p *printer) headerToken(h *header, k int, gap gapStyle) {
	i := h.toks[k]
	if open, ok := h.closes[i]; ok {
		p.appendPending(p.tr.scope(open).endSlot())
	}
	saved := p.ctx
	p.ctx.lineToBlock = h.lineToBlock[k]
	p.printToken(i, gap)
	p.ctx = saved
}

// signatureList prints the types and the close paren of the rpc signature
// list opened by the k-th header token and returns the index of the close
// paren. Like protocompile's printSignatureList, the list is a group: it
// stays on one line unless a comment forces a line break inside, and then
// the types go on their own indented lines and `)` on the next line. The
// close paren's trailing comments are printed after the group.
func (p *printer) signatureList(h *header, open int) int {
	closeK := open + 1
	for !h.signature[closeK] {
		closeK++
	}
	closeTok := h.toks[closeK]
	closeTrailing := p.tr.trailing(closeTok)
	saved := struct {
		w       writer
		pending []item
	}{p.w, append([]item(nil), p.pending...)}

	print := func(broken bool) {
		// The types are indented in both layouts: a line break left by a
		// trailing comment on `(` indents them too.
		p.w.level++
		if broken {
			p.w.newline(1)
		}
		for k := open + 1; k < closeK; k++ {
			p.headerToken(h, k, h.gap(k))
		}
		if broken {
			p.w.newline(1)
		}
		p.w.level--
		p.appendPending(p.tr.scope(h.toks[open]).endSlot())
		slot, leading := p.tr.leading(closeTok)
		p.appendPending(slot)
		p.appendPending(leading)
		p.emitTrivia(h.gap(closeK))
		p.w.text(p.f.Text(closeTok))
	}
	breaks := p.w.breaks
	print(false)
	if p.w.breaks != breaks {
		p.w = saved.w
		p.pending = saved.pending
		print(true)
	}
	p.emitTrailing(closeTrailing)
	return closeK
}

// body prints `{ ... }`: `{}` when it holds neither declarations nor
// comments, otherwise one declaration per line.
func (p *printer) body(b *syntax.Body) {
	s := p.tr.scope(b.Open)
	p.printToken(b.Open, gapSpace)

	var closeComments []item
	if leading := p.tr.tokens[b.Close].leading; hasComment(leading) {
		closeComments = leading
	}
	printable := false
	for _, d := range b.Decls {
		if d.Kind != syntax.DeclEmpty {
			printable = true
			break
		}
	}
	if !printable && !s.hasComments() && !p.scopeHasAttachedComments(b.Open) && len(closeComments) == 0 {
		p.printToken(b.Close, gapNone)
		return
	}

	p.w.level++
	p.scope(s, b.Decls, false)
	if len(closeComments) > 0 || p.pendingHasComments() {
		p.emitCloseComments(closeComments, s.blankBeforeClose)
	}
	p.w.level--

	if len(closeComments) > 0 {
		p.w.newline(1)
		p.w.text(p.f.Text(b.Close))
		p.emitTrailing(p.tr.trailing(b.Close))
		return
	}
	p.printToken(b.Close, gapNewline)
}

// scopeHasAttachedComments reports whether the open bracket at token open,
// its close bracket or any token directly inside has attached comments.
func (p *printer) scopeHasAttachedComments(open int) bool {
	t := p.tr
	openItem := int(t.itemOf[open])
	closeItem := int(t.match[openItem])
	if hasComment(t.tokens[open].trailing) || hasComment(t.tokens[t.items[closeItem].tok].leading) {
		return true
	}
	w := walker{t: t, pos: openItem + 1, start: openItem + 1, end: closeItem}
	for i := w.next(); i >= 0; i = w.next() {
		if w.skippable(i) {
			continue
		}
		a := t.tokens[t.items[i].tok]
		if hasComment(a.leading) || hasComment(a.trailing) {
			return true
		}
	}
	return false
}

// emitCloseComments emits the pending scope comments and the leading
// comments of a close bracket inside the scope's indentation.
func (p *printer) emitCloseComments(comments []item, blankBeforeClose bool) {
	for _, it := range p.pending {
		if it.isSpace() {
			continue
		}
		p.w.newline(1)
		p.emitComment(it.text)
	}
	p.pending = p.pending[:0]

	gap := gapNewline
	if blankBeforeClose {
		gap = gapBlankline
	}
	newlineRun := 0
	for _, it := range comments {
		if it.isSpace() {
			if it.isNewline() {
				newlineRun++
			}
			continue
		}
		if newlineRun >= 2 {
			gap = gapBlankline
		}
		newlineRun = 0
		p.emitGap(gap)
		p.emitComment(it.text)
		gap = gapNewline
	}
}

// header describes the code tokens of a declaration header (everything but
// the body) and how each is printed.
type header struct {
	f    *syntax.File
	d    *syntax.Decl
	toks []int
	// keyword marks tokens printed as keywords rather than as parts of a
	// path or value.
	keyword []bool
	// lineToBlock marks tokens whose trailing `//` comments become `/* */`.
	lineToBlock []bool
	// closes maps a close bracket token to its open bracket token.
	closes map[int]int
	// signature marks `(` `)` of an rpc signature.
	signature []bool
}

// newHeader classifies the header tokens of d before token end. This is a
// lexical stand-in for the typed declaration parts of protocompile's AST: a
// token printed by printPath (names, types) or inside an option value
// rewrites its trailing `//` comments to `/* */`; keywords, `=`, numbers
// and strings do not.
func newHeader(f *syntax.File, d *syntax.Decl, end int) *header {
	h := &header{f: f, d: d}
	for i := d.Start; i < end; i++ {
		if !f.IsComment(i) {
			h.toks = append(h.toks, i)
		}
	}
	n := len(h.toks)
	h.keyword = make([]bool, n)
	h.lineToBlock = make([]bool, n)
	h.signature = make([]bool, n)
	h.markKeywords()

	isRPC := f.Is(h.toks[0], "rpc") && h.keyword[0]
	var stack []int
	depth := 0
	inValue := false
	for k, i := range h.toks {
		mapArgs := f.Is(i, "<") && k > 0 && f.Is(h.toks[k-1], "map")
		switch {
		case f.Is(i, "(") || f.Is(i, "[") || f.Is(i, "{") || mapArgs:
			stack = append(stack, i)
			if isRPC && f.Is(i, "(") && depth == 0 {
				h.signature[k] = true
			}
			depth++
		case len(stack) > 0 && closes(f, stack[len(stack)-1], i):
			open := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			depth--
			if h.closes == nil {
				h.closes = make(map[int]int)
			}
			h.closes[i] = open
			if isRPC && f.Is(i, ")") && depth == 0 {
				h.signature[k] = true
			}
		}
		pathToken := !h.keyword[k] && (f.Kind(i) == lexer.KindIdent || f.Is(i, "."))
		extensionParen := (f.Is(i, "(") || f.Is(i, ")")) && !h.signature[k]
		value := inValue && (depth != 0 || !f.Is(i, ";"))
		h.lineToBlock[k] = pathToken || extensionParen || value || depth > 0 && !isRPC
		if d.Kind == syntax.DeclOption && depth == 0 && f.Is(i, "=") {
			inValue = true
		}
	}
	return h
}

var defPrefixes = map[string]bool{
	"optional": true,
	"repeated": true,
	"required": true,
	"export":   true,
	"local":    true,
}

var defKeywords = map[string]bool{
	"message": true,
	"enum":    true,
	"service": true,
	"oneof":   true,
	"extend":  true,
	"group":   true,
}

func (h *header) markKeywords() {
	f, toks := h.f, h.toks
	switch h.d.Kind {
	case syntax.DeclSyntax, syntax.DeclEdition, syntax.DeclPackage, syntax.DeclOption:
		h.keyword[0] = true
	case syntax.DeclImport:
		h.keyword[0] = true
		if len(toks) > 1 && (f.Is(toks[1], "public") || f.Is(toks[1], "weak") || f.Is(toks[1], "option")) {
			h.keyword[1] = true
		}
	case syntax.DeclRange:
		h.keyword[0] = true
		for k, i := range toks {
			if f.Is(i, "to") {
				h.keyword[k] = true
			}
		}
	case syntax.DeclDef:
		k := 0
		for k+1 < len(toks) && defPrefixes[string(f.Text(toks[k]))] && f.Kind(toks[k+1]) == lexer.KindIdent {
			h.keyword[k] = true
			k++
		}
		switch {
		case f.Is(toks[k], "rpc"):
			h.keyword[k] = true
			for j := k + 1; j < len(toks); j++ {
				if f.Is(toks[j], "returns") || f.Is(toks[j], "stream") && f.Is(toks[j-1], "(") {
					h.keyword[j] = true
				}
			}
		case h.d.Body != nil && defKeywords[string(f.Text(toks[k]))]:
			h.keyword[k] = true
		}
	}
}

// gap returns the gap before the k-th header token (k > 0).
func (h *header) gap(k int) gapStyle {
	f := h.f
	a, b := h.toks[k-1], h.toks[k]
	switch {
	case spaceBetween(f, h.d, a, b):
		return gapSpace
	case f.Is(b, ";"), f.Is(b, ","), f.Is(b, "]"):
		return gapInline
	case f.Is(a, "(") && !h.signature[k-1]:
		return gapPreserveTight
	}
	return gapPreserve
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
func spaceBetween(f *syntax.File, d *syntax.Decl, a, b int) bool {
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
		methodName := f.Is(d.Start, "rpc") && a == nextCode(f, d.Start)
		return !methodName
	}
	return true
}

// nextCode returns the first non-comment token after i.
func nextCode(f *syntax.File, i int) int {
	i++
	for i < f.Len() && f.IsComment(i) {
		i++
	}
	return i
}
