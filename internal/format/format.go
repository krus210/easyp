// Package format prints Protocol Buffers sources byte for byte like the
// pinned reference buf format (see package reference). Tokens come from the
// easyprotoc lexer, package syntax builds the lossless tree and package
// printer prints it.
package format

import (
	"fmt"

	"github.com/easyp-tech/easyp/internal/format/printer"
	"github.com/easyp-tech/easyp/internal/format/syntax"
)

// Source formats one .proto source. Like buf, it formats sources with syntax
// errors as far as the parser recovers from them. A source with a corrupt
// top-level definition, which buf rejects, returns its first syntax error as
// a *syntax.Error (deviation 3: the position matches buf, the message is
// EasyP's own).
func Source(src []byte) ([]byte, error) {
	f, err := syntax.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("Parse: %w", err)
	}
	if f.Corrupt() {
		first := f.Errors()[0]
		return nil, &first
	}
	return printer.Print(make([]byte, 0, len(src)), f), nil
}
