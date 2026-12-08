package syntax_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/easyp-tech/easyp/internal/format/syntax"
)

func TestCorpusRoundTripsThroughTokenStream(t *testing.T) {
	t.Parallel()

	var inputs []string
	err := filepath.WalkDir("../testdata/compat", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && filepath.Ext(path) == ".proto" {
			inputs = append(inputs, path)
		}
		return nil
	})
	require.NoError(t, err)
	require.NotEmpty(t, inputs)

	for _, path := range inputs {
		t.Run(filepath.ToSlash(path), func(t *testing.T) {
			t.Parallel()
			src, err := os.ReadFile(path)
			require.NoError(t, err)

			f, err := syntax.Parse(src)
			require.NoError(t, err)
			assert.Equal(t, string(src), string(f.AppendSource(nil)))
		})
	}
}

func TestParseRoundTripsTrivia(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		src  string
	}{
		{name: "empty", src: ""},
		{name: "only whitespace", src: " \n\t\r\n"},
		{name: "bom", src: "\xEF\xBB\xBFsyntax = \"proto3\";\n"},
		{name: "crlf", src: "syntax = \"proto3\";\r\nmessage A {\r\n  int32 a = 1;\r\n}\r\n"},
		{name: "comments everywhere", src: "// lead\nsyntax = \"proto3\"; // trail\n/* a */ message /* b */ A { // c\n  // d\n  int32 a = 1;\n  // e\n}\n// eof"},
		{name: "empty decls", src: ";message A {;};;"},
		{name: "option literal", src: "option (x) = {a: 1; b: {c: 2}};\nmessage A { int32 a = 1 [(y) = {z: 3}]; }"},
		{name: "no trailing newline", src: "message A {}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f, err := syntax.Parse([]byte(tt.src))
			require.NoError(t, err)
			assert.Equal(t, tt.src, string(f.AppendSource(nil)))
		})
	}
}

func TestParseBuildsDeclTree(t *testing.T) {
	t.Parallel()

	src := "syntax = \"proto3\";\npackage a.b;\nimport \"x.proto\";\noption o = 1;\n;\n" +
		"message M {\n  int32 f = 1;\n  reserved 2;\n  message N {}\n}\nservice S { rpc R(M) returns (M); }\n"
	f, err := syntax.Parse([]byte(src))
	require.NoError(t, err)

	kinds := make([]syntax.DeclKind, 0, len(f.Decls))
	for _, d := range f.Decls {
		kinds = append(kinds, d.Kind)
	}
	assert.Equal(t, []syntax.DeclKind{
		syntax.DeclSyntax, syntax.DeclPackage, syntax.DeclImport, syntax.DeclOption,
		syntax.DeclEmpty, syntax.DeclDef, syntax.DeclDef,
	}, kinds)

	message := f.Decls[5]
	require.NotNil(t, message.Body)
	assert.Equal(t, "{", string(f.Text(message.Body.Open)))
	assert.Equal(t, "}", string(f.Text(message.Body.Close)))
	require.Len(t, message.Body.Decls, 3)
	assert.Equal(t, syntax.DeclDef, message.Body.Decls[0].Kind)
	assert.Equal(t, syntax.DeclRange, message.Body.Decls[1].Kind)
	nested := message.Body.Decls[2]
	require.NotNil(t, nested.Body)
	assert.Empty(t, nested.Body.Decls)
	assert.Equal(t, "message", string(f.Text(nested.Start)))
}

func TestParseRejectsUnbalancedInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		src  string
		line int
		col  int
	}{
		{name: "unclosed body", src: "message A {\n  int32 a = 1;\n", line: 1, col: 11},
		{name: "stray close", src: "message A {}\n}\n", line: 2, col: 1},
		{name: "missing semicolon at eof", src: "syntax = \"proto3\"", line: 1, col: 1},
		{name: "lexer error", src: "message A { int32 a = 1a; }", line: 1, col: 23},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := syntax.Parse([]byte(tt.src))
			var synErr *syntax.Error
			require.ErrorAs(t, err, &synErr)
			assert.Equal(t, tt.line, synErr.Line)
			assert.Equal(t, tt.col, synErr.Column)
		})
	}
}
