package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/RenaLio/srchq/internal/config"
)

func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Manage the config file",
		Long: `Manage the config file: write an init template or print its path.
The config file itself is never displayed — it may contain plaintext keys;
use ` + "`config path`" + ` to locate it and edit it by hand.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			flagPath, _ := cmd.Flags().GetString("config")
			path, _ := config.ResolvePath(flagPath)
			fmt.Fprintln(cmd.OutOrStdout(), path)
			return nil
		},
	}

	init := &cobra.Command{
		Use:   "init",
		Short: "Write an init template to the config path",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			flagPath, _ := cmd.Flags().GetString("config")
			path, _ := config.ResolvePath(flagPath)
			if err := config.InitFile(path); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "wrote %s\n", path)
			return nil
		},
	}

	pathCmd := &cobra.Command{
		Use:   "path",
		Short: "Print the config file path",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			flagPath, _ := cmd.Flags().GetString("config")
			path, _ := config.ResolvePath(flagPath)
			fmt.Fprintln(cmd.OutOrStdout(), path)
			return nil
		},
	}

	cmd.AddCommand(init, pathCmd)
	return cmd
}

// loadConfig resolves and loads the config, honoring the persistent --config
// flag. Config problems are config-level errors (exit 5).
func loadConfig(cmd *cobra.Command) (*config.Config, error) {
	flagPath, _ := cmd.Flags().GetString("config")
	path, explicit := config.ResolvePath(flagPath)
	if explicit {
		if _, err := os.Stat(path); err != nil {
			return nil, &exitError{code: 5, err: fmt.Errorf("config file not found: %s", path)}
		}
	}
	cfg, err := config.Load(path)
	if err != nil {
		return nil, &exitError{code: 5, err: err}
	}
	return cfg, nil
}

func keyOr(envVal, cfgVal string) string {
	if envVal != "" {
		return envVal
	}
	return cfgVal
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
