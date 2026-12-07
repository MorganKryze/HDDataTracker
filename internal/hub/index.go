// Package hub reads the index of known connectors, hub/index.json. The index is data: nothing in
// it is downloaded or run.
package hub

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/MorganKryze/HDDataTracker/contract"
)

// FormatVersion is the only version of the index format this core reads.
const FormatVersion = 1

// Entry is a connector published in the hub.
type Entry struct {
	Name        string `json:"name"`
	Repo        string `json:"repo"`
	Contract    string `json:"contract"`
	Shop        string `json:"shop"`
	Description string `json:"description"`
}

// Index is the content of hub/index.json.
type Index struct {
	Version    int     `json:"version"`
	Connectors []Entry `json:"connectors"`
}

// Load reads an index and validates it. An unknown key is refused: the index is written by hand,
// a typo must show up when the pull request is reviewed rather than pass silently.
func Load(r io.Reader) (Index, error) {
	var idx Index
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&idx); err != nil {
		return Index{}, fmt.Errorf("hub index: invalid JSON: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Index{}, errors.New("hub index: data after the JSON object")
	}
	if idx.Version != FormatVersion {
		return Index{}, fmt.Errorf("hub index: version %d, this core reads version %d", idx.Version, FormatVersion)
	}
	seen := map[string]bool{}
	for i, e := range idx.Connectors {
		if err := e.validate(); err != nil {
			return Index{}, fmt.Errorf("hub index, entry %d (%q): %w", i+1, e.Name, err)
		}
		if seen[e.Name] {
			return Index{}, fmt.Errorf("hub index, entry %d: duplicate name %q", i+1, e.Name)
		}
		seen[e.Name] = true
	}
	return idx, nil
}

func (e Entry) validate() error {
	if !contract.ValidName(e.Name) {
		return errors.New("field name: lowercase letters, digits and hyphens, 40 characters at most")
	}
	u, err := url.Parse(e.Repo)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return errors.New("field repo: absolute https address expected, without credentials")
	}
	if err := contract.CompatibleVersion(e.Contract); err != nil {
		return fmt.Errorf("field contract: %w", err)
	}
	if strings.TrimSpace(e.Shop) == "" {
		return errors.New("field shop: empty")
	}
	return nil
}
