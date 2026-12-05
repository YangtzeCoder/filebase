package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"filebase/internal/errs"
	"filebase/internal/fs"
	"filebase/internal/output"
)

const version = "0.1.0"

func Execute(args []string, stdin io.Reader, stdout io.Writer) (int, error) {
	root := newRoot(stdin, stdout)
	root.SetArgs(args)

	err := root.Execute()
	if err == nil {
		return 0, nil
	}
	var execFailed execFailedError
	if errors.As(err, &execFailed) {
		return output.ExitCode(output.StatusFailed), nil
	}

	var collected interface {
		Error() string
		Errors() []errs.Error
	}
	if errors.As(err, &collected) {
		writeErr := output.Write(stdout, output.Response{
			Status: output.StatusFailed,
			Errors: collected.Errors(),
		})
		if writeErr != nil {
			return 1, fmt.Errorf("write error response: %w", writeErr)
		}
		return output.ExitCode(output.StatusFailed), nil
	}
	var appErr errs.Error
	if !errors.As(err, &appErr) {
		appErr = errs.New(errs.CodeInvalidArg, "args", err.Error())
	}

	writeErr := output.Write(stdout, output.Response{
		Status: output.StatusFailed,
		Errors: []errs.Error{appErr},
	})
	if writeErr != nil {
		return 1, fmt.Errorf("write error response: %w", writeErr)
	}
	return output.ExitCode(output.StatusFailed), nil
}

func newRoot(stdin io.Reader, stdout io.Writer) *cobra.Command {
	workdir := "."
	root := &cobra.Command{
		Use:           "filebase",
		Short:         "Query and update structured text files",
		SilenceErrors: true,
		SilenceUsage:  true,
		Version:       version,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
		PersistentPreRunE: func(_ *cobra.Command, _ []string) error {
			resolved, err := validateWorkdir(workdir)
			if err != nil {
				return err
			}
			workdir = resolved
			return nil
		},
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetVersionTemplate("{\"status\":\"ok\",\"version\":\"{{.Version}}\"}\n")
	root.PersistentFlags().StringVarP(&workdir, "workdir", "C", ".", "Working directory")
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(io.Discard)
	root.AddCommand(
		newExecCommand(func() string { return workdir }),
		newConfigCommand(func() string { return workdir }),
	)
	return root
}

func validateWorkdir(workdir string) (string, error) {
	if workdir == "" {
		return "", errs.New(errs.Code("invalid_workdir"), "--workdir", "workdir must not be empty")
	}
	absolute, err := filepath.Abs(filepath.Clean(fs.NormalizePath(workdir)))
	if err != nil {
		return "", errs.New(errs.Code("invalid_workdir"), "--workdir", fmt.Sprintf("cannot resolve workdir %q: %v", workdir, err))
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return "", errs.New(errs.Code("invalid_workdir"), "--workdir", fmt.Sprintf("workdir %q cannot be accessed: %v", workdir, err))
	}
	if !info.IsDir() {
		return "", errs.New(errs.Code("invalid_workdir"), "--workdir", fmt.Sprintf("workdir %q is not a directory", workdir))
	}
	directory, err := os.Open(absolute)
	if err != nil {
		return "", errs.New(errs.Code("invalid_workdir"), "--workdir", fmt.Sprintf("workdir %q cannot be accessed: %v", workdir, err))
	}
	if err := directory.Close(); err != nil {
		return "", errs.New(errs.Code("invalid_workdir"), "--workdir", fmt.Sprintf("close workdir %q: %v", workdir, err))
	}
	return absolute, nil
}
