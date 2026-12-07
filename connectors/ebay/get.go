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

// get reads a listing by its id and writes it on one line. Only an id outside the eBay form and a
// 404 return errNotFound: the core then removes the listing. A 400, a 409, an outage, a timeout or
// another id returned do not prove it is gone, and removing it would be wrong.
func get(ctx context.Context, stdin io.Reader, stdout io.Writer, cfg config) error {
	var req contract.GetRequest
	if err := readJSON(stdin, &req); err != nil {
		return err
	}
	if req.ID == "" {
		return fmt.Errorf("%w: empty id field", errBadInput)
	}
	// An id eBay could not have given names no listing: no need to call it.
	if !itemIDRe.MatchString(req.ID) {
		return fmt.Errorf("%w: id %q outside the v1|n|n form", errNotFound, req.ID)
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
			return fmt.Errorf("%w: %v", errNotFound, err)
		}
		return fmt.Errorf("eBay read: %w", err)
	}
	l, err := toListing(it)
	if err != nil {
		return fmt.Errorf("listing %q unusable: %w", req.ID, err)
	}
	if l.ID != req.ID {
		return fmt.Errorf("eBay returns listing %q for id %q", l.ID, req.ID)
	}
	if err := newEncoder(stdout).Encode(l); err != nil {
		return fmt.Errorf("writing to stdout: %w", err)
	}
	return nil
}
