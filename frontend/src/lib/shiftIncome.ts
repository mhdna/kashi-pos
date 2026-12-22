import { formatUsd } from "@/lib/format";
import type { CurrencyRate } from "@/lib/money";

// The shift income card's totals. Every IncomeRow.total is USD cents (the row's
// currency only picks how it is shown, see formatBalance), so a total is a
// plain sum of the rows on screen: it can never disagree with its lines.
// (It used to come from a separate shift-totals list that could be empty or
// stale, so the card showed Cash $243.00 above Income total $0.00.)

export interface IncomeLine {
  total: number;
  isOnAccount?: boolean;
}

const cents = (n: unknown) => Number(n) || 0;

/** What went into the drawer: every line except sales on account. */
export function collectedTotalCents(rows: IncomeLine[]): number {
  return rows.filter((r) => !r.isOnAccount).reduce((sum, r) => sum + cents(r.total), 0);
}

/** Sold on account: owed, not collected. */
export function onAccountTotalCents(rows: IncomeLine[]): number {
  return rows.filter((r) => r.isOnAccount).reduce((sum, r) => sum + cents(r.total), 0);
}

/** Collected minus what went out (expenses and loans, already in USD cents). */
export function netIncomeCents(collected: number, spentCents: number): number {
  return collected - spentCents;
}

// What was spent from an account during the shift, as the backend puts it on
// the account's row (addSpendToAccountRows). The amounts are in the account's
// own currency, x100, so LL comes off in LL; a row nothing was spent from has
// none of them.
export interface AccountSpend {
  currencyCode?: string;
  spentCents?: number;
  spentAmount?: number;
  leftAmount?: number;
}

export function hasSpend(row: AccountSpend): boolean {
  return Boolean(row.spentAmount);
}

/** An own-currency amount (x100), the way the balances are written: $230.00, LL 700,000, −$15.00. */
export function formatAccountAmount(amount: number, currencyCode: string | undefined, currencies: CurrencyRate[]): string {
  const minus = amount < 0 ? "−" : "";
  const value = Math.abs(cents(amount)) / 100;
  const currency = currencies.find((c) => c.code === currencyCode);
  if (!currencyCode || currencyCode === "USD") return `${minus}${formatUsd(value)}`;
  return `${minus}${currency?.symbol || currencyCode} ${Math.round(value).toLocaleString()}`;
}

/** The money spent, always shown as a minus: −$20.00. */
export function formatSpent(row: AccountSpend, currencies: CurrencyRate[]): string {
  return formatAccountAmount(-cents(row.spentAmount), row.currencyCode, currencies);
}

export function formatLeft(row: AccountSpend, currencies: CurrencyRate[]): string {
  return formatAccountAmount(cents(row.leftAmount), row.currencyCode, currencies);
}
