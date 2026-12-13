// @vitest-environment happy-dom
//
// The after-checkout "please pay" card: what the cashier sees, and that it
// can't be closed before its lock runs out.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { nextTick } from "vue";
import ui from "@/ui";
import PaymentReminderDialog from "./PaymentReminderDialog.vue";
import { reminderFromSettings } from "@/lib/paymentReminder";

const card = reminderFromSettings({
  enabled: true,
  logo: "data:image/png;base64,AAAA",
  badge: "CANCELLATION WARNING",
  title: "VPS hosting",
  subtitle: "2 months unpaid: $80",
  message: "Past due since 01/11/2026",
  lock_seconds: 3, // raised to the 10-second least wait
});

function mountDialog() {
  return mount(PaymentReminderDialog, { global: { plugins: [ui] }, attachTo: document.body });
}

const q = (sel: string) => document.querySelector(sel) as HTMLElement | null;

describe("PaymentReminderDialog", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => {
    vi.useRealTimers();
    document.body.innerHTML = "";
  });

  it("shows kashi's card and only lets the cashier close it after the lock", async () => {
    const wrapper = mountDialog();
    (wrapper.vm as any).show(card);
    await nextTick();
    expect(q("[data-test=reminder-badge]")?.textContent).toContain("CANCELLATION WARNING");
    expect(q("[data-test=reminder-title]")?.textContent).toBe("VPS hosting");
    expect(q("[data-test=reminder-subtitle]")?.textContent).toBe("2 months unpaid: $80");
    expect(q("[data-test=reminder-message]")?.textContent).toBe("Past due since 01/11/2026");
    expect(q("[data-test=reminder-logo]")?.getAttribute("src")).toBe("data:image/png;base64,AAAA");

    const button = () => q("[data-test=reminder-close]") as HTMLButtonElement;
    const spinning = () => button().querySelector(".k-progress-circular") !== null;
    expect(spinning()).toBe(true);
    expect(button().textContent).not.toMatch(/\d/);
    expect(button().disabled).toBe(true);
    button().click();
    await nextTick();
    expect((wrapper.vm as any).open).toBe(true);

    // Escape doesn't close it either.
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    await nextTick();
    expect((wrapper.vm as any).open).toBe(true);

    vi.advanceTimersByTime(9000);
    await nextTick();
    expect(spinning()).toBe(true);
    expect(button().disabled).toBe(true);

    vi.advanceTimersByTime(1000);
    await nextTick();
    expect(button().disabled).toBe(false);
    expect(spinning()).toBe(false);
    expect(button().textContent?.trim()).toBe("Close");
    button().click();
    await nextTick();
    expect((wrapper.vm as any).open).toBe(false);
    wrapper.unmount();
  });

  // The checkout awaits show(): nothing is saved or printed before the
  // cashier closes the card.
  it("lets the checkout go on only once the card is closed", async () => {
    const wrapper = mountDialog();
    let closed = false;
    void (wrapper.vm as any).show(card).then(() => (closed = true));
    await nextTick();
    vi.advanceTimersByTime(9000);
    await Promise.resolve();
    expect(closed).toBe(false);
    (q("[data-test=reminder-close]") as HTMLButtonElement).click();
    await Promise.resolve();
    expect(closed).toBe(false);
    vi.advanceTimersByTime(1000);
    await nextTick();
    (q("[data-test=reminder-close]") as HTMLButtonElement).click();
    await nextTick();
    await Promise.resolve();
    expect(closed).toBe(true);
    wrapper.unmount();
  });

  it("lets the checkout go on at once while the reminder is off", async () => {
    const wrapper = mountDialog();
    let closed = false;
    void (wrapper.vm as any).show(null).then(() => (closed = true));
    await Promise.resolve();
    expect(closed).toBe(true);
    wrapper.unmount();
  });

  it("counts how long it has been unpaid from kashi's date, as of when it opens", async () => {
    const wrapper = mountDialog();
    vi.setSystemTime(new Date(2026, 11, 13, 15));
    (wrapper.vm as any).show({ ...card, unpaidSince: "2026-11-02" });
    await nextTick();
    expect(q("[data-test=reminder-subtitle]")?.textContent).toBe("2 months due");
  });

  it("shows how long it has been due, never the amount", async () => {
    const wrapper = mountDialog();
    vi.setSystemTime(new Date(2026, 11, 13, 15));
    (wrapper.vm as any).show({ ...card, unpaidSince: "2026-11-02", amountDueCents: 4148 });
    await nextTick();
    expect(q("[data-test=reminder-subtitle]")?.textContent).toBe("2 months due");
    expect(q("[data-test=payment-reminder]")?.textContent).not.toContain("41.48");
    wrapper.unmount();
  });

  it("counts the days down to kashi's stop date", async () => {
    const wrapper = mountDialog();
    const say = async (now: Date, stop: string) => {
      vi.setSystemTime(now);
      (wrapper.vm as any).show({ ...card, stopDate: stop });
      await nextTick();
      return q("[data-test=reminder-stop]")?.textContent ?? null;
    };
    expect(await say(new Date(2026, 11, 8, 15), "2026-12-20")).toBe("This till stops working in 12 days, on 20/12/2026.");
    expect(await say(new Date(2026, 11, 19, 9), "2026-12-20")).toBe("This till stops working tomorrow, 20/12/2026.");
    expect(await say(new Date(2026, 11, 22, 9), "2026-12-20")).toBe("This till stops working today.");
    expect(await say(new Date(2026, 11, 8, 15), "")).toBeNull();
    wrapper.unmount();
  });

  it("shows nothing while the reminder is off", async () => {
    const wrapper = mountDialog();
    (wrapper.vm as any).show(null);
    await nextTick();
    expect((wrapper.vm as any).open).toBe(false);
    expect(q("[data-test=payment-reminder]")).toBeNull();
    wrapper.unmount();
  });

  it("restarts the lock on the next checkout", async () => {
    const wrapper = mountDialog();
    (wrapper.vm as any).show(card);
    vi.advanceTimersByTime(10000);
    await nextTick();
    (wrapper.vm as any).show(card);
    await nextTick();
    expect((q("[data-test=reminder-close]") as HTMLButtonElement).disabled).toBe(true);
    wrapper.unmount();
  });
});
