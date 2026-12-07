// Package runner lance un connecteur et ne rend que ce que le contrat accepte. Le connecteur est
// un programme non fiable : il tourne sans shell, avec un délai, un environnement minimal et une
// sortie bornée ; son groupe de processus entier est arrêté au délai.
package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/MorganKryze/HDDataTracker/contract"
	"github.com/MorganKryze/HDDataTracker/internal/oserr"
)

var (
	ErrTimeout       = errors.New("délai dépassé, connecteur arrêté")
	ErrOutputLimit   = errors.New("sortie trop longue, connecteur arrêté")
	ErrProtocol      = errors.New("réponse hors contrat")
	ErrBadInput      = errors.New("demande refusée par le connecteur")
	ErrNotFound      = errors.New("annonce introuvable")
	ErrRateLimited   = errors.New("limite de débit de la boutique atteinte")
	ErrNotConfigured = errors.New("connecteur non configuré")
)

// ExitError est la sortie d'un connecteur avec un code non nul.
type ExitError struct {
	Code   int
	Stderr string // au plus Limits.MaxStderrBytes octets
}

func (e *ExitError) Error() string {
	var msg string
	switch e.Code {
	case contract.ExitError:
		msg = "le connecteur est sorti avec le code 1 (erreur)"
	case contract.ExitBadInput, contract.ExitNotFound, contract.ExitRateLimited, contract.ExitNotConfigured:
		msg = fmt.Sprintf("le connecteur est sorti avec le code %d (%v)", e.Code, e.Unwrap())
	default:
		if e.Code < 0 {
			msg = "le connecteur a été arrêté par un signal"
		} else {
			msg = fmt.Sprintf("le connecteur est sorti avec le code %d, inconnu du contrat", e.Code)
		}
	}
	if e.Stderr != "" {
		// %q échappe les caractères de contrôle : stderr vient d'un programme non fiable.
		msg += fmt.Sprintf("\u202f: %q", e.Stderr)
	}
	return msg
}

// Unwrap rend le sens du code quand le contrat lui en donne un.
func (e *ExitError) Unwrap() error {
	switch e.Code {
	case contract.ExitBadInput:
		return ErrBadInput
	case contract.ExitNotFound:
		return ErrNotFound
	case contract.ExitRateLimited:
		return ErrRateLimited
	case contract.ExitNotConfigured:
		return ErrNotConfigured
	}
	return nil
}

// Limits bornent une exécution.
type Limits struct {
	Timeout        time.Duration
	MaxLineBytes   int
	MaxOutputBytes int64
	MaxListings    int // borne aussi le nombre de lignes écartées
	MaxStderrBytes int
}

// Bornes par opération. Elles ne font pas partie du contrat : les relever se fait ici, sans
// toucher aux connecteurs.
var (
	DescribeLimits = Limits{Timeout: 10 * time.Second, MaxLineBytes: 64 << 10, MaxOutputBytes: 64 << 10, MaxListings: 1, MaxStderrBytes: 8 << 10}
	SearchLimits   = Limits{Timeout: 60 * time.Second, MaxLineBytes: 64 << 10, MaxOutputBytes: 8 << 20, MaxListings: 1000, MaxStderrBytes: 8 << 10}
	GetLimits      = Limits{Timeout: 20 * time.Second, MaxLineBytes: 64 << 10, MaxOutputBytes: 64 << 10, MaxListings: 1, MaxStderrBytes: 8 << 10}
)

// waitDelay est le temps laissé aux sorties du connecteur pour se fermer après son arrêt.
const waitDelay = time.Second

// Connector est un connecteur installé.
type Connector struct {
	Path string
	Env  []string // noms des variables déclarées dans describe, jamais leurs valeurs
}

// Rejection est une ligne de stdout écartée, numérotée à partir de 1, lignes vides comprises.
type Rejection struct {
	Line   int
	Reason string
}

// SearchResult est le résultat d'une recherche.
type SearchResult struct {
	Listings  []contract.Listing
	Rejected  []Rejection
	Truncated bool
	Stderr    string
}

// Describe lance `describe` sans aucune variable déclarée : un connecteur se présente sans clé.
func Describe(ctx context.Context, path string, lim Limits) (contract.Description, error) {
	var out []byte
	_, err := run(ctx, Connector{Path: path}, "describe", nil, lim, func(_ int, line []byte, tooLong bool) bool {
		if tooLong {
			return false
		}
		out = append(append(out, line...), '\n')
		return true
	})
	if err != nil {
		return contract.Description{}, err
	}
	d, err := contract.DecodeDescription(out)
	if err != nil {
		return contract.Description{}, fmt.Errorf("describe\u202f: %w\u202f: %w", ErrProtocol, err)
	}
	return d, nil
}

// Search lance une recherche. Les annonces lues sont rendues même avec une erreur : délai,
// sortie trop longue ou code non nul ; l'erreur dit alors que le résultat est incomplet.
func Search(ctx context.Context, c Connector, crit contract.Criteria, lim Limits) (SearchResult, error) {
	if err := crit.Validate(); err != nil {
		return SearchResult{}, fmt.Errorf("critères refusés\u202f: %w", err)
	}
	input, err := json.Marshal(crit)
	if err != nil {
		return SearchResult{}, fmt.Errorf("critères illisibles\u202f: %w", err)
	}
	return collect(ctx, c, "search", input, lim)
}

// Get lit une annonce par son id. Seul le code 3 rend ErrNotFound : une sortie vide, un autre id
// ou une panne ne disent rien de l'annonce.
func Get(ctx context.Context, c Connector, id string, lim Limits) (contract.Listing, error) {
	input, err := json.Marshal(contract.GetRequest{ID: id})
	if err != nil {
		return contract.Listing{}, fmt.Errorf("id illisible\u202f: %w", err)
	}
	res, err := collect(ctx, c, "get", input, lim)
	if err != nil {
		return contract.Listing{}, err
	}
	if len(res.Rejected) > 0 {
		r := res.Rejected[0]
		return contract.Listing{}, fmt.Errorf("get\u202f: %w\u202f: ligne %d écartée, %s", ErrProtocol, r.Line, r.Reason)
	}
	if len(res.Listings) == 0 {
		return contract.Listing{}, fmt.Errorf("get\u202f: %w\u202f: aucune annonce rendue", ErrProtocol)
	}
	if l := res.Listings[0]; l.ID == id {
		return l, nil
	}
	return contract.Listing{}, fmt.Errorf("get\u202f: %w\u202f: l'annonce rendue porte un autre id", ErrProtocol)
}

// collect lance op et valide chaque ligne de stdout comme une annonce.
func collect(ctx context.Context, c Connector, op string, input []byte, lim Limits) (SearchResult, error) {
	var res SearchResult
	seen := map[string]int{}
	// Les lignes écartées ont la même borne que les annonces : sans elle, 8 Mio de lignes courtes
	// donneraient des millions de Rejection. Au-delà, le connecteur est arrêté et le résultat tronqué.
	reject := func(n int, reason string) bool {
		if len(res.Rejected) == lim.MaxListings {
			return false
		}
		res.Rejected = append(res.Rejected, Rejection{Line: n, Reason: reason})
		return true
	}
	stderr, err := run(ctx, c, op, input, lim, func(n int, line []byte, tooLong bool) bool {
		if tooLong {
			return reject(n, fmt.Sprintf("ligne de plus de %d octets", lim.MaxLineBytes))
		}
		l, err := contract.DecodeListing(line)
		if err != nil {
			return reject(n, err.Error())
		}
		if first, ok := seen[l.ID]; ok {
			return reject(n, fmt.Sprintf("id déjà reçu à la ligne %d", first))
		}
		if len(res.Listings) == lim.MaxListings {
			return false
		}
		seen[l.ID] = n
		res.Listings = append(res.Listings, l)
		return true
	})
	res.Stderr = stderr
	res.Truncated = errors.Is(err, ErrOutputLimit)
	return res, err
}

// run lance `path op` et passe chaque ligne non vide de stdout à onLine, qui rend false pour
// arrêter le connecteur. Il rend l'extrait de stderr et ErrTimeout, ErrOutputLimit, une
// *ExitError ou l'erreur du contexte parent.
func run(ctx context.Context, c Connector, op string, input []byte, lim Limits, onLine func(n int, line []byte, tooLong bool) bool) (string, error) {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	ctx, cancel := context.WithTimeoutCause(ctx, lim.Timeout, ErrTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, c.Path, op)
	cmd.Env = environ(c.Env)
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	stderr := &capped{max: lim.MaxStderrBytes}
	cmd.Stderr = stderr
	// Un groupe à lui : au délai, les processus que le connecteur a lancés meurent avec lui, sinon
	// un petit-fils qui garde stdout ouvert survivrait et ferait attendre la lecture.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = waitDelay
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", fmt.Errorf("%s\u202f: %w", op, oserr.French(err))
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("%s\u202f: lancement impossible\u202f: %w%s", op, oserr.French(err), launchHint(err))
	}
	// Un processus sorti du groupe échappe à l'arrêt et peut garder stdout ouvert. WaitDelay ne
	// ferme stdout que si stderr est encore lu : stdout est donc fermé ici, waitDelay après
	// l'arrêt, pour que la lecture et la vidange finissent dans tous les cas.
	finished := make(chan struct{})
	defer close(finished)
	defer context.AfterFunc(ctx, func() {
		timer := time.NewTimer(waitDelay)
		defer timer.Stop()
		select {
		case <-timer.C:
			_ = stdout.Close()
		case <-finished:
		}
	})()

	limited, readErr := readLines(stdout, lim, onLine)
	if limited || readErr != nil {
		stop(readErr) // tue le groupe par cmd.Cancel ; la cause dit qui a arrêté le connecteur
		// Vider stdout jusqu'à la mort du groupe, pour que Wait ne ferme pas un tube encore lu.
		_, _ = io.Copy(io.Discard, stdout)
	}
	waitErr := cmd.Wait()
	out := stderr.String()

	// La première cause d'arrêt l'emporte : au délai, la lecture peut finir sur un tube fermé par
	// WaitDelay, et c'est le délai qu'il faut signaler.
	switch cause := context.Cause(ctx); {
	case limited:
		return out, fmt.Errorf("%s\u202f: %w", op, ErrOutputLimit)
	case readErr == nil && waitErr == nil:
		return out, nil
	case errors.Is(cause, ErrTimeout):
		return out, fmt.Errorf("%s\u202f: %w après %s", op, ErrTimeout, lim.Timeout)
	case cause != nil && cause != readErr:
		return out, cause // l'appelant a annulé
	case readErr != nil:
		return out, fmt.Errorf("%s\u202f: lecture de stdout\u202f: %w", op, oserr.French(readErr))
	}
	var ee *exec.ExitError
	if errors.As(waitErr, &ee) {
		return out, &ExitError{Code: ee.ExitCode(), Stderr: out}
	}
	if errors.Is(waitErr, exec.ErrWaitDelay) {
		return out, fmt.Errorf("%s\u202f: stderr encore ouvert après la sortie du connecteur, par un processus qu'il a lancé", op)
	}
	return out, fmt.Errorf("%s\u202f: %w", op, oserr.French(waitErr))
}

// launchHint dit à l'auteur du connecteur quoi corriger quand le système refuse de le lancer.
func launchHint(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return ", le connecteur doit être exécutable (chmod +x)"
	case errors.Is(err, syscall.ENOEXEC):
		return ", un script commence par une ligne #!"
	}
	return ""
}

// readLines lit stdout ligne à ligne dans les bornes de lim. Une ligne trop longue est lue
// jusqu'à son saut de ligne sans être gardée. limited dit qu'une borne a arrêté la lecture.
func readLines(r io.Reader, lim Limits, onLine func(n int, line []byte, tooLong bool) bool) (limited bool, err error) {
	lr := &io.LimitedReader{R: r, N: lim.MaxOutputBytes + 1}
	br := bufio.NewReaderSize(lr, lim.MaxLineBytes+1)
	for n := 1; ; n++ {
		line, err := br.ReadSlice('\n')
		tooLong := false
		for errors.Is(err, bufio.ErrBufferFull) {
			tooLong = true
			_, err = br.ReadSlice('\n')
		}
		if err == io.EOF && lr.N == 0 {
			return true, nil // le dernier morceau dépasse la sortie permise
		}
		if err != nil && err != io.EOF {
			return false, err
		}
		if tooLong || len(bytes.TrimSpace(line)) > 0 {
			if !onLine(n, bytes.TrimSuffix(line, []byte("\n")), tooLong) {
				return true, nil
			}
		}
		if err == io.EOF {
			return false, nil
		}
	}
}

// environ construit l'environnement du connecteur : les variables réservées et celles qu'il a
// déclarées, si elles existent. Jamais nil : un Env nil hériterait de tout l'environnement.
func environ(declared []string) []string {
	env := []string{}
	for _, name := range slices.Concat(contract.ReservedEnv, declared) {
		if v, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+v)
		}
	}
	return env
}

// capped garde les premiers octets de stderr et jette le reste. Il accepte toujours tout : un
// refus arrêterait la copie et bloquerait le connecteur sur un tube plein.
type capped struct {
	buf []byte
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - len(c.buf); room > 0 {
		c.buf = append(c.buf, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

func (c *capped) String() string { return strings.ToValidUTF8(string(c.buf), "\uFFFD") }
