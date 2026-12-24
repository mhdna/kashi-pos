package main

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	db "kashi-pos/db/sqlc"
	"kashi-pos/internal/money"
)

type exchangeLine struct {
	Code string `json:"code"`
	// Barcode, when set, names the exact variant: codes repeat across a
	// product's colours and sizes, so a code alone resolves to the first
	// (see lineProduct). Sales already go by barcode the same way.
	Barcode        string `json:"barcode,omitempty"`
	Qty            int64  `json:"qty"`
	UnitPriceCents *int64 `json:"unitPriceCents,omitempty"`
	UnitDiscount   *int64 `json:"unitDiscount,omitempty"`
	SalespersonID  int64  `json:"salespersonId,omitempty"`
	Note           string `json:"note,omitempty"`
	// See salesInvoiceItem.SaleOption. On a returned line, what it was sold as.
	SaleOption string `json:"saleOption,omitempty"`
	// The following only apply to replacement (positive-qty) lines - a
	// returned line's price/discount always comes from the original sold
	// line (UnitPriceCents/UnitDiscount above are only ever used to *match*
	// which original line is being returned, never to reprice it).
	CustomPriceCents *int64  `json:"customPriceCents,omitempty"`
	UnitPricesCents  []int64 `json:"unitPricesCents,omitempty"`
	UnitDiscounts    []int64 `json:"unitDiscounts,omitempty"`
}

type exchangeRequest struct {
	// returned is kept as the first returned line for compatibility with the
	// existing validation/tests. returnedItems contains the complete request.
	returned      exchangeLine
	returnedItems []exchangeLine
	replacements  []exchangeLine
	// sources is each line of the request as sent, in order: the returned
	// item or replacement it was merged into, and how many units it brought.
	// The quote gives its amounts back per sent line (exchange_quote_lines.go).
	sources []exchangeSource
}

type exchangeSource struct {
	returned bool
	group    int   // index into returnedItems or replacements
	qty      int64 // units, always positive
}

type pricedReturnedProduct struct {
	product       db.Product
	line          db.InvoiceProduct
	qty           int64
	lineTotal     int64
	note          string
	salespersonID int64
	// The unit's place in its sale's deal; zero for a unit on no deal.
	deal dealExchangeLine
	// request is the returned item (request.returnedItems) this came from.
	request int
	// How lineTotal came about: lineTotal = paid + swapCredit - chargedBack.
	// paid is what the customer paid for these units on the sale; the other
	// two are set by settleExchangeDeals (deal_exchange.go).
	paid, swapCredit, chargedBack int64
	// A free unit's swap credit before any is used: up to its shelf price,
	// toward the replacements only. Zero for a paid unit.
	swapAllowance int64
	// The units' share of the sale's invoice discount, off paid.
	invoiceDiscount int64
}

type pricedExchange struct {
	returnedProduct  db.Product
	returnedLine     db.InvoiceProduct
	returnedTotal    int64
	returned         []pricedReturnedProduct
	replacements     []pricedInvoiceProduct
	replacementTotal int64
	// What the replacements must cover at the till: what was paid for the
	// returned units less any deal charged back -- their credit without the
	// free units' swap credit, which needn't be used (deal_exchange.go).
	requiredReplacement int64
	dealAdjustments     []exchangeDealAdjustment
}

func parseExchangeRequest(raw string, returnOnly ...bool) (exchangeRequest, error) {
	var lines []exchangeLine
	minimumLines := 2
	if len(returnOnly) > 0 && returnOnly[0] {
		minimumLines = 1
	}
	if err := json.Unmarshal([]byte(raw), &lines); err != nil || len(lines) < minimumLines {
		return exchangeRequest{}, fmt.Errorf("an exchange needs one returned item and at least one replacement")
	}

	var request exchangeRequest
	replacementIndex := make(map[string]int)
	for _, line := range lines {
		line.Code = strings.TrimSpace(line.Code)
		line.Barcode = strings.TrimSpace(line.Barcode)
		line.Note = strings.TrimSpace(line.Note)
		if line.Code == "" || line.Qty == 0 {
			return exchangeRequest{}, fmt.Errorf("invalid exchange item")
		}
		if len([]rune(line.Note)) > 2000 {
			return exchangeRequest{}, fmt.Errorf("note is too long for item %q", line.Code)
		}
		if line.Qty < 0 {
			if line.UnitPriceCents != nil && *line.UnitPriceCents <= 0 {
				return exchangeRequest{}, fmt.Errorf("invalid returned item price")
			}
			if line.UnitDiscount != nil && (*line.UnitDiscount < 0 || *line.UnitDiscount > 100) {
				return exchangeRequest{}, fmt.Errorf("invalid returned item discount")
			}
			returnedIndex := -1
			for index, returned := range request.returnedItems {
				if strings.EqualFold(returned.Code, line.Code) && returned.Barcode == line.Barcode && returned.SaleOption == line.SaleOption &&
					(returned.UnitPriceCents == nil || line.UnitPriceCents == nil || *returned.UnitPriceCents == *line.UnitPriceCents) &&
					(returned.UnitDiscount == nil || line.UnitDiscount == nil || *returned.UnitDiscount == *line.UnitDiscount) {
					returnedIndex = index
					break
				}
			}
			if returnedIndex >= 0 {
				if line.Qty < -math.MaxInt64-request.returnedItems[returnedIndex].Qty {
					return exchangeRequest{}, fmt.Errorf("returned quantity is too large")
				}
				request.returnedItems[returnedIndex].Qty += line.Qty
			} else {
				returnedIndex = len(request.returnedItems)
				request.returnedItems = append(request.returnedItems, line)
			}
			request.sources = append(request.sources, exchangeSource{returned: true, group: returnedIndex, qty: -line.Qty})
			if request.returned.Code == "" {
				request.returned = line
			}
			continue
		}
		if line.CustomPriceCents != nil && (*line.CustomPriceCents <= 0 || *line.CustomPriceCents > 99999999) {
			return exchangeRequest{}, fmt.Errorf("invalid custom price for replacement %q", line.Code)
		}
		if len(line.UnitPricesCents) > 0 {
			if int64(len(line.UnitPricesCents)) != line.Qty {
				return exchangeRequest{}, fmt.Errorf("unit prices do not match quantity for replacement %q", line.Code)
			}
			for _, price := range line.UnitPricesCents {
				if price <= 0 || price > 99999999 {
					return exchangeRequest{}, fmt.Errorf("invalid unit price for replacement %q", line.Code)
				}
			}
		}
		if len(line.UnitDiscounts) > 0 {
			if int64(len(line.UnitDiscounts)) != line.Qty {
				return exchangeRequest{}, fmt.Errorf("unit discounts do not match quantity for replacement %q", line.Code)
			}
			for _, discount := range line.UnitDiscounts {
				if discount < 0 || discount > 100 {
					return exchangeRequest{}, fmt.Errorf("invalid unit discount for replacement %q", line.Code)
				}
			}
		}
		// A replacement is allowed to reuse the same product code as a
		// returned line (e.g. swapping a defective unit for a fresh one of
		// the same product) - it's kept as its own separate line rather than
		// netted against the return, so the returned line stays negative and
		// the replacement stays positive.
		//
		// Lines of one product, sold as the same option, at the list price
		// merge into one. A line with
		// its own price (a typed price, per-unit prices or discounts) stays
		// its own line: two "Unknown item" replacements at $13.30 and $24.50
		// are two different things, and merging them used to refuse the
		// whole exchange. Only plain lines are in replacementIndex.
		normalizedCode := strings.ToLower(line.Code) + "\x00" + line.Barcode + "\x00" + line.SaleOption
		hasCustomPricing := line.CustomPriceCents != nil || len(line.UnitPricesCents) > 0 || len(line.UnitDiscounts) > 0
		if index, exists := replacementIndex[normalizedCode]; exists && !hasCustomPricing {
			current := request.replacements[index].Qty
			if line.Qty > math.MaxInt64-current {
				return exchangeRequest{}, fmt.Errorf("replacement quantity is too large")
			}
			request.replacements[index].Qty += line.Qty
			request.sources = append(request.sources, exchangeSource{group: index, qty: line.Qty})
			continue
		}
		if !hasCustomPricing {
			replacementIndex[normalizedCode] = len(request.replacements)
		}
		request.sources = append(request.sources, exchangeSource{group: len(request.replacements), qty: line.Qty})
		request.replacements = append(request.replacements, line)
	}
	if len(request.returnedItems) == 0 || (len(request.replacements) == 0 && (len(returnOnly) == 0 || !returnOnly[0])) {
		return exchangeRequest{}, fmt.Errorf("an exchange needs one returned item and at least one replacement")
	}
	return request, nil
}

// lineProduct is the product an exchange line names: by barcode when it
// carries one, else the first product with its code.
func lineProduct(a *App, q *db.Queries, line exchangeLine) (db.Product, error) {
	if line.Barcode != "" {
		return q.GetProductByBarcode(a.ctx, line.Barcode)
	}
	return q.GetProductByCode(a.ctx, line.Code)
}

func (a *App) validateAndPriceExchange(q *db.Queries, sourceID int64, request exchangeRequest, roundingMode string, customPricingEnabled, perUnitPricingEnabled bool, listPricing activePricing) (pricedExchange, error) {
	var result pricedExchange
	sourceLines, err := q.ListInvoiceProducts(a.ctx, sourceID)
	if err != nil {
		return result, fmt.Errorf("returned product was not sold on invoice")
	}
	saleDeals := map[string]dealTerms{}
	if deals, err := q.ListInvoiceDeals(a.ctx, sourceID); err == nil {
		for _, d := range deals {
			saleDeals[d.DealUid] = dealTermsFromInvoice(d)
		}
	}
	isReward := func(line db.InvoiceProduct) bool {
		if line.Quantity == 0 {
			return false
		}
		// A deal without its terms: a unit it made free swaps like any other.
		if line.DealUid == importedDealUID {
			return line.DealDiscount == line.UnitPrice*line.Quantity
		}
		return saleDeals[line.DealUid].isRewardUnit(line.UnitPrice, line.DealDiscount/line.Quantity, line.DealFallbackPercent, roundingMode)
	}
	// Units of one product at one price are alike on the shelf, free or
	// paid; a returned one is taken as the free unit first. That's the
	// customer's side of it -- the free unit swaps up to its price -- and
	// it's safe: the paid units they keep still earn it.
	candidates := slices.Clone(sourceLines)
	sort.SliceStable(candidates, func(i, j int) bool { return isReward(candidates[i]) && !isReward(candidates[j]) })
	returnedBefore, err := returnedByLine(a.ctx, q, sourceID, sourceLines)
	if err != nil {
		return result, fmt.Errorf("units already returned: %w", err)
	}
	for requestIndex, requested := range request.returnedItems {
		if requested.SalespersonID > 0 {
			if _, err := q.GetSalespersonByID(a.ctx, requested.SalespersonID); err != nil {
				return result, fmt.Errorf("salesman for returned item %s: %w", requested.Code, err)
			}
		}
		product, err := lineProduct(a, q, requested)
		if err != nil {
			return result, fmt.Errorf("returned product: %w", err)
		}
		// One request can span several sold lines: two alike units that
		// were sold as one paid and one free line arrive merged as a
		// quantity of 2 (parseExchangeRequest), and no single line holds
		// both. Each line gives what it still has, the free one first.
		type portion struct {
			line            db.InvoiceProduct
			qty             int64
			alreadyReturned int64
		}
		// Sold from two stands at one price and percent ("$10 stand" and full
		// price), the units differ only in what was paid: the option says
		// which. Units that paid the same are alike, whatever their option.
		soldAs := map[soldLineKey]bool{}
		if requested.SaleOption != "" {
			for _, line := range sourceLines {
				if line.ProductID == product.ID && line.SaleOption == requested.SaleOption {
					soldAs[returnedAs(line)] = true
				}
			}
		}
		var portions []portion
		left := -requested.Qty
		for _, line := range candidates {
			if left == 0 {
				break
			}
			if line.ProductID != product.ID || (requested.UnitPriceCents != nil && line.UnitPrice != *requested.UnitPriceCents) || (requested.UnitDiscount != nil && line.Discount != *requested.UnitDiscount) {
				continue
			}
			if len(soldAs) > 0 && !soldAs[returnedAs(line)] {
				continue
			}
			alreadyReturned := returnedBefore[line.ID]
			take := min(left, line.Quantity-alreadyReturned)
			if take <= 0 {
				continue
			}
			portions = append(portions, portion{line: line, qty: take, alreadyReturned: alreadyReturned})
			returnedBefore[line.ID] += take
			left -= take
		}
		if left > 0 {
			return result, fmt.Errorf("item has already been returned")
		}
		for _, part := range portions {
			originalLine, alreadyReturned, requestedQty := part.line, part.alreadyReturned, part.qty
			// What was paid for one unit. A deal line's units all paid the same
			// (applyDeals splits them), and a free unit paid nothing.
			unitTotal := originalLine.UnitPrice - money.RoundRatio(originalLine.UnitPrice*originalLine.Discount, 100, roundingMode)
			var deal dealExchangeLine
			if originalLine.DealUid != "" {
				deal = dealExchangeLine{dealUID: originalLine.DealUid, unitDeal: keyOfLine(originalLine).unitDeal, reward: isReward(originalLine)}
				unitTotal -= deal.unitDeal
			}
			if unitTotal > 0 && requestedQty > math.MaxInt64/unitTotal {
				return result, fmt.Errorf("returned total is too large")
			}
			invoiceShare := returnedInvoiceDiscount(originalLine, alreadyReturned, requestedQty)
			lineTotal := unitTotal*requestedQty - invoiceShare
			priced := pricedReturnedProduct{product: product, line: originalLine, qty: requestedQty, lineTotal: lineTotal, note: requested.Note, salespersonID: requested.SalespersonID, deal: deal, request: requestIndex, paid: lineTotal, invoiceDiscount: invoiceShare}
			result.returned = append(result.returned, priced)
			result.returnedTotal += priced.lineTotal
		}
	}
	if len(result.returned) > 0 {
		result.returnedProduct = result.returned[0].product
		result.returnedLine = result.returned[0].line
	}
	result.replacements = make([]pricedInvoiceProduct, 0, len(request.replacements))

	for requestIndex, line := range request.replacements {
		if line.SalespersonID > 0 {
			if _, err := q.GetSalespersonByID(a.ctx, line.SalespersonID); err != nil {
				return result, fmt.Errorf("salesman for replacement %s: %w", line.Code, err)
			}
		}
		product, err := lineProduct(a, q, line)
		if err != nil || product.IsActive == 0 {
			return result, fmt.Errorf("replacement product %s not found or inactive", line.Code)
		}
		// A replacement is a sale, so it is priced from the active lists
		// exactly as validateAndPriceItems prices a normal line. Before the
		// lists became authoritative this path read product.Price straight
		// off the row and so escaped price/discount lists entirely -- taking
		// a replacement was the one way to sell at a price central had not
		// set. A replacement for a product in no list now fails to price,
		// like any other unsellable line.
		product.Price = 0
		product.Discount = 0
		if listed, ok := listPricing.priceFor(product.Uid.String); ok {
			product.Price = listed.cents
		}
		// As in validateAndPriceItems: an option the product no longer asks
		// is sold at the plain discount.
		saleOption := ""
		if slices.Contains(listPricing.saleOptions[product.Uid.String], line.SaleOption) {
			saleOption = line.SaleOption
		}
		dealUID := ""
		if listed, ok := listPricing.discountForOption(product.Uid.String, saleOption); ok {
			product.Discount = listed.percent
			dealUID = listed.dealUID
		}
		if terms, ok := listPricing.deals[dealUID]; ok {
			line.CustomPriceCents, line.UnitPricesCents, line.UnitDiscounts = terms.dropListedPrices(
				product.Price, product.Discount, line.Qty, line.CustomPriceCents, line.UnitPricesCents, line.UnitDiscounts)
		}
		// The "Unknown item" placeholder has no list price: whatever the
		// cashier typed is its price (the picture session vouches for it),
		// as in validateAndPriceItems.
		isUnknown := product.Barcode == a.unknownBarcode()
		// A replacement is never priced by a deal (it is sold at its list
		// price); its deal only says whether it can stand in for a returned
		// paid unit of the sale's deal. Hand-priced, it can't.
		if isUnknown || line.CustomPriceCents != nil || len(line.UnitPricesCents) > 0 || len(line.UnitDiscounts) > 0 {
			dealUID = ""
		}
		// A fixed price ("the $10 stand") is what the unit costs, not a deal
		// it makes with others: a replacement is sold at it, as in a sale.
		if terms, ok := listPricing.deals[dealUID]; ok && terms.isFixedPrice() {
			product.Price = min(product.Price, terms.BundlePrice)
			dealUID = ""
		}
		if line.CustomPriceCents != nil {
			if !customPricingEnabled && !isUnknown {
				return result, fmt.Errorf("custom item pricing is disabled")
			}
			product.Price = *line.CustomPriceCents
		}
		// Mirrors validateAndPriceItems's per-unit bucketing: a replacement
		// line with per-unit price/discount overrides is split into one
		// priced sub-line per distinct (price, discount) pair, keeping unit
		// pricing consistent between a normal sale and a replacement line.
		priceQuantities := map[unitPricing]int64{
			{price: product.Price, discount: product.Discount}: line.Qty,
		}
		if len(line.UnitPricesCents) > 0 || len(line.UnitDiscounts) > 0 {
			if !isUnknown && !perUnitPricingEnabled {
				return result, fmt.Errorf("per-unit item pricing is disabled")
			}
			priceQuantities = make(map[unitPricing]int64)
			for index := int64(0); index < line.Qty; index++ {
				price := product.Price
				if len(line.UnitPricesCents) > 0 {
					price = line.UnitPricesCents[index]
				}
				discount := product.Discount
				if len(line.UnitDiscounts) > 0 {
					discount = line.UnitDiscounts[index]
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
				return result, err
			}
			priced.salespersonID = line.SalespersonID
			priced.note = line.Note
			priced.saleOption = saleOption
			priced.dealUID = dealUID
			priced.exchangeRequest = requestIndex
			if result.replacementTotal > math.MaxInt64-priced.lineTotal {
				return result, fmt.Errorf("replacement total is too large")
			}
			result.replacementTotal += priced.lineTotal
			result.replacements = append(result.replacements, priced)
		}
	}
	if err := a.settleExchangeDeals(q, sourceID, sourceLines, &result, roundingMode); err != nil {
		return result, err
	}
	return result, nil
}
