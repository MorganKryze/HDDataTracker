// Command hddatatracker is the core, driven from the command line.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/MorganKryze/HDDataTracker/contract"
	"github.com/MorganKryze/HDDataTracker/internal/connector"
	"github.com/MorganKryze/HDDataTracker/internal/oserr"
)

// version is replaced at the release build (-ldflags "-X main.version=..."), without the tag's "v".
// The initializer must stay a constant: the linker writes the value into the variable's static
// data, which a function call would overwrite when the package starts.
var version = "dev"

// buildVersion returns the version shown. The one stamped at build wins; failing that, the one the
// Go toolchain wrote into the binary (go install ...@v0.1.0, or a build in a git clone); otherwise
// "dev".
func buildVersion() string {
	info, ok := debug.ReadBuildInfo()
	return resolveVersion(version, info, ok)
}

func resolveVersion(stamped string, info *debug.BuildInfo, ok bool) string {
	if stamped != "dev" {
		return stamped
	}
	if ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return stamped
}

// errNotConforming is never shown: the report already says "does not conform".
var errNotConforming = errors.New("connector does not conform")

// errInterrupted says a signal stopped the check: it then says nothing about the connector.
var errInterrupted = errors.New("check interrupted")

// exitInterrupted is the code of a program stopped by Ctrl-C (128 + SIGINT), distinct from the
// code 1 of a connector that does not conform.
const exitInterrupted = 130

func main() {
	os.Exit(execute(os.Args[1:], os.Stdout, os.Stderr))
}

func execute(args []string, stdout, stderr io.Writer) int {
	// The connector runs in its own process group and does not receive the terminal's signals
	// (Ctrl-C, Ctrl-\, closing, lost SSH session): the cancelled context stops it.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	defer stop()

	root := &cobra.Command{
		Use:           "hddatatracker",
		Short:         "Search, compare and track hard drives",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          subcommandArgs,
		RunE:          func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.AddCommand(versionCmd(), connectorCmd())
	setUsage(root)
	if err := root.ExecuteContext(ctx); err != nil {
		if !errors.Is(err, errNotConforming) {
			fmt.Fprintf(stderr, "Error: %v\n", err)
		}
		if errors.Is(err, errInterrupted) {
			return exitInterrupted
		}
		return 1
	}
	return 0
}

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Show the core version and the connector contract version",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "hddatatracker %s (contract %s)\n", buildVersion(), contract.Version)
			return err
		},
	}
}

func connectorCmd() *cobra.Command {
	// Without RunE, cobra would show the help and exit with code 0 on a mistyped subcommand (see
	// subcommandArgs).
	group := &cobra.Command{
		Use:   "connector",
		Short: "Tools for connectors",
		Args:  subcommandArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	var criteriaPath string
	check := &cobra.Command{
		Use:   "check <path>",
		Short: "Check that a connector follows the contract",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return errors.New("give the connector path, only one: hddatatracker connector check <path>")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			crit := contract.Criteria{Query: "NAS hard drive", ShipTo: "FR", Limit: 5}
			if criteriaPath != "" {
				var err error
				if crit, err = readCriteria(criteriaPath); err != nil {
					return err
				}
			}
			path, err := filepath.Abs(args[0])
			if err != nil {
				return fmt.Errorf("connector path: %w", oserr.Plain(err))
			}
			r := connector.Check(cmd.Context(), path, crit)
			// The step cut by the signal would pass for a connector failure: no report.
			if cmd.Context().Err() != nil {
				return errInterrupted
			}
			if err := r.Write(cmd.OutOrStdout()); err != nil {
				return err
			}
			if !r.OK() {
				return errNotConforming
			}
			return nil
		},
	}
	check.Flags().StringVar(&criteriaPath, "criteria", "", "JSON criteria `file` (default: 5 \"NAS hard drive\" listings shippable to France)")
	group.AddCommand(check)
	return group
}

// readCriteria reads a criteria file, refused if it leaves the contract (contract.DecodeCriteria).
func readCriteria(path string) (contract.Criteria, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return contract.Criteria{}, fmt.Errorf("criteria %s: %w", path, oserr.Plain(err))
	}
	crit, err := contract.DecodeCriteria(raw)
	if err != nil {
		return contract.Criteria{}, fmt.Errorf("criteria %s refused: %w", path, err)
	}
	return crit, nil
}
