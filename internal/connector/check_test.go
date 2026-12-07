package connector

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/MorganKryze/HDDataTracker/contract"
	"github.com/MorganKryze/HDDataTracker/internal/runner"
)

const (
	line1 = `{"id":"a-1","title":"WD Red Plus 12 To","url":"https://shop.example/a-1","price":{"amount":18990,"currency":"EUR"},"condition":"new"}`
	line2 = `{"id":"b-2","title":"Seagate IronWolf 8 To","url":"https://shop.example/b-2","price":{"amount":15900,"currency":"EUR"},"condition":"used"}`
	desc  = `{"contract":"1.0","name":"fake","version":"0.1.0","shop":"Boutique de test","criteria":["query","ship_to","limit"],"limits":{}}`
)

// conforming est un faux connecteur qui respecte le contrat : chaque cas cassé en remplace un
// morceau.
const conforming = `#!/bin/sh
L1='` + line1 + `'
L2='` + line2 + `'
case "$1" in
describe)
  echo '` + desc + `'
  ;;
search)
  cat >/dev/null
  echo "$L1"; echo "$L2"
  ;;
get)
  input=$(cat)
  case "$input" in
  *'"a-1"'*) echo "$L1" ;;
  *'"b-2"'*) echo "$L2" ;;
  *) echo "annonce absente" >&2; exit 3 ;;
  esac
  ;;
*)
  exit 2
  ;;
esac
`

var crit = contract.Criteria{Query: "disque dur NAS", ShipTo: "FR", Limit: 5}

func write(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "connector")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// broken remplace old par new dans le script conforme, et échoue si old n'y est pas : un
// remplacement sans effet ferait tester le connecteur conforme.
func broken(t *testing.T, old, new string) string {
	t.Helper()
	if !strings.Contains(conforming, old) {
		t.Fatalf("le script conforme ne contient pas %q", old)
	}
	return write(t, strings.Replace(conforming, old, new, 1))
}

func names(r Report) string {
	var out []string
	for _, s := range r.Steps {
		out = append(out, s.Name)
	}
	return strings.Join(out, ",")
}

func TestCheckPassesConformingConnector(t *testing.T) {
	r := Check(context.Background(), write(t, conforming), crit)
	if !r.OK() {
		t.Fatalf("connecteur conforme refusé : %+v", r.Steps)
	}
	if got := names(r); got != "describe,search,get,get id inconnu" {
		t.Fatalf("étapes : %s", got)
	}
}

func TestCheckFailsEachBrokenPart(t *testing.T) {
	// Une annonce valide en tête, puis plus d'annonces que la recherche n'en admet : le lanceur
	// arrête le connecteur, et une liste tronquée ne vaut pas une recherche conforme.
	tooMany := fmt.Sprintf(`echo "$L1"; i=0; while [ $i -lt %d ]; do printf '%s\n' $i; i=$((i+1)); done`,
		runner.SearchLimits.MaxListings, strings.Replace(line1, `"a-1"`, `"n-%d"`, 1))
	cases := []struct {
		name, old, new string
		failed         string // nom de l'étape ratée, la dernière du rapport
		detail         string
	}{
		{"describe illisible", "echo '" + desc + "'", "echo 'pas du json'", "describe", "hors contrat"},
		{"recherche vide", `echo "$L1"; echo "$L2"`, `:`, "search", "aucune annonce"},
		{"ligne invalide", `echo "$L1"; echo "$L2"`, `echo "$L1"; echo '{"id":"x"}'; echo "$L2"`, "search", "ligne 2"},
		{"recherche en code 1", `echo "$L1"; echo "$L2"`, `echo "$L1"; echo "panne" >&2; exit 1`, "search", `code 1 (erreur)` + " : " + `"panne\n"`},
		{"id inconnu signalé par le code 1", "exit 3", "exit 1", "get id inconnu", "code 1"},
		{"recherche tronquée", `echo "$L1"; echo "$L2"`, tooMany, "search", "sortie trop longue"},
		{"get qui renvoie un autre id", `*'"a-1"'*) echo "$L1"`, `*'"a-1"'*) echo "$L2"`, "get", "autre id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := Check(context.Background(), broken(t, tc.old, tc.new), crit)
			if r.OK() {
				t.Fatalf("connecteur cassé déclaré conforme : %+v", r.Steps)
			}
			last := r.Steps[len(r.Steps)-1]
			if last.Name != tc.failed || last.OK {
				t.Fatalf("dernière étape %q (OK %v), attendu l'échec de %q : %+v", last.Name, last.OK, tc.failed, r.Steps)
			}
			for _, s := range r.Steps[:len(r.Steps)-1] {
				if !s.OK {
					t.Fatalf("le rapport continue après l'échec de %q", s.Name)
				}
			}
			if !strings.Contains(last.Detail, tc.detail) {
				t.Fatalf("détail %q, attendu %q", last.Detail, tc.detail)
			}
		})
	}
}

func TestCheckCitesAtMostFiveRejectedLines(t *testing.T) {
	bad := strings.Repeat(`echo '{"id":"x"}'; `, 8)
	r := Check(context.Background(), broken(t, `echo "$L1"; echo "$L2"`, bad+`echo "$L1"`), crit)
	last := r.Steps[len(r.Steps)-1]
	if last.Name != "search" || last.OK {
		t.Fatalf("attendu l'échec de search : %+v", r.Steps)
	}
	for _, want := range []string{"lignes écartées\u202f: 8", "ligne 5 :", "... et 3 autres"} {
		if !strings.Contains(last.Detail, want) {
			t.Fatalf("détail %q sans %q", last.Detail, want)
		}
	}
	if strings.Contains(last.Detail, "ligne 6") {
		t.Fatalf("plus de 5 lignes citées : %q", last.Detail)
	}
}

func TestCheckRefusesRelativePath(t *testing.T) {
	r := Check(context.Background(), "connector", crit)
	if r.OK() || len(r.Steps) != 1 || !strings.Contains(r.Steps[0].Detail, "absolu") {
		t.Fatalf("chemin relatif accepté : %+v", r.Steps)
	}
}

// waitPID attend que le faux connecteur écrive son pid dans file, 6 s au plus.
func waitPID(t *testing.T, file string) int {
	t.Helper()
	for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		raw, _ := os.ReadFile(file)
		if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && pid > 0 {
			return pid
		}
	}
	t.Fatalf("le connecteur n'a pas écrit son pid dans %s", file)
	return 0
}

func TestCheckStopsConnectorWhenContextCancelled(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	path := broken(t, `echo "$L1"; echo "$L2"`, `echo $$ >"`+pidFile+`"; exec sleep 30`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan Report, 1)
	go func() { done <- Check(ctx, path, crit) }()

	pid := waitPID(t, pidFile)
	cancel()
	select {
	case r := <-done:
		if last := r.Steps[len(r.Steps)-1]; last.Name != "search" || last.OK {
			t.Fatalf("attendu l'échec de search : %+v", r.Steps)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("Check ne rend pas la main après l'annulation du contexte")
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("connecteur %d encore vivant après l'annulation : %v", pid, err)
	}
}

// Un connecteur n'est pas fiable : il reçoit la variable qu'il déclare, jamais celles d'autrui, même
// sous son propre préfixe.
func TestCheckPassesOnlyDeclaredVariables(t *testing.T) {
	t.Setenv("FAKE_KEY", "valeur-de-test")
	t.Setenv("FAKE_UNDECLARED", "valeur-de-test")
	t.Setenv("GITHUB_TOKEN", "valeur-de-test")
	namesFile := filepath.Join(t.TempDir(), "env")
	withEnv := strings.Replace(desc, `"limits"`, `"env":[{"name":"FAKE_KEY","required":true}],"limits"`, 1)
	script := strings.Replace(conforming, "echo '"+desc+"'", "echo '"+withEnv+"'", 1)
	script = strings.Replace(script, "  cat >/dev/null\n", "  cat >/dev/null; env | cut -d= -f1 >\""+namesFile+"\"\n", 1)
	if !strings.Contains(script, namesFile) || !strings.Contains(script, "FAKE_KEY") {
		t.Fatal("le script conforme n'a pas été modifié")
	}

	if r := Check(context.Background(), write(t, script), crit); !r.OK() {
		t.Fatalf("connecteur refusé : %+v", r.Steps)
	}
	raw, err := os.ReadFile(namesFile)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Fields(string(raw))
	if !slices.Contains(got, "FAKE_KEY") {
		t.Fatalf("FAKE_KEY déclarée mais absente de l'environnement : %v", got)
	}
	for _, name := range []string{"FAKE_UNDECLARED", "GITHUB_TOKEN"} {
		if slices.Contains(got, name) {
			t.Fatalf("%s transmise sans être déclarée : %v", name, got)
		}
	}
}

func TestReportIsFrenchAndNamesFailures(t *testing.T) {
	var out bytes.Buffer
	r := Check(context.Background(), broken(t, "exit 3", "exit 1"), crit)
	if err := r.Write(&out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"describe", "search", "get", "OK", "ÉCHEC", "code 3", "Verdict : non conforme au contrat 1.0"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("rapport sans %q :\n%s", want, out.String())
		}
	}

	out.Reset()
	if err := Check(context.Background(), write(t, conforming), crit).Write(&out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "Verdict : conforme au contrat 1.0\n") || strings.Contains(out.String(), "ÉCHEC") {
		t.Fatalf("rapport conforme :\n%s", out.String())
	}
}

func TestEmptyReportIsNotOK(t *testing.T) {
	if (Report{}).OK() {
		t.Fatal("un rapport sans étape est déclaré conforme")
	}
}

// Le rapport nomme chaque variable déclarée et dit si elle est transmise, jamais sa valeur : celui
// qui vérifie un connecteur voit quelle clé de son environnement part chez lui.
func TestCheckNamesDeclaredVariables(t *testing.T) {
	withEnv := strings.Replace(desc, `"limits"`, `"env":[{"name":"FAKE_KEY","required":false},{"name":"FAKE_TOKEN","required":true}],"limits"`, 1)
	path := broken(t, "echo '"+desc+"'", "echo '"+withEnv+"'")
	detail := func(t *testing.T) string {
		t.Helper()
		r := Check(context.Background(), path, crit)
		if len(r.Steps) == 0 || r.Steps[0].Name != "describe" || !r.Steps[0].OK {
			t.Fatalf("describe en échec : %+v", r.Steps)
		}
		return r.Steps[0].Detail
	}

	t.Setenv("FAKE_KEY", "valeur-secrete-123")
	t.Setenv("FAKE_TOKEN", "")
	os.Unsetenv("FAKE_TOKEN")
	got := detail(t)
	for _, want := range []string{"FAKE_KEY présente (facultative)", "FAKE_TOKEN absente (requise)"} {
		if !strings.Contains(got, want) {
			t.Errorf("détail %q sans %q", got, want)
		}
	}
	// Ni la valeur ni sa longueur.
	for _, never := range []string{"sans clé", "valeur-secrete-123", strconv.Itoa(len("valeur-secrete-123"))} {
		if strings.Contains(got, never) {
			t.Errorf("détail %q contient %q", got, never)
		}
	}

	os.Unsetenv("FAKE_KEY")
	if got := detail(t); !strings.Contains(got, "FAKE_KEY absente (facultative)") {
		t.Errorf("détail %q sans FAKE_KEY absente", got)
	}

	r := Check(context.Background(), write(t, conforming), crit)
	if got := r.Steps[0].Detail; !strings.HasSuffix(got, "contrat 1.0, sans clé") {
		t.Errorf("connecteur sans variable : %q", got)
	}
}
