// Package syntax builds the lossless declaration tree that easyp format
// prints. Tokens come from the easyprotoc lexer; whitespace is the gap between
// token spans, so the token stream plus its gaps reproduces the source byte
// for byte. Comments are tokens that belong to no declaration: they sit
// between or inside declaration token ranges and are reached through the
// token stream.
package syntax

import (
	"bytes"
	"fmt"

	"github.com/easyp-tech/easyprotoc/lexer"
)

// DeclKind classifies a declaration by its leading keyword.
type DeclKind uint8

const (
	_ DeclKind = iota
	// DeclSyntax is `syntax = "...";`.
	DeclSyntax
	// DeclEdition is `edition = "...";`.
	DeclEdition
	// DeclPackage is `package a.b;`.
	DeclPackage
	// DeclImport is `import [public|weak|option] "path";`.
	DeclImport
	// DeclOption is `option name = value;`.
	DeclOption
	// DeclRange is `reserved ...;` or `extensions ...;`.
	DeclRange
	// DeclDef is any other declaration: message, enum, service, oneof,
	// extend, rpc, field, enum value or group.
	DeclDef
	// DeclEmpty is a stray `;`.
	DeclEmpty
)

// Decl is one declaration. Start and End delimit its tokens [Start, End),
// including its body and terminating `;`, and never start or end with a
// comment.
type Decl struct {
	Kind       DeclKind
	Start, End int
	// Body is the `{ ... }` block of a definition, nil when the declaration
	// has none.
	Body *Body
}

// Body is a `{ ... }` block with its nested declarations.
type Body struct {
	// Open and Close are the token indices of `{` and `}`.
	Open, Close int
	Decls       []Decl
}

// File is a parsed source file.
type File struct {
	src   []byte
	ts    *lexer.TokenStream
	Decls []Decl
}

// Error is a syntax error at a 1-based line and byte column.
type Error struct {
	Line, Column int
	Message      string
}

// Error implements error.
func (e *Error) Error() string {
	return fmt.Sprintf("%d:%d: %s", e.Line, e.Column, e.Message)
}

// Parse lexes src and builds its declaration tree.
func Parse(src []byte) (*File, error) {
	ts := lexer.NewTokenStream(len(src)/4, 64)
	if err := lexer.Lex(src, ts); err != nil {
		return nil, fmt.Errorf("Lex: %w", err)
	}
	f := &File{src: src, ts: ts}
	p := parser{f: f}
	decls, err := p.decls(false)
	if err != nil {
		return nil, err
	}
	f.Decls = decls
	return f, nil
}

// Len returns the number of tokens.
func (f *File) Len() int { return f.ts.Len() }

// Kind returns the lexical kind of token i.
func (f *File) Kind(i int) lexer.Kind { return f.ts.Kinds[i] }

// Text returns the source bytes of token i.
func (f *File) Text(i int) []byte {
	start := f.ts.Starts[i]
	return f.src[start : start+f.ts.Lens[i]]
}

// Is reports whether token i is the punctuation or identifier s.
func (f *File) Is(i int, s string) bool {
	if i < 0 || i >= f.Len() {
		return false
	}
	k := f.Kind(i)
	return (k == lexer.KindPunct || k == lexer.KindIdent) && string(f.Text(i)) == s
}

// IsComment reports whether token i is a comment.
func (f *File) IsComment(i int) bool {
	k := f.Kind(i)
	return k == lexer.KindLineComment || k == lexer.KindBlockComment
}

// Gap returns the whitespace before token i; Gap(Len()) is the whitespace
// after the last token. The first gap includes a leading byte order mark.
func (f *File) Gap(i int) []byte {
	var from uint32
	if i > 0 {
		from = f.ts.Starts[i-1] + f.ts.Lens[i-1]
	}
	to := uint32(len(f.src))
	if i < f.Len() {
		to = f.ts.Starts[i]
	}
	return f.src[from:to]
}

// Line returns the 0-based line of token i.
func (f *File) Line(i int) int {
	return lineOf(f.ts.Lines, f.ts.Starts[i])
}

// Between returns the source bytes between the end of token i and the start
// of token j, comments included.
func (f *File) Between(i, j int) []byte {
	return f.src[f.ts.Starts[i]+f.ts.Lens[i] : f.ts.Starts[j]]
}

// NewlinesBefore counts line breaks in the gap before token i.
func (f *File) NewlinesBefore(i int) int {
	return bytes.Count(f.Gap(i), []byte{'\n'})
}

// AppendSource appends the source reconstructed by walking the declaration
// tree, emitting every token and gap in order, and returns the extended
// buffer. It equals the parsed source byte for byte.
func (f *File) AppendSource(dst []byte) []byte {
	w := sourceWriter{f: f, dst: dst}
	w.decls(f.Decls)
	w.upTo(f.Len())
	return append(w.dst, f.Gap(f.Len())...)
}

type sourceWriter struct {
	f    *File
	dst  []byte
	next int
}

// upTo emits the tokens before end that no declaration owns (comments).
func (w *sourceWriter) upTo(end int) {
	for ; w.next < end; w.next++ {
		w.token(w.next)
	}
}

func (w *sourceWriter) token(i int) {
	w.dst = append(w.dst, w.f.Gap(i)...)
	w.dst = append(w.dst, w.f.Text(i)...)
}

func (w *sourceWriter) decls(decls []Decl) {
	for _, d := range decls {
		w.upTo(d.Start)
		if d.Body == nil {
			w.upTo(d.End)
			continue
		}
		w.upTo(d.Body.Open + 1)
		w.decls(d.Body.Decls)
		w.upTo(d.End)
	}
}

type parser struct {
	f   *File
	pos int
}

func (p *parser) skipComments() {
	for p.pos < p.f.Len() && p.f.IsComment(p.pos) {
		p.pos++
	}
}

// decls parses declarations until EOF or, inside a body, until `}`.
func (p *parser) decls(inBody bool) ([]Decl, error) {
	var decls []Decl
	for {
		p.skipComments()
		if p.pos >= p.f.Len() {
			return decls, nil
		}
		if p.f.Is(p.pos, "}") {
			if inBody {
				return decls, nil
			}
			return nil, p.errorAt(p.pos, "unexpected `}`")
		}
		d, err := p.decl()
		if err != nil {
			return nil, err
		}
		decls = append(decls, d)
	}
}

func (p *parser) decl() (Decl, error) {
	f := p.f
	d := Decl{Start: p.pos, Kind: p.kind(p.pos)}
	if d.Kind == DeclEmpty {
		p.pos++
		d.End = p.pos
		return d, nil
	}
	// depth counts brackets and literal braces; `;` and a body `{` only count
	// at depth zero.
	depth := 0
	prev := -1
	for ; p.pos < f.Len(); p.pos++ {
		i := p.pos
		if f.IsComment(i) {
			continue
		}
		if f.Kind(i) == lexer.KindError {
			return d, p.errorAt(i, fmt.Sprintf("unexpected %q", f.Text(i)))
		}
		switch {
		case f.Is(i, "(") || f.Is(i, "[") || f.Is(i, "<"):
			// `<` opens a map type or an angle message literal, whose
			// fields may be separated by `;`.
			depth++
		case f.Is(i, ")") || f.Is(i, "]") || f.Is(i, ">") && depth > 0:
			depth--
		case f.Is(i, "{") && (depth > 0 || f.Is(prev, "=") || f.Is(prev, ":")):
			depth++
		case f.Is(i, "{"):
			body, err := p.body()
			if err != nil {
				return d, err
			}
			d.Body = body
			d.End = p.pos
			return d, nil
		case f.Is(i, "}"):
			if depth == 0 {
				return d, p.errorAt(i, "unexpected `}`")
			}
			depth--
		case f.Is(i, ";") && depth == 0:
			p.pos++
			d.End = p.pos
			return d, nil
		}
		prev = i
	}
	return d, p.errorAt(d.Start, "declaration is not terminated")
}

// body parses `{ decls }` starting at `{` and leaves pos after `}`.
func (p *parser) body() (*Body, error) {
	b := &Body{Open: p.pos}
	p.pos++
	decls, err := p.decls(true)
	if err != nil {
		return nil, err
	}
	if p.pos >= p.f.Len() {
		return nil, p.errorAt(b.Open, "body is not closed")
	}
	b.Decls = decls
	b.Close = p.pos
	p.pos++
	return b, nil
}

func (p *parser) kind(i int) DeclKind {
	f := p.f
	if f.Is(i, ";") {
		return DeclEmpty
	}
	next := i + 1
	for next < f.Len() && f.IsComment(next) {
		next++
	}
	switch {
	case f.Is(i, "syntax") && f.Is(next, "="):
		return DeclSyntax
	case f.Is(i, "edition") && f.Is(next, "="):
		return DeclEdition
	case f.Is(i, "package"):
		return DeclPackage
	case f.Is(i, "import"):
		return DeclImport
	case f.Is(i, "option"):
		return DeclOption
	case f.Is(i, "reserved") || f.Is(i, "extensions"):
		return DeclRange
	}
	return DeclDef
}

func (p *parser) errorAt(i int, msg string) error {
	offset := p.f.ts.Starts[i]
	line := lineOf(p.f.ts.Lines, offset)
	return &Error{
		Line:    line + 1,
		Column:  int(offset-p.f.ts.Lines[line]) + 1,
		Message: msg,
	}
}

// lineOf returns the 0-based line containing offset.
func lineOf(lines []uint32, offset uint32) int {
	lo, hi := 0, len(lines)
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if lines[mid] <= offset {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}
