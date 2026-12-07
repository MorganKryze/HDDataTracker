package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// config porte ce qui touche au monde extérieur. Les adresses eBay sont fixées dans
// defaultConfig : aucune variable d'environnement ne les change, sans quoi les identifiants
// pourraient partir ailleurs. Seuls les tests en donnent d'autres.
type config struct {
	getenv        func(string) string
	tokenURL      string
	apiURL        string
	client        *http.Client
	searchTimeout time.Duration
	getTimeout    time.Duration
}

// defaultConfig vise l'API eBay de production. Les délais restent sous ceux du cœur (60 s et
// 20 s), pour sortir avec un message clair avant qu'il ne tue le processus.
func defaultConfig() config {
	return config{
		getenv:        os.Getenv,
		tokenURL:      "https://api.ebay.com/identity/v1/oauth2/token",
		apiURL:        "https://api.ebay.com/buy/browse/v1",
		client:        newHTTPClient(http.DefaultTransport),
		searchTimeout: 50 * time.Second,
		getTimeout:    15 * time.Second,
	}
}

// newHTTPClient rend un client qui ne suit aucune redirection : la suivre renverrait l'en-tête
// d'autorisation, identifiants ou jeton, vers une adresse que le code n'a pas choisie. Un 3xx
// devient une réponse en erreur. Aucun Timeout : le contexte de l'opération borne tous les appels
// ensemble.
func newHTTPClient(rt http.RoundTripper) *http.Client {
	return &http.Client{
		Transport: rt,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// apiError est une réponse non 2xx d'eBay. Elle ne cite que le statut, l'errorId et le message
// coupé, jamais le corps entier.
type apiError struct {
	Status, ErrorID int
	Message         string
}

func (e *apiError) Error() string {
	msg := fmt.Sprintf("eBay répond %d", e.Status)
	if e.ErrorID != 0 {
		msg += fmt.Sprintf(" (errorId %d)", e.ErrorID)
	}
	if e.Message != "" {
		msg += fmt.Sprintf("\u202f: %q", cutRunes(e.Message, 200))
	}
	return msg
}

func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

// newAPIError lit la liste errors d'une réponse eBay, si elle en a une.
func newAPIError(status int, body []byte) *apiError {
	var resp struct {
		Errors []struct {
			ErrorID int    `json:"errorId"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	e := &apiError{Status: status}
	if json.Unmarshal(body, &resp) == nil && len(resp.Errors) > 0 {
		e.ErrorID, e.Message = resp.Errors[0].ErrorID, resp.Errors[0].Message
	}
	return e
}

// session porte le jeton d'application d'une exécution. Il ne vit qu'en mémoire et se perd à la
// sortie : jamais écrit sur disque, ni sur stderr, ni dans une erreur. Un jeton par exécution
// coûte un appel, et aucun secret ne reste sur la machine.
type session struct {
	cfg   config
	token string
}

// newSession lit les identifiants et demande un jeton d'application. Une variable absente ou vide
// arrête tout avant le moindre appel, en la nommant sans montrer aucune valeur.
func newSession(ctx context.Context, cfg config) (*session, error) {
	id, secret := cfg.getenv(envClientID), cfg.getenv(envClientSecret)
	var missing []string
	if id == "" {
		missing = append(missing, envClientID)
	}
	if secret == "" {
		missing = append(missing, envClientSecret)
	}
	switch len(missing) {
	case 1:
		return nil, fmt.Errorf("%w\u202f: variable %s absente ou vide", errNotConfigured, missing[0])
	case 2:
		return nil, fmt.Errorf("%w\u202f: variables %s absentes ou vides", errNotConfigured, strings.Join(missing, " et "))
	}

	form := url.Values{
		"grant_type": {"client_credentials"},
		"scope":      {"https://api.ebay.com/oauth/api_scope"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("demande de jeton\u202f: %w", err)
	}
	req.SetBasicAuth(id, secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	status, body, err := send(cfg.client, req)
	if err != nil {
		return nil, fmt.Errorf("demande de jeton\u202f: %w", err)
	}
	switch {
	case status == http.StatusBadRequest || status == http.StatusUnauthorized:
		return nil, fmt.Errorf("%w\u202f: eBay refuse les identifiants (statut %d), vérifier %s et %s", errNotConfigured, status, envClientID, envClientSecret)
	case status == http.StatusTooManyRequests:
		return nil, fmt.Errorf("demande de jeton\u202f: %w", errRateLimited)
	case status < 200 || status > 299:
		return nil, fmt.Errorf("demande de jeton\u202f: %w", newAPIError(status, body))
	}
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &tok); err != nil || tok.AccessToken == "" {
		return nil, errors.New("demande de jeton\u202f: réponse eBay sans access_token")
	}
	return &session{cfg: cfg, token: tok.AccessToken}, nil
}

// getJSON lit path sous l'API Browse sur EBAY_FR, livraison vers shipTo, et décode la réponse
// dans v. Un 429 rend errRateLimited, sans nouvelle tentative ; un autre statut non 2xx, une
// *apiError.
func (s *session) getJSON(ctx context.Context, path string, q url.Values, shipTo string, v any) error {
	u := s.cfg.apiURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return fmt.Errorf("appel eBay\u202f: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("X-EBAY-C-MARKETPLACE-ID", marketplace)
	req.Header.Set("Accept-Language", "fr-FR")
	req.Header.Set("X-EBAY-C-ENDUSERCTX", "contextualLocation=country%3D"+shipTo)
	req.Header.Set("Accept", "application/json")
	status, body, err := send(s.cfg.client, req)
	if err != nil {
		return fmt.Errorf("appel eBay\u202f: %w", err)
	}
	switch {
	case status == http.StatusTooManyRequests:
		return errRateLimited
	case status < 200 || status > 299:
		return newAPIError(status, body)
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("réponse eBay illisible\u202f: %w", err)
	}
	return nil
}

// send envoie req et lit au plus maxBody octets de la réponse : une réponse plus grande est une
// erreur, pas une annonce tronquée. Le message d'erreur ne reprend jamais la demande ni ses
// en-têtes.
func send(client *http.Client, req *http.Request) (int, []byte, error) {
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, netError(req.URL.Host, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return 0, nil, netError(req.URL.Host, err)
	}
	if len(body) > maxBody {
		return 0, nil, fmt.Errorf("réponse de %s de plus de 4 Mio", req.URL.Host)
	}
	return resp.StatusCode, body, nil
}

// netError décrit un échec réseau sans l'adresse complète que *url.Error recopie : seul l'hôte
// est cité.
func netError(host string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("délai dépassé vers %s", host)
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("échec réseau vers %s\u202f: %w", host, err)
}
