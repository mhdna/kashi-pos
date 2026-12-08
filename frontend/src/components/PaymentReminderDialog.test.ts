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
  lock_seconds: 3,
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
    expect(button().textContent).toContain("Close (3)");
    expect(button().disabled).toBe(true);
    button().click();
    await nextTick();
    expect((wrapper.vm as any).open).toBe(true);

    // Escape doesn't close it either.
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    await nextTick();
    expect((wrapper.vm as any).open).toBe(true);

    vi.advanceTimersByTime(2000);
    await nextTick();
    expect(button().textContent).toContain("Close (1)");
    expect(button().disabled).toBe(true);

    vi.advanceTimersByTime(1000);
    await nextTick();
    expect(button().disabled).toBe(false);
    button().click();
    await nextTick();
    expect((wrapper.vm as any).open).toBe(false);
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
    vi.advanceTimersByTime(3000);
    await nextTick();
    (wrapper.vm as any).show(card);
    await nextTick();
    expect((q("[data-test=reminder-close]") as HTMLButtonElement).disabled).toBe(true);
    wrapper.unmount();
  });
});
