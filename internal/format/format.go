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

// Source formats one .proto source.
func Source(src []byte) ([]byte, error) {
	f, err := syntax.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("Parse: %w", err)
	}
	return printer.Print(make([]byte, 0, len(src)), f), nil
}
