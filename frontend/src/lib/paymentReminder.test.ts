import { describe, expect, it } from "vitest";
import type { Summary } from "./linkStatus";
import { canClose, reminderFromSettings, safeLogo, syncLightWithReminder } from "./paymentReminder";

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

  it("still shows work in progress and real sync problems as they are, with the hosting row", () => {
    const busy = { ...synced, tone: "busy", word: "Sending", spinner: { on: true, pct: null } } as Summary;
    const bad = { ...synced, tone: "bad", word: "Offline" } as Summary;
    const attention = { ...synced, tone: "attention", word: "Waiting" } as Summary;
    const spinningOk = { ...synced, spinner: { on: true, pct: 40 } } as Summary;
    for (const s of [busy, bad, attention, spinningOk]) {
      const out = syncLightWithReminder(s, on, words);
      expect({ ...out, rows: s.rows }).toEqual(s);
      expect(out.rows[0]?.key).toBe("payment");
    }
  });
});
