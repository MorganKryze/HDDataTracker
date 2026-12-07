package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/MorganKryze/HDDataTracker/contract"
)

// get lit une annonce par son id et l'écrit sur une ligne. Seuls un id hors de la forme eBay et
// un 404 rendent errNotFound : le cœur retire alors l'annonce. Un 400, un 409, une panne, un
// délai ou un autre id renvoyé ne prouvent pas qu'elle a disparu, et la retirer serait faux.
func get(ctx context.Context, stdin io.Reader, stdout io.Writer, cfg config) error {
	var req contract.GetRequest
	if err := readJSON(stdin, &req); err != nil {
		return err
	}
	if req.ID == "" {
		return fmt.Errorf("%w\u202f: champ id vide", errBadInput)
	}
	// Un id qu'eBay n'a pas pu donner ne désigne aucune annonce : inutile de l'appeler.
	if !itemIDRe.MatchString(req.ID) {
		return fmt.Errorf("%w\u202f: id %q hors de la forme v1|n|n", errNotFound, req.ID)
	}

	ctx, cancel := context.WithTimeout(ctx, cfg.getTimeout)
	defer cancel()
	s, err := newSession(ctx, cfg)
	if err != nil {
		return err
	}
	var it ebayItem
	if err := s.getJSON(ctx, "/item/"+url.PathEscape(req.ID), nil, "FR", &it); err != nil {
		var ae *apiError
		if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
			return fmt.Errorf("%w\u202f: %v", errNotFound, err)
		}
		return fmt.Errorf("lecture eBay\u202f: %w", err)
	}
	l, err := toListing(it)
	if err != nil {
		return fmt.Errorf("annonce %q inutilisable\u202f: %w", req.ID, err)
	}
	if l.ID != req.ID {
		return fmt.Errorf("eBay renvoie l'annonce %q pour l'id %q", l.ID, req.ID)
	}
	if err := newEncoder(stdout).Encode(l); err != nil {
		return fmt.Errorf("écriture sur stdout\u202f: %w", err)
	}
	return nil
}
