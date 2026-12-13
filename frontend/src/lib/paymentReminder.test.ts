import { describe, expect, it } from "vitest";
import type { Summary } from "./linkStatus";
import { canClose, monthsDue, reminderFromSettings, reminderSubtitle, safeLogo, stopCountdown, syncLightWithReminder, unpaidFor } from "./paymentReminder";

// What GetAppSettings sends for an enabled card (payment_reminder.go).
const card = {
  enabled: true,
  logo: "data:image/png;base64,AAAA",
  badge: "CANCELLATION WARNING",
  title: "VPS hosting",
  subtitle: "2 months unpaid: $80",
  message: "Past due since 01/11/2026",
  lock_seconds: 15,
  print_delay_seconds: 5,
  stop_date: "2026-12-20",
};

describe("reminderFromSettings", () => {
  it("reads the card kashi sent", () => {
    expect(reminderFromSettings(card)).toEqual({
      logo: "data:image/png;base64,AAAA",
      badge: "CANCELLATION WARNING",
      title: "VPS hosting",
      subtitle: "2 months unpaid: $80",
      message: "Past due since 01/11/2026",
      lockSeconds: 15,
      stopDate: "2026-12-20",
      unpaidSince: "",
      amountDueCents: 0,
    });
  });

  it("reads the amount due in cents, anything odd as none", () => {
    expect(reminderFromSettings({ ...card, amount_due_cents: 4148 })?.amountDueCents).toBe(4148);
    for (const bad of [0, -5, "abc", null, undefined]) {
      expect(reminderFromSettings({ ...card, amount_due_cents: bad })?.amountDueCents).toBe(0);
    }
  });

  it("is off for anything that isn't an enabled card", () => {
    for (const off of [undefined, null, "", "x", 1, {}, { ...card, enabled: false }, { ...card, enabled: "true" }]) {
      expect(reminderFromSettings(off)).toBeNull();
    }
  });

  it("keeps the lock between 10 and 60 seconds", () => {
    expect(reminderFromSettings({ ...card, lock_seconds: 0 })?.lockSeconds).toBe(10);
    expect(reminderFromSettings({ ...card, lock_seconds: -5 })?.lockSeconds).toBe(10);
    expect(reminderFromSettings({ ...card, lock_seconds: "abc" })?.lockSeconds).toBe(10);
    expect(reminderFromSettings({ ...card, lock_seconds: 1 })?.lockSeconds).toBe(10);
    expect(reminderFromSettings({ ...card, lock_seconds: 5 })?.lockSeconds).toBe(10);
    expect(reminderFromSettings({ ...card, lock_seconds: 10 })?.lockSeconds).toBe(10);
    expect(reminderFromSettings({ ...card, lock_seconds: 13 })?.lockSeconds).toBe(13);
    expect(reminderFromSettings({ ...card, lock_seconds: 500 })?.lockSeconds).toBe(60);
  });
});

describe("safeLogo", () => {
  it("takes inline images and https pictures only", () => {
    expect(safeLogo("data:image/svg+xml;base64,PHN2Zz4=")).toBe("data:image/svg+xml;base64,PHN2Zz4=");
    expect(safeLogo("https://example.com/logo.png")).toBe("https://example.com/logo.png");
    expect(safeLogo("http://example.com/logo.png")).toBe("");
    expect(safeLogo("javascript:alert(1)")).toBe("");
    expect(safeLogo("data:text/html;base64,AAAA")).toBe("");
  });
});

describe("stopCountdown", () => {
  const at = (y: number, m: number, d: number, h = 12) => new Date(y, m - 1, d, h);

  it("counts the calendar days left to the stop date", () => {
    expect(stopCountdown("2026-12-20", at(2026, 12, 8))).toEqual({ days: 12, date: "20/12/2026" });
    expect(stopCountdown("2026-12-20", at(2026, 12, 8, 0))).toEqual({ days: 12, date: "20/12/2026" });
    expect(stopCountdown("2026-12-20", at(2026, 12, 8, 23))).toEqual({ days: 12, date: "20/12/2026" });
    expect(stopCountdown("2026-12-20", at(2026, 12, 19))?.days).toBe(1);
    expect(stopCountdown("2026-12-20", at(2026, 12, 20))?.days).toBe(0);
    expect(stopCountdown("2027-01-02", at(2026, 12, 31))?.days).toBe(2);
    expect(stopCountdown("2027-03-30", at(2027, 3, 20))?.days).toBe(10);
  });

  it("stays at 0 past the date", () => {
    expect(stopCountdown("2026-12-20", at(2027, 1, 5))?.days).toBe(0);
  });

  it("is null without a readable date", () => {
    for (const bad of ["", "20/12/2026", "soon"]) expect(stopCountdown(bad, at(2026, 12, 8))).toBeNull();
    expect(reminderFromSettings({ ...card, stop_date: "20/12/2026" })?.stopDate).toBe("");
    expect(reminderFromSettings({ ...card, stop_date: 5 })?.stopDate).toBe("");
  });
});

describe("unpaidFor", () => {
  const at = (y: number, m: number, d: number, h = 12) => new Date(y, m - 1, d, h);

  it("counts 02/11/2026 to 13/12/2026 as 1 month and 11 days, whatever the hour", () => {
    for (const h of [0, 12, 23]) expect(unpaidFor("2026-11-02", at(2026, 12, 13, h))).toEqual({ months: 1, days: 11 });
  });

  it("goes up by the calendar", () => {
    expect(unpaidFor("2026-11-02", at(2026, 11, 2))).toEqual({ months: 0, days: 0 });
    expect(unpaidFor("2026-11-02", at(2026, 11, 3))).toEqual({ months: 0, days: 1 });
    expect(unpaidFor("2026-11-02", at(2026, 12, 1))).toEqual({ months: 0, days: 29 });
    expect(unpaidFor("2026-11-02", at(2026, 12, 2))).toEqual({ months: 1, days: 0 });
    expect(unpaidFor("2026-11-02", at(2027, 1, 1))).toEqual({ months: 1, days: 30 });
    expect(unpaidFor("2026-11-02", at(2027, 1, 2))).toEqual({ months: 2, days: 0 });
    expect(unpaidFor("2026-11-02", at(2027, 11, 5))).toEqual({ months: 12, days: 3 });
  });

  it("takes a month after the 31st as the end of a short month", () => {
    expect(unpaidFor("2027-01-31", at(2027, 2, 28))).toEqual({ months: 1, days: 0 });
    expect(unpaidFor("2027-01-31", at(2027, 3, 1))).toEqual({ months: 1, days: 1 });
    expect(unpaidFor("2027-01-31", at(2027, 3, 31))).toEqual({ months: 2, days: 0 });
    expect(unpaidFor("2028-01-31", at(2028, 2, 29))).toEqual({ months: 1, days: 0 });
  });

  it("never goes backwards day to day over two years", () => {
    let prev = -1;
    for (let i = 0; i < 730; i++) {
      const span = unpaidFor("2026-01-31", at(2026, 1, 31 + i))!;
      const total = span.months * 100 + span.days;
      expect(span.days).toBeLessThan(31);
      expect(total).toBeGreaterThan(prev);
      prev = total;
    }
  });

  it("is null before the date or without a readable one", () => {
    expect(unpaidFor("2026-12-20", at(2026, 12, 13))).toBeNull();
    for (const bad of ["", "02/11/2026", "soon", "2026-13-01"]) expect(unpaidFor(bad, at(2026, 12, 13))).toBeNull();
    expect(reminderFromSettings({ ...card, unpaid_since: "02/11/2026" })?.unpaidSince).toBe("");
    expect(reminderFromSettings({ ...card, unpaid_since: " 2026-11-02 " })?.unpaidSince).toBe("2026-11-02");
  });
});

describe("reminderSubtitle", () => {
  const r = reminderFromSettings({ ...card, subtitle: "Unpaid: $41.82" })!;
  const on = (since: string, now: Date) => reminderSubtitle({ ...r, unpaidSince: since }, now);

  it("counts one more month due on every 13th", () => {
    expect(on("2026-11-02", new Date(2026, 10, 2))).toBe("1 month due");
    expect(on("2026-11-02", new Date(2026, 10, 12))).toBe("1 month due");
    expect(on("2026-11-02", new Date(2026, 10, 13))).toBe("1 month due");
    expect(on("2026-11-02", new Date(2026, 11, 9))).toBe("1 month due");
    expect(on("2026-11-02", new Date(2026, 11, 12, 23))).toBe("1 month due");
    expect(on("2026-11-02", new Date(2026, 11, 13, 0))).toBe("2 months due");
    expect(on("2026-11-02", new Date(2026, 11, 14))).toBe("2 months due");
    expect(on("2026-11-02", new Date(2027, 0, 12))).toBe("2 months due");
    expect(on("2026-11-02", new Date(2027, 0, 13))).toBe("3 months due");
    expect(on("2026-11-20", new Date(2026, 11, 12))).toBe("1 month due");
    expect(on("2026-11-20", new Date(2026, 11, 13))).toBe("1 month due");
    expect(on("2026-11-20", new Date(2027, 0, 13))).toBe("2 months due");
    expect(on("2026-11-13", new Date(2026, 10, 13))).toBe("1 month due");
    expect(on("2026-11-13", new Date(2026, 11, 13))).toBe("2 months due");
  });

  it("matches counting the 13ths one by one, over hundreds of days", () => {
    const slow = (since: Date, now: Date) => {
      let n = 0;
      for (const d = new Date(since); d <= now; d.setDate(d.getDate() + 1)) if (d.getDate() === 13) n++;
      return Math.max(1, n);
    };
    const iso = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
    for (let i = 0; i < 400; i++) {
      const since = new Date(2026, 0, 1 + ((i * 37) % 700));
      const now = new Date(since.getFullYear(), since.getMonth(), since.getDate() + ((i * 53) % 500), 15);
      expect(monthsDue(iso(since), now), `${iso(since)} -> ${iso(now)}`).toBe(slow(since, now));
    }
    expect(monthsDue("", new Date())).toBe(0);
    expect(monthsDue("2027-01-01", new Date(2026, 11, 13))).toBe(0);
  });

  it("keeps kashi's subtitle without a date, or before it", () => {
    expect(on("", new Date(2026, 11, 13))).toBe("Unpaid: $41.82");
    expect(on("2027-01-01", new Date(2026, 11, 13))).toBe("Unpaid: $41.82");
  });

  it("leaves the amount off the checkout card", () => {
    const card13 = (since: string, now: Date) => reminderSubtitle({ ...r, amountDueCents: 4148, unpaidSince: since }, now);
    expect(card13("2026-11-02", new Date(2026, 11, 13))).toBe("2 months due");
    expect(card13("", new Date(2026, 11, 13))).toBe("Unpaid: $41.82");
  });

  it("leads the sync row with the amount due, with the months due in brackets", () => {
    const due = (since: string, now: Date) => reminderSubtitle({ ...r, amountDueCents: 4148, unpaidSince: since }, now, true);
    expect(due("2026-11-02", new Date(2026, 11, 13))).toBe("41.48$ (2 months due)");
    expect(due("2026-11-02", new Date(2026, 11, 9))).toBe("41.48$ (1 month due)");
    expect(due("", new Date(2026, 11, 13))).toBe("41.48$ due");
    expect(due("2027-01-01", new Date(2026, 11, 13))).toBe("41.48$ due");
    expect(reminderSubtitle({ ...r, amountDueCents: 8000, unpaidSince: "" }, new Date(), true)).toBe("80.00$ due");
    expect(reminderSubtitle({ ...r, amountDueCents: 5, unpaidSince: "" }, new Date(), true)).toBe("0.05$ due");
    expect(reminderSubtitle({ ...r, amountDueCents: 0, unpaidSince: "2026-11-02" }, new Date(2026, 11, 13), true)).toBe("2 months due");
  });

  it("the sync row shows the amount the checkout card leaves off", () => {
    const out = syncLightWithReminder(
      { rows: [], tone: "ok", icon: "", word: "", sub: "", title: "", spinner: { on: false, pct: null } } as unknown as Summary,
      { ...r, unpaidSince: "2026-11-02", amountDueCents: 4148 },
      { word: "Hosting error", title: "t", label: "Server hosting", value: "Unpaid" },
      new Date(2026, 11, 13),
    );
    expect(out.rows[0]?.detail).toBe("41.48$ (2 months due)");
  });

  it("the sync light's row says the same", () => {
    const out = syncLightWithReminder(
      { rows: [], tone: "ok", icon: "", word: "", sub: "", title: "", spinner: { on: false, pct: null } } as unknown as Summary,
      { ...r, unpaidSince: "2026-11-02" },
      { word: "Hosting error", title: "t", label: "Server hosting", value: "Unpaid" },
      new Date(2026, 11, 13),
    );
    expect(out.rows[0]?.detail).toBe("2 months due");
  });
});

describe("canClose", () => {
  it("only once the countdown is over", () => {
    expect(canClose(3)).toBe(false);
    expect(canClose(1)).toBe(false);
    expect(canClose(0)).toBe(true);
  });
});

describe("syncLightWithReminder", () => {
  const words = { word: "Payment due", title: "Unpaid", label: "Server hosting", value: "Unpaid" };
  const rows = [{ key: "internet", label: "Internet", state: "ok", value: "Connected", detail: "" }] as Summary["rows"];
  const synced = {
    tone: "ok", icon: "mdi-cloud-check-variant", word: "Synced", sub: "", title: "All synced", spinner: { on: false, pct: null },
    internetIcon: "", internetTone: "ok", liveIcon: "", liveTone: "ok", rows,
  } as Summary;
  const on = reminderFromSettings(card);

  it("turns Synced into Payment due and adds the red hosting row first", () => {
    const out = syncLightWithReminder(synced, on, words);
    expect(out).toMatchObject({ tone: "bad", icon: "mdi-cloud-alert-outline", word: "Payment due", title: "Unpaid" });
    expect(out.rows.map((r) => r.key)).toEqual(["payment", "internet"]);
    expect(out.rows[0]).toEqual({ key: "payment", label: "Server hosting", state: "bad", value: "Unpaid", detail: "2 months unpaid: $80" });
    expect(out.rows[1]).toEqual(rows[0]);
  });

  it("leaves the light alone while the reminder is off", () => {
    expect(syncLightWithReminder(synced, null, words)).toBe(synced);
  });

  it("says Hosting error whatever sync is doing, and keeps the true rows", () => {
    const busy = { ...synced, tone: "busy", word: "Sending", sub: "3/21", spinner: { on: true, pct: null } } as Summary;
    const bad = { ...synced, tone: "bad", word: "No central", sub: "2 waiting", icon: "mdi-cloud-off-outline" } as Summary;
    const attention = { ...synced, tone: "attention", word: "Waiting" } as Summary;
    const spinningOk = { ...synced, spinner: { on: true, pct: 40 } } as Summary;
    for (const s of [synced, busy, bad, attention, spinningOk]) {
      const out = syncLightWithReminder(s, on, words);
      expect(out).toMatchObject({ tone: "bad", icon: "mdi-cloud-alert-outline", word: "Payment due", sub: "", title: "Unpaid", spinner: { on: false, pct: null } });
      expect(out.rows).toEqual([expect.objectContaining({ key: "payment", state: "bad" }), ...s.rows]);
      expect(s.word).not.toBe("Payment due"); // the input is left as it was
    }
  });
});
