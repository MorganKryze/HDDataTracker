package contract

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// twoBytes is a letter of two bytes in UTF-8: it tells a bound in characters from a bound in bytes.
const twoBytes = "\u00f8"

// minimalLine carries only the required fields of a listing.
const minimalLine = `{"id":"v1|123456789|0","title":"WD Red Plus 12TB","url":"https://shop.example/itm/123456789","price":{"amount":18990,"currency":"EUR"},"condition":"new"}`

// fullLine carries every field of the contract, plus a field that a future minor version
// could add.
const fullLine = `{"id":"a-1","title":"Seagate IronWolf 8TB","url":"https://shop.example/a-1","price":{"amount":15900,"currency":"EUR"},"shipping":{"amount":0,"currency":"EUR"},"condition":"used","condition_text":"Used, SMART report included","seller":{"name":"seller","feedback_percent":99.5,"feedback_count":1200},"availability":"in_stock","buying_format":"fixed_price","capacity_gb":8000,"form_factor":"3.5","interface":"sata","brand":"Seagate","model":"ST8000VN004","item_country":"DE","ends_at":"2026-12-31T10:00:00Z","future_field":{"x":1}}`

// withField adds an optional field to the minimal line.
func withField(field string) string {
	return strings.Replace(minimalLine, `"condition":"new"`, `"condition":"new",`+field, 1)
}

// withURL replaces the address of the minimal line with raw JSON text.
func withURL(u string) string {
	return strings.Replace(minimalLine, `https://shop.example/itm/123456789`, u, 1)
}

// withTitle replaces the title of the minimal line with raw JSON text.
func withTitle(title string) string {
	return strings.Replace(minimalLine, `WD Red Plus 12TB`, title, 1)
}

func TestDecodeListingAcceptsMinimalAndFullLines(t *testing.T) {
	l, err := DecodeListing([]byte(minimalLine))
	if err != nil {
		t.Fatalf("minimal line refused: %v", err)
	}
	if l.ID != "v1|123456789|0" || l.Price.Amount != 18990 || l.Condition != ConditionNew {
		t.Fatalf("minimal line misread: %+v", l)
	}

	l, err = DecodeListing([]byte(fullLine))
	if err != nil {
		t.Fatalf("full line refused: %v", err)
	}
	if l.Shipping == nil || l.Shipping.Amount != 0 {
		t.Fatalf("free shipping misread: %+v", l.Shipping)
	}
	if l.Seller == nil || l.Seller.FeedbackPercent == nil || *l.Seller.FeedbackPercent != 99.5 {
		t.Fatalf("seller misread: %+v", l.Seller)
	}
	if l.CapacityGB != 8000 || l.EndsAt != "2026-12-31T10:00:00Z" || l.ItemCountry != "DE" {
		t.Fatalf("structured hints misread: %+v", l)
	}

	l, err = DecodeListing([]byte(withField(`"shipping":null`)))
	if err != nil {
		t.Fatalf("null shipping refused: %v", err)
	}
	if l.Shipping != nil {
		t.Fatalf("null shipping read as known: %+v", l.Shipping)
	}

	l, err = DecodeListing([]byte(withTitle(`WD\u00a0Red 12\u202fTB`)))
	if err != nil {
		t.Fatalf("title with no-break spaces refused: %v", err)
	}
	if l.Title != "WD\u00a0Red 12\u202fTB" {
		t.Fatalf("title misread: %q", l.Title)
	}

	// An explicit port and a punycode domain name remain valid https addresses.
	for _, u := range []string{`https://shop.example:8443/itm/1`, `https://shop.example:65535/itm/1`, `https://xn--bcher-kva.example/itm/1`} {
		if _, err := DecodeListing([]byte(withURL(u))); err != nil {
			t.Errorf("url %s refused: %v", u, err)
		}
	}
	// A complete surrogate pair is a single visible character; an escaped backslash followed by
	// "ud800" is only text. An emoji selector right after a visible character keeps the emoji of
	// a real listing.
	for raw, want := range map[string]string{
		`WD\ud83d\udcbeRed`:     "WD\U0001F4BERed",
		`WD\\ud800Red`:          `WD\ud800Red`,
		`WD Red \u2764\ufe0f`:   "WD Red \u2764\ufe0f",
		`Pack of 1\ufe0f\u20e3`: "Pack of 1\ufe0f\u20e3",
	} {
		l, err = DecodeListing([]byte(withTitle(raw)))
		if err != nil {
			t.Fatalf("title %s refused: %v", raw, err)
		}
		if l.Title != want {
			t.Fatalf("title %s misread: %q", raw, l.Title)
		}
	}
}

func TestDecodeListingRejectsBrokenLines(t *testing.T) {
	cases := []struct {
		name string
		line string
	}{
		{"broken json", `{"id":`},
		{"array", `[1,2]`},
		{"missing id", strings.Replace(minimalLine, `"id":"v1|123456789|0",`, ``, 1)},
		{"id of 257 bytes", strings.Replace(minimalLine, `v1|123456789|0`, strings.Repeat("x", 257), 1)},
		// 129 characters pass the character bound: only the byte bound refuses this id.
		{"id of 129 characters on 258 bytes", strings.Replace(minimalLine, `v1|123456789|0`, strings.Repeat(twoBytes, 129), 1)},
		{"empty title", withTitle(``)},
		{"control Cc", withTitle(`WD\u0007Red`)},
		{"bidi Cf", withTitle(`WD\u202eRed`)},
		{"zero width Cf", withTitle(`WD\u200bRed`)},
		{"soft hyphen Cf", withTitle(`WD\u00adRed`)},
		{"line separator Zl", withTitle(`WD\u2028Red`)},
		{"paragraph separator Zp", withTitle(`WD\u2029Red`)},
		{"private use Co", withTitle(`WD\ue000Red`)},
		{"noncharacter U+FDD0", withTitle(`WD\ufdd0Red`)},
		{"noncharacter U+FFFF", withTitle(`WD\uffffRed`)},
		{"tab", withTitle(`WD\tRed`)},
		{"free condition text with bidi", withField(`"condition_text":"Used\u202e"`)},
		{"brand with bidi", withField(`"brand":"WD\u202eRed"`)},
		{"model with bidi", withField(`"model":"WD\u202e120EFBX"`)},
		{"seller with zero width", withField(`"seller":{"name":"sel\u200dler"}`)},
		{"url javascript", strings.Replace(minimalLine, `https://shop.example/itm/123456789`, `javascript:alert(1)`, 1)},
		{"url http", strings.Replace(minimalLine, `https://`, `http://`, 1)},
		{"relative url", strings.Replace(minimalLine, `https://shop.example/itm/123456789`, `/itm/123456789`, 1)},
		{"opaque url without host", strings.Replace(minimalLine, `https://shop.example/itm/123456789`, `https:foo`, 1)},
		{"url without host with three slashes", strings.Replace(minimalLine, `https://shop.example/itm/123456789`, `https:///itm/123456789`, 1)},
		{"url without host with a port", withURL(`https://:443/itm/1`)},
		{"url with a misleading host in userinfo", withURL(`https://www.ebay.fr@evil.example/itm/1`)},
		{"url with a secret in userinfo", withURL(`https://user:token123@shop.example/itm/1`)},
		{"url with port 0", withURL(`https://shop.example:0/x`)},
		{"url with port 65536", withURL(`https://shop.example:65536/x`)},
		{"url with port 99999", withURL(`https://shop.example:99999/x`)},
		{"url with ideographic full stop", withURL(`https://www.ebay.fr\u3002evil.example/itm/1`)},
		{"url with fullwidth full stop", withURL(`https://www.ebay.fr\uff0eevil.example/itm/1`)},
		{"url with encoded ideographic full stop", withURL(`https://www.ebay.fr%E3%80%82evil.example/itm/1`)},
		{"url with cyrillic host", withURL(`https://\u0435bay.fr/itm/1`)},
		{"zero price", strings.Replace(minimalLine, `"amount":18990`, `"amount":0`, 1)},
		{"negative price", strings.Replace(minimalLine, `"amount":18990`, `"amount":-18990`, 1)},
		{"decimal price", strings.Replace(minimalLine, `"amount":18990`, `"amount":189.90`, 1)},
		{"price as text", strings.Replace(minimalLine, `"amount":18990`, `"amount":"15900"`, 1)},
		{"price above 10^9", strings.Replace(minimalLine, `"amount":18990`, `"amount":1000000001`, 1)},
		{"lowercase currency", strings.Replace(minimalLine, `"EUR"`, `"eur"`, 1)},
		{"negative shipping", withField(`"shipping":{"amount":-1,"currency":"EUR"}`)},
		{"condition mint", strings.Replace(minimalLine, `"condition":"new"`, `"condition":"mint"`, 1)},
		{"missing condition", strings.Replace(minimalLine, `,"condition":"new"`, ``, 1)},
		{"negative capacity", withField(`"capacity_gb":-1`)},
		{"format 5.25", withField(`"form_factor":"5.25"`)},
		{"unknown availability", withField(`"availability":"maybe"`)},
		{"ends_at not RFC 3339", withField(`"ends_at":"31/12/2026"`)},
		{"seller rating 101", withField(`"seller":{"name":"seller","feedback_percent":101}`)},
		// The invalid byte is the only fault of the line: without the UTF-8 check, encoding/json
		// would replace it with U+FFFD and the line would pass.
		{"byte 0xff in the title", withTitle("WD\xffRed")},
		// encoding/json replaces a lone surrogate with U+FFFD without error, and U+FFFD is visible.
		{"lone high surrogate in an escape", withTitle(`WD\ud800Red`)},
		{"lone low surrogate in an escape", withTitle(`WD\udc00Red`)},
		{"low then high surrogates", withTitle(`WD\udc00\ud800Red`)},
		{"high surrogate followed by another escape", withTitle(`WD\ud800\u0041Red`)},
		{"high surrogate at the end of the text", withTitle(`WD\ud800`)},
		{"lone surrogate in the seller", withField(`"seller":{"name":"sel\udfffler"}`)},
		// Graphic but invisible characters: they would pass IsGraphic alone.
		{"seller followed by a hangul filler", withField(`"seller":{"name":"seller\u3164"}`)},
		{"hangul choseong filler", withTitle(`WD\u115fRed`)},
		{"halfwidth hangul filler", withTitle(`WD\uffa0Red`)},
		{"invisible combining grapheme joiner", withTitle(`WD\u034fRed`)},
		{"invisible khmer vowel", withTitle(`WD\u17b4Red`)},
		{"mongolian variation selector", withTitle(`WD\u180bRed`)},
		{"supplementary variation selector", withTitle(`WD Red\udb40\udd00`)},
		{"text selector after a letter", withTitle(`WD\ufe0eRed`)},
		{"leading emoji selector", withTitle(`\ufe0fWD Red`)},
		{"emoji selector after a mark", withTitle(`WD e\u0301\ufe0f`)},
		// Every mark counts, not only nonspacing ones (Mn).
		{"emoji selector after an enclosing keycap mark", withTitle(`Pack of 1\u20e3\ufe0f`)},
		{"emoji selector after an enclosing circle", withTitle(`WD x\u20dd\ufe0f`)},
		{"emoji selector after a spacing mark", withTitle(`WD a\u0903\ufe0f`)},
		{"repeated emoji selectors", withTitle(`WD \u2764\ufe0f\ufe0f`)},
		// A space is not a visible character: a selector after it stays invisible.
		{"emoji selector after a space", withTitle(`WD \ufe0fRed`)},
		{"emoji selector after a no-break space", withTitle(`WD\u00a0\ufe0fRed`)},
		{"title of a space and an emoji selector", withTitle(` \ufe0f`)},
		{"seller followed by an ideographic space and a selector", withField(`"seller":{"name":"seller\u3000\ufe0f"}`)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if l, err := DecodeListing([]byte(c.line)); err == nil {
				t.Errorf("line wrongly accepted: %+v", l)
			}
		})
	}
}

func TestListingValidateRejectsInvalidUTF8(t *testing.T) {
	l, err := DecodeListing([]byte(minimalLine))
	if err != nil {
		t.Fatal(err)
	}
	l.Title = "WD\xffRed"
	if err := l.Validate(); err == nil {
		t.Error("title in invalid UTF-8 accepted")
	}
}

func TestDecodeDescription(t *testing.T) {
	valid := `{"contract":"1.0","name":"template-go","version":"0.1.0","shop":"Example shop","criteria":["query","limit"],"env":[{"name":"TEMPLATE_GO_API_KEY","required":true}],"limits":{"requests_per_day":5000,"max_results":1000},"future_field":true}`
	d, err := DecodeDescription([]byte(valid))
	if err != nil {
		t.Fatalf("valid description refused: %v", err)
	}
	if d.Name != "template-go" || len(d.Env) != 1 || d.Env[0].Name != "TEMPLATE_GO_API_KEY" || d.Limits.RequestsPerDay != 5000 {
		t.Fatalf("description misread: %+v", d)
	}
	if !d.RequiresKey() {
		t.Error("required variable not seen")
	}
	d.Env[0].Required = false
	if d.RequiresKey() {
		t.Error("optional variable seen as required")
	}

	cases := []struct {
		name  string
		raw   string
		field string // the message must name the faulty field
	}{
		{"contract 2.0", strings.Replace(valid, `"1.0"`, `"2.0"`, 1), "contract"},
		{"unreadable version", strings.Replace(valid, `"1.0"`, `"one"`, 1), "contract"},
		{"name with capitals", strings.Replace(valid, `template-go`, `Template-Go`, 1), "name"},
		{"unknown criterion", strings.Replace(valid, `"limit"]`, `"colour"]`, 1), "criteria"},
		{"variable shop-key", strings.Replace(valid, `TEMPLATE_GO_API_KEY`, `shop-key`, 1), "env"},
		{"reserved variable PATH", strings.Replace(valid, `TEMPLATE_GO_API_KEY`, `PATH`, 1), "env"},
		// The LC_ prefix of the connector lc covers LC_ALL: only the reserved list refuses it.
		{"reserved variable under the prefix", strings.Replace(strings.Replace(valid, `template-go`, `lc`, 1), `TEMPLATE_GO_API_KEY`, `LC_ALL`, 1), "env"},
		{"variable of another connector", strings.Replace(valid, `TEMPLATE_GO_API_KEY`, `EBAY_CLIENT_SECRET`, 1), "env"},
		{"variable without the prefix underscore", strings.Replace(valid, `TEMPLATE_GO_API_KEY`, `TEMPLATE_GOAPI_KEY`, 1), "env"},
		{"variable with the name prefix without hyphen", strings.Replace(valid, `TEMPLATE_GO_API_KEY`, `TEMPLATEGO_API_KEY`, 1), "env"},
		{"negative limit", strings.Replace(valid, `5000`, `-1`, 1), "limits"},
		{"criteria as text", strings.Replace(valid, `["query","limit"]`, `"query"`, 1), "criteria"},
		{"version as a number", strings.Replace(valid, `"0.1.0"`, `1`, 1), "version"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := DecodeDescription([]byte(c.raw))
			if err == nil {
				t.Fatal("description wrongly accepted")
			}
			if !strings.Contains(err.Error(), c.field) {
				t.Errorf("the message does not name the field %s: %v", c.field, err)
			}
		})
	}
}

// A declared variable starts with the connector name in capitals, hyphens turned into
// underscores: a connector with an unrelated name cannot claim another one's key.
func TestDescriptionEnvPrefix(t *testing.T) {
	describe := func(name, env string) Description {
		return Description{Contract: "1.0", Name: name, Version: "1", Shop: "Shop", Env: []EnvVar{{Name: env}}}
	}
	for _, d := range []Description{
		describe("ebay", "EBAY_CLIENT_ID"),
		describe("my-shop", "MY_SHOP_API_KEY"),
		describe("shop2", "SHOP2_TOKEN"),
	} {
		if err := d.Validate(); err != nil {
			t.Errorf("%s refused for %s: %v", d.Env[0].Name, d.Name, err)
		}
	}
	for _, d := range []Description{
		describe("my-shop", "EBAY_CLIENT_SECRET"),
		describe("my-shop", "AWS_SECRET_ACCESS_KEY"),
		describe("my-shop", "MY_API_KEY"),
		describe("ebay", "EBAYX_KEY"),
		// The prefix counts only at the start: elsewhere in the name, it grants nothing.
		describe("client", "EBAY_CLIENT_SECRET"),
		describe("secret", "AWS_SECRET_ACCESS_KEY"),
	} {
		if err := d.Validate(); err == nil {
			t.Errorf("%s accepted for %s", d.Env[0].Name, d.Name)
		}
	}
}
func TestCompatibleVersion(t *testing.T) {
	for _, v := range []string{"1.0", "1.3"} {
		if err := CompatibleVersion(v); err != nil {
			t.Errorf("%q refused: %v", v, err)
		}
	}
	for _, v := range []string{"", "2.0", "0.9", "1", "1.x", "v1.0"} {
		err := CompatibleVersion(v)
		if err == nil {
			t.Errorf("%q wrongly accepted", v)
			continue
		}
		// The message names the version of the connector and the one of the core.
		if !strings.Contains(err.Error(), `"`+v+`"`) || !strings.Contains(err.Error(), Version) {
			t.Errorf("%q: message without both versions: %v", v, err)
		}
	}
}

func TestValidName(t *testing.T) {
	for _, n := range []string{"ebay", "template-go", "0shop", strings.Repeat("a", 40)} {
		if !ValidName(n) {
			t.Errorf("%q refused", n)
		}
	}
	for _, n := range []string{"", "-shop", "Shop", "shop_go", "shop go", "shop--go", strings.Repeat("a", 41)} {
		if ValidName(n) {
			t.Errorf("%q wrongly accepted", n)
		}
	}
}

// validCriteria fills every criterion with an allowed value.
func validCriteria() Criteria {
	return Criteria{
		Query: "12TB NAS", CapacityGBMin: 8000, CapacityGBMax: 16000, FormFactor: "3.5",
		Interface: "sata", Class: "nas", Brands: []string{"Seagate"},
		Conditions: []Condition{ConditionNew, ConditionUsed}, MaxPrice: &Money{Amount: 30000, Currency: "EUR"},
		ShipTo: "FR", Limit: 1000,
	}
}

func TestCriteriaValidate(t *testing.T) {
	valid := validCriteria()
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid criteria refused: %v", err)
	}
	if err := (Criteria{}).Validate(); err != nil {
		t.Fatalf("empty criteria refused: %v", err)
	}
	// A single bound is a valid search: without a max, the min has nothing to exceed.
	for _, c := range []Criteria{{CapacityGBMin: 12000}, {CapacityGBMax: 8000}} {
		if err := c.Validate(); err != nil {
			t.Errorf("single capacity bound refused %+v: %v", c, err)
		}
	}

	cases := []struct {
		name string
		c    Criteria
	}{
		{"limit 1001", Criteria{Limit: 1001}},
		{"limit -1", Criteria{Limit: -1}},
		{"min capacity above the max", Criteria{CapacityGBMin: 12000, CapacityGBMax: 8000}},
		{"unknown form factor", Criteria{FormFactor: "5.25"}},
		{"unknown interface", Criteria{Interface: "ide"}},
		{"unknown class", Criteria{Class: "gaming"}},
		{"condition mint", Criteria{Conditions: []Condition{"mint"}}},
		{"ship_to France", Criteria{ShipTo: "France"}},
		{"currency euro", Criteria{MaxPrice: &Money{Amount: 30000, Currency: "euro"}}},
		{"query of 201 characters", Criteria{Query: strings.Repeat(twoBytes, 201)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.c.Validate(); err == nil {
				t.Errorf("criteria wrongly accepted: %+v", c.c)
			}
		})
	}
}

// listingWith applies set to the full listing, then validates it.
func listingWith(t *testing.T, set func(*Listing)) error {
	t.Helper()
	l, err := DecodeListing([]byte(fullLine))
	if err != nil {
		t.Fatalf("full line refused: %v", err)
	}
	set(&l)
	return l.Validate()
}

// descriptionWith applies set to a valid description, then validates it.
func descriptionWith(set func(*Description)) error {
	d := Description{
		Contract: "1.0", Name: "template-go", Version: "0.1.0", Shop: "Example shop",
		Criteria: []string{"query"}, Env: []EnvVar{{Name: "TEMPLATE_GO_API_KEY", Required: true}},
	}
	set(&d)
	return d.Validate()
}

// criteriaWith applies set to valid criteria, then validates them.
func criteriaWith(set func(*Criteria)) error {
	c := validCriteria()
	set(&c)
	return c.Validate()
}

// Every text field goes through the text rule: a control, a bidi or an invisible filler slipped
// into any of them rejects the message, and the reason names the field.
func TestEveryTextFieldFollowsTheTextRule(t *testing.T) {
	fields := []struct {
		name string
		set  func(t *testing.T, v string) error
	}{
		{"id", func(t *testing.T, v string) error { return listingWith(t, func(l *Listing) { l.ID = v }) }},
		{"title", func(t *testing.T, v string) error { return listingWith(t, func(l *Listing) { l.Title = v }) }},
		{"url", func(t *testing.T, v string) error {
			return listingWith(t, func(l *Listing) { l.URL = "https://shop.example/a-1/" + v })
		}},
		{"condition_text", func(t *testing.T, v string) error {
			return listingWith(t, func(l *Listing) { l.ConditionText = v })
		}},
		{"seller.name", func(t *testing.T, v string) error { return listingWith(t, func(l *Listing) { l.Seller.Name = v }) }},
		{"brand", func(t *testing.T, v string) error { return listingWith(t, func(l *Listing) { l.Brand = v }) }},
		{"model", func(t *testing.T, v string) error { return listingWith(t, func(l *Listing) { l.Model = v }) }},
		{"version", func(_ *testing.T, v string) error { return descriptionWith(func(d *Description) { d.Version = v }) }},
		{"shop", func(_ *testing.T, v string) error { return descriptionWith(func(d *Description) { d.Shop = v }) }},
		{"query", func(_ *testing.T, v string) error { return criteriaWith(func(c *Criteria) { c.Query = v }) }},
		{"brands", func(_ *testing.T, v string) error {
			return criteriaWith(func(c *Criteria) { c.Brands = []string{"Seagate", v} })
		}},
	}
	for _, f := range fields {
		if err := f.set(t, "WDRed"); err != nil {
			t.Fatalf("field %s: sound value refused: %v", f.name, err)
		}
		// Bell control, direction override, hangul filler.
		for _, bad := range []rune{0x0007, 0x202E, 0x3164} {
			t.Run(fmt.Sprintf("%s U+%04X", f.name, bad), func(t *testing.T) {
				err := f.set(t, "WD"+string(bad)+"Red")
				if err == nil {
					t.Fatal("value wrongly accepted")
				}
				if !strings.Contains(err.Error(), f.name) {
					t.Errorf("the reason does not name the field %s: %v", f.name, err)
				}
			})
		}
	}
}

// Every field with a list or a fixed format refuses a value outside its list, and the reason
// names the field.
func TestEveryListFieldRefusesAnOutsideValue(t *testing.T) {
	cases := []struct {
		field string
		err   func(t *testing.T) error
	}{
		{"condition", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.Condition = "mint" }) }},
		{"availability", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.Availability = "maybe" }) }},
		{"buying_format", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.BuyingFormat = "barter" }) }},
		{"form_factor", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.FormFactor = "5.25" }) }},
		{"interface", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.Interface = "ide" }) }},
		{"item_country", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.ItemCountry = "FRA" }) }},
		{"ends_at", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.EndsAt = "tomorrow" }) }},
		{"price.currency", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.Price.Currency = "eur" }) }},
		{"shipping.currency", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.Shipping.Currency = "eur" })
		}},
		{"contract", func(*testing.T) error { return descriptionWith(func(d *Description) { d.Contract = "2.0" }) }},
		{"name", func(*testing.T) error { return descriptionWith(func(d *Description) { d.Name = "My Shop" }) }},
		{"criteria", func(*testing.T) error {
			return descriptionWith(func(d *Description) { d.Criteria = []string{"query", "colour"} })
		}},
		{"env", func(*testing.T) error {
			return descriptionWith(func(d *Description) { d.Env[0].Name = "TEMPLATE_GO_api" })
		}},
		{"form_factor", func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.FormFactor = "5.25" }) }},
		{"interface", func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.Interface = "ide" }) }},
		{"class", func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.Class = "gaming" }) }},
		// unknown describes a listing, not a search.
		{"conditions", func(*testing.T) error {
			return criteriaWith(func(c *Criteria) { c.Conditions = []Condition{ConditionUnknown} })
		}},
		{"ship_to", func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.ShipTo = "fr" }) }},
		{"max_price.currency", func(*testing.T) error {
			return criteriaWith(func(c *Criteria) { c.MaxPrice.Currency = "eur" })
		}},
	}
	for _, c := range cases {
		t.Run(c.field, func(t *testing.T) {
			err := c.err(t)
			if err == nil {
				t.Fatal("value wrongly accepted")
			}
			if !strings.Contains(err.Error(), c.field) {
				t.Errorf("the reason does not name the field %s: %v", c.field, err)
			}
		})
	}
}

// Every numeric or length bound admits its limit value and refuses the next one.
func TestBoundsAdmitTheLimitAndRefuseTheNext(t *testing.T) {
	const host = "https://shop.example/" // 21 bytes
	count := func(n int64) *int64 { return &n }
	cases := []struct {
		name string
		err  func(t *testing.T) error
		ok   bool
	}{
		{"url of 2048 bytes", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.URL = host + strings.Repeat("a", MaxURLBytes-len(host)) })
		}, true},
		// 1035 characters only: only the byte bound refuses this url.
		{"url of 2049 bytes", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.URL = host + strings.Repeat(twoBytes, 1014) })
		}, false},
		{"title of 500 characters on 1000 bytes", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.Title = strings.Repeat(twoBytes, MaxTitleRunes) })
		}, true},
		{"title of 501 characters", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.Title = strings.Repeat("a", MaxTitleRunes+1) })
		}, false},
		{"zero feedback_count", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.Seller.FeedbackCount = count(0) })
		}, true},
		{"negative feedback_count", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.Seller.FeedbackCount = count(-1) })
		}, false},
		{"capacity_gb at the ceiling", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.CapacityGB = MaxCapacityGB })
		}, true},
		{"capacity_gb above the ceiling", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.CapacityGB = MaxCapacityGB + 1 })
		}, false},
		{"zero max_results", func(*testing.T) error {
			return descriptionWith(func(d *Description) { d.Limits.MaxResults = 0 })
		}, true},
		{"negative max_results", func(*testing.T) error {
			return descriptionWith(func(d *Description) { d.Limits.MaxResults = -1 })
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.err(t)
			if c.ok && err != nil {
				t.Errorf("limit value refused: %v", err)
			}
			if !c.ok && err == nil {
				t.Error("out of bounds value accepted")
			}
		})
	}
}

// A rejection reason quotes the faulty value cut at 64 characters: it goes into the check
// report and does not grow with the line received.
func TestRejectionReasonsQuoteAShortenedValue(t *testing.T) {
	long := strings.Repeat("x", 10_000)
	cases := []struct {
		name string
		err  func(t *testing.T) error
	}{
		{"condition", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.Condition = Condition(long) }) }},
		{"availability", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.Availability = long }) }},
		{"item_country", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.ItemCountry = long }) }},
		{"ends_at", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.EndsAt = long }) }},
		{"price.currency", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.Price.Currency = long }) }},
		{"non https url", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.URL = "ftp://" + long[:1000] })
		}},
		{"url host", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.URL = "https://" + strings.Repeat(twoBytes, 600) + ".example/" })
		}},
		{"url port", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.URL = "https://shop.example:" + strings.Repeat("9", 1000) + "/" })
		}},
		{"contract", func(*testing.T) error { return descriptionWith(func(d *Description) { d.Contract = long }) }},
		{"name", func(*testing.T) error { return descriptionWith(func(d *Description) { d.Name = long }) }},
		{"criteria", func(*testing.T) error { return descriptionWith(func(d *Description) { d.Criteria = []string{long} }) }},
		{"env", func(*testing.T) error {
			return descriptionWith(func(d *Description) { d.Env[0].Name = "TEMPLATE_GO_" + strings.ToUpper(long) })
		}},
		{"conditions", func(*testing.T) error {
			return criteriaWith(func(c *Criteria) { c.Conditions = []Condition{Condition(long)} })
		}},
		{"ship_to", func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.ShipTo = long }) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.err(t)
			if err == nil {
				t.Fatal("value wrongly accepted")
			}
			if msg := err.Error(); len(msg) > 400 || !strings.Contains(msg, `"…`) {
				t.Errorf("reason of %d bytes, value not cut: %.120s", len(msg), msg)
			}
		})
	}
}

func TestQuoteCutsAfter64Characters(t *testing.T) {
	if got, want := quote(strings.Repeat(twoBytes, 64)), `"`+strings.Repeat(twoBytes, 64)+`"`; got != want {
		t.Errorf("64 characters cut: %s", got)
	}
	if got, want := quote(strings.Repeat(twoBytes, 65)), `"`+strings.Repeat(twoBytes, 64)+`"…`; got != want {
		t.Errorf("65 characters cut wrongly: %s", got)
	}
}

// A JSON decoding error reads in plain words and names the faulty field: the type error is an
// author's most likely mistake, a price as text or in euros instead of cents. The decoder's own
// wording is never copied.
func TestJSONErrorReasonIsPlainAndNamesTheField(t *testing.T) {
	cases := []struct {
		name string
		err  func() error
		want string
	}{
		{"price as text", func() error {
			_, err := DecodeListing([]byte(strings.Replace(minimalLine, `"amount":18990`, `"amount":"15900"`, 1)))
			return err
		}, "field price.amount: string instead of an integer"},
		{"decimal price", func() error {
			_, err := DecodeListing([]byte(strings.Replace(minimalLine, `"amount":18990`, `"amount":159.9`, 1)))
			return err
		}, "field price.amount: number 159.9 instead of an integer"},
		{"criteria as text", func() error {
			_, err := DecodeDescription([]byte(`{"contract":"1.0","name":"shop","version":"1","shop":"Shop","criteria":"query"}`))
			return err
		}, "field criteria: string instead of an array"},
		{"seller as text", func() error {
			_, err := DecodeListing([]byte(withField(`"seller":"me"`)))
			return err
		}, "field seller: string instead of an object"},
		{"array instead of a listing", func() error {
			_, err := DecodeListing([]byte(`[1,2]`))
			return err
		}, "array instead of an object"},
		{"truncated json", func() error {
			_, err := DecodeListing([]byte(`{"id":`))
			return err
		}, "incomplete JSON"},
		{"faulty byte in last position", func() error {
			_, err := DecodeListing([]byte(`{"id":"a"} x`))
			return err
		}, "broken JSON at byte 12"},
		{"empty json", func() error {
			_, err := DecodeDescription(nil)
			return err
		}, "empty JSON"},
		{"broken json", func() error {
			_, err := DecodeListing([]byte(`{"id" "a"}`))
			return err
		}, "broken JSON at byte 7"}, // the faulty quote, counted from 1
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.err()
			if err == nil {
				t.Fatal("faulty JSON accepted")
			}
			msg := err.Error()
			if !strings.Contains(msg, c.want) {
				t.Errorf("reason %q, want %q", msg, c.want)
			}
			for _, raw := range []string{"json:", "cannot", "unmarshal", "Go struct", "invalid character", "unexpected"} {
				if strings.Contains(msg, raw) {
					t.Errorf("reason copies the decoder (%q): %q", raw, msg)
				}
			}
		})
	}
}

// The JSON decoder's error copies an out of type number in full: the reason cuts it at
// 64 characters, like a quoted value.
func TestJSONErrorReasonIsShortened(t *testing.T) {
	digits := strings.Repeat("9", 60_000)
	cases := map[string]func() error{
		"price.amount": func() error {
			_, err := DecodeListing([]byte(strings.Replace(minimalLine, `"amount":18990`, `"amount":`+digits, 1)))
			return err
		},
		"capacity_gb": func() error {
			_, err := DecodeListing([]byte(withField(`"capacity_gb":` + digits)))
			return err
		},
		"limits.max_results": func() error {
			_, err := DecodeDescription([]byte(`{"contract":"1.0","name":"shop","version":"1","shop":"Shop","limits":{"max_results":` + digits + `}}`))
			return err
		},
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			err := run()
			if err == nil {
				t.Fatal("out of type number accepted")
			}
			if msg := err.Error(); len(msg) > 160 || !strings.HasPrefix(msg, "invalid JSON") || !strings.Contains(msg, "field "+name) || !strings.Contains(msg, "…") {
				t.Errorf("reason of %d bytes, not cut or without the field: %.200s", len(msg), msg)
			}
		})
	}
}

// A required text made only of spaces, no-break ones included, counts as empty.
func TestRequiredTextOfSpacesOnlyIsEmpty(t *testing.T) {
	spaces := " " + string(rune(0x00A0)) + string(rune(0x202F)) + string(rune(0x3000))
	cases := []struct {
		field string
		err   func(t *testing.T) error
	}{
		{"id", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.ID = spaces }) }},
		{"title", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.Title = spaces }) }},
		{"seller.name", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.Seller.Name = " " }) }},
		{"version", func(*testing.T) error { return descriptionWith(func(d *Description) { d.Version = spaces }) }},
		{"shop", func(*testing.T) error { return descriptionWith(func(d *Description) { d.Shop = "  " }) }},
		{"brands", func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.Brands = []string{spaces} }) }},
	}
	for _, c := range cases {
		t.Run(c.field, func(t *testing.T) {
			if err := c.err(t); err == nil || !strings.Contains(err.Error(), c.field) {
				t.Errorf("text of spaces refused wrongly: %v", err)
			}
		})
	}
}

// Every reason starts with "field <key>", criteria included, and a bound where 0 means absent
// announces 0 as an allowed value.
func TestReasonsNameTheFieldAndTheAdmittedRange(t *testing.T) {
	cases := []struct {
		err  func(t *testing.T) error
		want string
	}{
		{func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.CapacityGB = -1 }) }, "field capacity_gb"},
		{func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.CapacityGB = -1 }) }, "outside 0 to"},
		{func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.Limit = -1 }) }, "field limit"},
		{func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.Limit = -1 }) }, "outside 0 to"},
		{func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.CapacityGBMax = -1 }) }, "field capacity_gb_max"},
		{func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.CapacityGBMax = -1 }) }, "outside 0 to"},
		{func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.CapacityGBMin = 20000 }) }, "field capacity_gb_min"},
		{func(*testing.T) error {
			return criteriaWith(func(c *Criteria) { c.Conditions = []Condition{"mint"} })
		}, "field conditions"},
		{func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.ShipTo = "fr" }) }, "field ship_to"},
	}
	for _, c := range cases {
		err := c.err(t)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("reason without %q: %v", c.want, err)
		}
	}
}

// Whatever DecodeListing accepts from any line follows the text rule and points to an https
// address: a connector's output cannot slip anything else through.
func FuzzDecodeListing(f *testing.F) {
	f.Add([]byte(minimalLine))
	f.Add([]byte(fullLine))
	f.Add([]byte(withTitle(`WD Red \u2764\ufe0f`)))
	f.Add([]byte(withField(`"seller":{"name":"seller\u3164"}`)))
	f.Add([]byte(withURL(`https://www.ebay.fr@evil.example/itm/1`)))
	f.Fuzz(func(t *testing.T, line []byte) {
		l, err := DecodeListing(line)
		if err != nil {
			return
		}
		texts := []string{l.ID, l.Title, l.URL, l.ConditionText, l.Brand, l.Model}
		if l.Seller != nil {
			texts = append(texts, l.Seller.Name)
		}
		for _, v := range texts {
			if !utf8.ValidString(v) {
				t.Fatalf("text in invalid UTF-8 accepted: %q", v)
			}
			prev := rune(-1)
			for _, r := range v {
				hidden := unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Co, unicode.Cs) ||
					unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) || unicode.Is(unicode.Noncharacter_Code_Point, r)
				lonelySelector := unicode.Is(unicode.Variation_Selector, r) &&
					(r != 0xFE0F || prev < 0 || unicode.In(prev, unicode.M, unicode.Zs))
				if hidden || lonelySelector {
					t.Fatalf("character U+%04X accepted in %q", r, v)
				}
				prev = r
			}
		}
		u, err := url.Parse(l.URL)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" {
			t.Fatalf("url accepted outside absolute https: %q", l.URL)
		}
		for _, r := range u.Hostname() {
			if r >= utf8.RuneSelf {
				t.Fatalf("non ASCII host accepted: %q", l.URL)
			}
		}
	})
}

// Hand-written criteria are read strictly: a typo or a null file would check the connector with
// other criteria than the intended ones.
func TestDecodeCriteria(t *testing.T) {
	c, err := DecodeCriteria([]byte(`{"query":"ironwolf","limit":2}`))
	if err != nil || c.Query != "ironwolf" || c.Limit != 2 {
		t.Fatalf("valid criteria: %+v, %v", c, err)
	}
	cases := []struct{ name, raw, want string }{
		{"null", `null`, "null instead of an object"},
		{"array", `[]`, "array instead of an object"},
		{"unknown key", `{"limt":5}`, `unknown key "limt" for contract 1.0 (allowed keys: query, capacity_gb_min`},
		{"limit as text", `{"limit":"5"}`, "field limit: string instead of an integer"},
		{"limit outside the contract", `{"limit":5000}`, "field limit: 5000 outside 0 to"},
		{"truncated json", `{"limit":`, "incomplete JSON"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DecodeCriteria([]byte(tc.raw)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %v, want %q", err, tc.want)
			}
		})
	}
}
