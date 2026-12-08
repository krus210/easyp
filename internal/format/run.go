package format

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"

	"github.com/easyp-tech/easyp/internal/format/syntax"
)

// Options configures Run.
type Options struct {
	// Root is the directory relative paths are resolved against, normally the
	// working directory.
	Root string
	// Path is an explicit .proto file or directory. Empty selects Root and
	// skips easyp_vendor, node_modules, hidden directories and nested Git
	// repositories (deviation 1 from buf) unless Paths names them; an
	// explicit path is formatted exactly as buf would, without skipping.
	Path string
	// Paths limits a directory input to these files or directories.
	Paths []string
	// ExcludePaths removes these files or directories from a directory input.
	ExcludePaths []string
	// DisableSymlinks stops following symlinks while selecting files.
	DisableSymlinks bool
	// Diff prints a unified diff of every changed file to Stdout like buf
	// format -d, using the system diff. Alone it prints nothing else; with
	// Write or a non-stdout Output those results are written as well.
	Diff bool
	// Write rewrites changed files in place.
	Write bool
	// Output is "" or "-" for Stdout, a path with the .proto extension for a
	// single file receiving every formatted file, or a directory receiving
	// each formatted file at its path relative to the input.
	Output string
	// ExitCode makes Run return ErrUnformatted after writing its results if
	// any selected file was not already formatted.
	ExitCode bool
	// StdinFilepath, when set, formats a single file read from Stdin and
	// prints it to Stdout; the path is only used in messages.
	StdinFilepath string
	Stdin         io.Reader
	// Stdout receives the formatted files concatenated in path order.
	Stdout io.Writer
}

// ErrUnformatted reports, with Options.ExitCode, that some selected file was
// not already formatted. The results are written before it is returned.
var ErrUnformatted = errors.New("files are not formatted")

// Failure is an error whose message buf prints as "Failure: <message>".
type Failure struct {
	Message string
}

// Error implements error.
func (f *Failure) Error() string {
	return f.Message
}

func failuref(format string, args ...any) error {
	return &Failure{Message: fmt.Sprintf(format, args...)}
}

// sourceFailure reports a file that cannot be formatted like buf reports a
// file it rejects: "<path>:<line>:<column>:<message>".
func sourceFailure(path string, err error) error {
	var synErr *syntax.Error
	if errors.As(err, &synErr) {
		return failuref("%s:%d:%d:%s", path, synErr.Line, synErr.Column, synErr.Message)
	}
	return fmt.Errorf("%s: %w", path, err)
}

// Run formats the selected files and writes them where Options says. Nothing
// is written unless every file formats: a file with syntax errors that buf
// rejects, or whose formatting would lose source (see Source), fails the run
// with a *Failure at its first error.
func Run(ctx context.Context, opts Options) error {
	if opts.StdinFilepath != "" {
		return runStdin(ctx, opts)
	}
	if opts.Write && !isStdout(opts.Output) {
		return failuref("cannot use --output when using --write")
	}
	files, err := selectFiles(opts)
	if err != nil {
		return fmt.Errorf("selectFiles: %w", err)
	}
	sources := make([][]byte, len(files))
	formatted := make([][]byte, len(files))
	var changed []int
	for i, file := range files {
		sources[i], err = os.ReadFile(file.path)
		if err != nil {
			return fmt.Errorf("ReadFile: %w", err)
		}
		formatted[i], err = Source(sources[i])
		if err != nil {
			return sourceFailure(file.display, err)
		}
		if !bytes.Equal(sources[i], formatted[i]) {
			changed = append(changed, i)
		}
	}

	if opts.Diff {
		for _, i := range changed {
			if err := writeDiff(ctx, opts.Stdout, sources[i], formatted[i], files[i].display); err != nil {
				return err
			}
		}
	}
	switch {
	case opts.Diff && !opts.Write && isStdout(opts.Output):
		// Like buf, -d alone prints only the diff.
	case opts.Write:
		for _, i := range changed {
			if err := writeFile(files[i].path, formatted[i]); err != nil {
				return fmt.Errorf("writeFile: %w", err)
			}
		}
	case isStdout(opts.Output):
		if _, err := opts.Stdout.Write(bytes.Join(formatted, nil)); err != nil {
			return fmt.Errorf("Write: %w", err)
		}
	case filepath.Ext(opts.Output) == ".proto":
		if err := writeFile(resolve(opts.Root, opts.Output), bytes.Join(formatted, nil)); err != nil {
			return fmt.Errorf("writeFile: %w", err)
		}
	default:
		if err := writeDir(opts.Root, opts.Output, files, formatted); err != nil {
			return fmt.Errorf("writeDir: %w", err)
		}
	}
	if opts.ExitCode && len(changed) > 0 {
		return ErrUnformatted
	}
	return nil
}

func runStdin(ctx context.Context, opts Options) error {
	switch {
	case opts.Path != "":
		return failuref("cannot specify an input when using --stdin-filepath")
	case opts.Write:
		return failuref("cannot use --write when using --stdin-filepath")
	case !isStdout(opts.Output):
		return failuref("cannot use --output when using --stdin-filepath")
	case len(opts.Paths) > 0:
		return failuref("cannot use --path when using --stdin-filepath")
	case len(opts.ExcludePaths) > 0:
		return failuref("cannot use --exclude-path when using --stdin-filepath")
	}
	if path.Ext(filepath.ToSlash(opts.StdinFilepath)) != ".proto" {
		return failuref("--stdin-filepath must be a path to a .proto file")
	}
	src, err := io.ReadAll(opts.Stdin)
	if err != nil {
		return fmt.Errorf("ReadAll: %w", err)
	}
	formatted, err := Source(src)
	if err != nil {
		return sourceFailure(opts.StdinFilepath, err)
	}
	if opts.Diff {
		if err := writeDiff(ctx, opts.Stdout, src, formatted, opts.StdinFilepath); err != nil {
			return err
		}
	} else if _, err := opts.Stdout.Write(formatted); err != nil {
		return fmt.Errorf("Write: %w", err)
	}
	if opts.ExitCode && !bytes.Equal(src, formatted) {
		return ErrUnformatted
	}
	return nil
}

// writeDiff prints the diff of one file; a *Failure is returned unwrapped.
func writeDiff(ctx context.Context, w io.Writer, orig, formatted []byte, name string) error {
	diff, err := unifiedDiff(ctx, orig, formatted, name)
	if err != nil {
		return err
	}
	if _, err := w.Write(diff); err != nil {
		return fmt.Errorf("Write: %w", err)
	}
	return nil
}

func isStdout(output string) bool {
	return output == "" || output == "-"
}

func resolve(root, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(root, p)
}

// writeFile replaces the content of path like buf: existing files keep their
// permissions, new files get 0644.
func writeFile(path string, content []byte) (err error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("OpenFile: %w", err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("Close: %w", closeErr)
		}
	}()
	if _, err := file.Write(content); err != nil {
		return fmt.Errorf("Write: %w", err)
	}
	return nil
}

// writeDir writes every formatted file below the output directory at its path
// relative to the input, creating the directory like buf.
func writeDir(root, output string, files []selected, formatted [][]byte) error {
	dir := resolve(root, output)
	info, err := os.Stat(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return fmt.Errorf("Stat: %w", err)
	case !info.IsDir():
		return failuref("%s: not a directory", output)
	}
	for i, file := range files {
		target := filepath.Join(dir, filepath.FromSlash(file.rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("MkdirAll: %w", err)
		}
		if err := writeFile(target, formatted[i]); err != nil {
			return fmt.Errorf("writeFile: %w", err)
		}
	}
	return nil
}
