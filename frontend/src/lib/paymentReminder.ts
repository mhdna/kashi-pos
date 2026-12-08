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
  };
}

// Only an inline image or an https picture; anything else shows the icon.
export function safeLogo(logo: string): string {
  return /^data:image\/[a-z+.-]+;base64,/i.test(logo) || /^https:\/\//i.test(logo) ? logo : "";
}

export function canClose(remaining: number): boolean {
  return remaining <= 0;
}

// While the reminder is on, the nav rail's sync light says so instead of
// "Synced", and its dialog opens with a red "Server hosting: Unpaid" row.
// Sync itself carries on; a real sync problem or work in progress still shows
// as it is, and the connection rows stay true.
export function syncLightWithReminder(
  summary: Summary,
  reminder: PaymentReminder | null,
  words: { word: string; title: string; label: string; value: string },
): Summary {
  if (!reminder) return summary;
  const row: Row = { key: "payment", label: words.label, state: "bad", value: words.value, detail: reminder.subtitle || reminder.message };
  const out = { ...summary, rows: [row, ...summary.rows] };
  if (summary.tone !== "ok" || summary.spinner.on) return out;
  return { ...out, tone: "bad", icon: "mdi-cloud-alert-outline", word: words.word, sub: "", title: words.title };
}
