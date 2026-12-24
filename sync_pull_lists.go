package main

import (
	"context"
	"database/sql"
	"fmt"

	db "kashi-pos/db/sqlc"
)

// Price and discount lists arrive whole -- a list row with its complete item
// set inline -- rather than as item-level deltas. Central sends them that way
// (see api/branch_sync_lists.go in the central repo) because nothing in this
// sync can express "this one item is gone": there is no row left to carry a
// flag, and the periodic full-mirror check only reconciles clients and
// products. Receiving the whole list lets the apply below clear and refill
// it, so a removal is expressed by the item simply not being in the payload.
//
// Both apply functions must stay idempotent: pullEntityLocked only advances
// the sync cursor after a full successful walk, so a failure mid-page means
// the same payload is applied again on the next tick.

type syncedPriceListItem struct {
	ProductVariantUID string `json:"product_variant_uid"`
	Price             int64  `json:"price"`
}

type syncedPriceList struct {
	UID       string                `json:"uid"`
	Name      string                `json:"name"`
	IsActive  bool                  `json:"is_active"`
	IsDefault bool                  `json:"is_default"`
	IsSpecial bool                  `json:"is_special"`
	Items     []syncedPriceListItem `json:"items"`
}

type syncedDiscountListItem struct {
	ProductVariantUID string `json:"product_variant_uid"`
	Discount          int64  `json:"discount"`
	// The deal the variant is on (deals.go), one of the list's Deals.
	DealUID string `json:"deal_uid,omitempty"`
	// What the variant gets outside a set on that deal, in place of the
	// deal's fallback (central's 000216); absent for the deal's own.
	DealFallbackPercent *int64 `json:"deal_fallback_percent,omitempty"`
}

// dealFallback is the row's own fallback, for a row on a deal.
func (item syncedDiscountListItem) dealFallback() sql.NullInt64 {
	if item.DealUID == "" || item.DealFallbackPercent == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *item.DealFallbackPercent, Valid: true}
}

// A deal's terms, sent with every list whose rows name it.
type syncedDeal struct {
	UID         string `json:"uid"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	BuyQty      int64  `json:"buy_qty"`
	GetQty      int64  `json:"get_qty"`
	Percent     int64  `json:"percent"`
	BundlePrice int64  `json:"bundle_price"`
	// What units outside a set get (central 000205); 0 for none.
	FallbackPercent int64 `json:"fallback_percent"`
	// The fallback is only for a cart that makes no set (central 000207).
	FallbackOnlyWithoutSet bool `json:"fallback_only_without_set"`
}

// A discount that applies only when the line is sold as the named sale
// option -- see 000126_sale_options.up.sql.
type syncedDiscountListOptionItem struct {
	ProductVariantUID string `json:"product_variant_uid"`
	SaleOption        string `json:"sale_option"`
	Discount          int64  `json:"discount"`
	// The deal the option gives in place of a percent (000159), one of the
	// list's Deals.
	DealUID string `json:"deal_uid,omitempty"`
	// The list asks this option itself, in place of the product's own.
	Asks      bool  `json:"asks,omitempty"`
	SortOrder int64 `json:"sort_order,omitempty"`
}

type syncedDiscountList struct {
	UID         string                         `json:"uid"`
	Name        string                         `json:"name"`
	IsActive    bool                           `json:"is_active"`
	IsDefault   bool                           `json:"is_default"`
	IsSpecial   bool                           `json:"is_special"`
	Items       []syncedDiscountListItem       `json:"items"`
	OptionItems []syncedDiscountListOptionItem `json:"option_items"`
	Deals       []syncedDeal                   `json:"deals"`
}

// A list central reports as inactive is deleted outright rather than kept and
// flagged: an inactive list prices nothing, and leaving thousands of dead
// items behind on a till only slows the pricing queries down. It comes back
// in full if central reactivates it.
func applySyncedPriceList(ctx context.Context, q *db.Queries, l syncedPriceList) error {
	if l.UID == "" {
		return fmt.Errorf("price list %q has no uid", l.Name)
	}
	list, err := q.UpsertPriceListByUID(ctx, db.UpsertPriceListByUIDParams{
		Uid:       sql.NullString{String: l.UID, Valid: true},
		Name:      l.Name,
		IsActive:  boolToInt64(l.IsActive),
		IsDefault: boolToInt64(l.IsDefault),
		IsSpecial: boolToInt64(l.IsSpecial),
	})
	if err != nil {
		return err
	}

	return applyListRows(ctx, q, list.ID, l.Items)
}

// applyListRows makes a price list's rows match what central sent, touching only
// the rows that differ. A list arrives whole whatever changed in it, so clearing
// and refilling it rewrote thousands of rows, and moved the pricing version for
// each, to change one.
func applyListRows(ctx context.Context, q *db.Queries, listID int64, items []syncedPriceListItem) error {
	existing, err := q.ListPriceListItems(ctx, listID)
	if err != nil {
		return err
	}
	have := make(map[string]int64, len(existing))
	for _, row := range existing {
		have[row.ProductUid] = row.Price
	}
	for _, item := range items {
		if item.ProductVariantUID == "" {
			continue
		}
		price, found := have[item.ProductVariantUID]
		delete(have, item.ProductVariantUID)
		if found && price == item.Price {
			continue
		}
		if err := q.InsertPriceListItem(ctx, db.InsertPriceListItemParams{
			PriceListID: listID, ProductUid: item.ProductVariantUID, Price: item.Price,
		}); err != nil {
			return err
		}
	}
	for uid := range have {
		if err := q.DeletePriceListItem(ctx, db.DeletePriceListItemParams{PriceListID: listID, ProductUid: uid}); err != nil {
			return err
		}
	}
	return nil
}

func applySyncedDiscountList(ctx context.Context, q *db.Queries, l syncedDiscountList) error {
	if l.UID == "" {
		return fmt.Errorf("discount list %q has no uid", l.Name)
	}
	list, err := q.UpsertDiscountListByUID(ctx, db.UpsertDiscountListByUIDParams{
		Uid:       sql.NullString{String: l.UID, Valid: true},
		Name:      l.Name,
		IsActive:  boolToInt64(l.IsActive),
		IsDefault: boolToInt64(l.IsDefault),
		IsSpecial: boolToInt64(l.IsSpecial),
	})
	if err != nil {
		return err
	}

	// Deals first: they are shared between lists and kept by uid, so a deal
	// a list stops naming is simply left unused, never deleted out from
	// under another list.
	for _, d := range l.Deals {
		if d.UID == "" {
			continue
		}
		if err := q.UpsertDeal(ctx, db.UpsertDealParams{
			Uid: d.UID, Name: d.Name, Kind: d.Kind, BuyQty: d.BuyQty,
			GetQty: d.GetQty, Percent: d.Percent, BundlePrice: d.BundlePrice,
			FallbackPercent: d.FallbackPercent, FallbackOnlyWithoutSet: boolInt(d.FallbackOnlyWithoutSet),
		}); err != nil {
			return err
		}
	}

	if err := applyDiscountListRows(ctx, q, list.ID, l.Items); err != nil {
		return err
	}
	return applyDiscountListOptionRows(ctx, q, list.ID, l.OptionItems)
}

// applyDiscountListRows is applyListRows for a discount list.
func applyDiscountListRows(ctx context.Context, q *db.Queries, listID int64, items []syncedDiscountListItem) error {
	existing, err := q.ListDiscountListItems(ctx, listID)
	if err != nil {
		return err
	}
	have := make(map[string]db.DiscountListItem, len(existing))
	for _, row := range existing {
		have[row.ProductUid] = row
	}
	for _, item := range items {
		if item.ProductVariantUID == "" {
			continue
		}
		row, found := have[item.ProductVariantUID]
		delete(have, item.ProductVariantUID)
		if found && row.Discount == item.Discount && row.DealUid == item.DealUID && row.DealFallbackPercent == item.dealFallback() {
			continue
		}
		if err := q.InsertDiscountListItem(ctx, db.InsertDiscountListItemParams{
			DiscountListID:      listID,
			ProductUid:          item.ProductVariantUID,
			Discount:            item.Discount,
			DealUid:             item.DealUID,
			DealFallbackPercent: item.dealFallback(),
		}); err != nil {
			return err
		}
	}
	for uid := range have {
		if err := q.DeleteDiscountListItem(ctx, db.DeleteDiscountListItemParams{DiscountListID: listID, ProductUid: uid}); err != nil {
			return err
		}
	}
	return nil
}

// applyDiscountListOptionRows is the same for the per-sale-option discounts.
func applyDiscountListOptionRows(ctx context.Context, q *db.Queries, listID int64, items []syncedDiscountListOptionItem) error {
	existing, err := q.ListDiscountListOptionItems(ctx, listID)
	if err != nil {
		return err
	}
	type key struct{ uid, option string }
	have := make(map[key]db.DiscountListOptionItem, len(existing))
	for _, row := range existing {
		have[key{row.ProductUid, row.SaleOption}] = row
	}
	for _, item := range items {
		if item.ProductVariantUID == "" || item.SaleOption == "" {
			continue
		}
		k := key{item.ProductVariantUID, item.SaleOption}
		row, found := have[k]
		delete(have, k)
		if found && row.Discount == item.Discount && row.DealUid == item.DealUID &&
			(row.Asks != 0) == item.Asks && row.SortOrder == item.SortOrder {
			continue
		}
		if err := q.InsertDiscountListOptionItem(ctx, db.InsertDiscountListOptionItemParams{
			DiscountListID: listID, ProductUid: item.ProductVariantUID, SaleOption: item.SaleOption, Discount: item.Discount,
			DealUid: item.DealUID, Asks: boolToInt64(item.Asks), SortOrder: item.SortOrder,
		}); err != nil {
			return err
		}
	}
	for k := range have {
		if err := q.DeleteDiscountListOptionItem(ctx, db.DeleteDiscountListOptionItemParams{
			DiscountListID: listID, ProductUid: k.uid, SaleOption: k.option,
		}); err != nil {
			return err
		}
	}
	return nil
}
