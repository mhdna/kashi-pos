import type { Client } from "@/lib/client";
import { roundDiscountCents, normalizeRoundingMode } from "@/lib/money";

export interface ExchangeItem {
  code: string;
  barcode: string;
  name: string;
  category?: string;
  color?: string;
  size?: string;
  price: number;
  soldUnitPrice?: number;
  soldUnitDiscount?: number;
  discount: number;
  available?: number;
  qty?: number;
  salespersonId?: number;
  salespersonName?: string;
  // Units sold on a deal (deal_exchange.go): its name, and how many of the
  // available units were free -- a free one swaps for anything up to its
  // price, and is the one taken back first.
  deal?: string;
  freeQty?: number;
  // What the deal took off each of these units; a free one's is its price.
  dealDiscount?: number;
  // What it was sold as: a season, or the stand it came from.
  saleOption?: string;
}

// The item's name with what it was sold as, the way the receipt says it.
export function soldItemName(item: { name?: string; saleOption?: string }): string {
  return item.saleOption ? `${item.name ?? ""} (${item.saleOption})` : (item.name ?? "");
}

export interface ExchangeInvoice {
  id: number;
  invoiceCode: string;
  client: Client;
  items: ExchangeItem[];
}

export interface ExchangeSelection {
  originalInvoiceId: number;
  // The sale's code (SA/CT/2026/00012), for the hold list; optional, as an
  // old draft or hold has none.
  originalInvoiceCode?: string;
  client: Client;
  returned: ExchangeItem[];
}

// A product's free and paid units of a deal are separate sold lines at the
// same price; on the shelf they are alike, so the dialog shows them as one
// item and the backend takes the free one back first.
export function mergeDealUnits(items: (ExchangeItem & { free?: boolean })[]): ExchangeItem[] {
  const out: ExchangeItem[] = [];
  const at = new Map<string, number>();
  for (const { free, ...item } of items) {
    const key = `${normalizeExchangeCode(item.code)}|${item.barcode}|${item.price}|${item.discount}|${item.saleOption ?? ""}`;
    const freeQty = free ? Number(item.available || 0) : 0;
    const index = at.get(key);
    if (index === undefined) {
      at.set(key, out.length);
      out.push({ ...item, freeQty });
      continue;
    }
    const merged = out[index]!;
    merged.available = Number(merged.available || 0) + Number(item.available || 0);
    merged.freeQty = Number(merged.freeQty || 0) + freeQty;
    merged.deal ||= item.deal;
    // A free unit's discount is its whole price: the paid ones say more.
    if (!free) merged.dealDiscount = item.dealDiscount;
  }
  return out;
}

export function normalizeExchangeCode(value: string): string {
  return value.trim().toLowerCase();
}

// What one unit is worth on the return screens: what was paid for it ("$10
// stand": $10), or for a free unit the price it swaps for.
export function effectiveExchangePrice(item: ExchangeItem, roundingMode = "half_up"): number {
  const price = exchangeLineTotal({ ...item, qty: 1 }, roundingMode);
  if (item.freeQty) return price;
  return Math.max(0, Math.round((price - Number(item.dealDiscount || 0)) * 100) / 100);
}

export function exchangeLineTotal(item: ExchangeItem, roundingMode = "half_up"): number {
  const qty = Number(item.qty || 1);
  const grossCents = Math.round(Number(item.price) * 100) * qty;
  const discountCents = roundDiscountCents(grossCents, Number(item.discount || 0), normalizeRoundingMode(roundingMode));
  return (grossCents - discountCents) / 100;
}

// The full codes a typed 5-digit invoice number can mean, likeliest first.
export function shortCodeCandidates(branchCode: string, digits: string, today: Date): [string, string] {
  const year = today.getFullYear();
  return [`SA/${branchCode}/${year}/${digits}`, `SA/${branchCode}/${year - 1}/${digits}`];
}

// exchange.go's answer when no sale has the code (TestExchangeSaleNotFoundWords
// keeps the two together); any other refusal is about a sale that was found.
export function isSaleNotFound(error: unknown): boolean {
  return String(error).includes("sales invoice not found");
}
