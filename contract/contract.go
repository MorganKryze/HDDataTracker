// Package contract describes the v1 connector contract: the messages exchanged on stdin and
// stdout, and the rules that decide whether what a connector writes is accepted. A connector's
// output is untrusted input: it leaves this package only once validated.
package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// Version is the contract version this core speaks. A minor version only adds optional fields;
// an incompatible change opens a new major version and a new document.
const Version = "1.0"

// Major is the only major version accepted from a connector.
const Major = 1

// Exit codes of a connector.
const (
	ExitOK            = 0
	ExitError         = 1
	ExitBadInput      = 2
	ExitNotFound      = 3 // the only code that says a listing is gone
	ExitRateLimited   = 4
	ExitNotConfigured = 5
)

// Field bounds. Raising them breaks no connector: a minor version is enough.
const (
	MaxIDBytes    = 256
	MaxTitleRunes = 500
	MaxTextRunes  = 500
	MaxURLBytes   = 2048
	MaxAmount     = 1_000_000_000 // in cents, so 10 million in the currency
	MaxCapacityGB = 1_000_000
	MaxQueryRunes = 200
	MaxLimit      = 1000
)

// Condition is the state of a drive as the shop declares it.
type Condition string

const (
	ConditionNew         Condition = "new"
	ConditionRefurbished Condition = "refurbished"
	ConditionUsed        Condition = "used"
	ConditionUnknown     Condition = "unknown"
)

// Money is an integer amount in cents with its ISO 4217 currency: never a float for money.
type Money struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

// Seller describes the seller of a listing.
type Seller struct {
	Name            string   `json:"name"`
	FeedbackPercent *float64 `json:"feedback_percent,omitempty"`
	FeedbackCount   *int64   `json:"feedback_count,omitempty"`
}

// Listing is a listing, one per line on stdout.
type Listing struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
	Price Money  `json:"price"`
	// A nil Shipping means shipping to the requested country is unknown, unlike 0 (free).
	Shipping      *Money    `json:"shipping"`
	Condition     Condition `json:"condition"`
	ConditionText string    `json:"condition_text,omitempty"`
	Seller        *Seller   `json:"seller,omitempty"`
	Availability  string    `json:"availability,omitempty"`
	BuyingFormat  string    `json:"buying_format,omitempty"`
	CapacityGB    int64     `json:"capacity_gb,omitempty"`
	FormFactor    string    `json:"form_factor,omitempty"`
	Interface     string    `json:"interface,omitempty"`
	Brand         string    `json:"brand,omitempty"`
	Model         string    `json:"model,omitempty"`
	ItemCountry   string    `json:"item_country,omitempty"`
	EndsAt        string    `json:"ends_at,omitempty"`
}

// Criteria are the criteria of a search, sent as one JSON object on stdin. All are optional;
// the zero value means absent.
type Criteria struct {
	Query         string      `json:"query,omitempty"`
	CapacityGBMin int64       `json:"capacity_gb_min,omitempty"`
	CapacityGBMax int64       `json:"capacity_gb_max,omitempty"`
	FormFactor    string      `json:"form_factor,omitempty"`
	Interface     string      `json:"interface,omitempty"`
	Class         string      `json:"class,omitempty"`
	Brands        []string    `json:"brands,omitempty"`
	Conditions    []Condition `json:"conditions,omitempty"`
	MaxPrice      *Money      `json:"max_price,omitempty"`
	ShipTo        string      `json:"ship_to,omitempty"`
	Limit         int         `json:"limit,omitempty"`
}

// GetRequest is sent on stdin to read one listing by its id.
type GetRequest struct {
	ID string `json:"id"`
}

// EnvVar is an environment variable the connector declares. The core passes on only those,
// plus ReservedEnv.
type EnvVar struct {
	Name     string `json:"name"`
	Required bool   `json:"required"`
}

// Limits are the shop's limits as announced by the connector.
type Limits struct {
	RequestsPerDay int `json:"requests_per_day,omitempty"`
	MaxResults     int `json:"max_results,omitempty"`
}

// Description is the answer to `describe`.
type Description struct {
	Contract string   `json:"contract"`
	Name     string   `json:"name"`
	Version  string   `json:"version"`
	Shop     string   `json:"shop"`
	Criteria []string `json:"criteria"`
	Env      []EnvVar `json:"env,omitempty"`
	Limits   Limits   `json:"limits"`
}

// CriteriaKeys are the criteria keys of the v1 contract.
var CriteriaKeys = []string{
	"query", "capacity_gb_min", "capacity_gb_max", "form_factor", "interface", "class",
	"brands", "conditions", "max_price", "ship_to", "limit",
}

// ReservedEnv are the variables the core always passes on: a connector does not declare them.
var ReservedEnv = []string{"PATH", "HOME", "TMPDIR", "LANG", "LC_ALL"}

var (
	nameRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	envRe      = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
	currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)
	countryRe  = regexp.MustCompile(`^[A-Z]{2}$`)
	versionRe  = regexp.MustCompile(`^([0-9]+)\.[0-9]+$`)
	// The browser rewrites a non ASCII host (U+3002 becomes a dot, a Cyrillic homograph imitates
	// a known domain): an international domain is written in punycode (xn--).
	hostRe = regexp.MustCompile(`^[A-Za-z0-9.-]+$`)

	listingConditions  = []Condition{ConditionNew, ConditionRefurbished, ConditionUsed, ConditionUnknown}
	criteriaConditions = []Condition{ConditionNew, ConditionRefurbished, ConditionUsed}
	availabilities     = []string{"in_stock", "limited", "out_of_stock", "unknown"}
	buyingFormats      = []string{"fixed_price", "auction"}
	formFactors        = []string{"3.5", "2.5"}
	interfaces         = []string{"sata", "sas"}
	classes            = []string{"nas", "enterprise", "desktop"}
)

// ValidName says whether a connector name follows the contract format: lowercase letters, digits
// and hyphens, 40 characters at most, no leading hyphen and no two hyphens in a row. That last ban
// keeps the variable prefix (envPrefix) readable, where a hyphen becomes an underscore.
func ValidName(name string) bool {
	return nameRe.MatchString(name) && !strings.Contains(name, "--")
}

// envPrefix is the prefix of the variables a connector may declare: its name in capitals, hyphens
// turned into underscores, followed by an underscore (my-shop gives MY_SHOP_). A connector with an
// unrelated name can no longer claim EBAY_CLIENT_SECRET. A name that extends another one still
// can (ebay-client covers EBAY_CLIENT_): installing therefore shows the declared variables.
func envPrefix(name string) string {
	return strings.ToUpper(strings.ReplaceAll(name, "-", "_")) + "_"
}

// CompatibleVersion accepts a 1.x contract version and refuses any other, naming the version
// received and the core's.
func CompatibleVersion(v string) error {
	m := versionRe.FindStringSubmatch(v)
	if m == nil {
		return fmt.Errorf("contract version %s is unreadable: this core speaks contract %s", quote(v), Version)
	}
	if m[1] != strconv.Itoa(Major) {
		return fmt.Errorf("contract version %s is incompatible: this core speaks contract %s", quote(v), Version)
	}
	return nil
}

// DecodeListing reads one JSON line and validates it. Unknown fields are ignored, since a minor
// version may add some; a malformed known field rejects the whole line.
func DecodeListing(line []byte) (Listing, error) {
	var l Listing
	if err := decode(line, &l); err != nil {
		return Listing{}, err
	}
	if err := l.Validate(); err != nil {
		return Listing{}, err
	}
	return l, nil
}

// DecodeCriteria reads hand-written criteria and validates them. An unknown key is refused: an
// ignored typo would search for something other than what is wanted.
func DecodeCriteria(raw []byte) (Criteria, error) {
	var keys map[string]json.RawMessage
	if err := decode(raw, &keys); err != nil {
		return Criteria{}, err
	}
	if keys == nil {
		return Criteria{}, errors.New("invalid JSON: null instead of an object")
	}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		if !slices.Contains(CriteriaKeys, k) {
			return Criteria{}, fmt.Errorf("unknown key %s for contract %s (allowed keys: %s)", quote(k), Version, strings.Join(CriteriaKeys, ", "))
		}
	}
	var c Criteria
	if err := decode(raw, &c); err != nil {
		return Criteria{}, err
	}
	if err := c.Validate(); err != nil {
		return Criteria{}, err
	}
	return c, nil
}

// DecodeDescription reads the answer to `describe` and validates it.
func DecodeDescription(raw []byte) (Description, error) {
	var d Description
	if err := decode(raw, &d); err != nil {
		return Description{}, err
	}
	if err := d.Validate(); err != nil {
		return Description{}, err
	}
	return d, nil
}

func decode(raw []byte, v any) error {
	// encoding/json replaces invalid UTF-8 with U+FFFD without error, which would pass the
	// allowlist: it must be refused first.
	if !utf8.Valid(raw) {
		return errors.New("invalid UTF-8")
	}
	// Same replacement for a lone surrogate written as an escape (\ud800): the text rule refuses
	// surrogates, so they must be seen in the raw JSON.
	if hasLoneSurrogate(raw) {
		return errors.New("lone UTF-16 surrogate in a \\u escape")
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return errors.New(jsonReason(err, raw))
	}
	return nil
}

// jsonReason rewrites an encoding/json error for the connector author: the faulty field, what
// was received and what was expected. The decoder's own wording is never copied.
func jsonReason(err error, raw []byte) string {
	var typeErr *json.UnmarshalTypeError
	var syntaxErr *json.SyntaxError
	switch {
	case errors.As(err, &typeErr):
		reason := jsonReceived(typeErr.Value) + " instead of " + jsonExpected(typeErr.Type)
		if typeErr.Field == "" {
			return "invalid JSON: " + reason
		}
		return fmt.Sprintf("invalid JSON: field %s: %s", typeErr.Field, reason)
	case errors.As(err, &syntaxErr):
		// Unmarshal does not tell a truncated line from a faulty last byte; the streaming decoder
		// returns io.ErrUnexpectedEOF on a truncated line.
		switch err := json.NewDecoder(bytes.NewReader(raw)).Decode(new(json.RawMessage)); {
		case errors.Is(err, io.EOF):
			return "empty JSON"
		case errors.Is(err, io.ErrUnexpectedEOF):
			return "incomplete JSON"
		}
		return fmt.Sprintf("broken JSON at byte %d", syntaxErr.Offset) // counted from 1
	}
	return "unreadable JSON"
}

// jsonReceived names the value received, described by encoding/json as "string" or
// "number 159.9". The decoder copies a number in full: it is cut like a quoted value.
func jsonReceived(value string) string {
	kind, literal, _ := strings.Cut(value, " ")
	words := map[string]string{"string": "string", "number": "number", "bool": "boolean", "array": "array", "object": "object"}
	word, ok := words[kind]
	if !ok {
		word = "value"
	}
	if literal == "" {
		return word
	}
	if head, long := cut(literal); long {
		literal = head + "…"
	}
	return word + " " + literal
}

// jsonExpected names the expected Go type in the contract's words.
func jsonExpected(t reflect.Type) string {
	if t == nil {
		return "another value"
	}
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "an integer"
	case reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.String:
		return "a string"
	case reflect.Bool:
		return "a boolean"
	case reflect.Slice, reflect.Array:
		return "an array"
	case reflect.Struct, reflect.Map:
		return "an object"
	case reflect.Pointer:
		return jsonExpected(t.Elem())
	}
	return "another value"
}

// hasLoneSurrogate says whether raw holds a \uD800 to \uDFFF escape that does not form a high
// then low pair. A backslash only appears in an escape in valid JSON: no need to track strings.
func hasLoneSurrogate(raw []byte) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		r, ok := escapedRune(raw[i:])
		if !ok {
			i++ // another escape: the escaped byte does not open a new one
			continue
		}
		i += 5
		if !utf16.IsSurrogate(r) {
			continue
		}
		low, ok := escapedRune(raw[i+1:])
		if !ok || utf16.DecodeRune(r, low) == unicode.ReplacementChar {
			return true
		}
		i += 6
	}
	return false
}

// escapedRune reads a \uXXXX escape at the start of b.
func escapedRune(b []byte) (rune, bool) {
	if len(b) < 6 || b[0] != '\\' || b[1] != 'u' {
		return 0, false
	}
	n, err := strconv.ParseUint(string(b[2:6]), 16, 16)
	return rune(n), err == nil
}

// Validate applies the v1 contract rules to a listing.
func (l Listing) Validate() error {
	if len(l.ID) > MaxIDBytes {
		return fmt.Errorf("field id: more than %d bytes", MaxIDBytes)
	}
	if err := checkText("id", l.ID, MaxIDBytes, true); err != nil {
		return err
	}
	if err := checkText("title", l.Title, MaxTitleRunes, true); err != nil {
		return err
	}
	if err := checkURL(l.URL); err != nil {
		return err
	}
	if err := checkMoney("price", l.Price, 1); err != nil {
		return err
	}
	if l.Shipping != nil {
		if err := checkMoney("shipping", *l.Shipping, 0); err != nil {
			return err
		}
	}
	if !slices.Contains(listingConditions, l.Condition) {
		return fmt.Errorf("field condition: %s not in %v", quote(string(l.Condition)), listingConditions)
	}
	if s := l.Seller; s != nil {
		if err := checkText("seller.name", s.Name, MaxTextRunes, true); err != nil {
			return err
		}
		if p := s.FeedbackPercent; p != nil && (*p < 0 || *p > 100) {
			return fmt.Errorf("field seller.feedback_percent: %v outside 0 to 100", *p)
		}
		if c := s.FeedbackCount; c != nil && *c < 0 {
			return fmt.Errorf("field seller.feedback_count: %d is negative", *c)
		}
	}
	if err := checkEnum("availability", l.Availability, availabilities); err != nil {
		return err
	}
	if err := checkEnum("buying_format", l.BuyingFormat, buyingFormats); err != nil {
		return err
	}
	if l.CapacityGB < 0 || l.CapacityGB > MaxCapacityGB {
		return fmt.Errorf("field capacity_gb: %d outside 0 to %d", l.CapacityGB, MaxCapacityGB)
	}
	if err := checkEnum("form_factor", l.FormFactor, formFactors); err != nil {
		return err
	}
	if err := checkEnum("interface", l.Interface, interfaces); err != nil {
		return err
	}
	for _, f := range []struct{ name, value string }{
		{"condition_text", l.ConditionText}, {"brand", l.Brand}, {"model", l.Model},
	} {
		if err := checkText(f.name, f.value, MaxTextRunes, false); err != nil {
			return err
		}
	}
	if l.ItemCountry != "" && !countryRe.MatchString(l.ItemCountry) {
		return fmt.Errorf("field item_country: %s is not an ISO 3166 country code (FR, DE)", quote(l.ItemCountry))
	}
	if l.EndsAt != "" {
		if _, err := time.Parse(time.RFC3339, l.EndsAt); err != nil {
			return fmt.Errorf("field ends_at: %s is not an RFC 3339 date", quote(l.EndsAt))
		}
	}
	return nil
}

// Validate applies the v1 contract rules to the answer to `describe`.
func (d Description) Validate() error {
	if err := CompatibleVersion(d.Contract); err != nil {
		return fmt.Errorf("field contract: %w", err)
	}
	if !ValidName(d.Name) {
		return fmt.Errorf("field name: %s is invalid (lowercase letters, digits and hyphens, 40 at most)", quote(d.Name))
	}
	if err := checkText("version", d.Version, MaxTextRunes, true); err != nil {
		return err
	}
	if err := checkText("shop", d.Shop, MaxTextRunes, true); err != nil {
		return err
	}
	for _, k := range d.Criteria {
		if !slices.Contains(CriteriaKeys, k) {
			return fmt.Errorf("field criteria: unknown key %s for contract %s", quote(k), Version)
		}
	}
	for _, e := range d.Env {
		if !envRe.MatchString(e.Name) {
			return fmt.Errorf("field env: name %s is invalid (A-Z, 0-9 and _, starting with a letter)", quote(e.Name))
		}
		if p := envPrefix(d.Name); !strings.HasPrefix(e.Name, p) {
			return fmt.Errorf("field env: %s does not start with %s, the prefix of connector %s", quote(e.Name), p, d.Name)
		}
		if slices.Contains(ReservedEnv, e.Name) {
			return fmt.Errorf("field env: %s is always passed on, it is not declared", e.Name)
		}
	}
	if d.Limits.RequestsPerDay < 0 || d.Limits.MaxResults < 0 {
		return errors.New("field limits: negative value")
	}
	return nil
}

// RequiresKey says whether the connector requires at least one environment variable.
func (d Description) RequiresKey() bool {
	return slices.ContainsFunc(d.Env, func(e EnvVar) bool { return e.Required })
}

// Validate checks criteria before a connector is started.
func (c Criteria) Validate() error {
	if err := checkText("query", c.Query, MaxQueryRunes, false); err != nil {
		return err
	}
	if c.Limit < 0 || c.Limit > MaxLimit {
		return fmt.Errorf("field limit: %d outside 0 to %d", c.Limit, MaxLimit)
	}
	for _, f := range []struct {
		name  string
		value int64
	}{{"capacity_gb_min", c.CapacityGBMin}, {"capacity_gb_max", c.CapacityGBMax}} {
		if f.value < 0 || f.value > MaxCapacityGB {
			return fmt.Errorf("field %s: %d outside 0 to %d", f.name, f.value, MaxCapacityGB)
		}
	}
	if c.CapacityGBMax > 0 && c.CapacityGBMin > c.CapacityGBMax {
		return fmt.Errorf("field capacity_gb_min: %d above capacity_gb_max (%d)", c.CapacityGBMin, c.CapacityGBMax)
	}
	if err := checkEnum("form_factor", c.FormFactor, formFactors); err != nil {
		return err
	}
	if err := checkEnum("interface", c.Interface, interfaces); err != nil {
		return err
	}
	if err := checkEnum("class", c.Class, classes); err != nil {
		return err
	}
	for _, b := range c.Brands {
		if err := checkText("brands", b, MaxTextRunes, true); err != nil {
			return err
		}
	}
	for _, cond := range c.Conditions {
		if !slices.Contains(criteriaConditions, cond) {
			return fmt.Errorf("field conditions: %s not in %v", quote(string(cond)), criteriaConditions)
		}
	}
	if c.MaxPrice != nil {
		if err := checkMoney("max_price", *c.MaxPrice, 1); err != nil {
			return err
		}
	}
	if c.ShipTo != "" && !countryRe.MatchString(c.ShipTo) {
		return fmt.Errorf("field ship_to: %s is not an ISO 3166 country code (FR, DE)", quote(c.ShipTo))
	}
	return nil
}

// checkText applies the contract's text rule. It is an allowlist: only visible characters
// (letters, marks, digits, punctuation, symbols) and Zs spaces pass. A denylist would one day let
// through an invisible character that fools the display: zero width, line separator, private
// use, noncharacter.
func checkText(field, v string, maxRunes int, required bool) error {
	// A text made only of spaces displays as an empty field.
	if required && strings.TrimSpace(v) == "" {
		return fmt.Errorf("field %s: empty", field)
	}
	if !utf8.ValidString(v) {
		return fmt.Errorf("field %s: invalid UTF-8", field)
	}
	if n := utf8.RuneCountInString(v); n > maxRunes {
		return fmt.Errorf("field %s: %d characters, %d at most", field, n, maxRunes)
	}
	prev := rune(-1)
	for _, r := range v {
		if !visible(r, prev) {
			return fmt.Errorf("field %s: character U+%04X refused", field, r)
		}
		prev = r
	}
	return nil
}

// emojiSelector asks for the emoji rendering of the character before it: without it, a heart
// in a title may display as a plain text symbol.
const emojiSelector = 0xFE0F

// visible says whether r passes the allowlist, prev being the character before it (-1 at the
// start, which is not graphic).
// Some graphic characters stay invisible: hangul fillers, default ignorable code points,
// variation selectors. A run of selectors would hide data under a harmless looking title. Only
// the emoji selector passes, once, right after a visible character that is neither a space, nor
// a mark, nor a selector itself.
func visible(r, prev rune) bool {
	if !unicode.IsGraphic(r) || unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) {
		return false
	}
	if !unicode.Is(unicode.Variation_Selector, r) {
		return true
	}
	// A selector is itself a mark (Mn): the condition also refuses two selectors in a row.
	return r == emojiSelector && unicode.IsGraphic(prev) && !unicode.Is(unicode.M, prev) && !unicode.Is(unicode.Zs, prev)
}

func checkURL(raw string) error {
	if len(raw) > MaxURLBytes {
		return fmt.Errorf("field url: more than %d bytes", MaxURLBytes)
	}
	if err := checkText("url", raw, MaxURLBytes, true); err != nil {
		return err
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return fmt.Errorf("field url: %s is not an absolute https address", quote(raw))
	}
	// Credentials before the host display one domain and open another
	// (https://www.ebay.fr@evil.example), or slip in a secret that would be stored then shown.
	if u.User != nil {
		return errors.New("field url: credentials before the host refused")
	}
	if !hostRe.MatchString(u.Hostname()) {
		return fmt.Errorf("field url: host %s missing or outside A-Z, 0-9, hyphen and dot", quote(u.Hostname()))
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("field url: port %s outside 1 to 65535", quote(p))
		}
	}
	return nil
}

func checkMoney(field string, m Money, min int64) error {
	if m.Amount < min || m.Amount > MaxAmount {
		return fmt.Errorf("field %s.amount: %d outside %d to %d cents", field, m.Amount, min, MaxAmount)
	}
	if !currencyRe.MatchString(m.Currency) {
		return fmt.Errorf("field %s.currency: %s is not an ISO 4217 code (EUR)", field, quote(m.Currency))
	}
	return nil
}

func checkEnum(field, v string, allowed []string) error {
	if v != "" && !slices.Contains(allowed, v) {
		return fmt.Errorf("field %s: %s not in %v", field, quote(v), allowed)
	}
	return nil
}

// quote quotes a faulty value in a rejection reason, cut at 64 characters.
func quote(v string) string {
	if head, long := cut(v); long {
		return strconv.Quote(head) + "…"
	}
	return strconv.Quote(v)
}

// cut returns the first 64 characters of v and says whether v had more. A rejection reason goes
// into the check report: it must not grow with the line received.
func cut(v string) (string, bool) {
	const limit = 64
	n := 0
	for i := range v {
		if n == limit {
			return v[:i], true
		}
		n++
	}
	return v, false
}
