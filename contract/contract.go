// Package contract décrit le contrat v1 des connecteurs : les messages échangés sur stdin et
// stdout, et les règles qui décident si ce qu'un connecteur écrit est accepté. La sortie d'un
// connecteur est une entrée non fiable : elle ne sort de ce paquet que validée.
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

// Version est la version du contrat que parle ce cœur. Une version mineure n'ajoute que des
// champs facultatifs ; un changement incompatible ouvre une nouvelle majeure et un nouveau
// document.
const Version = "1.0"

// Major est la seule version majeure acceptée chez un connecteur.
const Major = 1

// Codes de sortie d'un connecteur.
const (
	ExitOK            = 0
	ExitError         = 1
	ExitBadInput      = 2
	ExitNotFound      = 3 // seul code qui dit qu'une annonce a disparu
	ExitRateLimited   = 4
	ExitNotConfigured = 5
)

// Bornes des champs. Les relever ne casse aucun connecteur : une version mineure suffit.
const (
	MaxIDBytes    = 256
	MaxTitleRunes = 500
	MaxTextRunes  = 500
	MaxURLBytes   = 2048
	MaxAmount     = 1_000_000_000 // en centimes, soit 10 millions dans la devise
	MaxCapacityGB = 1_000_000
	MaxQueryRunes = 200
	MaxLimit      = 1000
)

// Condition est l'état d'un disque tel que la boutique le déclare.
type Condition string

const (
	ConditionNew         Condition = "new"
	ConditionRefurbished Condition = "refurbished"
	ConditionUsed        Condition = "used"
	ConditionUnknown     Condition = "unknown"
)

// Money est un montant entier en centimes avec sa devise ISO 4217 : jamais de flottant sur l'argent.
type Money struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

// Seller décrit le vendeur d'une annonce.
type Seller struct {
	Name            string   `json:"name"`
	FeedbackPercent *float64 `json:"feedback_percent,omitempty"`
	FeedbackCount   *int64   `json:"feedback_count,omitempty"`
}

// Listing est une annonce, une par ligne sur stdout.
type Listing struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
	Price Money  `json:"price"`
	// Shipping à nil veut dire livraison inconnue vers le pays demandé, distincte de 0 (gratuite).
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

// Criteria sont les critères d'une recherche, envoyés en un objet JSON sur stdin. Tous sont
// facultatifs ; la valeur zéro veut dire absent.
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

// GetRequest est envoyé sur stdin pour lire une annonce par son id.
type GetRequest struct {
	ID string `json:"id"`
}

// EnvVar est une variable d'environnement que le connecteur déclare. Le cœur ne transmet que
// celles-là, en plus de ReservedEnv.
type EnvVar struct {
	Name     string `json:"name"`
	Required bool   `json:"required"`
}

// Limits sont les limites de la boutique annoncées par le connecteur.
type Limits struct {
	RequestsPerDay int `json:"requests_per_day,omitempty"`
	MaxResults     int `json:"max_results,omitempty"`
}

// Description est la réponse de `describe`.
type Description struct {
	Contract string   `json:"contract"`
	Name     string   `json:"name"`
	Version  string   `json:"version"`
	Shop     string   `json:"shop"`
	Criteria []string `json:"criteria"`
	Env      []EnvVar `json:"env,omitempty"`
	Limits   Limits   `json:"limits"`
}

// CriteriaKeys sont les clés de critères du contrat v1.
var CriteriaKeys = []string{
	"query", "capacity_gb_min", "capacity_gb_max", "form_factor", "interface", "class",
	"brands", "conditions", "max_price", "ship_to", "limit",
}

// ReservedEnv sont les variables que le cœur transmet toujours : un connecteur ne les déclare pas.
var ReservedEnv = []string{"PATH", "HOME", "TMPDIR", "LANG", "LC_ALL"}

var (
	nameRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	envRe      = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
	currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)
	countryRe  = regexp.MustCompile(`^[A-Z]{2}$`)
	versionRe  = regexp.MustCompile(`^([0-9]+)\.[0-9]+$`)
	// Le navigateur réécrit un hôte non ASCII (U+3002 y devient un point, un homographe
	// cyrillique imite un domaine connu) : un domaine international s'écrit en punycode (xn--).
	hostRe = regexp.MustCompile(`^[A-Za-z0-9.-]+$`)

	listingConditions  = []Condition{ConditionNew, ConditionRefurbished, ConditionUsed, ConditionUnknown}
	criteriaConditions = []Condition{ConditionNew, ConditionRefurbished, ConditionUsed}
	availabilities     = []string{"in_stock", "limited", "out_of_stock", "unknown"}
	buyingFormats      = []string{"fixed_price", "auction"}
	formFactors        = []string{"3.5", "2.5"}
	interfaces         = []string{"sata", "sas"}
	classes            = []string{"nas", "enterprise", "desktop"}
)

// ValidName dit si un nom de connecteur respecte le format du contrat : minuscules, chiffres et
// tirets, 40 caractères au plus, sans tiret en tête ni deux tirets de suite. Ce dernier interdit
// garde lisible le préfixe des variables (envPrefix), où un tiret devient un tiret bas.
func ValidName(name string) bool {
	return nameRe.MatchString(name) && !strings.Contains(name, "--")
}

// envPrefix est le préfixe des variables qu'un connecteur peut déclarer : son nom en majuscules,
// tirets changés en tirets bas, suivi d'un tiret bas (ma-boutique donne MA_BOUTIQUE_). Un
// connecteur au nom sans rapport ne peut plus réclamer EBAY_CLIENT_SECRET. Un nom qui prolonge
// celui d'un autre le peut encore (ebay-client couvre EBAY_CLIENT_) : l'installation affiche donc
// les variables déclarées.
func envPrefix(name string) string {
	return strings.ToUpper(strings.ReplaceAll(name, "-", "_")) + "_"
}

// CompatibleVersion accepte une version du contrat 1.x et refuse toute autre, en nommant la
// version reçue et celle du cœur.
func CompatibleVersion(v string) error {
	m := versionRe.FindStringSubmatch(v)
	if m == nil {
		return fmt.Errorf("version du contrat %s illisible\u202f: ce cœur parle le contrat %s", quote(v), Version)
	}
	if m[1] != strconv.Itoa(Major) {
		return fmt.Errorf("version du contrat %s incompatible\u202f: ce cœur parle le contrat %s", quote(v), Version)
	}
	return nil
}

// DecodeListing lit une ligne JSON et la valide. Les champs inconnus sont ignorés, car une
// version mineure peut en ajouter ; un champ connu mal formé écarte la ligne entière.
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

// DecodeCriteria lit des critères écrits à la main et les valide. Une clé inconnue est refusée :
// une faute de frappe ignorée ferait chercher autre chose que ce qui est voulu.
func DecodeCriteria(raw []byte) (Criteria, error) {
	var keys map[string]json.RawMessage
	if err := decode(raw, &keys); err != nil {
		return Criteria{}, err
	}
	if keys == nil {
		return Criteria{}, errors.New("JSON invalide\u202f: null au lieu d'un objet")
	}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		if !slices.Contains(CriteriaKeys, k) {
			return Criteria{}, fmt.Errorf("clé %s inconnue du contrat %s (clés admises\u202f: %s)", quote(k), Version, strings.Join(CriteriaKeys, ", "))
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

// DecodeDescription lit la réponse de `describe` et la valide.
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
	// encoding/json remplace l'UTF-8 invalide par U+FFFD sans erreur, ce qui passerait la liste
	// blanche : il faut le refuser avant.
	if !utf8.Valid(raw) {
		return errors.New("UTF-8 invalide")
	}
	// Même remplacement pour un substitut isolé écrit en échappement (\ud800) : la règle de
	// texte refuse les substituts, il faut donc les voir dans le JSON brut.
	if hasLoneSurrogate(raw) {
		return errors.New("substitut UTF-16 isolé dans un échappement \\u")
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return errors.New(jsonReason(err, raw))
	}
	return nil
}

// jsonReason traduit une erreur d'encoding/json pour l'auteur du connecteur : le champ fautif, ce
// qui a été reçu et ce qui était attendu. Le texte anglais du décodeur n'est jamais recopié.
func jsonReason(err error, raw []byte) string {
	var typeErr *json.UnmarshalTypeError
	var syntaxErr *json.SyntaxError
	switch {
	case errors.As(err, &typeErr):
		reason := jsonReceived(typeErr.Value) + " au lieu " + jsonExpected(typeErr.Type)
		if typeErr.Field == "" {
			return "JSON invalide\u202f: " + reason
		}
		return fmt.Sprintf("JSON invalide\u202f: champ %s\u202f: %s", typeErr.Field, reason)
	case errors.As(err, &syntaxErr):
		// Unmarshal ne distingue pas une ligne coupée d'un octet fautif en dernière position ; le
		// décodeur en flux, lui, rend io.ErrUnexpectedEOF sur une ligne coupée.
		switch err := json.NewDecoder(bytes.NewReader(raw)).Decode(new(json.RawMessage)); {
		case errors.Is(err, io.EOF):
			return "JSON vide"
		case errors.Is(err, io.ErrUnexpectedEOF):
			return "JSON incomplet"
		}
		return fmt.Sprintf("JSON cassé à l'octet %d", syntaxErr.Offset) // compté à partir de 1
	}
	return "JSON illisible"
}

// jsonReceived nomme la valeur reçue, décrite par encoding/json en « string » ou « number 159.9 ».
// Un nombre est recopié en entier par le décodeur : il est coupé comme une valeur citée.
func jsonReceived(value string) string {
	kind, literal, _ := strings.Cut(value, " ")
	words := map[string]string{"string": "texte", "number": "nombre", "bool": "booléen", "array": "tableau", "object": "objet"}
	word, ok := words[kind]
	if !ok {
		word = "valeur"
	}
	if literal == "" {
		return word
	}
	if head, long := cut(literal); long {
		literal = head + "…"
	}
	return word + " " + literal
}

// jsonExpected nomme le type Go attendu dans les mots du contrat.
func jsonExpected(t reflect.Type) string {
	if t == nil {
		return "d'une autre valeur"
	}
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "d'un entier"
	case reflect.Float32, reflect.Float64:
		return "d'un nombre"
	case reflect.String:
		return "d'un texte"
	case reflect.Bool:
		return "d'un booléen"
	case reflect.Slice, reflect.Array:
		return "d'un tableau"
	case reflect.Struct, reflect.Map:
		return "d'un objet"
	case reflect.Pointer:
		return jsonExpected(t.Elem())
	}
	return "d'une autre valeur"
}

// hasLoneSurrogate dit si raw contient un échappement \uD800 à \uDFFF qui ne forme pas une paire
// haut puis bas. Une barre oblique ne paraît qu'en échappement dans un JSON valide : pas besoin
// de suivre les chaînes.
func hasLoneSurrogate(raw []byte) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		r, ok := escapedRune(raw[i:])
		if !ok {
			i++ // autre échappement : l'octet échappé n'en ouvre pas un nouveau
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

// escapedRune lit un échappement \uXXXX au début de b.
func escapedRune(b []byte) (rune, bool) {
	if len(b) < 6 || b[0] != '\\' || b[1] != 'u' {
		return 0, false
	}
	n, err := strconv.ParseUint(string(b[2:6]), 16, 16)
	return rune(n), err == nil
}

// Validate applique les règles du contrat v1 à une annonce.
func (l Listing) Validate() error {
	if len(l.ID) > MaxIDBytes {
		return fmt.Errorf("champ id\u202f: plus de %d octets", MaxIDBytes)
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
		return fmt.Errorf("champ condition\u202f: %s hors de %v", quote(string(l.Condition)), listingConditions)
	}
	if s := l.Seller; s != nil {
		if err := checkText("seller.name", s.Name, MaxTextRunes, true); err != nil {
			return err
		}
		if p := s.FeedbackPercent; p != nil && (*p < 0 || *p > 100) {
			return fmt.Errorf("champ seller.feedback_percent\u202f: %v hors de 0 à 100", *p)
		}
		if c := s.FeedbackCount; c != nil && *c < 0 {
			return fmt.Errorf("champ seller.feedback_count\u202f: %d négatif", *c)
		}
	}
	if err := checkEnum("availability", l.Availability, availabilities); err != nil {
		return err
	}
	if err := checkEnum("buying_format", l.BuyingFormat, buyingFormats); err != nil {
		return err
	}
	if l.CapacityGB < 0 || l.CapacityGB > MaxCapacityGB {
		return fmt.Errorf("champ capacity_gb\u202f: %d hors de 0 à %d", l.CapacityGB, MaxCapacityGB)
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
		return fmt.Errorf("champ item_country\u202f: %s n'est pas un code pays ISO 3166 (FR, DE)", quote(l.ItemCountry))
	}
	if l.EndsAt != "" {
		if _, err := time.Parse(time.RFC3339, l.EndsAt); err != nil {
			return fmt.Errorf("champ ends_at\u202f: %s n'est pas une date RFC 3339", quote(l.EndsAt))
		}
	}
	return nil
}

// Validate applique les règles du contrat v1 à la réponse de `describe`.
func (d Description) Validate() error {
	if err := CompatibleVersion(d.Contract); err != nil {
		return fmt.Errorf("champ contract\u202f: %w", err)
	}
	if !ValidName(d.Name) {
		return fmt.Errorf("champ name\u202f: %s invalide (minuscules, chiffres et tirets, 40 au plus)", quote(d.Name))
	}
	if err := checkText("version", d.Version, MaxTextRunes, true); err != nil {
		return err
	}
	if err := checkText("shop", d.Shop, MaxTextRunes, true); err != nil {
		return err
	}
	for _, k := range d.Criteria {
		if !slices.Contains(CriteriaKeys, k) {
			return fmt.Errorf("champ criteria\u202f: clé %s inconnue du contrat %s", quote(k), Version)
		}
	}
	for _, e := range d.Env {
		if !envRe.MatchString(e.Name) {
			return fmt.Errorf("champ env\u202f: nom %s invalide (A-Z, 0-9 et _, une lettre en tête)", quote(e.Name))
		}
		if p := envPrefix(d.Name); !strings.HasPrefix(e.Name, p) {
			return fmt.Errorf("champ env\u202f: %s ne commence pas par %s, le préfixe du connecteur %s", quote(e.Name), p, d.Name)
		}
		if slices.Contains(ReservedEnv, e.Name) {
			return fmt.Errorf("champ env\u202f: %s est toujours transmise, elle ne se déclare pas", e.Name)
		}
	}
	if d.Limits.RequestsPerDay < 0 || d.Limits.MaxResults < 0 {
		return errors.New("champ limits\u202f: valeur négative")
	}
	return nil
}

// RequiresKey dit si le connecteur exige au moins une variable d'environnement.
func (d Description) RequiresKey() bool {
	return slices.ContainsFunc(d.Env, func(e EnvVar) bool { return e.Required })
}

// Validate vérifie des critères avant de lancer un connecteur.
func (c Criteria) Validate() error {
	if err := checkText("query", c.Query, MaxQueryRunes, false); err != nil {
		return err
	}
	if c.Limit < 0 || c.Limit > MaxLimit {
		return fmt.Errorf("champ limit\u202f: %d hors de 0 à %d", c.Limit, MaxLimit)
	}
	for _, f := range []struct {
		name  string
		value int64
	}{{"capacity_gb_min", c.CapacityGBMin}, {"capacity_gb_max", c.CapacityGBMax}} {
		if f.value < 0 || f.value > MaxCapacityGB {
			return fmt.Errorf("champ %s\u202f: %d hors de 0 à %d", f.name, f.value, MaxCapacityGB)
		}
	}
	if c.CapacityGBMax > 0 && c.CapacityGBMin > c.CapacityGBMax {
		return fmt.Errorf("champ capacity_gb_min\u202f: %d au-dessus de capacity_gb_max (%d)", c.CapacityGBMin, c.CapacityGBMax)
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
			return fmt.Errorf("champ conditions\u202f: %s hors de %v", quote(string(cond)), criteriaConditions)
		}
	}
	if c.MaxPrice != nil {
		if err := checkMoney("max_price", *c.MaxPrice, 1); err != nil {
			return err
		}
	}
	if c.ShipTo != "" && !countryRe.MatchString(c.ShipTo) {
		return fmt.Errorf("champ ship_to\u202f: %s n'est pas un code pays ISO 3166 (FR, DE)", quote(c.ShipTo))
	}
	return nil
}

// checkText applique la règle de texte du contrat. C'est une liste blanche : seuls les
// caractères visibles (lettres, marques, chiffres, ponctuation, symboles) et les espaces Zs
// passent. Une liste noire laisserait passer un jour un caractère invisible qui trompe
// l'affichage : largeur nulle, séparateur de ligne, usage privé, non-caractère.
func checkText(field, v string, maxRunes int, required bool) error {
	// Un texte fait seulement d'espaces s'affiche comme un champ vide.
	if required && strings.TrimSpace(v) == "" {
		return fmt.Errorf("champ %s\u202f: vide", field)
	}
	if !utf8.ValidString(v) {
		return fmt.Errorf("champ %s\u202f: UTF-8 invalide", field)
	}
	if n := utf8.RuneCountInString(v); n > maxRunes {
		return fmt.Errorf("champ %s\u202f: %d caractères, %d au plus", field, n, maxRunes)
	}
	prev := rune(-1)
	for _, r := range v {
		if !visible(r, prev) {
			return fmt.Errorf("champ %s\u202f: caractère U+%04X refusé", field, r)
		}
		prev = r
	}
	return nil
}

// emojiSelector demande le rendu emoji du caractère qui le précède : sans lui, un cœur dans un
// titre peut s'afficher en simple symbole texte.
const emojiSelector = 0xFE0F

// visible dit si r passe la liste blanche, prev étant le caractère qui le précède (-1 en tête,
// qui n'est pas graphique).
// Certains caractères graphiques restent invisibles : remplissages hangul, points ignorables par
// défaut, sélecteurs de variante. Une suite de sélecteurs cacherait des données sous un titre
// d'apparence anodine. Seul le sélecteur emoji passe, une fois, juste après un caractère visible
// qui n'est ni une espace, ni une marque, ni lui-même un sélecteur.
func visible(r, prev rune) bool {
	if !unicode.IsGraphic(r) || unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) {
		return false
	}
	if !unicode.Is(unicode.Variation_Selector, r) {
		return true
	}
	// Un sélecteur est lui-même une marque (Mn) : la condition refuse aussi deux sélecteurs de suite.
	return r == emojiSelector && unicode.IsGraphic(prev) && !unicode.Is(unicode.M, prev) && !unicode.Is(unicode.Zs, prev)
}

func checkURL(raw string) error {
	if len(raw) > MaxURLBytes {
		return fmt.Errorf("champ url\u202f: plus de %d octets", MaxURLBytes)
	}
	if err := checkText("url", raw, MaxURLBytes, true); err != nil {
		return err
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return fmt.Errorf("champ url\u202f: %s n'est pas une adresse https absolue", quote(raw))
	}
	// Des identifiants avant l'hôte font afficher un domaine et en ouvrir un autre
	// (https://www.ebay.fr@evil.example), ou glissent un secret qui serait stocké puis affiché.
	if u.User != nil {
		return errors.New("champ url\u202f: identifiants avant l'hôte refusés")
	}
	if !hostRe.MatchString(u.Hostname()) {
		return fmt.Errorf("champ url\u202f: hôte %s absent ou hors de A-Z, 0-9, tiret et point", quote(u.Hostname()))
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("champ url\u202f: port %s hors de 1 à 65535", quote(p))
		}
	}
	return nil
}

func checkMoney(field string, m Money, min int64) error {
	if m.Amount < min || m.Amount > MaxAmount {
		return fmt.Errorf("champ %s.amount\u202f: %d hors de %d à %d centimes", field, m.Amount, min, MaxAmount)
	}
	if !currencyRe.MatchString(m.Currency) {
		return fmt.Errorf("champ %s.currency\u202f: %s n'est pas un code ISO 4217 (EUR)", field, quote(m.Currency))
	}
	return nil
}

func checkEnum(field, v string, allowed []string) error {
	if v != "" && !slices.Contains(allowed, v) {
		return fmt.Errorf("champ %s\u202f: %s hors de %v", field, quote(v), allowed)
	}
	return nil
}

// quote cite une valeur fautive dans une raison de refus, coupée à 64 caractères.
func quote(v string) string {
	if head, long := cut(v); long {
		return strconv.Quote(head) + "…"
	}
	return strconv.Quote(v)
}

// cut renvoie les 64 premiers caractères de v et dit si v en avait plus. Une raison de refus
// part dans le rapport de vérification : elle ne doit pas grossir avec la ligne reçue.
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
