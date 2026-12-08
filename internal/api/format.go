package api

import (
	"fmt"
	"os"

	"github.com/urfave/cli/v2"

	"github.com/easyp-tech/easyp/internal/format"
)

// Format prints .proto files formatted like the pinned reference buf format.
type Format struct{}

var _ Handler = (*Format)(nil)

// Command implements Handler.
func (f Format) Command() *cli.Command {
	return &cli.Command{
		Name:      "format",
		Usage:     "format .proto files like buf format",
		ArgsUsage: "[path]",
		Description: "Prints the formatted .proto files to stdout. Without a path, formats the current directory and " +
			"skips easyp_vendor, node_modules, hidden directories and nested Git repositories; an explicit file or " +
			"directory is formatted without skipping. No protobuf.mod, protobuf.lock or network access is needed.",
		Action: f.Action,
	}
}

// Action implements Handler.
func (f Format) Action(ctx *cli.Context) error {
	if ctx.NArg() > 1 {
		return &ExitError{Code: ExitCodeError, Err: fmt.Errorf("format accepts at most one path, got %d", ctx.NArg())}
	}
	root, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("Getwd: %w", err)
	}
	err = format.Run(format.Options{
		Root:   root,
		Path:   ctx.Args().First(),
		Stdout: ctx.App.Writer,
	})
	if err != nil {
		return fmt.Errorf("Run: %w", err)
	}
	return nil
}
