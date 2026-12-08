package format

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/easyp-tech/easyp/internal/sourceview"
	"github.com/easyp-tech/easyp/internal/workspace"
)

// Options configures Run.
type Options struct {
	// Root is the directory selected when Path is empty, normally the
	// working directory.
	Root string
	// Path is an explicit file or directory. Empty selects Root and skips
	// easyp_vendor, node_modules, hidden directories and nested Git
	// repositories (deviation 1 from buf); an explicit path is formatted
	// exactly as buf would, without skipping.
	Path string
	// Stdout receives the formatted files concatenated in path order.
	Stdout io.Writer
}

// Run formats the selected files and prints them to Stdout. Nothing is printed
// unless every file formats.
func Run(opts Options) error {
	files, err := selectFiles(opts.Root, opts.Path)
	if err != nil {
		return fmt.Errorf("selectFiles: %w", err)
	}
	var out []byte
	for _, file := range files {
		src, err := os.ReadFile(file.path)
		if err != nil {
			return fmt.Errorf("ReadFile: %w", err)
		}
		formatted, err := Source(src)
		if err != nil {
			return fmt.Errorf("%s: %w", file.display, err)
		}
		out = append(out, formatted...)
	}
	if _, err := opts.Stdout.Write(out); err != nil {
		return fmt.Errorf("Write: %w", err)
	}
	return nil
}

type selected struct {
	path    string
	display string
	// key orders files like buf: by slash-separated path relative to the
	// selected directory, compared byte by byte.
	key string
}

func selectFiles(root, path string) ([]selected, error) {
	var files []selected
	add := func(dir, display, path string) error {
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return fmt.Errorf("Rel: %w", err)
		}
		files = append(files, selected{path: path, display: filepath.Join(display, rel), key: filepath.ToSlash(rel)})
		return nil
	}

	if path == "" {
		err := workspace.Walk(root, func(p string, entry fs.DirEntry, walkErr error) error {
			// A directory alias into a nested repository is skipped like the
			// nested repository itself.
			if errors.Is(walkErr, sourceview.ErrNestedRepository) {
				return nil
			}
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || filepath.Ext(p) != ".proto" {
				return nil
			}
			return add(root, "", p)
		})
		if err != nil {
			return nil, fmt.Errorf("Walk: %w", err)
		}
	} else {
		abs := path
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(root, path)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return nil, fmt.Errorf("Stat: %w", err)
		}
		if !info.IsDir() {
			return []selected{{path: abs, display: path, key: filepath.ToSlash(path)}}, nil
		}
		err = filepath.WalkDir(abs, func(p string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || filepath.Ext(p) != ".proto" {
				return nil
			}
			return add(abs, path, p)
		})
		if err != nil {
			return nil, fmt.Errorf("WalkDir: %w", err)
		}
	}
	slices.SortFunc(files, func(a, b selected) int {
		return strings.Compare(a.key, b.key)
	})
	return files, nil
}
