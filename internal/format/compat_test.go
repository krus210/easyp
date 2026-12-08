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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
			assert.Equal(t, commentTexts(t, input), commentTexts(t, got))
		})
	}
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
