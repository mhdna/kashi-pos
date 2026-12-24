package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	db "kashi-pos/db/sqlc"
)

const (
	halfStand   = "50% stand"
	tenStand    = "$10 stand"
	springStand = "Spring"
)

// standList is Centro's list: lady pants on a 50% or a $10 rail, a lady outlet
// top that is Winter 50%, Summer 90% or Spring (buy 1 get 2), men's sweaters
// all on buy 1 get 2, socks at 20%.
func standList(priceOfTen int64) syncedDiscountList {
	ask := func(code, option string, sort, discount int64, deal string) syncedDiscountListOptionItem {
		return syncedDiscountListOptionItem{ProductVariantUID: "var-" + code, SaleOption: option, Discount: discount, DealUID: deal, Asks: true, SortOrder: sort}
	}
	list := syncedDiscountList{
		UID: "stands", Name: "Centro stands", IsActive: true,
		Items: []syncedDiscountListItem{
			{ProductVariantUID: "var-SWEATER", DealUID: "deal-b1g2"}, {ProductVariantUID: "var-SOCKS", Discount: 20},
			{ProductVariantUID: "var-TOP", Discount: 50},
		},
		Deals: []syncedDeal{
			{UID: "deal-ten", Name: "$10 each", Kind: dealBundlePrice, BuyQty: 1, BundlePrice: priceOfTen},
			{UID: "deal-b1g2", Name: "Buy 1 get 2 free", Kind: dealBuyGet, BuyQty: 1, GetQty: 2, Percent: 100},
		},
	}
	for _, code := range []string{"PANTS", "CHEAP"} {
		list.Items = append(list.Items, syncedDiscountListItem{ProductVariantUID: "var-" + code, Discount: 50})
		// Sent out of order: the till shows them by sort order.
		list.OptionItems = append(list.OptionItems, ask(code, tenStand, 11, 0, "deal-ten"), ask(code, halfStand, 10, 50, ""))
	}
	list.OptionItems = append(list.OptionItems, ask("TOP", "Winter", 2, 50, ""), ask("TOP", "Summer", 1, 90, ""), ask("TOP", springStand, 3, 0, "deal-b1g2"))
	return list
}

func setUpStandShop(t *testing.T) dealShop {
	t.Helper()
	ctx := context.Background()
	app, store, cashbox, client := setUpTestInvoiceApp(t, "http://localhost:9999")
	var prices []syncedPriceListItem
	for code, price := range map[string]int64{"PANTS": 3000, "CHEAP": 800, "TOP": 2000, "SWEATER": 2500, "SOCKS": 500, "JACKET": 9000} {
		v := syncedProductVariant{UID: "var-" + code, Barcode: "bc-" + code, IsActive: true, Code: code, Name: "Item " + code}
		if code == "TOP" {
			v.SaleOptions = []string{"Winter"} // what the product itself asks
		}
		if err := applySyncedProductVariant(ctx, store.Queries, v); err != nil {
			t.Fatal(err)
		}
		prices = append(prices, syncedPriceListItem{ProductVariantUID: v.UID, Price: price})
	}
	if err := applySyncedPriceList(ctx, store.Queries, syncedPriceList{UID: "prices", Name: "Prices", IsActive: true, Items: prices}); err != nil {
		t.Fatal(err)
	}
	if err := applySyncedDiscountList(ctx, store.Queries, standList(1000)); err != nil {
		t.Fatal(err)
	}
	salesperson, err := store.CreateSalesperson(ctx, "Cashier")
	if err != nil {
		t.Fatal(err)
	}
	return dealShop{app: app, store: store, cashbox: cashbox, client: client, salesperson: salesperson}
}

func on(code, stand string, qty int) salesInvoiceItem {
	return salesInvoiceItem{Barcode: "bc-" + code, Qty: float64(qty), SaleOption: stand}
}

// checkout sells the cart at its quote and answers with what was stored.
func (s dealShop) checkout(t *testing.T, items []salesInvoiceItem) (InvoiceQuote, SalesInvoiceResult, []db.InvoiceProduct) {
	t.Helper()
	itemsJSON := mustJSON(t, items)
	quote, err := s.app.QuoteInvoiceTotal(itemsJSON, s.client.ID)
	if err != nil {
		t.Fatalf("quote %s: %v", itemsJSON, err)
	}
	sale, err := s.app.salesInvoiceTx(SalesInvoiceParams{ItemsJSON: itemsJSON, ClientID: s.client.ID,
		PaymentsJSON: mustJSON(t, []checkoutPayment{{AccountID: s.cashbox.ID, AmountCents: quote.GrandTotalCents}})})
	if err != nil {
		t.Fatalf("checkout %s: %v", itemsJSON, err)
	}
	lines, err := s.store.ListInvoiceProducts(s.app.ctx, sale.InvoiceID)
	if err != nil {
		t.Fatal(err)
	}
	return quote, sale, lines
}

func (s dealShop) choices(t *testing.T, code string) []map[string]any {
	t.Helper()
	pricing, err := loadActivePricing(s.app.ctx, s.store.Queries)
	if err != nil {
		t.Fatal(err)
	}
	product, err := s.store.GetProductByBarcode(s.app.ctx, "bc-"+code)
	if err != nil {
		t.Fatal(err)
	}
	return saleOptionsMap(product, pricing)
}

func choiceNames(choices []map[string]any) string {
	var out []string
	for _, c := range choices {
		out = append(out, fmt.Sprintf("%v %v%% %v", c["name"], c["discount"], c["dealLabel"]))
	}
	return strings.Join(out, "; ")
}

// The till asks what the list asks, in its order, in place of the product's
// own question, and says what each choice gives.
func TestStandChoices(t *testing.T) {
	shop := setUpStandShop(t)
	for code, want := range map[string]string{
		"PANTS":   "50% stand 50% ; $10 stand 0% $10",
		"CHEAP":   "50% stand 50% ; $10 stand 0% $8", // $8 on the shelf: never $10
		"TOP":     "Summer 90% ; Winter 50% ; Spring 0% B1G2",
		"SWEATER": "", "SOCKS": "", "JACKET": "",
	} {
		if got := choiceNames(shop.choices(t, code)); got != want {
			t.Errorf("%s asks %q, want %q", code, got, want)
		}
	}

	// The choices as the scan sends them, for the picker's own test.
	raw, err := json.MarshalIndent(map[string]any{"PANTS": shop.choices(t, "PANTS"), "CHEAP": shop.choices(t, "CHEAP"), "TOP": shop.choices(t, "TOP")}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("frontend", "src", "lib", "testdata", "stand_choices.json"), append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}

	// Central switches the list off (it goes empty): only the product's own
	// question is left.
	if err := applySyncedDiscountList(shop.app.ctx, shop.store.Queries, syncedDiscountList{UID: "stands", Name: "Centro stands", IsActive: true}); err != nil {
		t.Fatal(err)
	}
	if got := choiceNames(shop.choices(t, "TOP")) + choiceNames(shop.choices(t, "PANTS")); got != "Winter 0% " {
		t.Errorf("list off: asks %q", got)
	}
}

// The branch's own list decides whether to ask, not the default one.
func TestStandChoicesFollowTheBranchList(t *testing.T) {
	shop := setUpStandShop(t)
	asks := syncedDiscountList{UID: "default", Name: "Shop default", IsActive: true, IsDefault: true, OptionItems: []syncedDiscountListOptionItem{
		{ProductVariantUID: "var-PANTS", SaleOption: "Other", Discount: 5, Asks: true},
		{ProductVariantUID: "var-SOCKS", SaleOption: "Other", Discount: 5, Asks: true},
		{ProductVariantUID: "var-JACKET", SaleOption: "Other", Discount: 5, Asks: true},
	}}
	if err := applySyncedDiscountList(shop.app.ctx, shop.store.Queries, asks); err != nil {
		t.Fatal(err)
	}
	for code, want := range map[string]string{
		"PANTS": "50% stand 50% ; $10 stand 0% $10", "SOCKS": "", "JACKET": "Other 5% ",
	} {
		if got := choiceNames(shop.choices(t, code)); got != want {
			t.Errorf("%s asks %q, want %q", code, got, want)
		}
	}
}

// The reported case: the same pants off the 50% rail are $15, off the $10
// rail $10, and the invoice, the receipt and central say which.
func TestCheckoutFromStands(t *testing.T) {
	shop := setUpStandShop(t)
	quote, sale, lines := shop.checkout(t, []salesInvoiceItem{on("PANTS", halfStand, 1), on("PANTS", tenStand, 2), on("CHEAP", tenStand, 1)})
	if quote.GrandTotalCents != 1500+2000+800 || sale.GrandTotal != quote.GrandTotalCents {
		t.Fatalf("total %d, sold at %d; want 4300", quote.GrandTotalCents, sale.GrandTotal)
	}
	stored := map[string]int64{}
	for _, l := range lines {
		stored[l.SaleOption] += l.LineTotal
	}
	if len(stored) != 2 || stored[halfStand] != 1500 || stored[tenStand] != 2800 {
		t.Fatalf("stored lines %+v", stored)
	}
	var names []string
	for _, item := range sale.Items {
		names = append(names, item.Name)
	}
	if !slices.Contains(names, "Item PANTS ($10 stand)") || !slices.Contains(names, "Item PANTS (50% stand)") {
		t.Fatalf("receipt names %q", names)
	}
	entries, err := shop.store.ListDueSyncOutboxEntries(shop.app.ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	var payload branchInvoicePayload
	if err := json.Unmarshal([]byte(entries[0].PayloadJson), &payload); err != nil {
		t.Fatal(err)
	}
	sent := map[string]int64{}
	for _, item := range payload.Items {
		sent[item.SaleOption] += item.LineTotal
	}
	if len(sent) != 2 || sent[halfStand] != 1500 || sent[tenStand] != 2800 {
		t.Fatalf("sent to central: %+v", sent)
	}
}

// Buy 1 get 2: three sweaters cost the dearest one, a fourth is paid. A
// Spring top is on the same deal, so it counts with them.
func TestBuy1Get2(t *testing.T) {
	shop := setUpStandShop(t)
	for _, tc := range []struct {
		items []salesInvoiceItem
		want  int64
	}{
		{[]salesInvoiceItem{on("SWEATER", "", 2)}, 5000},
		{[]salesInvoiceItem{on("SWEATER", "", 3)}, 2500},
		{[]salesInvoiceItem{on("SWEATER", "", 4)}, 5000},
		{[]salesInvoiceItem{on("SWEATER", "", 1), on("TOP", springStand, 2)}, 2500},
		{[]salesInvoiceItem{on("SWEATER", "", 2), on("TOP", "Winter", 1)}, 5000 + 1000},
	} {
		if quote, _, _ := shop.checkout(t, tc.items); quote.GrandTotalCents != tc.want {
			t.Errorf("%+v: %d, want %d", tc.items, quote.GrandTotalCents, tc.want)
		}
	}
}

// An unknown item isn't on "buy 1 get 2 sweaters" just because that is the
// only deal: it starts off it, and the salesperson can put it on.
func TestUnknownItemStaysOffAStandsDeal(t *testing.T) {
	shop := setUpStandShop(t)
	if _, err := shop.app.GetUnknownProduct(); err != nil {
		t.Fatal(err)
	}
	quote := quoteItems(t, shop.app, unknownLine("u1", 3000, ""))
	if lines := unknownQuoteLines(quote); quote.GrandTotalCents != 3000 || lines[0].UnknownDeal != unknownDealNone {
		t.Fatalf("untouched unknown item: %d, %+v", quote.GrandTotalCents, lines)
	}
	if quote := quoteItems(t, shop.app, unknownLine("u1", 3000, unknownDeal20)); quote.GrandTotalCents != 2400 {
		t.Fatalf("put on the deal by hand: %d, want 2400", quote.GrandTotalCents)
	}
}

// An exchanged-in item costs what its stand says, as in a sale.
func TestExchangeForAStandItem(t *testing.T) {
	shop := setUpStandShop(t)
	_, sale, _ := shop.checkout(t, []salesInvoiceItem{on("PANTS", tenStand, 1), on("SOCKS", "", 1)})
	price, none := int64(3000), int64(0)
	back := exchangeLine{Code: "PANTS", Barcode: "bc-PANTS", Qty: -1, UnitPriceCents: &price, UnitDiscount: &none}
	for _, tc := range []struct {
		code, stand string
		qty, pays   int64
	}{
		{"PANTS", tenStand, 1, 0}, // the same again: nothing to pay
		{"PANTS", tenStand, 2, 1000},
		{"PANTS", halfStand, 1, 500},
		{"CHEAP", tenStand, 2, 600},
		{"JACKET", "", 1, 8000},
	} {
		lines := []exchangeLine{back, {Code: tc.code, Barcode: "bc-" + tc.code, Qty: tc.qty, SaleOption: tc.stand}}
		q := quoteExchangeLines(t, shop, sale.InvoiceID, lines)
		if q.GrandTotalCents != tc.pays || q.ReturnedTotalCents != 1000 {
			t.Errorf("%s from %q x%d: pays %d for %d back, want %d for 1000", tc.code, tc.stand, tc.qty, q.GrandTotalCents, q.ReturnedTotalCents, tc.pays)
		}
	}
	lines := []exchangeLine{back, {Code: "PANTS", Barcode: "bc-PANTS", Qty: 2, SaleOption: tenStand}}
	checkoutQuoted(t, shop, sale.InvoiceID, lines, quoteExchangeLines(t, shop, sale.InvoiceID, lines))
}

// Any cart of stand items the screen can build quotes, checks out and stores
// the same money, and any of it can be exchanged for any other.
func TestAnyStandCartAddsUp(t *testing.T) {
	rng := rand.New(rand.NewSource(20261224))
	stands := map[string][]string{"PANTS": {halfStand, tenStand}, "CHEAP": {halfStand, tenStand}, "TOP": {"Summer", "Winter", springStand}, "SWEATER": {""}, "SOCKS": {""}, "JACKET": {""}}
	codes := []string{"PANTS", "CHEAP", "TOP", "SWEATER", "SOCKS", "JACKET"}
	each := map[string]int64{"PANTS" + halfStand: 1500, "PANTS" + tenStand: 1000, "CHEAP" + halfStand: 400, "CHEAP" + tenStand: 800, "TOPSummer": 200, "TOPWinter": 1000, "SOCKS": 400, "JACKET": 9000}
	b1g2 := map[string]int64{"TOP" + springStand: 2000, "SWEATER": 2500}
	shelf := map[string]int64{"PANTS": 3000, "CHEAP": 800, "TOP": 2000, "SWEATER": 2500, "SOCKS": 500, "JACKET": 9000}
	percent := map[string]int64{"PANTS" + halfStand: 50, "CHEAP" + halfStand: 50, "TOPSummer": 90, "TOPWinter": 50, "SOCKS": 20}
	shop := setUpStandShop(t)
	customPricesOn(t, shop)
	for trial := range 250 {
		var items []salesInvoiceItem
		var want int64
		var pool []int64
		seen := map[string]bool{}
		for range 1 + rng.Intn(6) {
			code := codes[rng.Intn(len(codes))]
			stand := stands[code][rng.Intn(len(stands[code]))]
			if seen[code+stand] {
				continue // the screen adds to the line it has
			}
			seen[code+stand] = true
			qty := 1 + rng.Intn(3)
			item := on(code, stand, qty)
			if trial%2 == 0 { // as the screen sends it with custom prices on
				item = screenLine(item, shelf[code], nil)
				for i := range item.UnitDiscounts {
					item.UnitDiscounts[i] = percent[code+stand]
				}
			}
			items = append(items, item)
			for range qty {
				if price, ok := b1g2[code+stand]; ok {
					pool = append(pool, price)
				} else {
					want += each[code+stand]
				}
			}
		}
		slices.Sort(pool)
		for _, price := range pool[len(pool)/3*2:] {
			want += price
		}
		quote, sale, lines := shop.checkout(t, items)
		var quoted, stored int64
		for _, l := range quote.Lines {
			quoted += l.LineTotalCents
		}
		for _, l := range lines {
			stored += l.LineTotal
			if l.LineTotal != l.UnitPrice*l.Quantity*(100-l.Discount)/100-l.DealDiscount {
				t.Fatalf("trial %d: line doesn't add up: %+v", trial, l)
			}
		}
		if quote.GrandTotalCents != want || quoted != want || stored != want || sale.GrandTotal != want {
			t.Fatalf("trial %d %+v: quote %d, its lines %d, stored %d, sold %d, want %d", trial, items, quote.GrandTotalCents, quoted, stored, sale.GrandTotal, want)
		}

		// Give one unit back and take enough of something else to cover it.
		sold := lines[rng.Intn(len(lines))]
		product, err := shop.store.GetProductByID(shop.app.ctx, sold.ProductID)
		if err != nil {
			t.Fatal(err)
		}
		code := codes[rng.Intn(4)]
		stand := stands[code][rng.Intn(len(stands[code]))]
		swap := []exchangeLine{
			{Code: product.Code, Barcode: product.Barcode, Qty: -1, UnitPriceCents: &sold.UnitPrice, UnitDiscount: &sold.Discount},
			{Code: code, Barcode: "bc-" + code, Qty: int64(1 + rng.Intn(3)), SaleOption: stand},
			{Code: "JACKET", Barcode: "bc-JACKET", Qty: 1},
		}
		unit, ok := each[code+stand]
		if !ok {
			unit = b1g2[code+stand] // a replacement makes no set of its own
		}
		q := quoteExchangeLines(t, shop, sale.InvoiceID, swap)
		if q.ReplacementTotalCents != unit*swap[1].Qty+9000 {
			t.Fatalf("trial %d: %s from %q x%d comes in at %d, want %d each", trial, code, stand, swap[1].Qty, q.ReplacementTotalCents-9000, unit)
		}
		checkoutQuoted(t, shop, sale.InvoiceID, swap, q)
	}
}

// screenLine is the line as the screen sends it where custom prices and
// discounts are on (every branch today): each unit's price and discount go
// along, typed or not.
func screenLine(item salesInvoiceItem, shelf int64, typed map[int]int64) salesInvoiceItem {
	item.CustomPriceCents = &shelf
	for i := range int(item.Qty) {
		price := shelf
		if p, ok := typed[i]; ok {
			price = p
		}
		item.UnitPricesCents = append(item.UnitPricesCents, price)
		item.UnitDiscounts = append(item.UnitDiscounts, 0)
	}
	return item
}

func customPricesOn(t *testing.T, shop dealShop) {
	t.Helper()
	for _, flag := range []string{customItemPricesFlag, customItemDiscountsFlag, perUnitItemPricesFlag} {
		if err := shop.store.SetFeatureFlag(shop.app.ctx, db.SetFeatureFlagParams{Key: flag, Enabled: 1}); err != nil {
			t.Fatal(err)
		}
	}
}

// With custom prices on, an untouched line is still at its stand's price or in
// its deal; only what the cashier typed leaves it.
func TestStandsWithCustomPricesOn(t *testing.T) {
	shop := setUpStandShop(t)
	customPricesOn(t, shop)
	for _, tc := range []struct {
		name string
		item salesInvoiceItem
		want int64
	}{
		{"untouched", screenLine(on("PANTS", tenStand, 2), 3000, nil), 2000},
		{"cheaper on the shelf", screenLine(on("CHEAP", tenStand, 2), 800, nil), 1600},
		{"one retyped at $7", screenLine(on("PANTS", tenStand, 3), 3000, map[int]int64{1: 700}), 2700},
		{"all retyped at $7", screenLine(on("PANTS", tenStand, 2), 3000, map[int]int64{0: 700, 1: 700}), 1400},
		{"buy 1 get 2 untouched", screenLine(on("SWEATER", "", 3), 2500, nil), 2500},
		{"buy 1 get 2, one retyped", screenLine(on("SWEATER", "", 3), 2500, map[int]int64{0: 2000}), 7000},
	} {
		if quote, _, _ := shop.checkout(t, []salesInvoiceItem{tc.item}); quote.GrandTotalCents != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, quote.GrandTotalCents, tc.want)
		}
	}

	// A typed discount is off the shelf price, in place of the stand's; the
	// other pair keeps the stand's price.
	item := screenLine(on("PANTS", tenStand, 2), 3000, nil)
	item.UnitDiscounts[0] = 80
	if quote := quoteItems(t, shop.app, item); quote.GrandTotalCents != 600+1000 {
		t.Errorf("one at 80%%: %d, want 1600", quote.GrandTotalCents)
	}

	// The same in an exchange.
	_, sale, _ := shop.checkout(t, []salesInvoiceItem{on("PANTS", tenStand, 1)})
	price, none := int64(3000), int64(0)
	for typed, want := range map[int64]int64{3000: 2000, 700: 1700} {
		lines := []exchangeLine{
			{Code: "PANTS", Barcode: "bc-PANTS", Qty: -1, UnitPriceCents: &price, UnitDiscount: &none},
			{Code: "PANTS", Barcode: "bc-PANTS", Qty: 2, SaleOption: tenStand, CustomPriceCents: &price, UnitPricesCents: []int64{typed, 3000}, UnitDiscounts: []int64{0, 0}},
		}
		if q := quoteExchangeLines(t, shop, sale.InvoiceID, lines); q.ReplacementTotalCents != want {
			t.Errorf("exchange, one at %d: replacements %d, want %d", typed, q.ReplacementTotalCents, want)
		}
	}
}

// One barcode from two stands is two replacements, each at its stand's price.
func TestExchangeKeepsTwoStandsApart(t *testing.T) {
	shop := setUpStandShop(t)
	_, sale, _ := shop.checkout(t, []salesInvoiceItem{on("SOCKS", "", 1)})
	lines := []exchangeLine{
		{Code: "SOCKS", Barcode: "bc-SOCKS", Qty: -1},
		{Code: "PANTS", Barcode: "bc-PANTS", Qty: 1, SaleOption: halfStand},
		{Code: "PANTS", Barcode: "bc-PANTS", Qty: 1, SaleOption: tenStand},
	}
	q := quoteExchangeLines(t, shop, sale.InvoiceID, lines)
	if q.ReplacementTotalCents != 2500 || q.Lines[1].LineTotalCents != 1500 || q.Lines[2].LineTotalCents != 1000 {
		t.Fatalf("replacements %d, lines %+v; want $15 and $10", q.ReplacementTotalCents, q.Lines)
	}
	checkoutQuoted(t, shop, sale.InvoiceID, lines, q)
}

// A price central changes reaches the option rows it is on, and re-sending
// the same list writes nothing.
func TestStandListResync(t *testing.T) {
	shop := setUpStandShop(t)
	version := func() int64 {
		v, err := shop.store.GetPricingVersion(shop.app.ctx)
		if err != nil {
			t.Fatal(err)
		}
		return v.Version
	}
	if err := applySyncedDiscountList(shop.app.ctx, shop.store.Queries, standList(1200)); err != nil {
		t.Fatal(err)
	}
	if quote := quoteItems(t, shop.app, on("PANTS", tenStand, 1)); quote.GrandTotalCents != 1200 {
		t.Fatalf("the $10 rail is now $12: %d", quote.GrandTotalCents)
	}
	// The $10 rail moves to another deal, nothing else about it changing.
	moved := standList(1200)
	moved.Deals = append(moved.Deals, syncedDeal{UID: "deal-seven", Name: "$7 each", Kind: dealBundlePrice, BuyQty: 1, BundlePrice: 700})
	for i := range moved.OptionItems {
		if o := &moved.OptionItems[i]; o.DealUID == "deal-ten" {
			o.DealUID = "deal-seven"
		}
	}
	if err := applySyncedDiscountList(shop.app.ctx, shop.store.Queries, moved); err != nil {
		t.Fatal(err)
	}
	if quote := quoteItems(t, shop.app, on("PANTS", tenStand, 1)); quote.GrandTotalCents != 700 {
		t.Fatalf("the rail is now $7: %d", quote.GrandTotalCents)
	}
	// The $10 rail becomes a 40% one, last on the screen and not asked.
	list := standList(1200)
	for i := range list.OptionItems {
		if o := &list.OptionItems[i]; o.SaleOption == tenStand {
			o.DealUID, o.Discount, o.SortOrder = "", 40, 1
		}
	}
	if err := applySyncedDiscountList(shop.app.ctx, shop.store.Queries, list); err != nil {
		t.Fatal(err)
	}
	if got := choiceNames(shop.choices(t, "PANTS")); got != "$10 stand 40% ; 50% stand 50% " {
		t.Fatalf("asks %q", got)
	}
	before, err := shop.store.ListActiveDiscountListOptionItems(shop.app.ctx)
	if err != nil {
		t.Fatal(err)
	}
	v := version()
	if err := applySyncedDiscountList(shop.app.ctx, shop.store.Queries, list); err != nil {
		t.Fatal(err)
	}
	after, err := shop.store.ListActiveDiscountListOptionItems(shop.app.ctx)
	if err != nil || !slices.Equal(before, after) {
		t.Fatalf("rows changed on a re-send: %v", err)
	}
	t.Logf("pricing version %d -> %d", v, version())
}

func TestFixedPriceLabel(t *testing.T) {
	ten := dealTerms{Kind: dealBundlePrice, BuyQty: 1, BundlePrice: 1000}
	for shelf, want := range map[int64]string{3000: "$10", 1000: "$10", 800: "$8", 750: "$7.50", 0: "$10"} {
		if got := ten.labelAt(shelf); got != want {
			t.Errorf("shelf %d: %q, want %q", shelf, got, want)
		}
	}
	if got := (dealTerms{Kind: dealBundlePrice, BuyQty: 3, BundlePrice: 5000}).labelAt(100); got != "3 for $50" {
		t.Errorf("a bundle keeps its label: %q", got)
	}
}
