package main

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MorganKryze/HDDataTracker/contract"
)

// ebayAmount est un montant de l'API Browse : une chaîne décimale et sa devise.
type ebayAmount struct {
	Value    string `json:"value"`
	Currency string `json:"currency"`
}

type shippingOption struct {
	ShippingCostType string      `json:"shippingCostType"`
	ShippingCost     *ebayAmount `json:"shippingCost"`
}

type availability struct {
	EstimatedAvailabilityStatus string `json:"estimatedAvailabilityStatus"`
}

// ebayItem porte les seuls champs lus d'un article Browse. Le vendeur n'y figure pas : aucune
// donnée d'utilisateur eBay n'est émise, ni donc gardée par le cœur.
type ebayItem struct {
	ItemID          string           `json:"itemId"`
	Title           string           `json:"title"`
	ItemWebURL      string           `json:"itemWebUrl"`
	Price           *ebayAmount      `json:"price"`
	CurrentBidPrice *ebayAmount      `json:"currentBidPrice"`
	ShippingOptions []shippingOption `json:"shippingOptions"`
	Condition       string           `json:"condition"`
	ConditionID     string           `json:"conditionId"`
	BuyingOptions   []string         `json:"buyingOptions"`
	ItemEndDate     string           `json:"itemEndDate"`
	ItemLocation    struct {
		Country string `json:"country"`
	} `json:"itemLocation"`
	ItemGroupType           string         `json:"itemGroupType"`
	ItemGroupHref           string         `json:"itemGroupHref"`
	Brand                   string         `json:"brand"`
	MPN                     string         `json:"mpn"`
	EstimatedAvailabilities []availability `json:"estimatedAvailabilities"`
}

// itemIDRe est la forme des ids Browse. Un id hors de cette forme n'est jamais écrit.
var itemIDRe = regexp.MustCompile(`^v1\|[0-9]{1,20}\|[0-9]{1,20}$`)

// forParts est l'état « pour pièces ou ne fonctionne pas » : jamais demandé, jamais écrit.
const forParts = "7000"

// conditionTable classe les états eBay. « Neuf autre » et « Neuf avec défauts » comptent comme
// occasion : le disque a été déballé, parfois monté, et doit passer par la règle du SMART.
var conditionTable = map[string]contract.Condition{
	"1000": contract.ConditionNew,
	"2000": contract.ConditionRefurbished, "2010": contract.ConditionRefurbished,
	"2020": contract.ConditionRefurbished, "2030": contract.ConditionRefurbished,
	"2500": contract.ConditionRefurbished,
	"1500": contract.ConditionUsed, "1750": contract.ConditionUsed, "2750": contract.ConditionUsed,
	"3000": contract.ConditionUsed, "4000": contract.ConditionUsed, "5000": contract.ConditionUsed,
	"6000": contract.ConditionUsed,
}

var availabilities = map[string]string{
	"IN_STOCK": "in_stock", "LIMITED_STOCK": "limited", "OUT_OF_STOCK": "out_of_stock",
}

// skipReasons sont les raisons d'écarter un article, dans l'ordre du total écrit sur stderr.
var skipReasons = []string{"id", "variantes", "montant", "état", "texte", "doublon"}

// skipError dit pourquoi un article est écarté : reason est l'une de skipReasons.
type skipError struct {
	reason string
	err    error
}

func (e *skipError) Error() string { return e.err.Error() }

func skip(reason, format string, args ...any) error {
	return &skipError{reason: reason, err: fmt.Errorf(format, args...)}
}

// toListing convertit un article Browse en annonce du contrat. Une erreur écarte l'article,
// avec sa raison ; une annonce rendue passe toujours Listing.Validate.
func toListing(it ebayItem) (contract.Listing, error) {
	if !itemIDRe.MatchString(it.ItemID) {
		return contract.Listing{}, skip("id", "id hors de la forme v1|n|n")
	}
	// Le prix d'une annonce à variantes est celui d'une seule d'entre elles, et la capacité est
	// inconnue : le prix au To serait faux.
	if it.ItemGroupType != "" || it.ItemGroupHref != "" {
		return contract.Listing{}, skip("variantes", "annonce à variantes")
	}
	if it.ConditionID == forParts {
		return contract.Listing{}, skip("état", "article pour pièces ou hors service")
	}
	condition, ok := conditionTable[it.ConditionID]
	if !ok {
		condition = contract.ConditionUnknown
	}

	// Une enchère sans prix d'achat immédiat n'a que son enchère courante.
	price := it.Price
	if price == nil {
		price = it.CurrentBidPrice
	}
	if price == nil {
		return contract.Listing{}, skip("montant", "aucun prix")
	}
	amount, err := cents(price.Value)
	if err != nil || amount < 1 {
		return contract.Listing{}, skip("montant", "prix %q illisible ou nul", price.Value)
	}
	ship, err := cheapestShipping(it.ShippingOptions)
	if err != nil {
		return contract.Listing{}, skip("montant", "%v", err)
	}

	l := contract.Listing{
		ID:            it.ItemID,
		Title:         clean(it.Title),
		URL:           it.ItemWebURL,
		Price:         contract.Money{Amount: amount, Currency: price.Currency},
		Shipping:      ship,
		Condition:     condition,
		ConditionText: clean(it.Condition),
		BuyingFormat:  buyingFormat(it.BuyingOptions),
		Brand:         clean(it.Brand),
		Model:         clean(it.MPN),
		ItemCountry:   it.ItemLocation.Country,
	}
	if end, err := time.Parse(time.RFC3339, it.ItemEndDate); err == nil {
		l.EndsAt = end.UTC().Format(time.RFC3339)
	}
	if len(it.EstimatedAvailabilities) > 0 {
		status, ok := availabilities[it.EstimatedAvailabilities[0].EstimatedAvailabilityStatus]
		if !ok {
			status = "unknown"
		}
		l.Availability = status
	}
	if err := l.Validate(); err != nil {
		return contract.Listing{}, skip("texte", "%v", err)
	}
	return l, nil
}

// cheapestShipping rend le coût connu le moins cher. Un coût calculé sans montant n'est pas
// gratuit : sans aucun coût connu, la livraison reste inconnue (nil).
func cheapestShipping(options []shippingOption) (*contract.Money, error) {
	var best *contract.Money
	for _, o := range options {
		if o.ShippingCost == nil || o.ShippingCost.Value == "" {
			continue
		}
		amount, err := cents(o.ShippingCost.Value)
		if err != nil {
			return nil, fmt.Errorf("livraison %q illisible", o.ShippingCost.Value)
		}
		if best == nil || amount < best.Amount {
			best = &contract.Money{Amount: amount, Currency: o.ShippingCost.Currency}
		}
	}
	return best, nil
}

func buyingFormat(options []string) string {
	switch {
	case slices.Contains(options, "AUCTION"):
		return "auction"
	case slices.Contains(options, "FIXED_PRICE"), slices.Contains(options, "BEST_OFFER"):
		return "fixed_price"
	}
	return ""
}

// clean remplace tabulations, retours et sauts de ligne par une espace et retire les espaces de
// bord. Tout autre caractère invisible reste, et le contrat écarte l'annonce.
func clean(s string) string {
	return strings.TrimSpace(strings.NewReplacer("\t", " ", "\r", " ", "\n", " ").Replace(s))
}

// amountRe est un montant décimal positif à deux décimales au plus. Quinze chiffres avant la
// virgule laissent la multiplication par 100 loin du plafond d'un int64.
var amountRe = regexp.MustCompile(`^([0-9]{1,15})(?:\.([0-9]{1,2}))?$`)

// cents convertit une chaîne décimale eBay en centimes, sans flottant : 0.29 en flottant donne
// 28,999… centimes.
func cents(v string) (int64, error) {
	m := amountRe.FindStringSubmatch(v)
	if m == nil {
		return 0, fmt.Errorf("montant %q illisible", v)
	}
	units, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("montant %q illisible\u202f: %w", v, err)
	}
	frac := int64(0)
	if m[2] != "" {
		frac, err = strconv.ParseInt((m[2] + "0")[:2], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("montant %q illisible\u202f: %w", v, err)
		}
	}
	return units*100 + frac, nil
}

// searchParams traduit les critères en paramètres de la recherche Browse. La requête et le prix
// maximum en euros sont exigés ici : Browse refuse une recherche sans mots-clés.
func searchParams(c contract.Criteria) (url.Values, error) {
	if strings.TrimSpace(c.Query) == "" {
		return nil, fmt.Errorf("%w\u202f: champ query vide, eBay exige des mots-clés", errBadInput)
	}
	filters := []string{"deliveryCountry:" + shipTo(c), "conditionIds:{" + strings.Join(conditionIDs(c.Conditions), "|") + "}"}
	if m := c.MaxPrice; m != nil {
		if m.Currency != "EUR" {
			return nil, fmt.Errorf("%w\u202f: champ max_price en %s, seul EUR est accepté", errBadInput, m.Currency)
		}
		filters = append(filters, fmt.Sprintf("price:[..%d.%02d],priceCurrency:EUR", m.Amount/100, m.Amount%100))
	}
	return url.Values{
		"q":      {c.Query},
		"limit":  {strconv.Itoa(pageSize)},
		"offset": {"0"},
		"filter": {strings.Join(filters, ",")},
	}, nil
}

// conditionIDs rend les états eBay demandés, triés : ceux des conditions données, ou toute la
// table sans elles. « Pour pièces » n'y est jamais.
func conditionIDs(want []contract.Condition) []string {
	var ids []string
	for id, c := range conditionTable {
		if len(want) == 0 || slices.Contains(want, c) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids) // quatre chiffres chacun : l'ordre des chaînes est l'ordre des nombres
	return ids
}

// shipTo est le pays de livraison demandé, la France par défaut.
func shipTo(c contract.Criteria) string {
	if c.ShipTo == "" {
		return "FR"
	}
	return c.ShipTo
}
