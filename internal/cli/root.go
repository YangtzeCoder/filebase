package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"filebase/internal/errs"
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
	root := &cobra.Command{
		Use:           "filebase",
		Short:         "Query and update structured text files",
		SilenceErrors: true,
		SilenceUsage:  true,
		Version:       version,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(io.Discard)
	root.AddCommand(
		newPlaceholder("exec", "Run a JSON request"),
		newPlaceholder("config", "Manage project configuration"),
	)
	return root
}

func newPlaceholder(name, short string) *cobra.Command {
	return &cobra.Command{
		Use:   name,
		Short: short,
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return cmd.Help()
			}
			return errs.New(errs.CodeNotImplemented, "args", name+" is not implemented yet")
		},
	}
}
