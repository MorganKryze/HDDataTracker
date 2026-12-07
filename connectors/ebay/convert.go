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

// ebayAmount is a Browse API amount: a decimal string and its currency.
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

// ebayItem holds the only fields read from a Browse item. The seller is not among them: no eBay
// user data is written, so the core keeps none.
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

// itemIDRe is the form of Browse ids. An id outside this form is never written.
var itemIDRe = regexp.MustCompile(`^v1\|[0-9]{1,20}\|[0-9]{1,20}$`)

// forParts is the "for parts or not working" condition: never requested, never written.
const forParts = "7000"

// conditionTable sorts the eBay conditions. "New other" and "New with defects" count as used:
// the drive was unboxed, sometimes mounted, and must go through the SMART rule.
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

// skipReasons are the reasons to skip an item, in the order of the total written to stderr.
var skipReasons = []string{"id", "variants", "amount", "condition", "text", "duplicate"}

// skipError says why an item is skipped: reason is one of skipReasons.
type skipError struct {
	reason string
	err    error
}

func (e *skipError) Error() string { return e.err.Error() }

func skip(reason, format string, args ...any) error {
	return &skipError{reason: reason, err: fmt.Errorf(format, args...)}
}

// toListing converts a Browse item into a contract listing. An error skips the item, with its
// reason; a returned listing always passes Listing.Validate.
func toListing(it ebayItem) (contract.Listing, error) {
	if !itemIDRe.MatchString(it.ItemID) {
		return contract.Listing{}, skip("id", "id outside the v1|n|n form")
	}
	// The price of a listing with variants is the price of one of them, and the capacity is
	// unknown: the price per TB would be wrong.
	if it.ItemGroupType != "" || it.ItemGroupHref != "" {
		return contract.Listing{}, skip("variants", "listing with variants")
	}
	if it.ConditionID == forParts {
		return contract.Listing{}, skip("condition", "item for parts or not working")
	}
	condition, ok := conditionTable[it.ConditionID]
	if !ok {
		condition = contract.ConditionUnknown
	}

	// An auction with no Buy It Now price has only its current bid.
	price := it.Price
	if price == nil {
		price = it.CurrentBidPrice
	}
	if price == nil {
		return contract.Listing{}, skip("amount", "no price")
	}
	amount, err := cents(price.Value)
	if err != nil || amount < 1 {
		return contract.Listing{}, skip("amount", "price %q unreadable or zero", price.Value)
	}
	ship, err := cheapestShipping(it.ShippingOptions)
	if err != nil {
		return contract.Listing{}, skip("amount", "%v", err)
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
		return contract.Listing{}, skip("text", "%v", err)
	}
	return l, nil
}

// cheapestShipping returns the cheapest known cost. A calculated cost with no amount is not free:
// with no known cost, shipping stays unknown (nil).
func cheapestShipping(options []shippingOption) (*contract.Money, error) {
	var best *contract.Money
	for _, o := range options {
		if o.ShippingCost == nil || o.ShippingCost.Value == "" {
			continue
		}
		amount, err := cents(o.ShippingCost.Value)
		if err != nil {
			return nil, fmt.Errorf("shipping %q unreadable", o.ShippingCost.Value)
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

// clean replaces tabs, carriage returns and line feeds with a space and trims the edges. Any
// other invisible character stays, and the contract rejects the listing.
func clean(s string) string {
	return strings.TrimSpace(strings.NewReplacer("\t", " ", "\r", " ", "\n", " ").Replace(s))
}

// amountRe is a positive decimal amount with two decimals at most. Fifteen digits before the
// point keep the multiplication by 100 far below the int64 ceiling.
var amountRe = regexp.MustCompile(`^([0-9]{1,15})(?:\.([0-9]{1,2}))?$`)

// cents converts an eBay decimal string to cents without floats: 0.29 as a float gives 28.999...
// cents.
func cents(v string) (int64, error) {
	m := amountRe.FindStringSubmatch(v)
	if m == nil {
		return 0, fmt.Errorf("amount %q unreadable", v)
	}
	units, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("amount %q unreadable: %w", v, err)
	}
	frac := int64(0)
	if m[2] != "" {
		frac, err = strconv.ParseInt((m[2] + "0")[:2], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("amount %q unreadable: %w", v, err)
		}
	}
	return units*100 + frac, nil
}

// searchParams turns the criteria into Browse search parameters. The query and a maximum price in
// euros are required here: Browse refuses a search without keywords.
func searchParams(c contract.Criteria) (url.Values, error) {
	if strings.TrimSpace(c.Query) == "" {
		return nil, fmt.Errorf("%w: empty query field, eBay requires keywords", errBadInput)
	}
	filters := []string{"deliveryCountry:" + shipTo(c), "conditionIds:{" + strings.Join(conditionIDs(c.Conditions), "|") + "}"}
	if m := c.MaxPrice; m != nil {
		if m.Currency != "EUR" {
			return nil, fmt.Errorf("%w: max_price field in %s, only EUR is accepted", errBadInput, m.Currency)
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

// conditionIDs returns the requested eBay conditions, sorted: those of the given conditions, or
// the whole table without them. "For parts" is never among them.
func conditionIDs(want []contract.Condition) []string {
	var ids []string
	for id, c := range conditionTable {
		if len(want) == 0 || slices.Contains(want, c) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids) // four digits each: string order is numeric order
	return ids
}

// shipTo is the requested shipping country, France by default.
func shipTo(c contract.Criteria) string {
	if c.ShipTo == "" {
		return "FR"
	}
	return c.ShipTo
}
