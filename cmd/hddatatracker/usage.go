package main

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Les textes de cobra et de pflag sont en anglais : l'aide, l'usage, la commande help, l'option
// d'aide et les erreurs d'options sont remplacés ici, à la racine, et toutes les commandes en
// héritent.

// usageTemplate reprend le modèle de cobra en français, sans alias, exemples ni groupes, que la
// CLI n'utilise pas.
const usageTemplate = `Utilisation :{{if .Runnable}}
  {{.UseLine}}{{if .HasAvailableFlags}} [options]{{end}}{{end}}{{if .HasAvailableSubCommands}}
  {{.CommandPath}} <commande>{{end}}{{if .HasAvailableSubCommands}}

Commandes :{{range .Commands}}{{if (or .IsAvailableCommand (eq .Name "help"))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

Options :
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableInheritedFlags}}

Options communes :
{{.InheritedFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableSubCommands}}

« {{.CommandPath}} <commande> --help » détaille une commande.{{end}}
`

// inFrench pose les textes français sur root, une fois toutes ses commandes ajoutées.
func inFrench(root *cobra.Command) {
	root.SetUsageTemplate(usageTemplate)
	root.PersistentFlags().BoolP("help", "h", false, "affiche l'aide de la commande")
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return fmt.Errorf("%s : %s", cmd.CommandPath(), flagReason(err))
	})
	help := &cobra.Command{
		Use:   "help [commande]",
		Short: "Affiche l'aide d'une commande",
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
	// Cobra ajoute « [flags] » à la ligne d'usage : le modèle écrit « [options] » à la place. La
	// distance des suggestions vaut 0 tant que cobra ne l'a pas fixée lui-même : 2 est sa valeur.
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

// subcommandArgs refuse un argument là où seule une sous-commande est admise. Sans lui, cobra
// répondrait en anglais, ou afficherait l'aide avec le code 0 : une CI qui appelle une commande
// mal tapée passerait sans rien vérifier.
func subcommandArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return unknownCommand(cmd, args[0])
	}
	return nil
}

// noArgs remplace cobra.NoArgs, dont le message est en anglais.
func noArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("%s : argument %q en trop", cmd.CommandPath(), args[0])
	}
	return nil
}

// unknownCommand nomme la commande inconnue et propose la plus proche, comme le fait cobra.
func unknownCommand(parent *cobra.Command, name string) error {
	if s := parent.SuggestionsFor(name); len(s) > 0 {
		return fmt.Errorf("commande %q inconnue, voulez-vous dire « %s » ?", name, s[0])
	}
	return fmt.Errorf("commande %q inconnue : « %s --help » liste les commandes", name, parent.CommandPath())
}

// flagReason traduit une erreur de pflag.
func flagReason(err error) string {
	var notExist *pflag.NotExistError
	var noValue *pflag.ValueRequiredError
	var badValue *pflag.InvalidValueError
	var badSyntax *pflag.InvalidSyntaxError
	switch {
	case errors.As(err, &notExist):
		return fmt.Sprintf("option %s inconnue", dashed(notExist.GetSpecifiedName(), notExist.GetSpecifiedShortnames()))
	case errors.As(err, &noValue):
		return fmt.Sprintf("l'option %s attend une valeur", dashed(noValue.GetSpecifiedName(), noValue.GetSpecifiedShortnames()))
	case errors.As(err, &badValue):
		return fmt.Sprintf("valeur %q refusée pour l'option --%s", badValue.GetValue(), badValue.GetFlag().Name)
	case errors.As(err, &badSyntax):
		return fmt.Sprintf("option %q mal écrite", badSyntax.GetSpecifiedFlag())
	}
	return "options illisibles"
}

// dashed écrit une option comme l'utilisateur l'a tapée : -x dans un groupe court, --nom sinon.
func dashed(name, shorthands string) string {
	if shorthands != "" {
		return "-" + name
	}
	return "--" + name
}
