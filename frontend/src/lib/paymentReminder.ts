import { t } from "@/i18n";
import type { Row, Summary } from "@/lib/linkStatus";

// The "please pay" card kashi can turn on for a branch (payment_reminder.go).
// While it is on, the till shows it after every checkout and the cashier can
// only close it once the lock runs out.

export interface PaymentReminder {
  logo: string;
  badge: string;
  title: string;
  subtitle: string;
  message: string;
  lockSeconds: number;
  stopDate: string; // YYYY-MM-DD or ""
  unpaidSince: string; // YYYY-MM-DD or ""
  amountDueCents: number; // USD cents, 0 for none
}

// The cashier always waits at least this long, whatever kashi sent.
const minLockSeconds = 10;
const maxLockSeconds = 60;

// The card from the till's settings, or null when it is off. Anything odd in
// what arrives is treated as off rather than showing a broken card.
export function reminderFromSettings(raw: unknown): PaymentReminder | null {
  if (!raw || typeof raw !== "object") return null;
  const r = raw as Record<string, unknown>;
  if (r.enabled !== true) return null;
  const text = (v: unknown) => (typeof v === "string" ? v.trim() : "");
  const lock = Math.floor(Number(r.lock_seconds));
  return {
    logo: safeLogo(text(r.logo)),
    badge: text(r.badge),
    title: text(r.title),
    subtitle: text(r.subtitle),
    message: text(r.message),
    lockSeconds: Number.isFinite(lock) ? Math.min(Math.max(lock, minLockSeconds), maxLockSeconds) : minLockSeconds,
    stopDate: /^\d{4}-\d{2}-\d{2}$/.test(text(r.stop_date)) ? text(r.stop_date) : "",
    unpaidSince: /^\d{4}-\d{2}-\d{2}$/.test(text(r.unpaid_since)) ? text(r.unpaid_since) : "",
    amountDueCents: amountCents(r.amount_due_cents),
  };
}

// A whole, positive number of cents, else 0.
function amountCents(v: unknown): number {
  const n = Math.round(Number(v));
  return Number.isFinite(n) && n > 0 ? n : 0;
}

// The amount as the card shows it: "41.48$".
export function formatAmountDue(cents: number): string {
  return `${(cents / 100).toFixed(2)}$`;
}

// Only an inline image or an https picture; anything else shows the icon.
export function safeLogo(logo: string): string {
  return /^data:image\/[a-z+.-]+;base64,/i.test(logo) || /^https:\/\//i.test(logo) ? logo : "";
}

// The days left until the card's stop date, counted in the till's own
// calendar days, and the date as DD/MM/YYYY; null without a date. Past the
// date, days stays 0.
export function stopCountdown(stopDate: string, now: Date): { days: number; date: string } | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(stopDate);
  if (!m) return null;
  const [y, mo, d] = [Number(m[1]), Number(m[2]), Number(m[3])];
  const stop = Date.UTC(y, mo - 1, d);
  const today = Date.UTC(now.getFullYear(), now.getMonth(), now.getDate());
  const days = Math.max(0, Math.round((stop - today) / 86_400_000));
  return { days, date: `${m[3]}/${m[2]}/${m[1]}` };
}

// How long the bill has been unpaid on the till's calendar: whole months
// since the date (a month after 31/01 is the last day of February), then the
// days left over. Null without a readable date or when the date is still to
// come.
export function unpaidFor(since: string, now: Date): { months: number; days: number } | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(since);
  if (!m) return null;
  const [y, mo, d] = [Number(m[1]), Number(m[2]) - 1, Number(m[3])];
  if (mo > 11 || d < 1 || d > 31) return null;
  const day = (yy: number, mm: number, dd: number) => Date.UTC(yy, mm, dd) / 86_400_000;
  // The date `months` months after since, clamped to that month's last day.
  const after = (months: number) => {
    const last = new Date(Date.UTC(y, mo + months + 1, 0)).getUTCDate();
    return day(y, mo + months, Math.min(d, last));
  };
  const today = day(now.getFullYear(), now.getMonth(), now.getDate());
  if (today < day(y, mo, d)) return null;
  let months = 0;
  while (after(months + 1) <= today) months++;
  return { months, days: Math.round(today - after(months)) };
}

// The line under the card's title: how many monthly bills are due ("2 months
// due"), or kashi's own subtitle as written without an unpaid-since date (or
// before it). With withAmount (the sync dialog's row, never the checkout
// card) it leads with the amount when kashi sent one: "41.48$ (2 months due)",
// or "41.48$ due" without a date.
export function reminderSubtitle(r: PaymentReminder, now: Date, withAmount = false): string {
  const months = monthsDue(r.unpaidSince, now);
  const amount = withAmount && r.amountDueCents > 0 ? formatAmountDue(r.amountDueCents) : "";
  if (!months) return amount ? t("{amount} due", { amount }) : r.subtitle;
  const due = months === 1 ? t("1 month due") : t("{n} months due", { n: months });
  return amount ? `${amount} (${due})` : due;
}

// Each month's bill falls due on this day of the month.
export const billDueDay = 13;

// The monthly bills due on the till's calendar: one for every 13th from the
// unpaid-since day through today, and at least one once that day has come
// (from 02/11: 1 until 12/12, 2 from 13/12, 3 from 13/01). 0 without a
// readable date or before it.
export function monthsDue(since: string, now: Date): number {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(since);
  if (!m || !unpaidFor(since, now)) return 0;
  const [y, mo, d] = [Number(m[1]), Number(m[2]) - 1, Number(m[3])];
  // Count the 13ths in [since, today] by months: the 13th of since's month
  // counts only if since is on or before it.
  const monthsApart = (now.getFullYear() - y) * 12 + (now.getMonth() - mo);
  const count = monthsApart + 1 - (d > billDueDay ? 1 : 0) - (now.getDate() < billDueDay ? 1 : 0);
  return Math.max(1, count);
}

export function canClose(remaining: number): boolean {
  return remaining <= 0;
}

// While the reminder is on, the nav rail's sync light says "Hosting error"
// whatever sync is doing: no spinner, no "Sending" or "No central". Sync itself
// carries on quietly (the branch's data still reaches central), and its dialog
// opens with a red "Server hosting: Unpaid" row above the true connection rows.
export function syncLightWithReminder(
  summary: Summary,
  reminder: PaymentReminder | null,
  words: { word: string; title: string; label: string; value: string },
  now: Date = new Date(),
): Summary {
  if (!reminder) return summary;
  const row: Row = { key: "payment", label: words.label, state: "bad", value: words.value, detail: reminderSubtitle(reminder, now, true) || reminder.message };
  return {
    ...summary,
    rows: [row, ...summary.rows],
    tone: "bad",
    icon: "mdi-cloud-alert-outline",
    word: words.word,
    sub: "",
    title: words.title,
    spinner: { on: false, pct: null },
  };
}
