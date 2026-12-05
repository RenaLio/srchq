package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"srchq/internal/engine"
)

const version = "0.0.1"

type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string {
	if e.err == nil {
		return ""
	}
	return e.err.Error()
}

func (e *exitError) Unwrap() error { return e.err }

func main() {
	os.Exit(execute(os.Args[1:], os.Stdout, os.Stderr))
}

func execute(args []string, stdout, stderr io.Writer) int {
	root := newRootCmd()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)

	if err := root.Execute(); err != nil {
		var ee *exitError
		if errors.As(err, &ee) {
			if ee.err != nil {
				fmt.Fprintf(stderr, "error: %v\n", ee.err)
			}
			return ee.code
		}
		fmt.Fprintf(stderr, "error: %v\n", err)
		switch {
		case errors.Is(err, engine.ErrNotConfigured):
			return 5
		case errors.Is(err, engine.ErrAllFailed):
			return 3
		default:
			return 2
		}
	}
	return 0
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:     "srchq [query]",
		Short:   "One search entry for Tavily and Exa",
		Long:    "srchq is a single search entry for Tavily and Exa.\nIt tries configured providers in order and reports which one answered.",
		Version: version,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return cmd.Help()
			}
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			return runSearch(cmd, args[0], cfg)
		},
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetVersionTemplate("srchq v{{.Version}}\n")
	root.PersistentFlags().String("config", "", "path to config file (default: platform config dir)")
	addSearchFlags(root)
	root.AddCommand(newSearchCmd())
	root.AddCommand(newFetchCmd())
	root.AddCommand(newConfigCmd())
	return root
}
