package syntax

import "github.com/easyp-tech/easyprotoc/lexer"

// The typed header of a declaration follows the grammar of protocompile's
// experimental parser (parse_decl.go, parse_def.go, parse_expr.go,
// parse_path.go, parse_type.go) closely enough that its printer can be
// ported construct by construct. Token fields hold token indices; -1 means
// the token is absent. Comments are not part of the typed tree: they stay in
// the token stream and are attached by the printer.

// Path is a possibly qualified name: components separated by `.` or `/`,
// each an identifier or a parenthesized extension name.
type Path struct {
	Components []PathComponent
}

// PathComponent is one component of a path.
type PathComponent struct {
	// Sep is the `.` or `/` before the component, -1 for none.
	Sep int
	// Name is the identifier or the `(` of an extension name, -1 when a
	// separator is not followed by a name.
	Name int
	// Ext is the name inside the parentheses of an extension component.
	Ext *Path
	// Close is the `)` of an extension component.
	Close int
}

// IsZero reports whether the path has no components.
func (p Path) IsZero() bool { return len(p.Components) == 0 }

// First returns the first token of the path, -1 for an empty path.
func (p Path) First() int {
	if p.IsZero() {
		return -1
	}
	c := p.Components[0]
	if c.Sep >= 0 {
		return c.Sep
	}
	return c.Name
}

// Last returns the token carrying the path's trailing comments: the last
// identifier, the `)` of a final extension component, or a dangling
// separator; -1 for an empty path.
func (p Path) Last() int {
	last := -1
	for _, c := range p.Components {
		switch {
		case c.Ext != nil:
			last = c.Close
		case c.Name >= 0:
			last = c.Name
		case c.Sep >= 0:
			last = c.Sep
		}
	}
	return last
}

// TypeKind classifies a type.
type TypeKind uint8

const (
	// TypePath is a named type such as `int32` or `.foo.Bar`.
	TypePath TypeKind = iota
	// TypePrefixed is a type with a label or `stream` before it.
	TypePrefixed
	// TypeGeneric is `map<K, V>`.
	TypeGeneric
)

// Type is the type of a field or of an rpc input or output.
type Type struct {
	Kind TypeKind
	// Prefix is the label of a prefixed type.
	Prefix int
	// Inner is the prefixed type.
	Inner *Type
	// Path is the name of a path or generic type.
	Path Path
	// Args are the arguments of a generic type.
	Args *TypeList
}

// TypeList is a bracketed, comma-separated list of types: generic arguments
// or an rpc input or output.
type TypeList struct {
	Open, Close int
	Types       []Type
	// Commas[i] separates Types[i] and Types[i+1].
	Commas []int
}

// ExprKind classifies an expression.
type ExprKind uint8

const (
	// ExprLiteral is a number or a string; adjacent strings form one
	// compound literal.
	ExprLiteral ExprKind = iota
	// ExprPath is an identifier or a qualified name.
	ExprPath
	// ExprPrefixed is `-` followed by an expression.
	ExprPrefixed
	// ExprRange is `a to b`.
	ExprRange
	// ExprArray is `[a, b]`.
	ExprArray
	// ExprDict is a message literal `{...}` or `<...>`.
	ExprDict
	// ExprField is a message literal field `key: value` or `key {...}`.
	ExprField
)

// Expr is a value expression.
type Expr struct {
	Kind ExprKind
	// Tok is the literal (its first string when compound), the `-` of a
	// prefixed expression, the `to` of a range, the open bracket of an
	// array or dict, or the `:` of a field (-1 when omitted).
	Tok int
	// Last is the last string of a literal; equal to Tok unless compound.
	Last int
	// Close is the close bracket of an array or dict.
	Close int
	// Path is the value of a path expression.
	Path Path
	// X is the operand of a prefixed expression, the start of a range or
	// the key of a field; Y is the end of a range or the value of a field.
	X, Y *Expr
	// Elems are the elements of an array or the fields of a dict.
	Elems []Expr
	// Seps[i] is the separator after Elems[i], -1 for none.
	Seps []int
}

// IsCompound reports whether a literal consists of several adjacent strings.
func (e *Expr) IsCompound() bool { return e.Kind == ExprLiteral && e.Last != e.Tok }

// LastToken returns the token carrying the expression's trailing comments,
// -1 for a field.
func (e *Expr) LastToken() int {
	switch e.Kind {
	case ExprLiteral:
		return e.Last
	case ExprPath:
		return e.Path.Last()
	case ExprPrefixed:
		return e.X.LastToken()
	case ExprArray, ExprDict:
		return e.Close
	}
	return -1
}

// FirstToken returns the first token of a literal or path expression, -1
// otherwise.
func (e *Expr) FirstToken() int {
	switch e.Kind {
	case ExprLiteral:
		return e.Tok
	case ExprPath:
		return e.Path.First()
	}
	return -1
}

// CompactOptions is `[name = value, ...]` after a field, enum value, range
// or other declaration.
type CompactOptions struct {
	Open, Close int
	Entries     []OptionEntry
	// Commas[i] separates Entries[i] and Entries[i+1].
	Commas []int
}

// OptionEntry is one `name = value` entry of compact options.
type OptionEntry struct {
	Path  Path
	Eq    int
	Value *Expr
}

// DefKind classifies a DeclDef or DeclOption declaration.
type DefKind uint8

const (
	// DefField is `[label] type name = tag [options];`.
	DefField DefKind = iota
	// DefEnumValue is `NAME = number [options];`.
	DefEnumValue
	// DefMessage, DefEnum, DefService, DefOneof and DefExtend are
	// `keyword name { ... }`.
	DefMessage
	DefEnum
	DefService
	DefOneof
	DefExtend
	// DefGroup is `label group Name = tag [options] { ... }`.
	DefGroup
	// DefMethod is `rpc Name(In) returns (Out) { ... }` or `;`.
	DefMethod
	// DefOption is `option name = value;`.
	DefOption
)

// Header is the typed form of a declaration without its body.
type Header struct {
	Def DefKind
	// Keyword is the leading keyword (syntax, edition, package, import,
	// option, reserved, extensions, message, enum, service, oneof, extend,
	// group, rpc), -1 for fields and enum values.
	Keyword int
	// Prefixes are the modifiers before a keyword definition (export,
	// local, or the label of a group).
	Prefixes []int
	// Modifiers are the import modifiers (public, weak, option).
	Modifiers []int
	// Type is the type of a field.
	Type *Type
	// Name is the declared name, the package name, the option name or the
	// extendee.
	Name Path
	// Inputs, Returns and Outputs form an rpc signature.
	Inputs  *TypeList
	Returns int
	Outputs *TypeList
	// Eq is the `=` before Value, -1 when absent.
	Eq int
	// Value is the syntax or edition value, the import path, the option
	// value or the field or enum value number.
	Value *Expr
	// Ranges and RangeCommas are the items of a reserved or extensions
	// declaration.
	Ranges      []Expr
	RangeCommas []int
	Options     *CompactOptions
	// Rest are tokens the grammar did not consume, printed as they come.
	Rest []int
	// Semi is the terminating `;`, -1 when the declaration ends with a
	// body or has none.
	Semi int
}

var defKeywords = map[string]DefKind{
	"message": DefMessage,
	"enum":    DefEnum,
	"service": DefService,
	"oneof":   DefOneof,
	"extend":  DefExtend,
}

var labels = map[string]bool{
	"optional": true,
	"repeated": true,
	"required": true,
}

var defPrefixes = map[string]bool{
	"optional": true,
	"repeated": true,
	"required": true,
	"export":   true,
	"local":    true,
}

// Header parses the typed header of d: its tokens up to the body or the
// end of the declaration. It panics for an empty declaration.
func (f *File) Header(d *Decl) *Header {
	end := d.End
	if d.Body != nil {
		end = d.Body.Open
	}
	c := cursor{f: f, pos: d.Start, end: end}
	h := &Header{Keyword: -1, Returns: -1, Eq: -1, Semi: -1}
	switch d.Kind {
	case DeclSyntax, DeclEdition:
		h.Keyword = c.next()
		h.Eq = c.accept("=")
		h.Value = c.expr(false)
		h.Options = c.compactOptions()
	case DeclPackage:
		h.Keyword = c.next()
		h.Name = c.path()
	case DeclImport:
		h.Keyword = c.next()
		for c.peekIs("public") || c.peekIs("weak") || c.peekIs("option") {
			h.Modifiers = append(h.Modifiers, c.next())
		}
		h.Value = c.expr(false)
	case DeclOption:
		h.Def = DefOption
		h.Keyword = c.next()
		h.Name = c.path()
		h.Eq = c.accept("=")
		if h.Eq >= 0 {
			h.Value = c.expr(false)
		}
	case DeclRange:
		h.Keyword = c.next()
		for c.canStartExpr() {
			e := c.expr(false)
			h.Ranges = append(h.Ranges, *e)
			comma := c.accept(",")
			if comma < 0 {
				break
			}
			h.RangeCommas = append(h.RangeCommas, comma)
		}
	case DeclDef:
		c.def(h, d.Body != nil)
	}
	if h.Options == nil && c.peekIs("[") {
		h.Options = c.compactOptions()
	}
	for {
		i := c.peek()
		if i < 0 {
			break
		}
		if c.f.Is(i, ";") && c.after(i) < 0 {
			h.Semi = c.next()
			break
		}
		h.Rest = append(h.Rest, c.next())
	}
	return h
}

func (c *cursor) def(h *Header, hasBody bool) {
	f := c.f
	var prefixes []int
	for {
		i := c.peek()
		next := c.after(i)
		startsType := c.kind(next) == lexer.KindIdent || f.Is(next, ".")
		if i < 0 || !defPrefixes[string(f.Text(i))] || f.Kind(i) != lexer.KindIdent || !startsType {
			break
		}
		prefixes = append(prefixes, c.next())
	}
	i := c.peek()
	kw := ""
	if i >= 0 && f.Kind(i) == lexer.KindIdent {
		kw = string(f.Text(i))
	}
	next := c.after(i)
	switch {
	case kw == "rpc" && c.kind(next) == lexer.KindIdent:
		h.Def = DefMethod
		h.Prefixes = prefixes
		h.Keyword = c.next()
		h.Name = c.path()
		if c.peekIs("(") {
			h.Inputs = c.typeList(")")
		}
		if c.peekIs("returns") {
			h.Returns = c.next()
			if c.peekIs("(") {
				h.Outputs = c.typeList(")")
			}
		}
		return
	case hasBody && kw == "group" && c.kind(next) == lexer.KindIdent:
		h.Def = DefGroup
		h.Prefixes = prefixes
		h.Keyword = c.next()
		h.Name = c.path()
		h.Eq = c.accept("=")
		if h.Eq >= 0 {
			h.Value = c.expr(false)
		}
		return
	case hasBody && kw != "" && (c.kind(next) == lexer.KindIdent || f.Is(next, ".")):
		if kind, ok := defKeywords[kw]; ok {
			h.Def = kind
			h.Prefixes = prefixes
			h.Keyword = c.next()
			h.Name = c.path()
			return
		}
	}

	// A field or an enum value: [labels] type name = tag, or name = tag.
	t := c.typ()
	for k := len(prefixes) - 1; k >= 0; k-- {
		t = &Type{Kind: TypePrefixed, Prefix: prefixes[k], Inner: t}
	}
	if len(prefixes) == 0 && t.Kind == TypePath && !c.canStartPath() {
		h.Def = DefEnumValue
		h.Name = t.Path
	} else {
		h.Def = DefField
		h.Type = t
		h.Name = c.path()
	}
	h.Eq = c.accept("=")
	if h.Eq >= 0 {
		h.Value = c.expr(false)
	}
}

// cursor walks the code tokens of a declaration header, skipping comments.
type cursor struct {
	f        *File
	pos, end int
}

// after returns the first code token after i, -1 at the end.
func (c *cursor) after(i int) int {
	if i < 0 {
		return -1
	}
	for i++; i < c.end; i++ {
		if !c.f.IsComment(i) {
			return i
		}
	}
	return -1
}

// peek returns the next code token, -1 at the end.
func (c *cursor) peek() int {
	for c.pos < c.end && c.f.IsComment(c.pos) {
		c.pos++
	}
	if c.pos >= c.end {
		return -1
	}
	return c.pos
}

func (c *cursor) peekIs(s string) bool { return c.f.Is(c.peek(), s) }

// kind returns the kind of token i, 0 for -1.
func (c *cursor) kind(i int) lexer.Kind {
	if i < 0 {
		return 0
	}
	return c.f.Kind(i)
}

func (c *cursor) next() int {
	i := c.peek()
	if i >= 0 {
		c.pos = i + 1
	}
	return i
}

// accept consumes the next token if it is s and returns it, else -1.
func (c *cursor) accept(s string) int {
	if c.peekIs(s) {
		return c.next()
	}
	return -1
}

func (c *cursor) canStartPath() bool {
	i := c.peek()
	return i >= 0 && (c.f.Kind(i) == lexer.KindIdent || c.f.Is(i, ".") || c.f.Is(i, "/") || c.f.Is(i, "("))
}

func (c *cursor) canStartExpr() bool {
	i := c.peek()
	if i < 0 {
		return false
	}
	switch c.f.Kind(i) {
	case lexer.KindString, lexer.KindInt, lexer.KindFloat:
		return true
	}
	return c.canStartPath() || c.f.Is(i, "-") || c.f.Is(i, "[") || c.f.Is(i, "{") || c.f.Is(i, "<")
}

// matching returns the bracket closing the one at open, -1 if unclosed.
func (c *cursor) matching(open int, closer string) int {
	f := c.f
	opener := string(f.Text(open))
	depth := 0
	for i := open; i < c.end; i++ {
		switch {
		case f.IsComment(i):
		case f.Is(i, opener):
			depth++
		case f.Is(i, closer):
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// path parses a path like protocompile's parsePath.
func (c *cursor) path() Path {
	var p Path
	if !c.canStartPath() {
		return p
	}
	f := c.f
	comp := PathComponent{Sep: -1, Name: -1, Close: -1}
	first := true
	for {
		i := c.peek()
		switch {
		case i < 0:
		case f.Is(i, ".") || f.Is(i, "/"):
			if comp.Sep >= 0 {
				p.Components = append(p.Components, comp)
				comp = PathComponent{Sep: -1, Name: -1, Close: -1}
			}
			comp.Sep = c.next()
			first = false
			continue
		case f.Kind(i) == lexer.KindIdent && (first || comp.Sep >= 0):
			comp.Name = c.next()
			p.Components = append(p.Components, comp)
			comp = PathComponent{Sep: -1, Name: -1, Close: -1}
			first = false
			continue
		case f.Is(i, "(") && (first || comp.Sep >= 0):
			closeTok := c.matching(i, ")")
			if closeTok < 0 {
				break
			}
			comp.Name = c.next()
			inner := cursor{f: f, pos: c.pos, end: closeTok}
			ext := inner.path()
			comp.Ext = &ext
			comp.Close = closeTok
			c.pos = closeTok + 1
			p.Components = append(p.Components, comp)
			comp = PathComponent{Sep: -1, Name: -1, Close: -1}
			first = false
			continue
		}
		break
	}
	if comp.Sep >= 0 {
		p.Components = append(p.Components, comp)
	}
	return p
}

// typ parses a type: labels and `stream` prefixes, a path, and generic
// arguments.
func (c *cursor) typ() *Type {
	f := c.f
	i := c.peek()
	next := c.after(i)
	if i >= 0 && (labels[string(f.Text(i))] || f.Is(i, "stream")) && f.Kind(i) == lexer.KindIdent &&
		(c.kind(next) == lexer.KindIdent || f.Is(next, ".")) {
		prefix := c.next()
		return &Type{Kind: TypePrefixed, Prefix: prefix, Inner: c.typ()}
	}
	t := &Type{Kind: TypePath, Path: c.path()}
	if c.peekIs("<") {
		t.Kind = TypeGeneric
		t.Args = c.typeList(">")
	}
	return t
}

// typeList parses a bracketed list of types; the cursor is at the open
// bracket.
func (c *cursor) typeList(closer string) *TypeList {
	open := c.next()
	l := &TypeList{Open: open, Close: c.matching(open, closer)}
	end := l.Close
	if end < 0 {
		end = c.end
	}
	inner := cursor{f: c.f, pos: open + 1, end: end}
	for inner.peek() >= 0 {
		start := inner.pos
		l.Types = append(l.Types, *inner.typ())
		comma := inner.accept(",")
		if comma < 0 {
			if inner.pos == start {
				inner.next()
			}
			if inner.peek() >= 0 && !inner.canStartPath() {
				inner.next()
			}
			continue
		}
		l.Commas = append(l.Commas, comma)
	}
	c.pos = end
	if l.Close >= 0 {
		c.pos = l.Close + 1
	}
	return l
}

// compactOptions parses `[name = value, ...]` if the cursor is at `[`.
func (c *cursor) compactOptions() *CompactOptions {
	if !c.peekIs("[") {
		return nil
	}
	open := c.next()
	o := &CompactOptions{Open: open, Close: c.matching(open, "]")}
	end := o.Close
	if end < 0 {
		end = c.end
	}
	inner := cursor{f: c.f, pos: open + 1, end: end}
	for inner.peek() >= 0 {
		start := inner.pos
		e := OptionEntry{Path: inner.path(), Eq: -1}
		e.Eq = inner.accept("=")
		if e.Eq >= 0 {
			e.Value = inner.expr(false)
		}
		o.Entries = append(o.Entries, e)
		comma := inner.accept(",")
		if comma < 0 {
			if inner.pos == start {
				inner.next()
			}
			continue
		}
		o.Commas = append(o.Commas, comma)
	}
	c.pos = end
	if o.Close >= 0 {
		c.pos = o.Close + 1
	}
	return o
}

// expr parses an expression like protocompile's parseExpr; inLiteral
// enables `key: value` fields inside arrays and dicts.
func (c *cursor) expr(inLiteral bool) *Expr {
	return c.infix(inLiteral, false, nil, 0)
}

func (c *cursor) infix(inLiteral, inArray bool, lhs *Expr, prec int) *Expr {
	f := c.f
	if lhs == nil {
		lhs = c.prefix(inLiteral)
		if lhs == nil || c.peek() < 0 {
			return lhs
		}
	}
	next := c.peek()
	if c.kind(next) == lexer.KindIdent {
		after := c.after(next)
		if f.Is(after, "=") || f.Is(after, ":") || f.Is(after, "{") || f.Is(after, "<") || f.Is(after, "[") {
			return lhs
		}
	}
	switch prec {
	case 0:
		if inLiteral {
			switch {
			case f.Is(next, ":") || f.Is(next, "="):
				colon := c.next()
				return &Expr{Kind: ExprField, Tok: colon, X: lhs, Y: c.infix(inLiteral, inArray, nil, prec+1)}
			case (f.Is(next, "{") || f.Is(next, "<") || f.Is(next, "[")) && lhs.Kind != ExprField && !inArray:
				return &Expr{Kind: ExprField, Tok: -1, X: lhs, Y: c.infix(inLiteral, inArray, nil, prec+1)}
			}
		}
		return c.infix(inLiteral, inArray, lhs, prec+1)
	case 1:
		if f.Is(next, "to") {
			to := c.next()
			return &Expr{Kind: ExprRange, Tok: to, X: lhs, Y: c.infix(inLiteral, inArray, nil, prec)}
		}
		return c.infix(inLiteral, inArray, lhs, prec+1)
	}
	return lhs
}

func (c *cursor) prefix(inLiteral bool) *Expr {
	if c.peekIs("-") {
		minus := c.next()
		inner := c.prefix(inLiteral)
		if inner == nil {
			return &Expr{Kind: ExprPrefixed, Tok: minus, X: &Expr{Kind: ExprPath}}
		}
		return &Expr{Kind: ExprPrefixed, Tok: minus, X: inner}
	}
	return c.solo()
}

func (c *cursor) solo() *Expr {
	f := c.f
	i := c.peek()
	if i < 0 {
		return nil
	}
	switch {
	case f.Kind(i) == lexer.KindString:
		e := &Expr{Kind: ExprLiteral, Tok: c.next()}
		e.Last = e.Tok
		for c.peek() >= 0 && f.Kind(c.peek()) == lexer.KindString {
			e.Last = c.next()
		}
		return e
	case f.Kind(i) == lexer.KindInt || f.Kind(i) == lexer.KindFloat:
		e := &Expr{Kind: ExprLiteral, Tok: c.next()}
		e.Last = e.Tok
		return e
	case c.canStartPath():
		return &Expr{Kind: ExprPath, Path: c.path()}
	case f.Is(i, "["):
		return c.literal("]", ExprArray)
	case f.Is(i, "{"):
		return c.literal("}", ExprDict)
	case f.Is(i, "<"):
		return c.literal(">", ExprDict)
	}
	return nil
}

// literal parses an array or dict literal; the cursor is at its open
// bracket.
func (c *cursor) literal(closer string, kind ExprKind) *Expr {
	open := c.next()
	e := &Expr{Kind: kind, Tok: open, Close: c.matching(open, closer)}
	end := e.Close
	if end < 0 {
		end = c.end
	}
	inner := cursor{f: c.f, pos: open + 1, end: end}
	for inner.peek() >= 0 {
		start := inner.pos
		var elem *Expr
		if kind == ExprArray {
			elem = inner.infix(true, true, nil, 0)
		} else {
			elem = inner.expr(true)
			if elem != nil && elem.Kind != ExprField {
				elem = &Expr{Kind: ExprField, Tok: -1, Y: elem}
			}
		}
		if elem != nil {
			e.Elems = append(e.Elems, *elem)
			sep := inner.accept(",")
			if sep < 0 && kind == ExprDict {
				sep = inner.accept(";")
			}
			e.Seps = append(e.Seps, sep)
		}
		if inner.pos == start {
			inner.next()
		}
	}
	c.pos = end
	if e.Close >= 0 {
		c.pos = e.Close + 1
	}
	return e
}
