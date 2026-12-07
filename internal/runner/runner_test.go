package runner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/MorganKryze/HDDataTracker/contract"
)

const (
	line1  = `{"id":"a-1","title":"WD Red Plus 12 To","url":"https://shop.example/a-1","price":{"amount":18990,"currency":"EUR"},"condition":"new"}`
	line2  = `{"id":"b-2","title":"Seagate IronWolf 8 To","url":"https://shop.example/b-2","price":{"amount":15900,"currency":"EUR"},"condition":"used"}`
	descV1 = `{"contract":"1.0","name":"fake","version":"0.1.0","shop":"Boutique de test","criteria":["query"],"env":[{"name":"FAKE_KEY","required":true}],"limits":{}}`
)

// TestMain sert aussi de processus d'aide. Lancé avec leave-group, le binaire de test quitte le
// groupe de processus du connecteur, comme un petit-fils hostile, écrit son pid et attend 30 s en
// gardant les sorties qu'il a héritées.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "leave-group" {
		if syscall.Setpgid(0, 0) != nil || os.WriteFile(os.Args[2], []byte(strconv.Itoa(os.Getpid())), 0o644) != nil {
			os.Exit(1)
		}
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fake écrit un faux connecteur shell dans un dossier temporaire. Le script voit L1 et L2, deux
// annonces valides, et DIR, son propre dossier, pour y déposer ce que le test relit.
func fake(t *testing.T, body string) Connector {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "connector")
	script := "#!/bin/sh\nL1='" + line1 + "'\nL2='" + line2 + "'\nDIR='" + dir + "'\n" + body + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return Connector{Path: path}
}

// testLimits sont des bornes petites pour que chaque test reste rapide. Le délai reste large :
// sous charge, macOS met parfois plus de 2 s à lancer un script, et seuls les tests de délai
// fixent le leur.
func testLimits() Limits {
	return Limits{Timeout: 10 * time.Second, MaxLineBytes: 4096, MaxOutputBytes: 64 << 10, MaxListings: 10, MaxStderrBytes: 256}
}

func readFile(t *testing.T, c Connector, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(filepath.Dir(c.Path), name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func ids(ls []contract.Listing) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = l.ID
	}
	return out
}

func TestSearchReadsValidListings(t *testing.T) {
	c := fake(t, `echo "$L1"; echo "$L2"`)
	res, err := Search(context.Background(), c, contract.Criteria{}, testLimits())
	if err != nil {
		t.Fatalf("recherche en échec : %v", err)
	}
	if got := strings.Join(ids(res.Listings), ","); got != "a-1,b-2" {
		t.Fatalf("annonces lues : %s", got)
	}
	if len(res.Rejected) != 0 || res.Truncated {
		t.Fatalf("résultat inattendu : %+v", res)
	}
	if res.Listings[0].Price.Amount != 18990 {
		t.Fatalf("prix mal lu : %+v", res.Listings[0].Price)
	}
}

func TestSearchSendsCriteriaOnStdin(t *testing.T) {
	c := fake(t, `echo "$1" > "$DIR/op"; cat > "$DIR/stdin"; echo "$L1"`)
	crit := contract.Criteria{Query: "disque dur NAS", ShipTo: "FR", Limit: 5}
	if _, err := Search(context.Background(), c, crit, testLimits()); err != nil {
		t.Fatalf("recherche en échec : %v", err)
	}
	if op := readFile(t, c, "op"); op != "search\n" {
		t.Fatalf("opération reçue : %q", op)
	}
	var got contract.Criteria
	if err := json.Unmarshal([]byte(readFile(t, c, "stdin")), &got); err != nil {
		t.Fatalf("stdin illisible : %v", err)
	}
	if got.Query != crit.Query || got.ShipTo != "FR" || got.Limit != 5 {
		t.Fatalf("critères reçus : %+v", got)
	}
}

func TestSearchRefusesInvalidCriteriaWithoutRunning(t *testing.T) {
	c := fake(t, `touch "$DIR/ran"; echo "$L1"`)
	_, err := Search(context.Background(), c, contract.Criteria{Limit: 5000}, testLimits())
	if err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("critères invalides acceptés : %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(filepath.Dir(c.Path), "ran")); statErr == nil {
		t.Fatal("le connecteur a été lancé malgré des critères invalides")
	}
}

func TestSearchRejectsBadLinesAndKeepsGoodOnes(t *testing.T) {
	c := fake(t, `echo "$L1"
echo '{broken'
echo
echo 'pas du json'
echo "$L1"
printf '%s\n' '{"id":"c-3","title":"WD\u200bRed","url":"https://shop.example/c-3","price":{"amount":100,"currency":"EUR"},"condition":"new"}'
echo "$L2"`)
	res, err := Search(context.Background(), c, contract.Criteria{}, testLimits())
	if err != nil {
		t.Fatalf("recherche en échec : %v", err)
	}
	if got := strings.Join(ids(res.Listings), ","); got != "a-1,b-2" {
		t.Fatalf("annonces gardées : %s", got)
	}
	if len(res.Rejected) != 4 {
		t.Fatalf("lignes écartées : %+v", res.Rejected)
	}
	lines := []int{}
	for _, r := range res.Rejected {
		if r.Reason == "" {
			t.Fatalf("ligne %d écartée sans raison", r.Line)
		}
		lines = append(lines, r.Line)
	}
	if lines[0] != 2 || lines[1] != 4 || lines[2] != 5 || lines[3] != 6 {
		t.Fatalf("numéros des lignes écartées : %v", lines)
	}
	if !strings.Contains(res.Rejected[2].Reason, "déjà reçu") {
		t.Fatalf("doublon mal expliqué : %q", res.Rejected[2].Reason)
	}
}

func TestSearchRejectsOversizedLine(t *testing.T) {
	c := fake(t, `head -c 10000 /dev/zero | tr '\0' a; echo; echo "$L1"`)
	res, err := Search(context.Background(), c, contract.Criteria{}, testLimits())
	if err != nil {
		t.Fatalf("recherche en échec : %v", err)
	}
	if len(res.Rejected) != 1 || res.Rejected[0].Line != 1 {
		t.Fatalf("ligne trop longue non écartée : %+v", res.Rejected)
	}
	if len(res.Listings) != 1 || res.Listings[0].ID != "a-1" {
		t.Fatalf("annonce après la ligne trop longue perdue : %+v", res.Listings)
	}
}

func TestSearchLineLimitIsExact(t *testing.T) {
	lim := testLimits()
	// Des espaces après l'accolade ouvrante amènent chaque annonce à la taille voulue, saut de
	// ligne non compris.
	pad := func(line string, size int) string { return "{" + strings.Repeat(" ", size-len(line)) + line[1:] }
	atLimit, overLimit := pad(line1, lim.MaxLineBytes), pad(line2, lim.MaxLineBytes+1)
	c := fake(t, `printf '%s\n' '`+atLimit+`' '`+overLimit+`'`)
	res, err := Search(context.Background(), c, contract.Criteria{}, lim)
	if err != nil {
		t.Fatalf("recherche en échec : %v", err)
	}
	if len(res.Listings) != 1 || res.Listings[0].ID != "a-1" {
		t.Fatalf("annonces gardées : %v, attendu a-1 seule (ligne de %d octets)", ids(res.Listings), lim.MaxLineBytes)
	}
	if len(res.Rejected) != 1 || res.Rejected[0].Line != 2 {
		t.Fatalf("ligne de %d octets non écartée : %+v", lim.MaxLineBytes+1, res.Rejected)
	}
}

func TestSearchStopsEndlessOutput(t *testing.T) {
	c := fake(t, `echo "$L1"; while :; do echo "$L2"; done`)
	// Un délai long : seul l'arrêt à la borne peut rendre la main avant 5 s.
	lim := testLimits()
	lim.Timeout = 30 * time.Second
	start := time.Now()
	res, err := Search(context.Background(), c, contract.Criteria{}, lim)
	if !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("erreur attendue ErrOutputLimit, reçue %v", err)
	}
	if !res.Truncated {
		t.Fatal("résultat non marqué tronqué")
	}
	if len(res.Listings) != 2 {
		t.Fatalf("annonces lues avant l'arrêt perdues : %v", ids(res.Listings))
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("arrêt trop lent : %s", d)
	}
}

func TestSearchStopsTooManyListings(t *testing.T) {
	c := fake(t, `i=0
while [ $i -lt 50 ]; do
  echo "{\"id\":\"n-$i\",\"title\":\"Disque $i\",\"url\":\"https://shop.example/$i\",\"price\":{\"amount\":100,\"currency\":\"EUR\"},\"condition\":\"new\"}"
  i=$((i+1))
done`)
	res, err := Search(context.Background(), c, contract.Criteria{}, testLimits())
	if !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("erreur attendue ErrOutputLimit, reçue %v", err)
	}
	if len(res.Listings) != 10 || !res.Truncated {
		t.Fatalf("attendu 10 annonces et tronqué, reçu %d, tronqué %v", len(res.Listings), res.Truncated)
	}
}

func TestSearchStopsEndlessRejectedLines(t *testing.T) {
	c := fake(t, `echo "$L1"; while :; do echo x; done`)
	lim := testLimits()
	lim.Timeout = 30 * time.Second
	start := time.Now()
	res, err := Search(context.Background(), c, contract.Criteria{}, lim)
	if !errors.Is(err, ErrOutputLimit) || !res.Truncated {
		t.Fatalf("erreur attendue ErrOutputLimit et tronqué, reçue %v, tronqué %v", err, res.Truncated)
	}
	if len(res.Rejected) != lim.MaxListings {
		t.Fatalf("lignes écartées gardées : %d, attendu %d", len(res.Rejected), lim.MaxListings)
	}
	if len(res.Listings) != 1 || res.Listings[0].ID != "a-1" {
		t.Fatalf("annonce lue avant l'arrêt perdue : %+v", res.Listings)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("arrêt trop lent : %s", d)
	}
}

// timeoutUnderTest est le délai des tests qui le mesurent. Il laisse au script le temps d'écrire
// sa première annonce : sous charge, macOS met plus de 1,5 s à le lancer.
const timeoutUnderTest = 5 * time.Second

func TestSearchTimeoutKillsProcessGroup(t *testing.T) {
	c := fake(t, `echo "$L1"; sleep 30 & echo $! > "$DIR/pid"; wait`)
	lim := testLimits()
	lim.Timeout = timeoutUnderTest
	start := time.Now()
	res, err := Search(context.Background(), c, contract.Criteria{}, lim)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("erreur attendue ErrTimeout, reçue %v", err)
	}
	if d := time.Since(start); d > timeoutUnderTest+4500*time.Millisecond {
		t.Fatalf("retour trop lent : %s", d)
	}
	if len(res.Listings) != 1 || res.Listings[0].ID != "a-1" {
		t.Fatalf("annonce lue avant le délai perdue : %+v", res.Listings)
	}
	pid, convErr := strconv.Atoi(strings.TrimSpace(readFile(t, c, "pid")))
	if convErr != nil {
		t.Fatal(convErr)
	}
	deadline := time.Now().Add(2 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("le petit-fils %d survit au délai", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Un petit-fils sorti du groupe échappe à l'arrêt ; il ne doit ni bloquer la recherche ni changer
// l'erreur rendue.
func TestTimeoutWithGrandchildOutsideGroup(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"garde stdout et stderr": "",
		"garde seulement stdout": " 2>/dev/null",
	}
	for name, redirect := range cases {
		t.Run(name, func(t *testing.T) {
			c := fake(t, `echo "$L1"; '`+bin+`' leave-group "$DIR/pid"`+redirect+` & wait`)
			t.Cleanup(func() {
				if b, err := os.ReadFile(filepath.Join(filepath.Dir(c.Path), "pid")); err == nil {
					if pid, err := strconv.Atoi(string(b)); err == nil {
						_ = syscall.Kill(pid, syscall.SIGKILL)
					}
				}
			})
			lim := testLimits()
			lim.Timeout = timeoutUnderTest
			type result struct {
				res SearchResult
				err error
			}
			done := make(chan result, 1)
			go func() {
				res, err := Search(context.Background(), c, contract.Criteria{}, lim)
				done <- result{res, err}
			}()
			select {
			case r := <-done:
				if !errors.Is(r.err, ErrTimeout) {
					t.Fatalf("erreur attendue ErrTimeout, reçue %v", r.err)
				}
				if len(r.res.Listings) != 1 || r.res.Listings[0].ID != "a-1" {
					t.Fatalf("annonce lue avant le délai perdue : %+v", r.res.Listings)
				}
			case <-time.After(timeoutUnderTest + 4500*time.Millisecond):
				t.Fatalf("recherche toujours bloquée %s après le lancement", timeoutUnderTest+4500*time.Millisecond)
			}
		})
	}
}

func TestStderrIsBoundedAndDrained(t *testing.T) {
	c := fake(t, `head -c 1000000 /dev/zero | tr '\0' x >&2; echo "$L1"`)
	res, err := Search(context.Background(), c, contract.Criteria{}, testLimits())
	if err != nil {
		t.Fatalf("recherche en échec : %v", err)
	}
	if len(res.Listings) != 1 {
		t.Fatalf("annonce perdue derrière stderr : %+v", res.Listings)
	}
	if len(res.Stderr) != 256 {
		t.Fatalf("stderr gardé : %d octets, attendu 256", len(res.Stderr))
	}
}

func TestExitCodesMapToErrors(t *testing.T) {
	want := map[int]error{1: nil, 2: ErrBadInput, 3: ErrNotFound, 4: ErrRateLimited, 5: ErrNotConfigured}
	sentinels := []error{ErrBadInput, ErrNotFound, ErrRateLimited, ErrNotConfigured, ErrTimeout, ErrOutputLimit, ErrProtocol}
	for code := 1; code <= 5; code++ {
		c := fake(t, `echo "panne $1" >&2; exit `+strconv.Itoa(code))
		_, err := Search(context.Background(), c, contract.Criteria{}, testLimits())
		var ee *ExitError
		if !errors.As(err, &ee) || ee.Code != code {
			t.Fatalf("code %d : erreur %v", code, err)
		}
		if !strings.Contains(ee.Stderr, "panne search") || !strings.Contains(err.Error(), "panne search") {
			t.Fatalf("code %d : stderr non cité : %q", code, err.Error())
		}
		if !strings.Contains(err.Error(), strconv.Itoa(code)) {
			t.Fatalf("code %d : message sans le code : %q", code, err.Error())
		}
		for _, s := range sentinels {
			if errors.Is(err, s) != (s == want[code]) {
				t.Fatalf("code %d : errors.Is(%v) = %v", code, s, errors.Is(err, s))
			}
		}
	}
}

func TestEnvIsMinimal(t *testing.T) {
	t.Setenv("OTHER_SECRET", "x")
	t.Setenv("FAKE_KEY", "x")
	c := fake(t, `env | cut -d= -f1 > "$DIR/env-$1"
case "$1" in
describe) echo '`+descV1+`' ;;
search) echo "$L1" ;;
esac`)
	d, err := Describe(context.Background(), c.Path, testLimits())
	if err != nil {
		t.Fatalf("describe en échec : %v", err)
	}
	c.Env = []string{d.Env[0].Name}
	if _, err := Search(context.Background(), c, contract.Criteria{}, testLimits()); err != nil {
		t.Fatalf("recherche en échec : %v", err)
	}
	names := func(op string) []string { return strings.Fields(readFile(t, c, "env-"+op)) }
	has := func(list []string, name string) bool {
		for _, n := range list {
			if n == name {
				return true
			}
		}
		return false
	}
	describeEnv, searchEnv := names("describe"), names("search")
	for _, list := range [][]string{describeEnv, searchEnv} {
		if has(list, "OTHER_SECRET") {
			t.Fatalf("variable non déclarée transmise : %v", list)
		}
		if !has(list, "PATH") {
			t.Fatalf("PATH absent : %v", list)
		}
	}
	if has(describeEnv, "FAKE_KEY") {
		t.Fatalf("describe a reçu la clé : %v", describeEnv)
	}
	if !has(searchEnv, "FAKE_KEY") {
		t.Fatalf("search n'a pas reçu la clé déclarée : %v", searchEnv)
	}
}

func TestDescribe(t *testing.T) {
	c := fake(t, `echo '`+descV1+`'`)
	d, err := Describe(context.Background(), c.Path, testLimits())
	if err != nil {
		t.Fatalf("describe v1 refusé : %v", err)
	}
	if d.Name != "fake" || d.Contract != "1.0" || len(d.Env) != 1 {
		t.Fatalf("description mal lue : %+v", d)
	}

	c = fake(t, `echo '`+strings.Replace(descV1, `"1.0"`, `"2.0"`, 1)+`'`)
	if _, err := Describe(context.Background(), c.Path, testLimits()); !errors.Is(err, ErrProtocol) {
		t.Fatalf("describe v2 : erreur attendue ErrProtocol, reçue %v", err)
	}
}

func TestGet(t *testing.T) {
	c := fake(t, `echo "$1" > "$DIR/op"; cat > "$DIR/stdin"; echo "$L1"`)
	l, err := Get(context.Background(), c, "a-1", testLimits())
	if err != nil || l.ID != "a-1" {
		t.Fatalf("lecture par id : %+v, %v", l, err)
	}
	if op := readFile(t, c, "op"); op != "get\n" {
		t.Fatalf("opération reçue : %q", op)
	}
	var req contract.GetRequest
	if err := json.Unmarshal([]byte(readFile(t, c, "stdin")), &req); err != nil || req.ID != "a-1" {
		t.Fatalf("stdin reçu : %q, %v", readFile(t, c, "stdin"), err)
	}

	c = fake(t, `exit 3`)
	if _, err := Get(context.Background(), c, "a-1", testLimits()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("code 3 : erreur attendue ErrNotFound, reçue %v", err)
	}

	for name, body := range map[string]string{
		"id différent": `echo "$L2"`,
		"sortie vide":  `exit 0`,
	} {
		c = fake(t, body)
		_, err := Get(context.Background(), c, "a-1", testLimits())
		if !errors.Is(err, ErrProtocol) || errors.Is(err, ErrNotFound) {
			t.Fatalf("%s : erreur attendue ErrProtocol sans ErrNotFound, reçue %v", name, err)
		}
	}
}

// Les bornes de production sont celles que le contrat annonce aux auteurs de connecteurs : les
// relever doit faire rougir un test, pas passer inaperçu.
func TestDefaultLimitsMatchTheContract(t *testing.T) {
	cases := map[string]struct{ got, want Limits }{
		"describe": {DescribeLimits, Limits{Timeout: 10 * time.Second, MaxLineBytes: 64 << 10, MaxOutputBytes: 64 << 10, MaxListings: 1, MaxStderrBytes: 8 << 10}},
		"search":   {SearchLimits, Limits{Timeout: 60 * time.Second, MaxLineBytes: 64 << 10, MaxOutputBytes: 8 << 20, MaxListings: 1000, MaxStderrBytes: 8 << 10}},
		"get":      {GetLimits, Limits{Timeout: 20 * time.Second, MaxLineBytes: 64 << 10, MaxOutputBytes: 64 << 10, MaxListings: 1, MaxStderrBytes: 8 << 10}},
	}
	for op, c := range cases {
		if c.got != c.want {
			t.Errorf("bornes de %s : %+v, attendu %+v", op, c.got, c.want)
		}
	}
}

// Un connecteur qu'on ne peut pas lancer est signalé en français, avec ce que son auteur corrige :
// le texte de fork/exec ne doit pas atteindre le rapport.
func TestLaunchErrorsAreFrench(t *testing.T) {
	dir := t.TempDir()
	notExec := filepath.Join(dir, "not-exec")
	noShebang := filepath.Join(dir, "no-shebang")
	if os.WriteFile(notExec, []byte("#!/bin/sh\necho x\n"), 0o644) != nil || os.WriteFile(noShebang, []byte("echo x\n"), 0o755) != nil {
		t.Fatal("écriture des faux connecteurs")
	}
	cases := []struct{ name, path, want string }{
		{"absent", filepath.Join(dir, "nope"), "fichier introuvable"},
		{"non exécutable", notExec, "accès refusé, le connecteur doit être exécutable (chmod +x)"},
		{"script sans ligne #!", noShebang, "format d'exécutable inconnu, un script commence par une ligne #!"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Describe(context.Background(), c.path, testLimits())
			if err == nil {
				t.Fatal("connecteur lancé à tort")
			}
			if msg := err.Error(); !strings.Contains(msg, "describe : lancement impossible : "+c.want) {
				t.Errorf("raison %q, attendu %q", msg, c.want)
			}
			for _, english := range []string{"fork/exec", "no such file", "permission denied", "exec format error"} {
				if strings.Contains(err.Error(), english) {
					t.Errorf("raison en anglais (%q) : %q", english, err.Error())
				}
			}
		})
	}
}

// Un processus lancé par le connecteur qui garde stderr ouvert après sa sortie fait expirer
// WaitDelay : la raison le dit en français.
func TestOutputHeldOpenAfterExitIsReportedInFrench(t *testing.T) {
	c := fake(t, `echo "$L1"; sleep 3 >/dev/null &`)
	res, err := Search(context.Background(), c, contract.Criteria{}, testLimits())
	if err == nil {
		t.Fatal("sortie d'erreur gardée ouverte non signalée")
	}
	if msg := err.Error(); !strings.Contains(msg, "search : stderr encore ouvert après la sortie du connecteur") || strings.Contains(msg, "WaitDelay") {
		t.Errorf("raison %q", msg)
	}
	if len(res.Listings) != 1 {
		t.Errorf("annonce lue perdue : %+v", res.Listings)
	}
}
