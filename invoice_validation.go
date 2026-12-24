package main

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	db "kashi-pos/db/sqlc"
	"kashi-pos/internal/money"
	"kashi-pos/internal/receipt"
)

type pricedInvoiceProduct struct {
	product       db.Product
	qty           int64
	unitPrice     int64
	discount      int64
	lineTotal     int64
	salespersonID int64
	note          string
	// The name given to an unknown item line (see salesInvoiceItem.Name); ''
	// for any other line.
	itemName       string
	priceListID    int64
	discountListID int64
	saleOption     string
	// The option as the cart sent it, kept even when it no longer counts,
	// so the quote's line matches the cart's (invoice_quote.go).
	cartSaleOption string
	// The deal the line is on, and what it took off the whole line (cents);
	// lineTotal already has it off. See deals.go.
	dealUID      string
	dealName     string
	dealLabel    string
	dealDiscount int64
	// What the line's units get outside a set, in place of the deal's
	// fallback (central's 000216); unset for the deal's own.
	dealFallback sql.NullInt64
	// In an exchange, the replacement (exchangeRequest.replacements) this
	// line was priced from; a line can be split into several.
	exchangeRequest int
	// What the line gave up by having its discount (NoDiscount) or its deal
	// (NoDeal) turned off: the percent, or the deal's short label.
	offDiscount  int64
	offDealLabel string
	// The biggest percent the line went without for an invoice discount
	// that replaces item discounts (dropDiscount).
	replacedDiscount int64
	// The cart's line ref, and for an unknown item line the deal choice in
	// force ("" when the till has no deal to offer it); see LineQuote.
	lineRef     string
	unknownDeal string
	// The deal it would join, for the picker; see unknownDealOffer.
	unknownDealLabel string
	unknownDealName  string
	// The line's share of the sale's invoice discount (invoice_discounts.go);
	// lineTotal already has it off.
	invoiceDiscount int64
}

type unitPricing struct {
	price    int64
	discount int64
}

// salesInventoryID picks the inventory to stamp on invoices.inventory_id.
//
// Nothing about a sale depends on this beyond the FK: stock is neither
// checked nor decremented at checkout (see the disabled block in
// salesInvoiceTx) and validateAndPriceItems ignores the id entirely. So an
// unset setting, an unknown id, or an empty inventory must never stop a
// cashier from selling - the worst case is an invoice labelled with the
// wrong inventory, which the separate stock-reconciliation workflow can
// correct. Only a database with no inventories at all is unrecoverable
// here, because the FK has nothing to point at.
//
// If stock deduction is ever re-enabled in salesInvoiceTx, revisit this:
// silently guessing an inventory is fine for a label, but not for deciding
// which shelf to take units off.
func (a *App) salesInventoryID(configuredID int64) (int64, error) {
	inventories, err := a.store.ListInventories(a.ctx)
	if err != nil {
		return 0, fmt.Errorf("list inventories: %w", err)
	}
	if len(inventories) == 0 {
		return 0, fmt.Errorf("no inventory exists to record the sale against")
	}
	// Configured and real - the normal path.
	for _, inventory := range inventories {
		if inventory.ID == configuredID {
			return inventory.ID, nil
		}
	}
	if len(inventories) == 1 {
		return inventories[0].ID, nil
	}
	// Unset, or pointing at an inventory that no longer exists. Prefer the
	// one this branch has actually been selling from; a second inventory can
	// appear at any time as a side effect of a stock import (admin_server.go
	// does INSERT INTO inventories ... ON CONFLICT DO NOTHING).
	lastUsed, err := a.store.GetLastInvoiceInventoryID(a.ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("last sales inventory: %w", err)
	}
	if err == nil {
		for _, inventory := range inventories {
			if inventory.ID == lastUsed {
				return inventory.ID, nil
			}
		}
	}
	// No history to learn from. ListInventories is ordered by id, so this is
	// the oldest - the "Default" seeded at first run.
	return inventories[0].ID, nil
}

func (a *App) resolveClientID(id int64) (int64, error) {
	if id > 0 {
		if _, err := a.store.GetClientByID(a.ctx, id); err != nil {
			return 0, fmt.Errorf("client: %w", err)
		}
		return id, nil
	}
	walkIn, err := a.store.GetClientByPhone(a.ctx, "00000000")
	if err != nil {
		return 0, fmt.Errorf("walk-in client is not configured")
	}
	return walkIn.ID, nil
}

func (a *App) validateAndPriceItems(q *db.Queries, inventoryID int64, items []salesInvoiceItem, roundingMode string, customPricingEnabled bool, listPricing activePricing, perUnitPricingEnabled ...bool) ([]pricedInvoiceProduct, int64, int64, []receipt.InvoiceItem, error) {
	products := make([]pricedInvoiceProduct, 0, len(items))
	var subtotal int64
	discountToggleChecked, dealToggleChecked := false, false
	// What central set on the sale on screen (live_cart.go); empty otherwise.
	liveOverrides := a.liveCart.activeOverrides()
	for _, item := range items {
		// Every unknown item shares one barcode, so central names one by its
		// line ref instead.
		var lineOverride liveCartLineOverride
		overridden := false
		if strings.TrimSpace(item.Barcode) != a.unknownBarcode() {
			lineOverride, overridden = applyLiveCartOverride(liveOverrides, &item)
		} else {
			lineOverride, overridden = applyUnknownLiveCartOverride(liveOverrides, &item)
		}
		if item.NoDiscount && !discountToggleChecked {
			if !a.flagEnabled(a.ctx, discountToggleFlag) {
				return nil, 0, 0, nil, fmt.Errorf("turning a discount off is disabled")
			}
			discountToggleChecked = true
		}
		if item.NoDeal && !dealToggleChecked {
			if !a.flagEnabled(a.ctx, dealToggleFlag) {
				return nil, 0, 0, nil, fmt.Errorf("turning a deal off is disabled")
			}
			dealToggleChecked = true
		}
		if item.SalespersonID > 0 {
			if _, err := q.GetSalespersonByID(a.ctx, item.SalespersonID); err != nil {
				return nil, 0, 0, nil, fmt.Errorf("salesman for item %s: %w", item.Code, err)
			}
		}
		var product db.Product
		var err error
		if strings.TrimSpace(item.Barcode) != "" {
			product, err = q.GetProductByBarcode(a.ctx, strings.TrimSpace(item.Barcode))
		} else {
			product, err = q.GetProductByCode(a.ctx, item.Code)
		}
		if err != nil {
			return nil, 0, 0, nil, fmt.Errorf("product %s: %w", item.Code, err)
		}
		// The built-in "Unknown item" placeholder is never really off: earlier
		// versions' catalog check could switch it off by mistake.
		if product.IsActive == 0 && product.Barcode != defaultUnknownBarcode {
			return nil, 0, 0, nil, fmt.Errorf("product %s is inactive", item.Code)
		}
		// The product row's price/discount columns are frozen (000097): the
		// sellable price comes from the active lists, keyed by the shared uid.
		// They're zeroed first so a stale row value can never be charged -- a
		// product in no list ends up at 0 and is rejected by
		// priceInvoiceProduct below, which is what "Central never priced this,
		// so it can't be sold" looks like at the till.
		product.Price = 0
		product.Discount = 0
		var priceListID, discountListID int64
		dealUID := ""
		var dealFallback sql.NullInt64
		if listed, ok := listPricing.priceFor(product.Uid.String); ok {
			product.Price = listed.cents
			priceListID = listed.listID
		}
		// The option only counts if the product still asks it: one left over
		// in a cart from before central took the product's options away is sold
		// at the plain discount, rather than failing the sale.
		saleOption := ""
		if slices.Contains(listPricing.saleOptions[product.Uid.String], item.SaleOption) {
			saleOption = item.SaleOption
		}
		if listed, ok := listPricing.discountForOption(product.Uid.String, saleOption); ok {
			product.Discount = listed.percent
			discountListID = listed.listID
			dealUID = listed.dealUID
			dealFallback = listed.dealFallback
		}
		if terms, ok := listPricing.deals[dealUID]; ok {
			item.CustomPriceCents, item.UnitPricesCents, item.UnitDiscounts = terms.dropListedPrices(
				product.Price, product.Discount, int64(item.Qty), item.CustomPriceCents, item.UnitPricesCents, item.UnitDiscounts)
		}

		// A manual override still wins over the list price -- the cashier is
		// deliberately overriding a price they can see, not inventing one for
		// a product central never priced. The line stops being attributed to
		// the list once it no longer carries the list's value.
		// The "Unknown item" placeholder has no list price: whatever the
		// cashier typed is its price, whatever the custom-price settings say
		// (central's picture session is what vouches for the sale instead).
		isUnknown := product.Barcode == a.unknownBarcode()
		// Its price is the cashier's to type, but a discount on top follows the
		// branch's custom-discount setting like any other line.
		if isUnknown && hasUnitDiscount(item, 0) && !a.flagEnabled(a.ctx, customItemDiscountsFlag) {
			return nil, 0, 0, nil, fmt.Errorf("custom item discounts are off for this branch")
		}
		if item.CustomPriceCents != nil {
			if !customPricingEnabled && !isUnknown {
				return nil, 0, 0, nil, fmt.Errorf("custom item pricing is disabled")
			}
			product.Price = *item.CustomPriceCents
			priceListID = 0
		}
		if len(item.UnitPricesCents) > 0 {
			priceListID = 0
		}
		if len(item.UnitDiscounts) > 0 {
			discountListID = 0
		}
		// A line priced by hand stays out of its deal: the cashier set what it
		// costs, and a deal never stacks on another saving. So does the
		// "Unknown item" placeholder, which is in no list.
		if isUnknown || item.CustomPriceCents != nil || len(item.UnitPricesCents) > 0 || len(item.UnitDiscounts) > 0 {
			dealUID = ""
		}
		// A discount or deal turned off at the till: the line goes without
		// it, and the cart is told what it gave up so it can offer it back.
		var offDiscount int64
		offDealLabel := ""
		if item.NoDiscount && !isUnknown && product.Discount > 0 {
			offDiscount = product.Discount
			product.Discount = 0
			discountListID = 0
		}
		// For an invoice discount that replaces item discounts: no percent of
		// its own, typed or listed. A line central priced keeps central's.
		var replacedDiscount int64
		dropDiscount := item.dropDiscount && !overridden
		if dropDiscount {
			replacedDiscount = product.Discount
			for _, d := range item.UnitDiscounts {
				replacedDiscount = max(replacedDiscount, d)
			}
			product.Discount = 0
			discountListID = 0
		}
		if item.NoDeal && !isUnknown && dealUID != "" {
			if terms, ok := listPricing.deals[dealUID]; ok {
				offDealLabel = terms.withFallback(dealFallback).label()
			}
			dealUID = ""
		}
		// A line central priced from the live cart: its price and discount are
		// central's, past the branch's settings, and like any line priced by
		// hand it leaves its deal.
		// central's discount on an unknown item (its price is already on the
		// line as a custom price, and its deal choice on item.UnknownDeal).
		if overridden && isUnknown && lineOverride.Discount != nil {
			product.Discount = *lineOverride.Discount
		}
		if overridden && !isUnknown {
			if lineOverride.PriceCents != nil {
				product.Price = *lineOverride.PriceCents
				priceListID = 0
			}
			if lineOverride.Discount != nil {
				product.Discount = *lineOverride.Discount
				discountListID = 0
			}
			if dealUID != "" && lineOverride.NoDeal {
				if terms, ok := listPricing.deals[dealUID]; ok {
					offDealLabel = terms.withFallback(dealFallback).label()
				}
			}
			if lineOverride.NoDeal || lineOverride.PriceCents != nil || lineOverride.Discount != nil {
				dealUID = ""
			}
		}
		// An unknown item joins the shop's deal at the fallback the
		// salesperson picked, unless they took it out -- or typed it a
		// discount, since a deal never stacks on another saving.
		unknownDeal := ""
		if isUnknown && listPricing.unknownDealUID != "" {
			choice := item.UnknownDeal
			if choice == "" {
				choice = listPricing.unknownDealDefault
			}
			fallback, onDeal, err := unknownDealFallback(choice)
			if err != nil {
				return nil, 0, 0, nil, err
			}
			unknownDeal = unknownDealNone
			if onDeal && !hasUnitDiscount(item, product.Discount) {
				dealUID, dealFallback = listPricing.unknownDealUID, fallback
				unknownDeal = choice
			}
		}
		// Central turned every deal off for this sale.
		if liveOverrides.AllDealsOff && dealUID != "" {
			if !isUnknown {
				if terms, ok := listPricing.deals[dealUID]; ok {
					offDealLabel = terms.withFallback(dealFallback).label()
				}
			} else {
				unknownDeal = unknownDealNone
			}
			dealUID = ""
		}
		priceQuantities := map[unitPricing]int64{
			{price: product.Price, discount: product.Discount}: int64(item.Qty),
		}
		if len(item.UnitPricesCents) > 0 || len(item.UnitDiscounts) > 0 {
			if !isUnknown && (len(perUnitPricingEnabled) == 0 || !perUnitPricingEnabled[0]) {
				return nil, 0, 0, nil, fmt.Errorf("per-unit item pricing is disabled")
			}
			priceQuantities = make(map[unitPricing]int64)
			for index := int64(0); index < int64(item.Qty); index++ {
				price := product.Price
				if len(item.UnitPricesCents) > 0 {
					price = item.UnitPricesCents[index]
				}
				discount := product.Discount
				if len(item.UnitDiscounts) > 0 && !dropDiscount {
					discount = item.UnitDiscounts[index]
				}
				priceQuantities[unitPricing{price: price, discount: discount}]++
			}
		}
		prices := make([]unitPricing, 0, len(priceQuantities))
		for pricing := range priceQuantities {
			prices = append(prices, pricing)
		}
		sort.Slice(prices, func(i, j int) bool {
			if prices[i].price == prices[j].price {
				return prices[i].discount < prices[j].discount
			}
			return prices[i].price < prices[j].price
		})
		for _, pricing := range prices {
			qty := priceQuantities[pricing]
			pricedProduct := product
			pricedProduct.Price = pricing.price
			pricedProduct.Discount = pricing.discount
			priced, err := priceInvoiceProduct(pricedProduct, qty, roundingMode)
			if err != nil {
				return nil, 0, 0, nil, err
			}
			priced.salespersonID = item.SalespersonID
			priced.note = strings.TrimSpace(item.Note)
			// Only an unknown item takes a name, and "Unknown item" is no name.
			if name := strings.TrimSpace(item.Name); product.Barcode == a.unknownBarcode() && name != product.Name {
				priced.itemName = name
			}
			priced.saleOption = saleOption
			priced.cartSaleOption = item.SaleOption
			priced.dealUID = dealUID
			if dealUID != "" {
				priced.dealFallback = dealFallback
			}
			priced.offDiscount = offDiscount
			priced.replacedDiscount = replacedDiscount
			priced.offDealLabel = offDealLabel
			priced.lineRef = item.LineRef
			priced.unknownDeal = unknownDeal
			if isUnknown {
				priced.unknownDealLabel, priced.unknownDealName = unknownDealOffer(listPricing)
			}
			if pricing.price == product.Price {
				priced.priceListID = priceListID
			}
			if pricing.discount == product.Discount {
				priced.discountListID = discountListID
			}
			gross := pricing.price * qty
			if subtotal > math.MaxInt64-gross {
				return nil, 0, 0, nil, fmt.Errorf("invoice total is too large")
			}
			subtotal += gross
			products = append(products, priced)
		}
	}
	// Deals price lines together, so they come once every line is known; a
	// deal only ever takes off, so the totals can't grow past the checks above.
	products = applyDeals(products, listPricing.deals, roundingMode)
	var discountedSubtotal int64
	receiptItems := make([]receipt.InvoiceItem, 0, len(products))
	for _, p := range products {
		discountedSubtotal += p.lineTotal
		receiptItems = append(receiptItems, receiptItemFor(p))
	}
	return products, subtotal, discountedSubtotal, receiptItems, nil
}

// maxItemNameRunes is the longest name a cashier can give an unknown item.
const maxItemNameRunes = 80

// displayName is what the line is called on the invoice and the receipt: the
// name the cashier gave an unknown item, else its product's.
func (p pricedInvoiceProduct) displayName() string {
	if p.itemName != "" {
		return p.itemName
	}
	return p.product.Name
}

// receiptItemFor is a priced line as the receipt prints it. A deal line
// carries its saving as an amount (a bundle's share is rarely a whole
// percent) and says so when a unit is free: "Shirt (FREE)".
func receiptItemFor(p pricedInvoiceProduct) receipt.InvoiceItem {
	item := receipt.InvoiceItem{
		Name: nameWithSaleOption(p.displayName(), p.saleOption), Code: p.product.Code, Barcode: p.product.Barcode,
		Category: p.product.Description, Color: p.product.Color, Size: p.product.Size,
		Price: float64(p.unitPrice) / 100, Discount: float64(p.discount), Qty: float64(p.qty),
	}
	if p.dealDiscount > 0 {
		item.Deal = p.dealName
		item.Free = p.isFree()
		item.DealDiscount = float64(p.dealDiscount) / 100
		item.Discount = float64(p.dealDiscount) * 100 / float64(p.unitPrice*p.qty)
		item.Name = nameWithDeal(item.Name, item.Free)
	}
	return item
}

// nameWithDeal marks a free deal unit on the receipt and the till's lists.
// A unit that only got a saving shows it in the discount column, and the
// deal's long name would only wrap the line.
func nameWithDeal(name string, free bool) string {
	if free {
		return name + " (FREE)"
	}
	return name
}

func priceInvoiceProduct(product db.Product, qty int64, roundingMode string) (pricedInvoiceProduct, error) {
	if qty <= 0 || product.Price <= 0 || product.Discount < 0 || product.Discount > 100 {
		return pricedInvoiceProduct{}, fmt.Errorf("invalid pricing for product %s", product.Code)
	}
	if qty > math.MaxInt64/product.Price {
		return pricedInvoiceProduct{}, fmt.Errorf("line total is too large for product %s", product.Code)
	}
	gross := product.Price * qty
	if product.Discount > 0 && gross > math.MaxInt64/product.Discount {
		return pricedInvoiceProduct{}, fmt.Errorf("line discount is too large for product %s", product.Code)
	}
	lineDiscount := money.RoundRatio(gross*product.Discount, 100, roundingMode)
	return pricedInvoiceProduct{
		product:   product,
		qty:       qty,
		unitPrice: product.Price,
		discount:  product.Discount,
		lineTotal: gross - lineDiscount,
	}, nil
}

// nameWithSaleOption is the line's name on the receipt: "Lady Jacket
// (Summer)", so the receipt says which stock was sold.
func nameWithSaleOption(name, saleOption string) string {
	if saleOption == "" {
		return name
	}
	return name + " (" + saleOption + ")"
}
