package format_test

import (
	"bytes"
	"flag"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/easyp-tech/easyprotoc/protoc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/easyp-tech/easyp/internal/format"
	"github.com/easyp-tech/easyp/internal/format/reference"
	"github.com/easyp-tech/easyp/internal/format/syntax"
)

// update regenerates expected outputs with the pinned buf. Expected outputs are
// never written by hand: CI runs TestCorpusMatchesReference without -update and
// fails when the committed files differ from what the pinned buf prints.
var update = flag.Bool("update", false, "regenerate compat corpus expected outputs with the pinned buf")

const corpusDir = "testdata/compat"

// notIdempotent lists corpus cases on which the reference buf itself is not
// idempotent. EasyP prints what buf prints, so formatting these cases twice
// must change the output too; a case that becomes idempotent is removed here.
var notIdempotent = map[string]string{
	"header/options_noncanonical.proto": "buf sorts an option name written with spaces by a key without its parenthesized components, then prints the name canonically, so its own output sorts differently",
}

// dropsComments lists corpus cases on which the reference buf itself loses
// comment text. EasyP prints what buf prints, so the comments invariant
// expects exactly the listed comments to disappear.
var dropsComments = map[string][]string{
	// buf elides the separators of message literal fields and prints only
	// their trailing comments; a comment on its own line before a `,` is
	// lost.
	"upstream/buf/proto2/option/v1/option_message_field.proto": {"Leadingcommenton','"},
}

type corpusCase struct {
	name   string
	input  string
	golden string
}

func corpus(t *testing.T) []corpusCase {
	t.Helper()
	var cases []corpusCase
	err := filepath.WalkDir(corpusDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".proto" {
			return nil
		}
		name, err := filepath.Rel(corpusDir, path)
		if err != nil {
			return err
		}
		cases = append(cases, corpusCase{
			name:   filepath.ToSlash(name),
			input:  path,
			golden: strings.TrimSuffix(path, ".proto") + ".golden",
		})
		return nil
	})
	require.NoError(t, err)
	require.NotEmpty(t, cases)
	return cases
}

func TestCorpusMatchesReference(t *testing.T) {
	t.Parallel()
	buf := reference.Buf(t)

	for _, tc := range corpus(t) {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.CommandContext(t.Context(), buf, "format", filepath.Base(tc.input))
			cmd.Dir = filepath.Dir(tc.input)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			want, err := cmd.Output()
			require.NoError(t, err, stderr.String())

			if *update {
				require.NoError(t, os.WriteFile(tc.golden, want, 0o644))
				return
			}
			got, err := os.ReadFile(tc.golden)
			require.NoError(t, err, "expected output is missing; regenerate with go test ./internal/format -run TestCorpusMatchesReference -update")
			assert.Equal(t, string(want), string(got), "expected output differs from the pinned buf; regenerate it, never edit it by hand")
		})
	}
}

func TestCorpusFormatsLikeReference(t *testing.T) {
	t.Parallel()

	for _, tc := range corpus(t) {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			input, err := os.ReadFile(tc.input)
			require.NoError(t, err)
			want, err := os.ReadFile(tc.golden)
			require.NoError(t, err)

			got, err := format.Source(input)
			require.NoError(t, err)
			assert.Equal(t, string(want), string(got))

			again, err := format.Source(got)
			require.NoError(t, err)
			if reason, ok := notIdempotent[tc.name]; ok {
				assert.NotEqual(t, string(got), string(again), "case became idempotent; remove it from notIdempotent (%s)", reason)
				return
			}
			assert.Equal(t, string(got), string(again), "formatting is not idempotent")
		})
	}
}

// TestCorpusKeepsComments checks that formatting loses no comment text: the
// formatter may move comments, rewrite `//` to `/* */` and reindent block
// comments, but every comment's words survive.
func TestCorpusKeepsComments(t *testing.T) {
	t.Parallel()

	for _, tc := range corpus(t) {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			input, err := os.ReadFile(tc.input)
			require.NoError(t, err)

			got, err := format.Source(input)
			require.NoError(t, err)
			want := slices.DeleteFunc(commentTexts(t, input), func(text string) bool {
				return slices.Contains(dropsComments[tc.name], text)
			})
			assert.Equal(t, want, commentTexts(t, got))
		})
	}
}

// TestCorpusKeepsSchema checks that formatting does not change the meaning
// of a file: every corpus input that easyprotoc compiles, with its imports
// resolved from its directory, compiles to the same descriptor after
// formatting. Inputs that do not compile (missing imports, deliberately odd
// sources) are skipped.
func TestCorpusKeepsSchema(t *testing.T) {
	t.Parallel()

	compiled := 0
	for _, tc := range corpus(t) {
		input, err := os.ReadFile(tc.input)
		require.NoError(t, err)
		name := filepath.Base(tc.input)
		dir := protoc.DirResolver(filepath.Dir(tc.input))
		compile := func(src []byte) (*descriptorpb.FileDescriptorSet, error) {
			result, err := protoc.Compile(t.Context(), []string{name},
				protoc.WithResolver(protoc.MultiResolver{protoc.MemResolver{name: src}, dir}),
				protoc.WithStandardImports(true),
			)
			if err != nil {
				return nil, err
			}
			return result.DescriptorSet(), nil
		}
		want, err := compile(input)
		if err != nil {
			continue
		}
		compiled++
		t.Run(tc.name, func(t *testing.T) {
			got, err := format.Source(input)
			require.NoError(t, err)
			gotSet, err := compile(got)
			require.NoError(t, err)
			assert.True(t, proto.Equal(sortImports(want), sortImports(gotSet)), "descriptor changed by formatting")
		})
	}
	t.Logf("%d corpus inputs compile", compiled)
	assert.NotZero(t, compiled)
}

// sortImports sorts the dependencies of every file, keeping the public and
// weak markers on the same imports: the formatter sorts imports, which
// changes only their order.
func sortImports(set *descriptorpb.FileDescriptorSet) *descriptorpb.FileDescriptorSet {
	set = proto.CloneOf(set)
	for _, file := range set.GetFile() {
		deps := file.GetDependency()
		public := make(map[string]bool)
		for _, i := range file.GetPublicDependency() {
			public[deps[i]] = true
		}
		weak := make(map[string]bool)
		for _, i := range file.GetWeakDependency() {
			weak[deps[i]] = true
		}
		slices.Sort(deps)
		file.PublicDependency, file.WeakDependency = nil, nil
		for i, dep := range deps {
			if public[dep] {
				file.PublicDependency = append(file.PublicDependency, int32(i))
			}
			if weak[dep] {
				file.WeakDependency = append(file.WeakDependency, int32(i))
			}
		}
	}
	return set
}

// commentTexts returns the sorted texts of the comments in src without
// comment markers and whitespace.
func commentTexts(t *testing.T, src []byte) []string {
	t.Helper()
	f, err := syntax.Parse(src)
	require.NoError(t, err)
	var texts []string
	for i := range f.Len() {
		if !f.IsComment(i) {
			continue
		}
		text := string(f.Text(i))
		if body, ok := strings.CutPrefix(text, "//"); ok {
			text = body
		} else {
			text = strings.TrimSuffix(strings.TrimPrefix(text, "/*"), "*/")
		}
		texts = append(texts, strings.Join(strings.Fields(text), ""))
	}
	slices.Sort(texts)
	return texts
}
