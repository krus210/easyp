package main

import (
	"path/filepath"
	"testing"
)

// Cases use t.Chdir and therefore stay sequential.
func TestFormatSelectionMatchesBuf(t *testing.T) {
	cases := []formatModeCase{
		{name: "path dir", files: modeFiles, args: []string{"--path", "a"}},
		{name: "path file", files: modeFiles, args: []string{"--path", "a/x.proto"}},
		{name: "path union", files: modeFiles, args: []string{"--path", "a/x.proto", "--path", "sub"}},
		{name: "path comma list", files: modeFiles, args: []string{"--path", "a,sub"}},
		{name: "path dot slash and trailing slash", files: modeFiles, args: []string{"--path", "./a/", "--path", "sub/"}},
		{name: "path absolute", files: modeFiles, args: []string{"--path", rootPlaceholder + "/a"}},
		{name: "path missing", files: modeFiles, args: []string{"--path", "nope"}},
		{name: "path nested twice", files: modeFiles, args: []string{"--path", "a", "--path", "a/x.proto"}},
		{name: "path from subdir", files: modeFiles, cwd: "a", args: []string{"--path", "x.proto"}},
		{name: "path with input", files: modeFiles, args: []string{"--path", "a/x.proto", "a"}},
		{name: "path outside input", files: modeFiles, args: []string{"--path", "sub", "a"}},
		{name: "path partly outside input", files: modeFiles, args: []string{"--path", "a/x.proto", "--path", "sub", "a"}},
		{name: "path missing inside input", files: modeFiles, args: []string{"--path", "a/nope", "a"}},
		{name: "path equals input", files: modeFiles, args: []string{"--path", "./a", "a"}},
		{name: "path equals cwd", files: modeFiles, args: []string{"--path", "."}},
		{name: "path with proto file input", files: modeFiles, args: []string{"--path", "a/x.proto", "a/x.proto"}},
		{name: "path with write", files: modeFiles, args: []string{"-w", "--path", "a/x.proto"}},
		{name: "exclude dir", files: modeFiles, args: []string{"--exclude-path", "a"}},
		{name: "exclude file", files: modeFiles, args: []string{"--exclude-path", "a/x.proto"}},
		{name: "exclude everything", files: modeFiles, args: []string{"--exclude-path", "a", "--exclude-path", "sub"}},
		{name: "exclude missing", files: modeFiles, args: []string{"--exclude-path", "nope"}},
		{name: "exclude outside input", files: modeFiles, args: []string{"--exclude-path", "sub", "a"}},
		{name: "exclude equals input", files: modeFiles, args: []string{"--exclude-path", "a", "a"}},
		{name: "exclude equals cwd", files: modeFiles, args: []string{"--exclude-path", "."}},
		{name: "exclude with proto file input", files: modeFiles, args: []string{"--exclude-path", "a/ok.proto", "a/x.proto"}},
		{name: "path and exclude", files: modeFiles, args: []string{"--path", "a", "--exclude-path", "a/x.proto"}},
		{name: "path and exclude same", files: modeFiles, args: []string{"--path", "./a/", "--exclude-path", "a"}},
		{name: "path and exclude same file", files: modeFiles, args: []string{"--path", "a/x.proto", "--exclude-path", "a/x.proto", "a"}},
		{name: "exclude contains path", files: modeFiles, args: []string{"--exclude-path", "a", "--path", "a/x.proto"}},
		{name: "exclude with write", files: modeFiles, args: []string{"-w", "--exclude-path", "sub"}},

		// Deviation 1: what --path or the path argument names is formatted
		// even inside a directory skipped without a path.
		{name: "path selects skipped dir", files: map[string]string{"easyp_vendor/v.proto": "message.proto", "a.proto": "enum.proto"}, args: []string{"--path", "easyp_vendor"}},
		{name: "path selects file in hidden dir", files: map[string]string{".hidden/h.proto": "message.proto", ".hidden/i.proto": "enum.proto"}, args: []string{"--path", ".hidden/h.proto"}},
		{name: "path selects hidden file", files: map[string]string{".h.proto": "message.proto", "a.proto": "enum.proto"}, args: []string{"--path", ".h.proto", "--path", "a.proto"}},
		{name: "write explicit file in skipped dir", files: map[string]string{"node_modules/p/n.proto": "message.proto"}, args: []string{"-w", "node_modules/p/n.proto"}},
		{name: "write explicit skipped dir", files: map[string]string{"node_modules/p/n.proto": "message.proto"}, args: []string{"-w", "node_modules"}},

		// Native separators: backslashes on Windows.
		{name: "native path argument", files: modeFiles, args: []string{"-w", filepath.FromSlash("a/x.proto")}},
		{name: "native path flags", files: modeFiles, args: []string{"--path", filepath.FromSlash("a/x.proto"), "--exclude-path", filepath.FromSlash("sub/c.proto")}},
		{name: "native output dir", files: modeFiles, args: []string{"-o", filepath.FromSlash("out/nested"), filepath.FromSlash("a/")}},
		{name: "native stdin path", stdin: unformattedProto, args: []string{"--stdin-filepath", filepath.FromSlash("foo/bar.proto")}},
		{name: "native same path error", files: modeFiles, args: []string{"--path", filepath.FromSlash("a/x.proto"), "--exclude-path", "a/x.proto"}},

		{name: "symlinks followed", files: map[string]string{"real/r.proto": "message.proto"}, links: map[string]string{"linkdir": "real", "zfile.proto": "real/r.proto"}},
		{name: "symlink to file", files: map[string]string{"real/r.proto": "message.proto"}, links: map[string]string{"lf.proto": "real/r.proto"}},
		{name: "symlink seen twice", files: map[string]string{"real/r.proto": "message.proto"}, links: map[string]string{"linkdir": "real", "linkfile.proto": "real/r.proto"}},
		{name: "symlink outside input", files: map[string]string{"in/real/r.proto": "message.proto", "ext/e.proto": "enum.proto"}, links: map[string]string{"in/extlink": "../ext"}, cwd: "in"},
		{name: "symlink loop", files: map[string]string{"real/r.proto": "message.proto"}, links: map[string]string{"real/loop": ".."}},
		{name: "broken symlink", files: map[string]string{"real/r.proto": "message.proto"}, links: map[string]string{"broken.proto": "nope.proto", "brokendir": "nope"}},
		{name: "symlinks disabled", files: map[string]string{"real/r.proto": "message.proto"}, links: map[string]string{"linkdir": "real", "lf.proto": "real/r.proto"}, args: []string{"--disable-symlinks"}},
		{name: "symlinked input dir", files: map[string]string{"real/r.proto": "message.proto"}, links: map[string]string{"linkdir": "real"}, args: []string{"linkdir"}},
		{name: "symlinked input dir disabled", files: map[string]string{"real/r.proto": "message.proto"}, links: map[string]string{"linkdir": "real"}, args: []string{"--disable-symlinks", "linkdir"}},
		{name: "symlinked input file", files: map[string]string{"real/r.proto": "message.proto"}, links: map[string]string{"lf.proto": "real/r.proto"}, args: []string{"lf.proto"}},
		{name: "symlinked input file disabled", files: map[string]string{"real/r.proto": "message.proto"}, links: map[string]string{"lf.proto": "real/r.proto"}, args: []string{"--disable-symlinks", "lf.proto"}},
		{name: "path through symlink", files: map[string]string{"real/r.proto": "message.proto"}, links: map[string]string{"linkdir": "real"}, args: []string{"--path", "linkdir"}},
		{name: "path through symlink disabled", files: map[string]string{"real/r.proto": "message.proto"}, links: map[string]string{"linkdir": "real"}, args: []string{"--disable-symlinks", "--path", "linkdir"}},
		{name: "write through symlinks", files: map[string]string{"real/r.proto": "message.proto", "real/s.proto": "enum.proto"}, links: map[string]string{"linkdir": "real", "lf.proto": "real/s.proto"}, args: []string{"-w"}},
		{name: "write symlinks disabled", files: map[string]string{"real/r.proto": "message.proto"}, links: map[string]string{"lf.proto": "real/r.proto"}, args: []string{"-w", "--disable-symlinks", "lf.proto"}},
		// buf reads a .proto file input from its directory; with symlinks
		// disabled a symlinked directory holds no files.
		{name: "write file below symlinked dir disabled", files: map[string]string{"ext/f.proto": "message.proto"}, links: map[string]string{"ws/alias": "../ext"}, cwd: "ws", args: []string{"-w", "--disable-symlinks", "alias/f.proto"}},
		{name: "write file below symlinked dir", files: map[string]string{"ext/f.proto": "message.proto"}, links: map[string]string{"ws/alias": "../ext"}, cwd: "ws", args: []string{"-w", "alias/f.proto"}},
		{name: "write file two levels below symlinked dir disabled", files: map[string]string{"ext/sub/f.proto": "message.proto"}, links: map[string]string{"ws/alias": "../ext"}, cwd: "ws", args: []string{"-w", "--disable-symlinks", "alias/sub/f.proto"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertFormatLikeBuf(t, tc)
		})
	}
}
