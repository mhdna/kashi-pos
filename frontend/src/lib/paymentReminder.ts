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
    lockSeconds: Number.isFinite(lock) && lock > 0 ? Math.min(lock, maxLockSeconds) : 10,
  };
}

// Only an inline image or an https picture; anything else shows the icon.
export function safeLogo(logo: string): string {
  return /^data:image\/[a-z+.-]+;base64,/i.test(logo) || /^https:\/\//i.test(logo) ? logo : "";
}

export function canClose(remaining: number): boolean {
  return remaining <= 0;
}
