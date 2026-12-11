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
}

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
    lockSeconds: Number.isFinite(lock) && lock > 0 ? Math.min(lock, maxLockSeconds) : 5,
    stopDate: /^\d{4}-\d{2}-\d{2}$/.test(text(r.stop_date)) ? text(r.stop_date) : "",
  };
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

export function canClose(remaining: number): boolean {
  return remaining <= 0;
}

// While the reminder is on, the nav rail's sync light says "Payment required"
// whatever sync is doing: no spinner, no "Sending" or "No central". Sync itself
// carries on quietly (the branch's data still reaches central), and its dialog
// opens with a red "Server hosting: Unpaid" row above the true connection rows.
export function syncLightWithReminder(
  summary: Summary,
  reminder: PaymentReminder | null,
  words: { word: string; title: string; label: string; value: string },
): Summary {
  if (!reminder) return summary;
  const row: Row = { key: "payment", label: words.label, state: "bad", value: words.value, detail: reminder.subtitle || reminder.message };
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
