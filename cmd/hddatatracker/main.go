// Commande hddatatracker : le cœur, piloté en ligne de commande.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/MorganKryze/HDDataTracker/contract"
	"github.com/MorganKryze/HDDataTracker/internal/connector"
)

// version est remplacée au build de release (-ldflags "-X main.version=...").
var version = "dev"

// errNotConforming n'est jamais affichée : le rapport dit déjà « non conforme ».
var errNotConforming = errors.New("connecteur non conforme")

// errInterrupted dit qu'un signal a arrêté la vérification : elle ne dit alors rien du connecteur.
var errInterrupted = errors.New("vérification interrompue")

// exitInterrupted est le code d'un programme arrêté par Ctrl-C (128 + SIGINT), distinct du code 1
// d'un connecteur non conforme.
const exitInterrupted = 130

func main() {
	os.Exit(execute(os.Args[1:], os.Stdout, os.Stderr))
}

func execute(args []string, stdout, stderr io.Writer) int {
	// Le connecteur tourne dans son propre groupe de processus et ne reçoit pas les signaux du
	// terminal (Ctrl-C, Ctrl-\, fermeture, session SSH perdue) : le contexte annulé l'arrête.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	defer stop()

	root := &cobra.Command{
		Use:           "hddatatracker",
		Short:         "Cherche, compare et suit des disques durs",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.AddCommand(versionCmd(), connectorCmd())
	if err := root.ExecuteContext(ctx); err != nil {
		if !errors.Is(err, errNotConforming) {
			fmt.Fprintf(stderr, "Erreur : %v\n", err)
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
		Short: "Affiche la version du cœur et celle du contrat des connecteurs",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "hddatatracker %s (contrat %s)\n", version, contract.Version)
			return err
		},
	}
}

func connectorCmd() *cobra.Command {
	// Sans RunE, cobra afficherait l'aide et sortirait avec le code 0 sur une sous-commande mal
	// tapée : une CI qui appelle « connector chek » passerait sans rien vérifier.
	group := &cobra.Command{
		Use:   "connector",
		Short: "Outils pour les connecteurs",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fmt.Errorf("sous-commande %q inconnue : hddatatracker connector check <chemin>", args[0])
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	var criteriaPath string
	check := &cobra.Command{
		Use:   "check <chemin>",
		Short: "Vérifie qu'un connecteur respecte le contrat",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return errors.New("indiquer le chemin du connecteur, un seul : hddatatracker connector check <chemin>")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			crit := contract.Criteria{Query: "disque dur NAS", ShipTo: "FR", Limit: 5}
			if criteriaPath != "" {
				var err error
				if crit, err = readCriteria(criteriaPath); err != nil {
					return err
				}
			}
			if err := crit.Validate(); err != nil {
				return fmt.Errorf("critères refusés : %w", err)
			}
			path, err := filepath.Abs(args[0])
			if err != nil {
				return fmt.Errorf("chemin du connecteur : %w", err)
			}
			r := connector.Check(cmd.Context(), path, crit)
			// L'étape coupée par le signal passerait pour un échec du connecteur : pas de rapport.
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
	check.Flags().StringVar(&criteriaPath, "criteria", "", "fichier JSON de critères (par défaut, 5 annonces « disque dur NAS » livrables en France)")
	group.AddCommand(check)
	return group
}

// readCriteria lit un fichier de critères. Une clé inconnue est refusée : une faute de frappe
// ignorée ferait vérifier le connecteur avec d'autres critères que ceux voulus.
func readCriteria(path string) (contract.Criteria, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return contract.Criteria{}, fmt.Errorf("lecture des critères : %w", err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return contract.Criteria{}, fmt.Errorf("critères %s illisibles, un objet JSON est attendu : %w", path, err)
	}
	for k := range keys {
		if !slices.Contains(contract.CriteriaKeys, k) {
			return contract.Criteria{}, fmt.Errorf("critères %s : clé %q inconnue du contrat %s", path, k, contract.Version)
		}
	}
	var crit contract.Criteria
	if err := json.Unmarshal(raw, &crit); err != nil {
		return contract.Criteria{}, fmt.Errorf("critères %s illisibles : %w", path, err)
	}
	return crit, nil
}
