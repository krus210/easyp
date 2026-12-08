package syntax

import (
	"fmt"

	"github.com/easyp-tech/easyprotoc/lexer"
)

// FirstLost is the source-loss guard of deviation 2 from buf: it returns an
// error at the first identifier, keyword, number or string of src that out
// lacks, or nil when out keeps all of them. Tokens are compared as
// protocompile sees them, so a malformed number, an unterminated string or a
// non-ASCII identifier counts; punctuation, comments, whitespace and
// unrecognized bytes do not. Occurrences are counted, the order is not:
// formatting reorders imports and options.
func FirstLost(src, out []byte) *Error {
	outTokens, err := tokenize(out)
	if err != nil {
		return nil
	}
	have := make(map[string]int)
	for i := range outTokens.out.Len() {
		if text, ok := word(out, outTokens.out, i); ok {
			have[text]++
		}
	}
	srcTokens, err := tokenize(src)
	if err != nil {
		return nil
	}
	ts := srcTokens.out
	if srcTokens.unparsed {
		// protocompile sees no tokens in a file that is not UTF-8 text and
		// buf prints it empty; its words are easyprotoc's.
		ts = lexer.NewTokenStream(0, 0)
		if err := lexer.Lex(src, ts); err != nil {
			return nil
		}
	}
	for i := range ts.Len() {
		text, ok := word(src, ts, i)
		if !ok && srcTokens.unparsed && ts.Kinds[i] == lexer.KindError && src[ts.Starts[i]] != '/' {
			// In easyprotoc's view, malformed strings and numbers are
			// errors; everything but a comment counts.
			text, ok = string(src[ts.Starts[i]:ts.Starts[i]+ts.Lens[i]]), true
		}
		if !ok {
			continue
		}
		if have[text] > 0 {
			have[text]--
			continue
		}
		lines := lineStarts(src)
		line := lineOf(lines, ts.Starts[i])
		return &Error{
			Line:    line + 1,
			Column:  int(ts.Starts[i]-lines[line]) + 1,
			Message: fmt.Sprintf("formatting would drop %q after a syntax error; fix the syntax error first", text),
			offset:  ts.Starts[i],
		}
	}
	return nil
}

func word(src []byte, ts *lexer.TokenStream, i int) (string, bool) {
	switch ts.Kinds[i] {
	case lexer.KindIdent, lexer.KindInt, lexer.KindFloat, lexer.KindString:
		return string(src[ts.Starts[i] : ts.Starts[i]+ts.Lens[i]]), true
	}
	return "", false
}
