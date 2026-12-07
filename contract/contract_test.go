package contract

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// minimalLine ne porte que les champs obligatoires d'une annonce.
const minimalLine = `{"id":"v1|123456789|0","title":"WD Red Plus 12 To","url":"https://shop.example/itm/123456789","price":{"amount":18990,"currency":"EUR"},"condition":"new"}`

// fullLine porte tous les champs du contrat, plus un champ qu'une version mineure future
// pourrait ajouter.
const fullLine = `{"id":"a-1","title":"Seagate IronWolf 8 To","url":"https://shop.example/a-1","price":{"amount":15900,"currency":"EUR"},"shipping":{"amount":0,"currency":"EUR"},"condition":"used","condition_text":"Occasion, SMART fourni","seller":{"name":"vendeur","feedback_percent":99.5,"feedback_count":1200},"availability":"in_stock","buying_format":"fixed_price","capacity_gb":8000,"form_factor":"3.5","interface":"sata","brand":"Seagate","model":"ST8000VN004","item_country":"DE","ends_at":"2026-12-31T10:00:00Z","future_field":{"x":1}}`

// withField ajoute un champ facultatif à la ligne minimale.
func withField(field string) string {
	return strings.Replace(minimalLine, `"condition":"new"`, `"condition":"new",`+field, 1)
}

// withURL remplace l'adresse de la ligne minimale par un texte JSON brut.
func withURL(u string) string {
	return strings.Replace(minimalLine, `https://shop.example/itm/123456789`, u, 1)
}

// withTitle remplace le titre de la ligne minimale par un texte JSON brut.
func withTitle(title string) string {
	return strings.Replace(minimalLine, `WD Red Plus 12 To`, title, 1)
}

func TestDecodeListingAcceptsMinimalAndFullLines(t *testing.T) {
	l, err := DecodeListing([]byte(minimalLine))
	if err != nil {
		t.Fatalf("ligne minimale refusée : %v", err)
	}
	if l.ID != "v1|123456789|0" || l.Price.Amount != 18990 || l.Condition != ConditionNew {
		t.Fatalf("ligne minimale mal lue : %+v", l)
	}

	l, err = DecodeListing([]byte(fullLine))
	if err != nil {
		t.Fatalf("ligne complète refusée : %v", err)
	}
	if l.Shipping == nil || l.Shipping.Amount != 0 {
		t.Fatalf("livraison gratuite mal lue : %+v", l.Shipping)
	}
	if l.Seller == nil || l.Seller.FeedbackPercent == nil || *l.Seller.FeedbackPercent != 99.5 {
		t.Fatalf("vendeur mal lu : %+v", l.Seller)
	}
	if l.CapacityGB != 8000 || l.EndsAt != "2026-12-31T10:00:00Z" || l.ItemCountry != "DE" {
		t.Fatalf("indices structurés mal lus : %+v", l)
	}

	l, err = DecodeListing([]byte(withField(`"shipping":null`)))
	if err != nil {
		t.Fatalf("livraison null refusée : %v", err)
	}
	if l.Shipping != nil {
		t.Fatalf("livraison null lue comme connue : %+v", l.Shipping)
	}

	l, err = DecodeListing([]byte(withTitle(`WD\u00a0Red 12\u202fTo`)))
	if err != nil {
		t.Fatalf("titre avec espaces insécables refusé : %v", err)
	}
	if l.Title != "WD\u00a0Red 12\u202fTo" {
		t.Fatalf("titre mal lu : %q", l.Title)
	}

	// Une paire de substituts complète est un seul caractère visible ; une barre oblique
	// échappée suivie de « ud800 » n'est que du texte.
	// Un port explicite et un nom de domaine en punycode restent des adresses https valides.
	for _, u := range []string{`https://shop.example:8443/itm/1`, `https://shop.example:65535/itm/1`, `https://xn--bcher-kva.example/itm/1`} {
		if _, err := DecodeListing([]byte(withURL(u))); err != nil {
			t.Errorf("url %s refusée : %v", u, err)
		}
	}
	// Un sélecteur emoji juste après un caractère visible garde l'emoji d'une vraie annonce.
	for raw, want := range map[string]string{
		`WD\ud83d\udcbeRed`:    "WD\U0001F4BERed",
		`WD\\ud800Red`:         `WD\ud800Red`,
		`WD Red \u2764\ufe0f`:  "WD Red \u2764\ufe0f",
		`Lot de 1\ufe0f\u20e3`: "Lot de 1\ufe0f\u20e3",
	} {
		l, err = DecodeListing([]byte(withTitle(raw)))
		if err != nil {
			t.Fatalf("titre %s refusé : %v", raw, err)
		}
		if l.Title != want {
			t.Fatalf("titre %s mal lu : %q", raw, l.Title)
		}
	}
}

func TestDecodeListingRejectsBrokenLines(t *testing.T) {
	cases := []struct {
		name string
		line string
	}{
		{"json cassé", `{"id":`},
		{"tableau", `[1,2]`},
		{"id manquant", strings.Replace(minimalLine, `"id":"v1|123456789|0",`, ``, 1)},
		{"id de 257 octets", strings.Replace(minimalLine, `v1|123456789|0`, strings.Repeat("x", 257), 1)},
		// 129 caractères passent la borne en caractères : seule la borne en octets refuse cet id.
		{"id de 129 caractères sur 258 octets", strings.Replace(minimalLine, `v1|123456789|0`, strings.Repeat("é", 129), 1)},
		{"titre vide", withTitle(``)},
		{"contrôle Cc", withTitle(`WD\u0007Red`)},
		{"bidi Cf", withTitle(`WD\u202eRed`)},
		{"largeur nulle Cf", withTitle(`WD\u200bRed`)},
		{"trait d'union conditionnel Cf", withTitle(`WD\u00adRed`)},
		{"séparateur de ligne Zl", withTitle(`WD\u2028Red`)},
		{"séparateur de paragraphe Zp", withTitle(`WD\u2029Red`)},
		{"usage privé Co", withTitle(`WD\ue000Red`)},
		{"non-caractère U+FDD0", withTitle(`WD\ufdd0Red`)},
		{"non-caractère U+FFFF", withTitle(`WD\uffffRed`)},
		{"tabulation", withTitle(`WD\tRed`)},
		{"état libre avec bidi", withField(`"condition_text":"Occasion\u202e"`)},
		{"marque avec bidi", withField(`"brand":"WD\u202eRed"`)},
		{"modèle avec bidi", withField(`"model":"WD\u202e120EFBX"`)},
		{"vendeur avec largeur nulle", withField(`"seller":{"name":"ven\u200ddeur"}`)},
		{"url javascript", strings.Replace(minimalLine, `https://shop.example/itm/123456789`, `javascript:alert(1)`, 1)},
		{"url http", strings.Replace(minimalLine, `https://`, `http://`, 1)},
		{"url relative", strings.Replace(minimalLine, `https://shop.example/itm/123456789`, `/itm/123456789`, 1)},
		{"url sans hôte opaque", strings.Replace(minimalLine, `https://shop.example/itm/123456789`, `https:foo`, 1)},
		{"url sans hôte à trois barres", strings.Replace(minimalLine, `https://shop.example/itm/123456789`, `https:///itm/123456789`, 1)},
		{"url sans hôte avec un port", withURL(`https://:443/itm/1`)},
		{"url avec un hôte trompeur en userinfo", withURL(`https://www.ebay.fr@evil.example/itm/1`)},
		{"url avec un secret en userinfo", withURL(`https://user:token123@shop.example/itm/1`)},
		{"url au port 0", withURL(`https://shop.example:0/x`)},
		{"url au port 65536", withURL(`https://shop.example:65536/x`)},
		{"url au port 99999", withURL(`https://shop.example:99999/x`)},
		{"url à point idéographique", withURL(`https://www.ebay.fr\u3002evil.example/itm/1`)},
		{"url à point pleine chasse", withURL(`https://www.ebay.fr\uff0eevil.example/itm/1`)},
		{"url à point idéographique encodé", withURL(`https://www.ebay.fr%E3%80%82evil.example/itm/1`)},
		{"url à hôte cyrillique", withURL(`https://\u0435bay.fr/itm/1`)},
		{"prix nul", strings.Replace(minimalLine, `"amount":18990`, `"amount":0`, 1)},
		{"prix négatif", strings.Replace(minimalLine, `"amount":18990`, `"amount":-18990`, 1)},
		{"prix décimal", strings.Replace(minimalLine, `"amount":18990`, `"amount":189.90`, 1)},
		{"prix en texte", strings.Replace(minimalLine, `"amount":18990`, `"amount":"15900"`, 1)},
		{"prix au-dessus de 10^9", strings.Replace(minimalLine, `"amount":18990`, `"amount":1000000001`, 1)},
		{"devise en minuscules", strings.Replace(minimalLine, `"EUR"`, `"eur"`, 1)},
		{"livraison négative", withField(`"shipping":{"amount":-1,"currency":"EUR"}`)},
		{"état mint", strings.Replace(minimalLine, `"condition":"new"`, `"condition":"mint"`, 1)},
		{"état absent", strings.Replace(minimalLine, `,"condition":"new"`, ``, 1)},
		{"capacité négative", withField(`"capacity_gb":-1`)},
		{"format 5.25", withField(`"form_factor":"5.25"`)},
		{"disponibilité inconnue", withField(`"availability":"maybe"`)},
		{"ends_at non RFC 3339", withField(`"ends_at":"31/12/2026"`)},
		{"note vendeur 101", withField(`"seller":{"name":"vendeur","feedback_percent":101}`)},
		// L'octet invalide est la seule faute de la ligne : sans le contrôle UTF-8, encoding/json
		// le remplacerait par U+FFFD et la ligne passerait.
		{"octet 0xff dans le titre", withTitle("WD\xffRed")},
		// encoding/json remplace un substitut isolé par U+FFFD sans erreur, et U+FFFD est visible.
		{"substitut haut isolé en échappement", withTitle(`WD\ud800Red`)},
		{"substitut bas isolé en échappement", withTitle(`WD\udc00Red`)},
		{"substituts bas puis haut", withTitle(`WD\udc00\ud800Red`)},
		{"substitut haut suivi d'un autre échappement", withTitle(`WD\ud800\u0041Red`)},
		{"substitut haut en fin de texte", withTitle(`WD\ud800`)},
		{"substitut isolé dans le vendeur", withField(`"seller":{"name":"ven\udfffdeur"}`)},
		// Caractères graphiques mais invisibles : ils passeraient IsGraphic seul.
		{"vendeur suivi d'un remplissage hangul", withField(`"seller":{"name":"vendeur\u3164"}`)},
		{"remplissage hangul de tête", withTitle(`WD\u115fRed`)},
		{"remplissage hangul de demi-chasse", withTitle(`WD\uffa0Red`)},
		{"graphème combinant invisible", withTitle(`WD\u034fRed`)},
		{"voyelle khmer invisible", withTitle(`WD\u17b4Red`)},
		{"sélecteur de variante mongol", withTitle(`WD\u180bRed`)},
		{"sélecteur de variante supplémentaire", withTitle(`WD Red\udb40\udd00`)},
		{"sélecteur de texte après une lettre", withTitle(`WD\ufe0eRed`)},
		{"sélecteur emoji en tête", withTitle(`\ufe0fWD Red`)},
		{"sélecteur emoji après une marque", withTitle(`WD e\u0301\ufe0f`)},
		// Toutes les marques comptent, pas seulement les non espaçantes (Mn).
		{"sélecteur emoji après une marque englobante de touche", withTitle(`Lot de 1\u20e3\ufe0f`)},
		{"sélecteur emoji après un cercle englobant", withTitle(`WD x\u20dd\ufe0f`)},
		{"sélecteur emoji après une marque à chasse", withTitle(`WD a\u0903\ufe0f`)},
		{"sélecteurs emoji répétés", withTitle(`WD \u2764\ufe0f\ufe0f`)},
		// Une espace n'est pas un caractère visible : un sélecteur après elle reste invisible.
		{"sélecteur emoji après une espace", withTitle(`WD \ufe0fRed`)},
		{"sélecteur emoji après une espace insécable", withTitle(`WD\u00a0\ufe0fRed`)},
		{"titre d'une espace et d'un sélecteur emoji", withTitle(` \ufe0f`)},
		{"vendeur suivi d'une espace idéographique et d'un sélecteur", withField(`"seller":{"name":"vendeur\u3000\ufe0f"}`)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if l, err := DecodeListing([]byte(c.line)); err == nil {
				t.Errorf("ligne acceptée à tort : %+v", l)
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
		t.Error("titre en UTF-8 invalide accepté")
	}
}

func TestDecodeDescription(t *testing.T) {
	valid := `{"contract":"1.0","name":"template-go","version":"0.1.0","shop":"Boutique exemple","criteria":["query","limit"],"env":[{"name":"TEMPLATE_GO_API_KEY","required":true}],"limits":{"requests_per_day":5000,"max_results":1000},"future_field":true}`
	d, err := DecodeDescription([]byte(valid))
	if err != nil {
		t.Fatalf("description valide refusée : %v", err)
	}
	if d.Name != "template-go" || len(d.Env) != 1 || d.Env[0].Name != "TEMPLATE_GO_API_KEY" || d.Limits.RequestsPerDay != 5000 {
		t.Fatalf("description mal lue : %+v", d)
	}
	if !d.RequiresKey() {
		t.Error("variable requise non vue")
	}
	d.Env[0].Required = false
	if d.RequiresKey() {
		t.Error("variable facultative vue comme requise")
	}

	cases := []struct {
		name  string
		raw   string
		field string // le message doit nommer le champ fautif
	}{
		{"contrat 2.0", strings.Replace(valid, `"1.0"`, `"2.0"`, 1), "contract"},
		{"version illisible", strings.Replace(valid, `"1.0"`, `"un"`, 1), "contract"},
		{"nom avec majuscules", strings.Replace(valid, `template-go`, `Template-Go`, 1), "name"},
		{"critère inconnu", strings.Replace(valid, `"limit"]`, `"colour"]`, 1), "criteria"},
		{"variable shop-key", strings.Replace(valid, `TEMPLATE_GO_API_KEY`, `shop-key`, 1), "env"},
		{"variable réservée PATH", strings.Replace(valid, `TEMPLATE_GO_API_KEY`, `PATH`, 1), "env"},
		// Le préfixe LC_ du connecteur lc couvre LC_ALL : seule la liste réservée la refuse.
		{"variable réservée sous le préfixe", strings.Replace(strings.Replace(valid, `template-go`, `lc`, 1), `TEMPLATE_GO_API_KEY`, `LC_ALL`, 1), "env"},
		{"variable d'un autre connecteur", strings.Replace(valid, `TEMPLATE_GO_API_KEY`, `EBAY_CLIENT_SECRET`, 1), "env"},
		{"variable sans le tiret bas du préfixe", strings.Replace(valid, `TEMPLATE_GO_API_KEY`, `TEMPLATE_GOAPI_KEY`, 1), "env"},
		{"variable au préfixe de nom sans tiret", strings.Replace(valid, `TEMPLATE_GO_API_KEY`, `TEMPLATEGO_API_KEY`, 1), "env"},
		{"limite négative", strings.Replace(valid, `5000`, `-1`, 1), "limits"},
		{"critères en texte", strings.Replace(valid, `["query","limit"]`, `"query"`, 1), "criteria"},
		{"version en nombre", strings.Replace(valid, `"0.1.0"`, `1`, 1), "version"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := DecodeDescription([]byte(c.raw))
			if err == nil {
				t.Fatal("description acceptée à tort")
			}
			if !strings.Contains(err.Error(), c.field) {
				t.Errorf("le message ne nomme pas le champ %s : %v", c.field, err)
			}
		})
	}
}

// Une variable déclarée commence par le nom du connecteur en majuscules, tirets changés en
// tirets bas : un connecteur au nom sans rapport ne réclame pas la clé d'un autre.
func TestDescriptionEnvPrefix(t *testing.T) {
	describe := func(name, env string) Description {
		return Description{Contract: "1.0", Name: name, Version: "1", Shop: "Boutique", Env: []EnvVar{{Name: env}}}
	}
	for _, d := range []Description{
		describe("ebay", "EBAY_CLIENT_ID"),
		describe("ma-boutique", "MA_BOUTIQUE_API_KEY"),
		describe("shop2", "SHOP2_TOKEN"),
	} {
		if err := d.Validate(); err != nil {
			t.Errorf("%s refusée pour %s : %v", d.Env[0].Name, d.Name, err)
		}
	}
	for _, d := range []Description{
		describe("ma-boutique", "EBAY_CLIENT_SECRET"),
		describe("ma-boutique", "AWS_SECRET_ACCESS_KEY"),
		describe("ma-boutique", "MA_API_KEY"),
		describe("ebay", "EBAYX_KEY"),
		// Le préfixe compte en tête seulement : ailleurs dans le nom, il ne donne aucun droit.
		describe("client", "EBAY_CLIENT_SECRET"),
		describe("secret", "AWS_SECRET_ACCESS_KEY"),
	} {
		if err := d.Validate(); err == nil {
			t.Errorf("%s acceptée pour %s", d.Env[0].Name, d.Name)
		}
	}
}
func TestCompatibleVersion(t *testing.T) {
	for _, v := range []string{"1.0", "1.3"} {
		if err := CompatibleVersion(v); err != nil {
			t.Errorf("%q refusée : %v", v, err)
		}
	}
	for _, v := range []string{"", "2.0", "0.9", "1", "1.x", "v1.0"} {
		err := CompatibleVersion(v)
		if err == nil {
			t.Errorf("%q acceptée à tort", v)
			continue
		}
		// Le message nomme la version du connecteur et celle du cœur.
		if !strings.Contains(err.Error(), `"`+v+`"`) || !strings.Contains(err.Error(), Version) {
			t.Errorf("%q : message sans les deux versions : %v", v, err)
		}
	}
}

func TestValidName(t *testing.T) {
	for _, n := range []string{"ebay", "template-go", "0shop", strings.Repeat("a", 40)} {
		if !ValidName(n) {
			t.Errorf("%q refusé", n)
		}
	}
	for _, n := range []string{"", "-shop", "Shop", "shop_go", "shop go", "shop--go", strings.Repeat("a", 41)} {
		if ValidName(n) {
			t.Errorf("%q accepté à tort", n)
		}
	}
}

// validCriteria remplit chaque critère d'une valeur admise.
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
		t.Fatalf("critères valides refusés : %v", err)
	}
	if err := (Criteria{}).Validate(); err != nil {
		t.Fatalf("critères vides refusés : %v", err)
	}
	// Une borne seule est une recherche valide : sans max, le min n'a rien à dépasser.
	for _, c := range []Criteria{{CapacityGBMin: 12000}, {CapacityGBMax: 8000}} {
		if err := c.Validate(); err != nil {
			t.Errorf("borne de capacité seule refusée %+v : %v", c, err)
		}
	}

	cases := []struct {
		name string
		c    Criteria
	}{
		{"limit 1001", Criteria{Limit: 1001}},
		{"limit -1", Criteria{Limit: -1}},
		{"capacité min au-dessus de la max", Criteria{CapacityGBMin: 12000, CapacityGBMax: 8000}},
		{"format inconnu", Criteria{FormFactor: "5.25"}},
		{"interface inconnue", Criteria{Interface: "ide"}},
		{"classe inconnue", Criteria{Class: "gaming"}},
		{"état mint", Criteria{Conditions: []Condition{"mint"}}},
		{"ship_to France", Criteria{ShipTo: "France"}},
		{"devise euro", Criteria{MaxPrice: &Money{Amount: 30000, Currency: "euro"}}},
		{"query de 201 caractères", Criteria{Query: strings.Repeat("é", 201)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.c.Validate(); err == nil {
				t.Errorf("critères acceptés à tort : %+v", c.c)
			}
		})
	}
}

// listingWith applique set à l'annonce complète, puis la valide.
func listingWith(t *testing.T, set func(*Listing)) error {
	t.Helper()
	l, err := DecodeListing([]byte(fullLine))
	if err != nil {
		t.Fatalf("ligne complète refusée : %v", err)
	}
	set(&l)
	return l.Validate()
}

// descriptionWith applique set à une description valide, puis la valide.
func descriptionWith(set func(*Description)) error {
	d := Description{
		Contract: "1.0", Name: "template-go", Version: "0.1.0", Shop: "Boutique exemple",
		Criteria: []string{"query"}, Env: []EnvVar{{Name: "TEMPLATE_GO_API_KEY", Required: true}},
	}
	set(&d)
	return d.Validate()
}

// criteriaWith applique set à des critères valides, puis les valide.
func criteriaWith(set func(*Criteria)) error {
	c := validCriteria()
	set(&c)
	return c.Validate()
}

// Chaque champ texte passe par la règle de texte : un contrôle, un bidi ou un remplissage
// invisible glissé dans n'importe lequel écarte le message, et la raison nomme le champ.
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
			t.Fatalf("champ %s : valeur saine refusée : %v", f.name, err)
		}
		// Contrôle sonore, inversion de sens, remplissage hangul.
		for _, bad := range []rune{0x0007, 0x202E, 0x3164} {
			t.Run(fmt.Sprintf("%s U+%04X", f.name, bad), func(t *testing.T) {
				err := f.set(t, "WD"+string(bad)+"Red")
				if err == nil {
					t.Fatal("valeur acceptée à tort")
				}
				if !strings.Contains(err.Error(), f.name) {
					t.Errorf("la raison ne nomme pas le champ %s : %v", f.name, err)
				}
			})
		}
	}
}

// Chaque champ à liste ou à format fixe refuse une valeur hors de sa liste, et la raison nomme
// le champ.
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
		{"ends_at", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.EndsAt = "demain" }) }},
		{"price.currency", func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.Price.Currency = "eur" }) }},
		{"shipping.currency", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.Shipping.Currency = "eur" })
		}},
		{"contract", func(*testing.T) error { return descriptionWith(func(d *Description) { d.Contract = "2.0" }) }},
		{"name", func(*testing.T) error { return descriptionWith(func(d *Description) { d.Name = "Ma Boutique" }) }},
		{"criteria", func(*testing.T) error {
			return descriptionWith(func(d *Description) { d.Criteria = []string{"query", "colour"} })
		}},
		{"env", func(*testing.T) error {
			return descriptionWith(func(d *Description) { d.Env[0].Name = "TEMPLATE_GO_api" })
		}},
		{"form_factor", func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.FormFactor = "5.25" }) }},
		{"interface", func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.Interface = "ide" }) }},
		{"class", func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.Class = "gaming" }) }},
		// unknown décrit une annonce, pas une recherche.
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
				t.Fatal("valeur acceptée à tort")
			}
			if !strings.Contains(err.Error(), c.field) {
				t.Errorf("la raison ne nomme pas le champ %s : %v", c.field, err)
			}
		})
	}
}

// Chaque borne numérique ou de longueur admet sa valeur limite et refuse la suivante.
func TestBoundsAdmitTheLimitAndRefuseTheNext(t *testing.T) {
	const host = "https://shop.example/" // 21 octets
	count := func(n int64) *int64 { return &n }
	cases := []struct {
		name string
		err  func(t *testing.T) error
		ok   bool
	}{
		{"url de 2048 octets", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.URL = host + strings.Repeat("a", MaxURLBytes-len(host)) })
		}, true},
		// 1035 caractères seulement : seule la borne en octets refuse cette url.
		{"url de 2049 octets", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.URL = host + strings.Repeat("é", 1014) })
		}, false},
		{"titre de 500 caractères sur 1000 octets", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.Title = strings.Repeat("é", MaxTitleRunes) })
		}, true},
		{"titre de 501 caractères", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.Title = strings.Repeat("a", MaxTitleRunes+1) })
		}, false},
		{"feedback_count nul", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.Seller.FeedbackCount = count(0) })
		}, true},
		{"feedback_count négatif", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.Seller.FeedbackCount = count(-1) })
		}, false},
		{"capacity_gb au plafond", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.CapacityGB = MaxCapacityGB })
		}, true},
		{"capacity_gb au-dessus du plafond", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.CapacityGB = MaxCapacityGB + 1 })
		}, false},
		{"max_results nul", func(*testing.T) error {
			return descriptionWith(func(d *Description) { d.Limits.MaxResults = 0 })
		}, true},
		{"max_results négatif", func(*testing.T) error {
			return descriptionWith(func(d *Description) { d.Limits.MaxResults = -1 })
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.err(t)
			if c.ok && err != nil {
				t.Errorf("valeur limite refusée : %v", err)
			}
			if !c.ok && err == nil {
				t.Error("valeur hors borne acceptée")
			}
		})
	}
}

// Une raison de refus cite la valeur fautive coupée à 64 caractères : elle part dans le rapport
// de vérification et ne grossit pas avec la ligne reçue.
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
		{"url non https", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.URL = "ftp://" + long[:1000] })
		}},
		{"hôte d'url", func(t *testing.T) error {
			return listingWith(t, func(l *Listing) { l.URL = "https://" + strings.Repeat("é", 600) + ".example/" })
		}},
		{"port d'url", func(t *testing.T) error {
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
				t.Fatal("valeur acceptée à tort")
			}
			if msg := err.Error(); len(msg) > 400 || !strings.Contains(msg, `"…`) {
				t.Errorf("raison de %d octets, valeur non coupée : %.120s", len(msg), msg)
			}
		})
	}
}

func TestQuoteCutsAfter64Characters(t *testing.T) {
	if got, want := quote(strings.Repeat("é", 64)), `"`+strings.Repeat("é", 64)+`"`; got != want {
		t.Errorf("64 caractères coupés : %s", got)
	}
	if got, want := quote(strings.Repeat("é", 65)), `"`+strings.Repeat("é", 64)+`"…`; got != want {
		t.Errorf("65 caractères mal coupés : %s", got)
	}
}

// Une erreur de décodage JSON se lit en français et nomme le champ fautif : l'erreur de type est
// la faute la plus probable d'un auteur, un prix en texte ou en euros au lieu de centimes.
func TestJSONErrorReasonIsFrenchAndNamesTheField(t *testing.T) {
	cases := []struct {
		name string
		err  func() error
		want string
	}{
		{"prix en texte", func() error {
			_, err := DecodeListing([]byte(strings.Replace(minimalLine, `"amount":18990`, `"amount":"15900"`, 1)))
			return err
		}, "champ price.amount\u202f: texte au lieu d'un entier"},
		{"prix décimal", func() error {
			_, err := DecodeListing([]byte(strings.Replace(minimalLine, `"amount":18990`, `"amount":159.9`, 1)))
			return err
		}, "champ price.amount\u202f: nombre 159.9 au lieu d'un entier"},
		{"critères en texte", func() error {
			_, err := DecodeDescription([]byte(`{"contract":"1.0","name":"shop","version":"1","shop":"Boutique","criteria":"query"}`))
			return err
		}, "champ criteria\u202f: texte au lieu d'un tableau"},
		{"vendeur en texte", func() error {
			_, err := DecodeListing([]byte(withField(`"seller":"moi"`)))
			return err
		}, "champ seller\u202f: texte au lieu d'un objet"},
		{"tableau au lieu d'une annonce", func() error {
			_, err := DecodeListing([]byte(`[1,2]`))
			return err
		}, "tableau au lieu d'un objet"},
		{"json coupé", func() error {
			_, err := DecodeListing([]byte(`{"id":`))
			return err
		}, "JSON incomplet"},
		{"octet fautif en dernière position", func() error {
			_, err := DecodeListing([]byte(`{"id":"a"} x`))
			return err
		}, "JSON cassé à l'octet 12"},
		{"json vide", func() error {
			_, err := DecodeDescription(nil)
			return err
		}, "JSON vide"},
		{"json cassé", func() error {
			_, err := DecodeListing([]byte(`{"id" "a"}`))
			return err
		}, "JSON cassé à l'octet 7"}, // le guillemet fautif, compté à partir de 1
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.err()
			if err == nil {
				t.Fatal("JSON fautif accepté")
			}
			msg := err.Error()
			if !strings.Contains(msg, c.want) {
				t.Errorf("raison %q, attendu %q", msg, c.want)
			}
			for _, english := range []string{"json:", "cannot", "unmarshal", "Go struct", "invalid character", "unexpected"} {
				if strings.Contains(msg, english) {
					t.Errorf("raison en anglais (%q) : %q", english, msg)
				}
			}
		})
	}
}

// L'erreur du décodeur JSON recopie un nombre hors type en entier : la raison la coupe à
// 64 caractères, comme une valeur citée.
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
			_, err := DecodeDescription([]byte(`{"contract":"1.0","name":"shop","version":"1","shop":"Boutique","limits":{"max_results":` + digits + `}}`))
			return err
		},
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			err := run()
			if err == nil {
				t.Fatal("nombre hors type accepté")
			}
			if msg := err.Error(); len(msg) > 160 || !strings.HasPrefix(msg, "JSON invalide") || !strings.Contains(msg, "champ "+name) || !strings.Contains(msg, "…") {
				t.Errorf("raison de %d octets, non coupée ou sans le champ : %.200s", len(msg), msg)
			}
		})
	}
}

// Un texte obligatoire fait seulement d'espaces, insécables comprises, compte comme vide.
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
				t.Errorf("texte d'espaces mal refusé : %v", err)
			}
		})
	}
}

// Toutes les raisons commencent par « champ <clé> », critères compris, et une borne dont 0 veut
// dire absent annonce 0 comme valeur admise.
func TestReasonsNameTheFieldAndTheAdmittedRange(t *testing.T) {
	cases := []struct {
		err  func(t *testing.T) error
		want string
	}{
		{func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.CapacityGB = -1 }) }, "champ capacity_gb"},
		{func(t *testing.T) error { return listingWith(t, func(l *Listing) { l.CapacityGB = -1 }) }, "hors de 0 à"},
		{func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.Limit = -1 }) }, "champ limit"},
		{func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.Limit = -1 }) }, "hors de 0 à"},
		{func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.CapacityGBMax = -1 }) }, "champ capacity_gb_max"},
		{func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.CapacityGBMax = -1 }) }, "hors de 0 à"},
		{func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.CapacityGBMin = 20000 }) }, "champ capacity_gb_min"},
		{func(*testing.T) error {
			return criteriaWith(func(c *Criteria) { c.Conditions = []Condition{"mint"} })
		}, "champ conditions"},
		{func(*testing.T) error { return criteriaWith(func(c *Criteria) { c.ShipTo = "fr" }) }, "champ ship_to"},
	}
	for _, c := range cases {
		err := c.err(t)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("raison sans %q : %v", c.want, err)
		}
	}
}

// Ce que DecodeListing accepte d'une ligne quelconque respecte la règle de texte et pointe vers
// une adresse https : la sortie d'un connecteur ne peut rien faire passer d'autre.
func FuzzDecodeListing(f *testing.F) {
	f.Add([]byte(minimalLine))
	f.Add([]byte(fullLine))
	f.Add([]byte(withTitle(`WD Red \u2764\ufe0f`)))
	f.Add([]byte(withField(`"seller":{"name":"vendeur\u3164"}`)))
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
				t.Fatalf("texte en UTF-8 invalide accepté : %q", v)
			}
			prev := rune(-1)
			for _, r := range v {
				hidden := unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Co, unicode.Cs) ||
					unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) || unicode.Is(unicode.Noncharacter_Code_Point, r)
				lonelySelector := unicode.Is(unicode.Variation_Selector, r) &&
					(r != 0xFE0F || prev < 0 || unicode.In(prev, unicode.M, unicode.Zs))
				if hidden || lonelySelector {
					t.Fatalf("caractère U+%04X accepté dans %q", r, v)
				}
				prev = r
			}
		}
		u, err := url.Parse(l.URL)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" {
			t.Fatalf("url acceptée hors https absolu : %q", l.URL)
		}
		for _, r := range u.Hostname() {
			if r >= utf8.RuneSelf {
				t.Fatalf("hôte non ASCII accepté : %q", l.URL)
			}
		}
	})
}

// Des critères écrits à la main sont lus strictement : une faute de frappe ou un fichier null
// ferait vérifier le connecteur avec d'autres critères que ceux voulus.
func TestDecodeCriteria(t *testing.T) {
	c, err := DecodeCriteria([]byte(`{"query":"ironwolf","limit":2}`))
	if err != nil || c.Query != "ironwolf" || c.Limit != 2 {
		t.Fatalf("critères valides : %+v, %v", c, err)
	}
	cases := []struct{ name, raw, want string }{
		{"null", `null`, "null au lieu d'un objet"},
		{"tableau", `[]`, "tableau au lieu d'un objet"},
		{"clé inconnue", `{"limt":5}`, `clé "limt" inconnue du contrat 1.0 (clés admises : query, capacity_gb_min`},
		{"limite en texte", `{"limit":"5"}`, "champ limit : texte au lieu d'un entier"},
		{"limite hors contrat", `{"limit":5000}`, "champ limit : 5000 hors de 0 à"},
		{"json coupé", `{"limit":`, "JSON incomplet"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DecodeCriteria([]byte(tc.raw)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("erreur %v, attendu %q", err, tc.want)
			}
		})
	}
}
