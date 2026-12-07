package main

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// The texts of cobra and pflag are replaced here, at the root, and every command inherits them:
// the help, the usage, the help command, the help flag and the flag errors. The CLI then words
// every message the same way, never with a library's raw text.

// usageTemplate takes cobra's template without aliases, examples or groups, which the CLI does
// not use, and calls flags options.
const usageTemplate = `Usage:{{if .Runnable}}
  {{.UseLine}}{{if .HasAvailableFlags}} [options]{{end}}{{end}}{{if .HasAvailableSubCommands}}
  {{.CommandPath}} <command>{{end}}{{if .HasAvailableSubCommands}}

Commands:{{range .Commands}}{{if (or .IsAvailableCommand (eq .Name "help"))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

Options:
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableInheritedFlags}}

Global options:
{{.InheritedFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableSubCommands}}

"{{.CommandPath}} <command> --help" details a command.{{end}}
`

// setUsage puts the CLI's own texts on root, once all its commands are added.
func setUsage(root *cobra.Command) {
	root.SetUsageTemplate(usageTemplate)
	root.PersistentFlags().BoolP("help", "h", false, "show this help")
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return fmt.Errorf("%s: %s", cmd.CommandPath(), flagReason(err))
	})
	help := &cobra.Command{
		Use:   "help [command]",
		Short: "Show a command's help",
		RunE: func(c *cobra.Command, args []string) error {
			cmd, rest, err := c.Root().Find(args)
			if err != nil {
				return err
			}
			if len(rest) > 0 {
				return unknownCommand(cmd, rest[0])
			}
			return cmd.Help()
		},
	}
	root.SetHelpCommand(help)
	// Cobra adds "[flags]" to the usage line: the template writes "[options]" instead. The
	// suggestion distance is 0 until cobra sets it itself: 2 is its value.
	var each func(*cobra.Command)
	each = func(c *cobra.Command) {
		c.DisableFlagsInUseLine = true
		c.SuggestionsMinimumDistance = 2
		for _, sub := range c.Commands() {
			each(sub)
		}
	}
	each(root)
	help.DisableFlagsInUseLine = true
}

// subcommandArgs refuses an argument where only a subcommand is allowed. Without it, cobra would
// show the help with code 0: a CI that calls a mistyped command would pass without checking
// anything.
func subcommandArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return unknownCommand(cmd, args[0])
	}
	return nil
}

// noArgs replaces cobra.NoArgs, whose message names the command differently from the others.
func noArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("%s: extra argument %q", cmd.CommandPath(), args[0])
	}
	return nil
}

// unknownCommand names the unknown command and suggests the closest one, as cobra does.
func unknownCommand(parent *cobra.Command, name string) error {
	if s := parent.SuggestionsFor(name); len(s) > 0 {
		return fmt.Errorf("unknown command %q, did you mean %q?", name, s[0])
	}
	return fmt.Errorf("unknown command %q: \"%s --help\" lists the commands", name, parent.CommandPath())
}

// flagReason rewrites a pflag error.
func flagReason(err error) string {
	var notExist *pflag.NotExistError
	var noValue *pflag.ValueRequiredError
	var badValue *pflag.InvalidValueError
	var badSyntax *pflag.InvalidSyntaxError
	switch {
	case errors.As(err, &notExist):
		return fmt.Sprintf("unknown option %s", dashed(notExist.GetSpecifiedName(), notExist.GetSpecifiedShortnames()))
	case errors.As(err, &noValue):
		return fmt.Sprintf("option %s needs a value", dashed(noValue.GetSpecifiedName(), noValue.GetSpecifiedShortnames()))
	case errors.As(err, &badValue):
		return fmt.Sprintf("value %q refused for option --%s", badValue.GetValue(), badValue.GetFlag().Name)
	case errors.As(err, &badSyntax):
		return fmt.Sprintf("malformed option %q", badSyntax.GetSpecifiedFlag())
	}
	return "unreadable options"
}

// dashed writes an option as the user typed it: -x in a short group, --name otherwise.
func dashed(name, shorthands string) string {
	if shorthands != "" {
		return "-" + name
	}
	return "--" + name
}
