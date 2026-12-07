package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	line1 = `{"id":"a-1","title":"WD Red Plus 12 To","url":"https://shop.example/a-1","price":{"amount":18990,"currency":"EUR"},"condition":"new"}`
	desc  = `{"contract":"1.0","name":"fake","version":"0.1.0","shop":"Boutique de test","criteria":["query"],"limits":{}}`
)

// fakeConnector écrit un faux connecteur dans dir. Avec absentCode à 3 il respecte le contrat ;
// il enregistre les critères reçus dans criteria.json.
func fakeConnector(t *testing.T, dir, absentCode string) string {
	t.Helper()
	script := `#!/bin/sh
L1='` + line1 + `'
case "$1" in
describe) echo '` + desc + `' ;;
search) cat >"` + filepath.Join(dir, "criteria.json") + `"; echo "$L1" ;;
get)
  case "$(cat)" in
  *'"a-1"'*) echo "$L1" ;;
  *) exit ` + absentCode + ` ;;
  esac
  ;;
esac
`
	path := filepath.Join(dir, "connector")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func run(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = execute(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestVersionPrintsContract(t *testing.T) {
	code, out, _ := run("version")
	if code != 0 || out != "hddatatracker dev (contrat 1.0)\n" {
		t.Fatalf("code %d, sortie %q", code, out)
	}
}

func TestResolveVersion(t *testing.T) {
	installed := &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}}
	cases := []struct {
		name    string
		stamped string
		info    *debug.BuildInfo
		ok      bool
		want    string
	}{
		{"injectée au build", "0.2.0", installed, true, "0.2.0"},
		{"go install d'un tag, sans le v", "dev", installed, true, "0.1.0"},
		{"build local sans VCS", "dev", &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, true, "dev"},
		{"version de module vide", "dev", &debug.BuildInfo{}, true, "dev"},
		{"sans informations de build", "dev", nil, false, "dev"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := resolveVersion(c.stamped, c.info, c.ok); got != c.want {
				t.Fatalf("resolveVersion = %q, attendu %q", got, c.want)
			}
		})
	}
}

// TestLdflagsVersion construit le binaire comme make dist et vérifie que -X atteint bien la
// variable : un renommage ou un initialiseur non constant la laisserait à « dev » sans erreur.
func TestLdflagsVersion(t *testing.T) {
	if testing.Short() {
		t.Skip("construit un binaire")
	}
	bin := filepath.Join(t.TempDir(), "hddatatracker")
	build := exec.Command("go", "build", "-ldflags", "-X main.version=9.8.7", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build : %v\n%s", err, out)
	}
	out, err := exec.Command(bin, "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := string(out); got != "hddatatracker 9.8.7 (contrat 1.0)\n" {
		t.Fatalf("sortie %q", got)
	}
}

func TestConnectorCheckExitCode(t *testing.T) {
	t.Run("connecteur conforme", func(t *testing.T) {
		dir := t.TempDir()
		code, out, errOut := run("connector", "check", fakeConnector(t, dir, "3"))
		if code != 0 || !strings.Contains(out, "Verdict : conforme") || errOut != "" {
			t.Fatalf("code %d\nstdout : %s\nstderr : %s", code, out, errOut)
		}
		got, err := os.ReadFile(filepath.Join(dir, "criteria.json"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != `{"query":"disque dur NAS","ship_to":"FR","limit":5}` {
			t.Fatalf("critères par défaut : %s", got)
		}
	})

	t.Run("connecteur cassé", func(t *testing.T) {
		code, out, errOut := run("connector", "check", fakeConnector(t, t.TempDir(), "1"))
		if code == 0 || !strings.Contains(out, "ÉCHEC") {
			t.Fatalf("code %d\nstdout : %s", code, out)
		}
		// Le rapport dit déjà « non conforme » : stderr ne le répète pas.
		if errOut != "" {
			t.Fatalf("stderr : %q", errOut)
		}
	})

	t.Run("chemin relatif résolu depuis le dossier courant", func(t *testing.T) {
		dir := t.TempDir()
		fakeConnector(t, dir, "3")
		t.Chdir(dir)
		if code, out, errOut := run("connector", "check", "connector"); code != 0 {
			t.Fatalf("code %d\nstdout : %s\nstderr : %s", code, out, errOut)
		}
	})

	t.Run("chemin manquant", func(t *testing.T) {
		code, out, errOut := run("connector", "check")
		if code == 0 || out != "" || !strings.Contains(errOut, "chemin du connecteur") {
			t.Fatalf("code %d\nstdout : %s\nstderr : %s", code, out, errOut)
		}
	})

	// Une faute de frappe dans un Makefile ou une CI ne doit pas passer pour une vérification réussie.
	t.Run("sous-commande inconnue", func(t *testing.T) {
		code, out, errOut := run("connector", "chek", fakeConnector(t, t.TempDir(), "3"))
		if code != 1 || out != "" || !strings.HasPrefix(errOut, "Erreur : ") || !strings.Contains(errOut, `"chek"`) {
			t.Fatalf("code %d\nstdout : %s\nstderr : %s", code, out, errOut)
		}
	})

	t.Run("groupe sans sous-commande", func(t *testing.T) {
		code, out, errOut := run("connector")
		if code != 0 || !strings.Contains(out, "check") || errOut != "" {
			t.Fatalf("code %d\nstdout : %s\nstderr : %s", code, out, errOut)
		}
	})

	t.Run("critères fournis", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(t.TempDir(), "criteria.json")
		if err := os.WriteFile(file, []byte(`{"query":"ironwolf","limit":2}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if code, out, errOut := run("connector", "check", fakeConnector(t, dir, "3"), "--criteria", file); code != 0 {
			t.Fatalf("code %d\nstdout : %s\nstderr : %s", code, out, errOut)
		}
		got, err := os.ReadFile(filepath.Join(dir, "criteria.json"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != `{"query":"ironwolf","limit":2}` {
			t.Fatalf("critères envoyés : %s", got)
		}
	})

	for _, tc := range []struct{ name, criteria, want string }{
		{"limite hors contrat", `{"limit":5000}`, "limit"},
		{"clé inconnue", `{"limt":5}`, "limt"},
		{"json coupé", `{"limit":`, "JSON incomplet"},
		{"limite en texte", `{"limit":"5"}`, "champ limit"},
		{"null", `null`, "null au lieu d'un objet"},
	} {
		t.Run("critères refusés, "+tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "criteria.json")
			if err := os.WriteFile(file, []byte(tc.criteria), 0o644); err != nil {
				t.Fatal(err)
			}
			code, out, errOut := run("connector", "check", fakeConnector(t, t.TempDir(), "3"), "--criteria", file)
			if code == 0 || out != "" || !strings.Contains(errOut, tc.want) || !strings.HasPrefix(errOut, "Erreur : ") {
				t.Fatalf("code %d\nstdout : %s\nstderr : %s", code, out, errOut)
			}
			assertFrench(t, out+errOut)
		})
	}

	t.Run("fichier de critères absent", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "absent.json")
		code, out, errOut := run("connector", "check", fakeConnector(t, t.TempDir(), "3"), "--criteria", missing)
		if code != 1 || out != "" || !strings.Contains(errOut, "fichier introuvable") {
			t.Fatalf("code %d\nstdout : %s\nstderr : %s", code, out, errOut)
		}
		assertFrench(t, out+errOut)
	})
}

// assertFrench échoue si une sortie de la CLI contient un texte anglais venu de cobra, de pflag,
// d'encoding/json ou du système.
func assertFrench(t *testing.T, output string) {
	t.Helper()
	for _, english := range []string{
		"unknown", "Usage:", "Flags:", "help for", "Did you mean", "Available Commands", "[flags]",
		"[command]", "for more information", "Help about", "flag needs", "json:", "cannot", "unmarshal",
		"no such file", "permission denied", "exec format error", "fork/exec", "invalid argument", "invalid character", "unexpected",
	} {
		if strings.Contains(output, english) {
			t.Errorf("texte anglais %q dans la sortie :\n%s", english, output)
		}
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

// Le connecteur tourne dans son propre groupe de processus : le signal reçu par la CLI doit
// l'arrêter, sinon il survit orphelin et sans délai. Une interruption ne dit rien du connecteur :
// aucun verdict, et le code 130 la distingue d'un connecteur non conforme.
func TestSignalStopsConnector(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT} {
		t.Run(sig.String(), func(t *testing.T) {
			dir := t.TempDir()
			pidFile := filepath.Join(dir, "pid")
			path := filepath.Join(dir, "connector")
			script := `#!/bin/sh
case "$1" in
describe) echo '` + desc + `' ;;
search) echo $$ >"` + pidFile + `"; exec sleep 30 ;;
esac
`
			if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			type result struct {
				code        int
				out, errOut string
			}
			done := make(chan result, 1)
			go func() {
				code, out, errOut := run("connector", "check", path)
				done <- result{code, out, errOut}
			}()

			// Le pid écrit prouve que execute tourne déjà : le signal arrive après son abonnement.
			pid := waitPID(t, pidFile)
			if err := syscall.Kill(os.Getpid(), sig); err != nil {
				t.Fatal(err)
			}
			select {
			case r := <-done:
				if r.code != 130 {
					t.Errorf("code %d après %v, attendu 130", r.code, sig)
				}
				if r.out != "" {
					t.Errorf("stdout après %v : %q", sig, r.out)
				}
				if !strings.Contains(r.errOut, "vérification interrompue") || strings.Contains(r.errOut, "signal received") {
					t.Errorf("stderr après %v : %q", sig, r.errOut)
				}
			case <-time.After(6 * time.Second):
				t.Fatalf("la commande ne rend pas la main après %v", sig)
			}
			if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
				t.Fatalf("connecteur %d encore vivant après %v : %v", pid, sig, err)
			}
		})
	}
}

// Aide, options, commandes inconnues et connecteurs impossibles à lancer : tout ce que la CLI
// écrit est en français, y compris ce que cobra et le système produiraient en anglais.
func TestCLISpeaksFrench(t *testing.T) {
	dir := t.TempDir()
	good := fakeConnector(t, dir, "3")
	notExec := filepath.Join(dir, "not-exec")
	if err := os.WriteFile(notExec, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		args []string
		code int
		want string
	}{
		{"commande mal tapée", []string{"conector", "check", good}, 1, "commande \"conector\" inconnue, voulez-vous dire «\u202fconnector\u202f»\u202f?"},
		{"commande inconnue", []string{"zzz"}, 1, `commande "zzz" inconnue`},
		{"option sans valeur", []string{"connector", "check", good, "--criteria"}, 1, "l'option --criteria attend une valeur"},
		{"option inconnue", []string{"connector", "check", good, "--bogus"}, 1, "option --bogus inconnue"},
		{"option courte inconnue", []string{"-x"}, 1, "option -x inconnue"},
		{"argument en trop pour version", []string{"version", "extra"}, 1, `argument "extra" en trop`},
		{"aide d'un sujet inconnu", []string{"help", "conector"}, 1, `commande "conector" inconnue`},
		{"connecteur absent", []string{"connector", "check", filepath.Join(dir, "nope")}, 1, "lancement impossible\u202f: fichier introuvable"},
		{"connecteur non exécutable", []string{"connector", "check", notExec}, 1, "chmod +x"},
		{"aide de la racine", []string{"--help"}, 0, "Commandes\u202f:"},
		{"aide courte", []string{"-h"}, 0, "Utilisation\u202f:"},
		{"racine sans commande", nil, 0, "Utilisation\u202f:"},
		{"aide de check", []string{"connector", "check", "--help"}, 0, "--criteria fichier"},
		{"commande help", []string{"help", "connector"}, 0, "check"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, out, errOut := run(c.args...)
			if code != c.code || !strings.Contains(out+errOut, c.want) {
				t.Fatalf("code %d, attendu %d et %q\nstdout : %s\nstderr : %s", code, c.code, c.want, out, errOut)
			}
			assertFrench(t, out+errOut)
		})
	}
}
