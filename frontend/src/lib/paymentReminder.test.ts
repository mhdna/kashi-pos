import { describe, expect, it } from "vitest";
import type { Summary } from "./linkStatus";
import { canClose, reminderFromSettings, safeLogo, stopCountdown, syncLightWithReminder } from "./paymentReminder";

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
    });
  });

  it("is off for anything that isn't an enabled card", () => {
    for (const off of [undefined, null, "", "x", 1, {}, { ...card, enabled: false }, { ...card, enabled: "true" }]) {
      expect(reminderFromSettings(off)).toBeNull();
    }
  });

  it("keeps the lock between 1 and 60 seconds", () => {
    expect(reminderFromSettings({ ...card, lock_seconds: 0 })?.lockSeconds).toBe(5);
    expect(reminderFromSettings({ ...card, lock_seconds: -5 })?.lockSeconds).toBe(5);
    expect(reminderFromSettings({ ...card, lock_seconds: "abc" })?.lockSeconds).toBe(5);
    expect(reminderFromSettings({ ...card, lock_seconds: 1 })?.lockSeconds).toBe(1);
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

  it("says Payment required whatever sync is doing, and keeps the true rows", () => {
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
