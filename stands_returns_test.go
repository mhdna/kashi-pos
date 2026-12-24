package main

import (
	"encoding/json"
	"maps"
	"math/rand"
	"testing"
	"time"
)

// twinStands puts pants on two stands that charge the same, and one that
// takes nothing off: sold lines that differ only by their stand, and lines
// that share a shelf price and percent but not what was paid.
func twinStands(t *testing.T, shop dealShop) {
	t.Helper()
	list := standList(1000)
	ask := func(option string, sort, discount int64) syncedDiscountListOptionItem {
		return syncedDiscountListOptionItem{ProductVariantUID: "var-PANTS", SaleOption: option, Discount: discount, Asks: true, SortOrder: sort}
	}
	list.OptionItems = append(list.OptionItems, ask("Table", 12, 50), ask("Window", 13, 0))
	if err := applySyncedDiscountList(shop.app.ctx, shop.store.Queries, list); err != nil {
		t.Fatal(err)
	}
}

func backFrom(code, stand string, price, discount, qty int64) exchangeLine {
	return exchangeLine{Code: code, Barcode: "bc-" + code, Qty: -qty, UnitPriceCents: &price, UnitDiscount: &discount, SaleOption: stand}
}

var jacketOut = exchangeLine{Code: "JACKET", Barcode: "bc-JACKET", Qty: 1}

// The $10 pair comes back at $10 though the same pants were also sold at the
// full $30: the same shelf price and percent, told apart by the stand.
func TestReturnCreditsTheStandItCameFrom(t *testing.T) {
	shop := setUpStandShop(t)
	twinStands(t, shop)
	for _, first := range []string{"Window", tenStand} {
		second := map[string]string{"Window": tenStand, tenStand: "Window"}[first]
		_, sale, _ := shop.checkout(t, []salesInvoiceItem{on("PANTS", first, 1), on("PANTS", second, 1)})
		for _, stand := range []string{tenStand, "Window"} {
			want := map[string]int64{"Window": 3000, tenStand: 1000}[stand]
			lines := []exchangeLine{backFrom("PANTS", stand, 3000, 0, 1), jacketOut}
			q := quoteExchangeLines(t, shop, sale.InvoiceID, lines)
			if q.ReturnedTotalCents != want {
				t.Errorf("sold %s first, returning %s credits %d, want %d", first, stand, q.ReturnedTotalCents, want)
			}
			checkoutQuoted(t, shop, sale.InvoiceID, lines, q)
		}
		if _, err := shop.app.GetExchangeInvoiceByID(sale.InvoiceID); err == nil {
			t.Error("everything was returned, yet the sale still offers items")
		}
	}
}

// Two stands that charge the same: returning one unit leaves the other to
// return, whichever is named, and a till too old to name one still can.
func TestReturnTwinLinesOneAtATime(t *testing.T) {
	for _, order := range [][]string{{halfStand, "Table"}, {"Table", halfStand}, {"Table", "Table"}, {"", ""}} {
		shop := setUpStandShop(t)
		twinStands(t, shop)
		_, sale, _ := shop.checkout(t, []salesInvoiceItem{on("PANTS", halfStand, 1), on("PANTS", "Table", 1)})
		for i, stand := range order {
			loaded, err := shop.app.GetExchangeInvoiceByID(sale.InvoiceID)
			if err != nil {
				t.Fatalf("%q, return %d: %v", order, i+1, err)
			}
			var left int64
			for _, item := range loaded["items"].([]map[string]any) {
				left += item["available"].(int64)
			}
			if left != int64(2-i) {
				t.Fatalf("%q, before return %d: %d left, want %d", order, i+1, left, 2-i)
			}
			lines := []exchangeLine{backFrom("PANTS", stand, 3000, 50, 1), jacketOut}
			q := quoteExchangeLines(t, shop, sale.InvoiceID, lines)
			if q.ReturnedTotalCents != 1500 {
				t.Fatalf("%q, return %d credits %d, want 1500", order, i+1, q.ReturnedTotalCents)
			}
			checkoutQuoted(t, shop, sale.InvoiceID, lines, q)
		}
		itemsJSON := mustJSON(t, []exchangeLine{backFrom("PANTS", "", 3000, 50, 1), jacketOut})
		if _, err := shop.app.QuoteExchangeTotal(itemsJSON, sale.InvoiceID); err == nil {
			t.Fatalf("%q: a third unit came back of two sold", order)
		}
	}
}

// Whatever was sold, from whatever stands, comes back unit by unit in any
// order at exactly what was paid for it, and never more of it than was sold.
func TestAnyStandSaleReturnsWhatWasPaid(t *testing.T) {
	rng := rand.New(rand.NewSource(20261225))
	shop := setUpStandShop(t)
	twinStands(t, shop)
	paid := map[string]int64{halfStand: 1500, "Table": 1500, tenStand: 1000, "Window": 3000}
	percent := map[string]int64{halfStand: 50, "Table": 50}
	stands := []string{halfStand, "Table", tenStand, "Window"}
	for trial := range 60 {
		var items []salesInvoiceItem
		var units []string
		rng.Shuffle(len(stands), func(i, j int) { stands[i], stands[j] = stands[j], stands[i] })
		for _, stand := range stands[:1+rng.Intn(4)] {
			qty := 1 + rng.Intn(3)
			items = append(items, on("PANTS", stand, qty))
			for range qty {
				units = append(units, stand)
			}
		}
		quote, sale, _ := shop.checkout(t, items)
		rng.Shuffle(len(units), func(i, j int) { units[i], units[j] = units[j], units[i] })
		var credited int64
		for _, stand := range units {
			lines := []exchangeLine{backFrom("PANTS", stand, 3000, percent[stand], 1), jacketOut}
			q := quoteExchangeLines(t, shop, sale.InvoiceID, lines)
			if q.ReturnedTotalCents != paid[stand] {
				t.Fatalf("trial %d %v: %s credits %d, want %d", trial, units, stand, q.ReturnedTotalCents, paid[stand])
			}
			checkoutQuoted(t, shop, sale.InvoiceID, lines, q)
			credited += q.ReturnedTotalCents
		}
		if credited != quote.GrandTotalCents {
			t.Fatalf("trial %d: %d came back of %d paid", trial, credited, quote.GrandTotalCents)
		}
	}
}

// Central returns the line its admin picked, not the first at that price.
func TestRemoteReturnPicksTheStand(t *testing.T) {
	half, none := int64(50), int64(0)
	price := int64(3000)
	for _, tc := range []struct {
		name string
		item remoteReturnInvoiceItemPayload
		want int64
	}{
		{"the $10 stand", remoteReturnInvoiceItemPayload{UnitPrice: &price, Discount: &none, SaleOption: tenStand}, 1000},
		{"full price", remoteReturnInvoiceItemPayload{UnitPrice: &price, Discount: &none, SaleOption: "Window"}, 3000},
		{"the 50% stand, by its percent", remoteReturnInvoiceItemPayload{UnitPrice: &price, Discount: &half}, 1500},
		{"an older central names no stand", remoteReturnInvoiceItemPayload{UnitPrice: &price}, 1500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shop := setUpStandShop(t)
			twinStands(t, shop)
			_, sale, _ := shop.checkout(t, []salesInvoiceItem{on("PANTS", halfStand, 1), on("PANTS", tenStand, 1), on("PANTS", "Window", 1)})
			product, err := shop.store.GetProductByBarcode(shop.app.ctx, "bc-PANTS")
			if err != nil {
				t.Fatal(err)
			}
			ref, err := shop.store.GetInvoiceClientRef(shop.app.ctx, sale.InvoiceID)
			if err != nil {
				t.Fatal(err)
			}
			tc.item.BranchProductID, tc.item.Quantity = product.ID, 1
			payload := mustJSON(t, remoteReturnInvoiceCommandPayload{ClientRef: ref, Items: []remoteReturnInvoiceItemPayload{tc.item}})
			if err := shop.app.executeRemoteReturnInvoiceCommand(shop.app.ctx, json.RawMessage(payload)); err != nil {
				t.Fatal(err)
			}
			var refunded int64
			if err := shop.app.conn.QueryRow(`SELECT -sum(line_total) FROM invoice_products WHERE quantity < 0`).Scan(&refunded); err != nil {
				t.Fatal(err)
			}
			if refunded != tc.want {
				t.Fatalf("refunded %d, want %d", refunded, tc.want)
			}
		})
	}
}

// The details screen and a reprint name the stand, as the first receipt did.
func TestReprintNamesTheStand(t *testing.T) {
	shop := setUpStandShop(t)
	_, sale, _ := shop.checkout(t, []salesInvoiceItem{on("PANTS", tenStand, 1)})
	details, err := shop.app.GetInvoiceDetails(sale.InvoiceID)
	if err != nil {
		t.Fatal(err)
	}
	if item := details["items"].([]map[string]any)[0]; item["saleOption"] != tenStand || item["name"] != "Item PANTS" {
		t.Fatalf("details item: %v sold as %v", item["name"], item["saleOption"])
	}
	if got := receiptItemsFromDetails(details)[0].Name; got != sale.Items[0].Name || got != "Item PANTS ($10 stand)" {
		t.Fatalf("reprint says %q, the receipt said %q", got, sale.Items[0].Name)
	}
}

// Central can price one of two lines of a barcode; an older central, which
// names no stand, still prices both.
func TestLiveCartOverrideNamesTheStand(t *testing.T) {
	shop := setUpStandShop(t)
	if err := shop.app.ReportLiveCart(`{"saleRef":"sale-1","mode":"sale","lines":[]}`); err != nil {
		t.Fatal(err)
	}
	cart := []salesInvoiceItem{on("PANTS", halfStand, 1), on("PANTS", tenStand, 1)}
	for _, tc := range []struct {
		lines []liveCartLineOverride
		want  int64
	}{
		{nil, 2500},
		{[]liveCartLineOverride{{Barcode: "bc-PANTS", SaleOption: tenStand, PriceCents: cents(700)}}, 1500 + 700},
		{[]liveCartLineOverride{{Barcode: "bc-PANTS", SaleOption: halfStand, PriceCents: cents(900), Discount: cents(0)}}, 900 + 1000},
		{[]liveCartLineOverride{{Barcode: "bc-PANTS", SaleOption: tenStand, NoDeal: true}}, 1500 + 3000},
		{[]liveCartLineOverride{{Barcode: "bc-PANTS", SaleOption: tenStand, PriceCents: cents(700)}, {Barcode: "bc-PANTS", SaleOption: halfStand, PriceCents: cents(900), Discount: cents(0)}}, 1600},
		{[]liveCartLineOverride{{Barcode: "bc-PANTS", PriceCents: cents(700), Discount: cents(0)}}, 1400},
	} {
		setOverrides(t, shop.app, liveCartOverrides{Lines: tc.lines})
		if got := quoteItems(t, shop.app, cart...).GrandTotalCents; got != tc.want {
			t.Errorf("%+v: %d, want %d", tc.lines, got, tc.want)
		}
	}
}

// A sale pulled back from central onto a fresh till is returned at what was
// paid, not at the shelf price: its deal, stand and invoice discount come too.
func TestImportedSaleReturnsWhatWasPaid(t *testing.T) {
	shop := setUpStandShop(t)
	imp := &branchHistoryImporter{app: shop.app, shiftIDByBranch: map[int64]int64{}, salespersonByName: map[string]int64{}, cashboxByName: map[string]int64{}, invoiceIDByRef: map[string]int64{}}
	item := func(code, deal, stand string, qty, price, discount, dealOff, invoiceOff int64) syncBranchInvoiceHistoryItem {
		return syncBranchInvoiceHistoryItem{
			Barcode: "bc-" + code, ProductUID: "var-" + code, UnitPrice: price, Discount: discount, Quantity: qty,
			LineTotal: price*qty*(100-discount)/100 - dealOff - invoiceOff,
			Deal:      deal, DealDiscount: dealOff, InvoiceDiscount: invoiceOff, SaleOption: stand,
		}
	}
	row := syncBranchInvoiceHistoryRow{
		ClientRef: "old-1", Kind: "sale", BranchInvoiceCode: "SA/CT/2026/00901", OccurredAt: time.Now(),
		Items: []syncBranchInvoiceHistoryItem{
			item("PANTS", "$10 each", tenStand, 2, 3000, 0, 4000, 0),
			item("TOP", "A deal this till lost", springStand, 1, 2000, 0, 2000, 0),
			item("SOCKS", "", "", 1, 500, 20, 0, 40),
		},
	}
	for _, it := range row.Items {
		row.GrandTotal += it.LineTotal
	}
	if _, err := imp.importOneInvoice(shop.app.ctx, row); err != nil {
		t.Fatal(err)
	}
	sale, err := shop.store.GetSalesInvoiceByCode(shop.app.ctx, row.BranchInvoiceCode)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		back exchangeLine
		want int64
	}{
		{backFrom("PANTS", tenStand, 3000, 0, 1), 1000},
		{backFrom("PANTS", "", 3000, 0, 1), 1000},
		// Free then: worth nothing back, but it swaps up to its price.
		{backFrom("TOP", "", 2000, 0, 1), 2000},
		{backFrom("SOCKS", "", 500, 20, 1), 360},
	} {
		lines := []exchangeLine{tc.back, jacketOut}
		q := quoteExchangeLines(t, shop, sale.ID, lines)
		if q.ReturnedTotalCents != tc.want {
			t.Errorf("%s: credits %d, want %d", tc.back.Code, q.ReturnedTotalCents, tc.want)
		}
		checkoutQuoted(t, shop, sale.ID, lines, q)
	}
	lines, err := shop.store.ListInvoiceProducts(shop.app.ctx, sale.ID)
	if err != nil {
		t.Fatal(err)
	}
	uids := map[int64]string{}
	for _, l := range lines {
		uids[l.UnitPrice] = l.DealUid
	}
	if want := map[int64]string{3000: "deal-ten", 2000: importedDealUID, 500: ""}; !maps.Equal(uids, want) {
		t.Fatalf("deals by price %v, want %v", uids, want)
	}
}

// A quantity no shop sells must not take the till's memory with it.
func TestListedPricesOfAHugeQuantity(t *testing.T) {
	ten := dealTerms{Kind: dealBundlePrice, BuyQty: 1, BundlePrice: 1000}
	if c, p, d := ten.dropListedPrices(3000, 0, 1<<62, cents(3000), nil, nil); c != nil || p != nil || d != nil {
		t.Fatal("the list's own price stayed as a typed one")
	}
	if c, _, _ := ten.dropListedPrices(3000, 0, 1<<62, cents(700), nil, nil); c == nil || *c != 700 {
		t.Fatal("the typed price was dropped")
	}
}
