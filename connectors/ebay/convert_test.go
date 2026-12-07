package main

import (
	"errors"
	"testing"

	"github.com/MorganKryze/HDDataTracker/contract"
)

// baseItem est un article eBay à prix fixe, neuf, sans option de livraison.
func baseItem() ebayItem {
	return ebayItem{
		ItemID:        "v1|110000000001|0",
		Title:         "Disque dur NAS 12 To",
		ItemWebURL:    "https://www.ebay.fr/itm/110000000001",
		Price:         &ebayAmount{Value: "189.90", Currency: "EUR"},
		Condition:     "Neuf",
		ConditionID:   "1000",
		BuyingOptions: []string{"FIXED_PRICE"},
	}
}

func itemWith(set func(*ebayItem)) ebayItem {
	it := baseItem()
	set(&it)
	return it
}

func shipping(costType, value string) shippingOption {
	o := shippingOption{ShippingCostType: costType}
	if value != "" {
		o.ShippingCost = &ebayAmount{Value: value, Currency: "EUR"}
	}
	return o
}

func TestToListing(t *testing.T) {
	cases := []struct {
		name  string
		item  ebayItem
		check func(t *testing.T, l contract.Listing)
	}{
		{"neuf livraison gratuite", itemWith(func(it *ebayItem) {
			it.ShippingOptions = []shippingOption{shipping("FIXED", "0.00")}
			it.ItemLocation.Country = "FR"
		}), func(t *testing.T, l contract.Listing) {
			if l.ID != "v1|110000000001|0" || l.URL != "https://www.ebay.fr/itm/110000000001" || l.Title != "Disque dur NAS 12 To" {
				t.Errorf("champs recopiés : %+v", l)
			}
			if l.Price != (contract.Money{Amount: 18990, Currency: "EUR"}) || l.Condition != contract.ConditionNew || l.ConditionText != "Neuf" {
				t.Errorf("prix ou état : %+v", l)
			}
			if l.Shipping == nil || *l.Shipping != (contract.Money{Amount: 0, Currency: "EUR"}) {
				t.Errorf("livraison %+v, attendu 0", l.Shipping)
			}
			if l.ItemCountry != "FR" || l.BuyingFormat != "fixed_price" || l.Seller != nil {
				t.Errorf("pays, format ou vendeur : %+v", l)
			}
		}},
		{"occasion option la moins chère", itemWith(func(it *ebayItem) {
			it.ConditionID, it.Condition = "3000", "Occasion"
			it.ShippingOptions = []shippingOption{shipping("FIXED", "12.50"), shipping("CALCULATED", ""), shipping("FIXED", "9.90")}
		}), func(t *testing.T, l contract.Listing) {
			if l.Condition != contract.ConditionUsed || l.Shipping == nil || l.Shipping.Amount != 990 {
				t.Errorf("état %s, livraison %+v ; attendu used et 990", l.Condition, l.Shipping)
			}
		}},
		{"reconditionné coût calculé inconnu", itemWith(func(it *ebayItem) {
			it.ConditionID = "2500"
			it.ShippingOptions = []shippingOption{shipping("CALCULATED", "")}
		}), func(t *testing.T, l contract.Listing) {
			if l.Condition != contract.ConditionRefurbished || l.Shipping != nil {
				t.Errorf("état %s, livraison %+v ; attendu refurbished et nil", l.Condition, l.Shipping)
			}
		}},
		{"price in GBP and shipping in USD", itemWith(func(it *ebayItem) {
			it.Price = &ebayAmount{Value: "120.00", Currency: "GBP"}
			it.ShippingOptions = []shippingOption{{ShippingCostType: "FIXED", ShippingCost: &ebayAmount{Value: "5.00", Currency: "USD"}}}
		}), func(t *testing.T, l contract.Listing) {
			if l.Price != (contract.Money{Amount: 12000, Currency: "GBP"}) {
				t.Errorf("price %+v, expected 12000 GBP as eBay gave it", l.Price)
			}
			if l.Shipping == nil || *l.Shipping != (contract.Money{Amount: 500, Currency: "USD"}) {
				t.Errorf("shipping %+v, expected 500 USD as eBay gave it", l.Shipping)
			}
		}},
		{"sans option de livraison", baseItem(), func(t *testing.T, l contract.Listing) {
			if l.Shipping != nil {
				t.Errorf("livraison %+v, attendu nil", l.Shipping)
			}
		}},
		{"enchère", itemWith(func(it *ebayItem) {
			it.Price = nil
			it.CurrentBidPrice = &ebayAmount{Value: "85.00", Currency: "EUR"}
			it.BuyingOptions = []string{"AUCTION"}
			it.ItemEndDate = "2026-12-12T18:30:00.000Z"
		}), func(t *testing.T, l contract.Listing) {
			if l.BuyingFormat != "auction" || l.Price.Amount != 8500 || l.EndsAt != "2026-12-12T18:30:00Z" {
				t.Errorf("enchère : format %s, prix %d, fin %s", l.BuyingFormat, l.Price.Amount, l.EndsAt)
			}
		}},
		{"enchère avec achat immédiat", itemWith(func(it *ebayItem) {
			it.BuyingOptions = []string{"FIXED_PRICE", "AUCTION"}
			it.CurrentBidPrice = &ebayAmount{Value: "85.00", Currency: "EUR"}
		}), func(t *testing.T, l contract.Listing) {
			if l.BuyingFormat != "auction" || l.Price.Amount != 18990 {
				t.Errorf("format %s, prix %d ; attendu auction et le prix eBay", l.BuyingFormat, l.Price.Amount)
			}
		}},
		{"offre directe", itemWith(func(it *ebayItem) { it.BuyingOptions = []string{"BEST_OFFER"} }), func(t *testing.T, l contract.Listing) {
			if l.BuyingFormat != "fixed_price" {
				t.Errorf("format %q, attendu fixed_price", l.BuyingFormat)
			}
		}},
		{"format inconnu", itemWith(func(it *ebayItem) { it.BuyingOptions = []string{"CLASSIFIED_AD"} }), func(t *testing.T, l contract.Listing) {
			if l.BuyingFormat != "" {
				t.Errorf("format %q, attendu absent", l.BuyingFormat)
			}
		}},
		{"marque modèle stock limité", itemWith(func(it *ebayItem) {
			it.Brand, it.MPN = "Marque", "MOD-12000"
			it.EstimatedAvailabilities = []availability{{EstimatedAvailabilityStatus: "LIMITED_STOCK"}}
		}), func(t *testing.T, l contract.Listing) {
			if l.Brand != "Marque" || l.Model != "MOD-12000" || l.Availability != "limited" {
				t.Errorf("marque %q, modèle %q, disponibilité %q", l.Brand, l.Model, l.Availability)
			}
		}},
		{"tabulation et saut de ligne", itemWith(func(it *ebayItem) {
			it.Title = " Disque\tdur\r\nNAS "
			it.Condition = "Occasion\n"
		}), func(t *testing.T, l contract.Listing) {
			if l.Title != "Disque dur  NAS" || l.ConditionText != "Occasion" {
				t.Errorf("titre %q, état %q", l.Title, l.ConditionText)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l, err := toListing(c.item)
			if err != nil {
				t.Fatalf("article écarté : %v", err)
			}
			if err := l.Validate(); err != nil {
				t.Fatalf("annonce refusée par le contrat : %v", err)
			}
			c.check(t, l)
		})
	}
}

func TestToListingConditionTable(t *testing.T) {
	want := map[string]contract.Condition{
		"1000": contract.ConditionNew,
		"1500": contract.ConditionUsed, "1750": contract.ConditionUsed, "2750": contract.ConditionUsed,
		"3000": contract.ConditionUsed, "4000": contract.ConditionUsed, "5000": contract.ConditionUsed,
		"6000": contract.ConditionUsed,
		"2000": contract.ConditionRefurbished, "2010": contract.ConditionRefurbished,
		"2020": contract.ConditionRefurbished, "2030": contract.ConditionRefurbished,
		"2500": contract.ConditionRefurbished,
		"9999": contract.ConditionUnknown, "": contract.ConditionUnknown,
	}
	for id, cond := range want {
		l, err := toListing(itemWith(func(it *ebayItem) { it.ConditionID = id }))
		if err != nil {
			t.Errorf("état %q : écarté : %v", id, err)
			continue
		}
		if l.Condition != cond {
			t.Errorf("état %q : %s, attendu %s", id, l.Condition, cond)
		}
	}
}

func TestToListingRefusesUnusableItems(t *testing.T) {
	cases := []struct {
		name   string
		item   ebayItem
		reason string
	}{
		{"pour pièces", itemWith(func(it *ebayItem) { it.ConditionID = "7000" }), "condition"},
		{"variantes par le type", itemWith(func(it *ebayItem) { it.ItemGroupType = "SELLER_DEFINED_VARIATIONS" }), "variants"},
		{"variantes par le lien", itemWith(func(it *ebayItem) {
			it.ItemGroupHref = "https://api.ebay.com/buy/browse/v1/item/get_items_by_item_group?item_group_id=1"
		}), "variants"},
		{"trois décimales", itemWith(func(it *ebayItem) { it.Price.Value = "10.999" }), "amount"},
		{"prix nul", itemWith(func(it *ebayItem) { it.Price.Value = "0.00" }), "amount"},
		{"sans prix", itemWith(func(it *ebayItem) { it.Price = nil }), "amount"},
		{"livraison illisible", itemWith(func(it *ebayItem) {
			it.ShippingOptions = []shippingOption{shipping("FIXED", "-1")}
		}), "amount"},
		{"largeur nulle", itemWith(func(it *ebayItem) { it.Title = "Disque\u200bdur" }), "text"},
		{"adresse http", itemWith(func(it *ebayItem) { it.ItemWebURL = "http://www.ebay.fr/itm/1" }), "text"},
		{"id hors forme", itemWith(func(it *ebayItem) { it.ItemID = "110000000001" }), "id"},
		{"id à trois parties fausses", itemWith(func(it *ebayItem) { it.ItemID = "v1|11a|0" }), "id"},
		{"id avec un saut de ligne", itemWith(func(it *ebayItem) { it.ItemID = "v1|1|0\n" }), "id"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := toListing(c.item)
			if err == nil {
				t.Fatal("article gardé à tort")
			}
			var s *skipError
			if !errors.As(err, &s) || s.reason != c.reason {
				t.Errorf("raison %v, attendu %s", err, c.reason)
			}
		})
	}
}

func TestCents(t *testing.T) {
	for v, want := range map[string]int64{
		"189.90": 18990, "189.9": 18990, "189": 18900, "0.29": 29, "1.15": 115, "0.00": 0,
		"9999999.99": 999999999,
	} {
		got, err := cents(v)
		if err != nil || got != want {
			t.Errorf("cents(%q) = %d, %v ; attendu %d", v, got, err, want)
		}
	}
	for _, v := range []string{"10.999", "-1", "1e3", "1,50", "", ".5", "1.", " 1", "+1", "0x10", "99999999999999999999"} {
		if got, err := cents(v); err == nil {
			t.Errorf("cents(%q) = %d accepté à tort", v, got)
		}
	}
}
