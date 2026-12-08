package printer

// The trivia index is a port of protocompile experimental/ast/printer
// trivia.go (Apache-2.0, Buf Technologies) at the reference commit. It is
// kept close to the original so upstream changes port line by line; names in
// comments refer to the original functions.

import (
	"bytes"

	"github.com/easyp-tech/easyprotoc/lexer"

	"github.com/easyp-tech/easyp/internal/format/syntax"
)

// item is one element of the token stream as protocompile's lexer sees it:
// a code token, a comment, or whitespace. Whitespace is split like
// protocompile does: a run without line breaks, or a single "\n".
type item struct {
	// tok is the token index of a code token or comment, -1 for whitespace.
	tok  int32
	text []byte
}

func (it item) isSpace() bool   { return it.tok < 0 }
func (it item) isNewline() bool { return it.tok < 0 && len(it.text) == 1 && it.text[0] == '\n' }

// attached holds the trivia bound to one code token.
type attached struct {
	// leading is the trivia between the previous code token of the same
	// scope and this one, minus what went to a trailing run or a slot.
	leading []item
	// trailing is the comment on the same line after this token.
	trailing []item
}

// scope holds the detached trivia of one scope: the file, a body or a
// bracketed header part. Trivia before the last blank line in front of an
// element stays in the element's slot, so it keeps its position when
// elements are reordered.
type scope struct {
	// slots[k] is the detached trivia before element k; the last slot is the
	// trivia between the last element and the end of the scope.
	slots [][]item
	// starts[k] is the token index of the first token of element k.
	starts []int32
	// blankBefore[k] reports a blank line before element k.
	blankBefore []bool
	// blankBeforeClose reports a blank line before the end of the scope.
	blankBeforeClose bool
}

// endSlot returns the trivia between the last element and the scope's end.
func (s *scope) endSlot() []item {
	if s == nil || len(s.slots) == 0 {
		return nil
	}
	return s.slots[len(s.slots)-1]
}

// hasBlankBefore reports a blank line before element i.
func (s *scope) hasBlankBefore(i int) bool {
	return s != nil && i < len(s.blankBefore) && s.blankBefore[i]
}

func (s *scope) hasComments() bool {
	if s == nil {
		return false
	}
	for _, slot := range s.slots {
		if hasComment(slot) {
			return true
		}
	}
	return false
}

// trivia is the trivia decomposition of one file.
type trivia struct {
	f     *syntax.File
	items []item
	// match maps an open bracket item to its close item and back; -1 for
	// any other item or an unmatched bracket.
	match []int32
	// itemOf maps a token index to its item index.
	itemOf []int32
	tokens []attached
	// scopes maps the token index of an open bracket to its scope; file
	// holds the file scope.
	scopes map[int32]*scope
	file   *scope
	// slotOf maps the token index of an element start to its slot.
	slotOf map[int32][]item
	// blankOf reports a blank line before the element starting at a token.
	blankOf map[int32]bool
}

// scopeMode classifies a scope: decl scopes end elements at `;` or a body,
// literal scopes also at `,`.
type scopeMode uint8

const (
	modeDecl scopeMode = iota
	modeList
	modeDict
)

func (m scopeMode) isLiteral() bool { return m == modeList || m == modeDict }

func newTrivia(f *syntax.File) *trivia {
	t := &trivia{
		f:       f,
		tokens:  make([]attached, f.Len()),
		itemOf:  make([]int32, f.Len()),
		scopes:  make(map[int32]*scope),
		slotOf:  make(map[int32][]item),
		blankOf: make(map[int32]bool),
	}
	t.split()
	t.matchBrackets()
	w := walker{t: t, pos: 0, start: 0, end: len(t.items)}
	t.file = w.walkScope(-1, modeDecl)
	return t
}

// split builds the item list from tokens and the whitespace gaps between
// them.
func (t *trivia) split() {
	f := t.f
	appendSpace := func(gap []byte) {
		for len(gap) > 0 {
			before, after, found := bytes.Cut(gap, []byte{'\n'})
			if len(before) > 0 {
				t.items = append(t.items, item{tok: -1, text: before})
			}
			if !found {
				break
			}
			t.items = append(t.items, item{tok: -1, text: gap[len(before) : len(before)+1]})
			gap = after
		}
	}
	for i := range f.Len() {
		gap := f.Gap(i)
		if i == 0 {
			gap = bytes.TrimPrefix(gap, []byte("\xEF\xBB\xBF"))
		}
		appendSpace(gap)
		t.itemOf[i] = int32(len(t.items))
		t.items = append(t.items, item{tok: int32(i), text: f.Text(i)})
	}
	appendSpace(f.Gap(f.Len()))
}

// matchBrackets pairs `(` `[` `{` `<` with their closing brackets, and the
// first and last string of a run of adjacent strings, like protocompile's
// lexer and parser fuse them: the angle brackets of map types and message
// literals are the only `<` `>` of the language, and a compound string is
// one fused token whose interior strings form a scope.
func (t *trivia) matchBrackets() {
	t.match = make([]int32, len(t.items))
	var stack []int32
	runStart, runEnd := -1, -1
	endRun := func() {
		if runEnd > runStart {
			t.match[runStart] = int32(runEnd)
			t.match[runEnd] = int32(runStart)
		}
		runStart, runEnd = -1, -1
	}
	for i, it := range t.items {
		t.match[i] = -1
		if it.isSpace() || t.f.IsComment(int(it.tok)) {
			continue
		}
		tok := int(it.tok)
		if t.f.Kind(tok) == lexer.KindString {
			if runStart < 0 {
				runStart = i
			}
			runEnd = i
			continue
		}
		endRun()
		switch {
		case t.f.Is(tok, "("), t.f.Is(tok, "["), t.f.Is(tok, "{"), t.f.Is(tok, "<"):
			stack = append(stack, int32(i))
		case t.f.Is(tok, ")"), t.f.Is(tok, "]"), t.f.Is(tok, "}"), t.f.Is(tok, ">"):
			if len(stack) > 0 && closes(t.f, int(t.items[stack[len(stack)-1]].tok), tok) {
				open := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				t.match[open] = int32(i)
				t.match[i] = open
			}
		}
	}
	endRun()
}

func closes(f *syntax.File, open, close int) bool {
	switch {
	case f.Is(open, "("):
		return f.Is(close, ")")
	case f.Is(open, "["):
		return f.Is(close, "]")
	case f.Is(open, "{"):
		return f.Is(close, "}")
	default:
		return f.Is(close, ">")
	}
}

func (t *trivia) leading(i int) []item { return t.tokens[i].leading }

func (t *trivia) trailing(i int) []item { return t.tokens[i].trailing }

func (t *trivia) scope(open int) *scope { return t.scopes[int32(open)] }

// isComment reports whether it is a comment.
func (t *trivia) isComment(it item) bool {
	return it.tok >= 0 && t.f.IsComment(int(it.tok))
}

// is reports whether it is the code token s.
func (t *trivia) is(it item, s string) bool {
	return it.tok >= 0 && t.f.Is(int(it.tok), s)
}

// isFused reports whether it is an open bracket with a matching close.
func (t *trivia) isFused(idx int) bool {
	return t.match[idx] > int32(idx)
}

func hasComment(items []item) bool {
	for _, it := range items {
		if !it.isSpace() {
			return true
		}
	}
	return false
}

// firstNewline returns the index of the first newline item, or len(items).
func firstNewline(items []item) int {
	for i, it := range items {
		if it.isNewline() {
			return i
		}
	}
	return len(items)
}

// splitDetached splits trivia at the last blank line: two newline items
// separated by nothing but whitespace.
func splitDetached(items []item) (detached, rest []item) {
	lastBlankEnd := -1
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		switch {
		case !it.isSpace():
			lastBlankEnd = -1
		case it.isNewline():
			if lastBlankEnd != -1 {
				return items[:lastBlankEnd], items[lastBlankEnd:]
			}
			lastBlankEnd = i
		}
	}
	return nil, items
}

// walker is a cursor over the items of one scope. Moving over an open
// bracket skips its whole bracketed group, like protocompile's cursor over a
// fused token.
type walker struct {
	t          *trivia
	pos        int
	start, end int
}

// next returns the next item index and advances, or -1 at the end.
func (w *walker) next() int {
	if w.pos >= w.end {
		return -1
	}
	i := w.pos
	if w.t.isFused(i) {
		w.pos = int(w.t.match[i]) + 1
	} else {
		w.pos++
	}
	return i
}

// prev steps back over one item (a whole bracketed group).
func (w *walker) prev() {
	if w.pos <= w.start {
		return
	}
	i := w.pos - 1
	if m := w.t.match[i]; m >= 0 && m < int32(i) {
		w.pos = int(m)
		return
	}
	w.pos = i
}

// peek returns the next code item index without advancing, or -1.
func (w *walker) peek() int {
	saved := w.pos
	defer func() { w.pos = saved }()
	for i := w.next(); i >= 0; i = w.next() {
		if it := w.t.items[i]; !it.isSpace() && !w.t.isComment(it) {
			return i
		}
	}
	return -1
}

func (w *walker) skippable(i int) bool {
	it := w.t.items[i]
	return it.isSpace() || w.t.isComment(it)
}

func (w *walker) isSeparator(mode scopeMode, i int) bool {
	if i < 0 {
		return false
	}
	it := w.t.items[i]
	switch {
	case w.t.is(it, ","):
		return mode.isLiteral()
	case w.t.is(it, ";"):
		return mode == modeDict
	}
	return false
}

// walkScope records the trivia of the scope the walker covers; openTok is
// the token index of its open bracket, -1 for the file.
func (w *walker) walkScope(openTok int32, mode scopeMode) *scope {
	t := w.t
	s := &scope{}
	var pending []item
	hadBlank := false
	for i := w.next(); i >= 0; i = w.next() {
		if w.skippable(i) {
			pending = append(pending, t.items[i])
			continue
		}
		// A comment on the line of the open brace, before the first
		// element, trails the brace.
		if len(s.slots) == 0 && openTok >= 0 {
			nl := firstNewline(pending)
			if nl < len(pending) && hasComment(pending[:nl]) {
				t.tokens[openTok].trailing = pending[:nl]
				pending = pending[nl:]
			}
		}
		detached, rest := splitDetached(pending)
		s.slots = append(s.slots, detached)
		blank := hadBlank
		if len(s.blankBefore) == 0 && !blank && hasComment(detached) {
			blank = true
		}
		s.blankBefore = append(s.blankBefore, blank)
		tok := t.items[i].tok
		s.starts = append(s.starts, tok)
		t.tokens[tok] = attached{leading: rest}
		pending = nil
		hadBlank = w.walkDecl(i, mode)
	}
	s.slots = append(s.slots, pending)
	if !hadBlank && openTok >= 0 && len(pending) > 0 {
		detached, rest := splitDetached(pending)
		hadBlank = hasComment(detached) && hasComment(rest)
	}
	s.blankBeforeClose = hadBlank
	for k, tok := range s.starts {
		t.slotOf[tok] = s.slots[k]
		t.blankOf[tok] = s.blankBefore[k]
	}
	if openTok >= 0 {
		t.scopes[openTok] = s
	}
	return s
}

// walkFused records the scope inside the bracket group opening at item
// open and returns the item index of its close bracket.
func (w *walker) walkFused(open int, parentSawAssign bool) int {
	t := w.t
	closeIdx := int(t.match[open])
	mode := modeDecl
	switch {
	case t.is(t.items[open], "["):
		mode = modeList
	case t.is(t.items[open], "{"), t.is(t.items[open], "<"):
		if parentSawAssign {
			mode = modeDict
		}
	}
	inner := walker{t: t, pos: open + 1, start: open + 1, end: closeIdx}
	s := inner.walkScope(t.items[open].tok, mode)

	last := len(s.slots) - 1
	detached, rest := splitDetached(s.slots[last])
	s.slots[last] = detached
	t.tokens[t.items[closeIdx].tok] = attached{leading: rest}
	return closeIdx
}

// walkDecl records the trivia of the element starting at item first and
// reports whether a blank line separates it from the next element.
func (w *walker) walkDecl(first int, mode scopeMode) bool {
	t := w.t
	endTok := first
	var pending []item
	sawAssign := false
	for i := first; i >= 0; i = w.next() {
		if i != first && w.skippable(i) {
			pending = append(pending, t.items[i])
			continue
		}
		it := t.items[i]
		if i != first {
			leading := pending
			nl := firstNewline(leading)
			hoistInline := nl < len(leading) ||
				mode == modeDict && t.is(it, ",") && t.is(t.items[endTok], "}")
			if hasComment(leading[:nl]) && hoistInline {
				t.tokens[t.items[endTok].tok].trailing = leading[:nl]
				leading = leading[nl:]
			}
			t.tokens[it.tok] = attached{leading: leading}
			pending = nil
		}
		if t.is(it, "=") {
			sawAssign = true
		}
		endTok = i
		fused := t.isFused(i)
		if fused {
			endTok = w.walkFused(i, sawAssign)
		}
		boundary := t.is(it, ";")
		if fused && t.is(it, "{") {
			next := w.peek()
			switch {
			case w.isSeparator(mode, next):
				boundary = false
			case sawAssign && next >= 0 && t.is(t.items[next], ";"):
				boundary = false
			default:
				boundary = true
			}
		}
		if mode.isLiteral() && t.is(it, ",") {
			boundary = true
		}
		if boundary {
			break
		}
	}

	// Trailing trivia of the element: comments on its last line and blank
	// lines below, up to the last newline.
	afterNewline := false
	atEndOfScope := true
	hasBlankLine := false
	var trailing []item
	for i := w.next(); i >= 0; i = w.next() {
		it := t.items[i]
		isNewline := it.isNewline()
		isSpace := it.isSpace() && !isNewline
		isComment := t.isComment(it)
		if !afterNewline && !isNewline && !isSpace && !isComment {
			w.prev()
			atEndOfScope = false
			break
		}
		if afterNewline && !isNewline && !isSpace {
			nl := firstNewline(trailing)
			detached, rest := splitDetached(trailing[nl:])
			hasBlankLine = len(detached) > 0
			w.prev()
			for range rest {
				w.prev()
			}
			trailing = trailing[:nl+len(detached)]
			atEndOfScope = false
			break
		}
		afterNewline = afterNewline || isNewline
		trailing = append(trailing, it)
	}
	if atEndOfScope && len(pending) > 0 && len(trailing) == 0 {
		nl := firstNewline(pending)
		if hasComment(pending[:nl]) {
			trailing = pending[:nl]
		}
		rest := pending[nl:]
		if hasComment(rest) {
			_, attachedRest := splitDetached(rest)
			hasBlankLine = len(rest) > len(attachedRest)
			for range rest {
				w.prev()
			}
		}
	}
	if atEndOfScope && !afterNewline && len(trailing) > 0 && t.is(t.items[endTok], ";") {
		hasBlock := false
		for _, it := range trailing {
			if t.isComment(it) && bytes.HasPrefix(it.text, []byte("/*")) {
				hasBlock = true
				break
			}
		}
		if hasBlock {
			for range trailing {
				w.prev()
			}
			trailing = nil
		}
	}
	if atEndOfScope && afterNewline {
		nl := firstNewline(trailing)
		for range len(trailing) - nl {
			w.prev()
		}
		trailing = trailing[:nl]
	}
	if len(trailing) > 0 {
		t.tokens[t.items[endTok].tok].trailing = trailing
	}
	return hasBlankLine
}
