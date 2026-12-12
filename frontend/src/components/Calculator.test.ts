// @vitest-environment happy-dom
//
// The calculator with the real UI kit and the Wails backend mocked: a sale
// paid in dollars and LL with LL change back, in sale, exchange and
// settlement mode. What it shows as paid, and the LL it sends, must be what
// checkout records (tx_invoice.go, lib/cashPayments.ts).
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import ui from "@/ui";

vi.mock("../../wailsjs/go/main/App", () => ({
  ListCurrencies: vi.fn(),
  ListCheckoutCouponTypes: vi.fn(),
  ListPaymentMethods: vi.fn(),
  QuotePaymentStatusPicked: vi.fn(),
  QuoteSettlementPaymentStatus: vi.fn(),
  QuoteExchangePaymentStatus: vi.fn(),
}));
vi.mock("../../wailsjs/runtime/runtime", () => ({ EventsOn: vi.fn(() => () => {}) }));
vi.mock("@/lib/display", async () => {
  const { ref } = await import("vue");
  const calculatorTotalCurrency = ref("USD");
  return {
    calculatorTotalCurrency,
    setCalculatorTotalCurrency: (code: string) => (calculatorTotalCurrency.value = code),
  };
});

import {
  ListCheckoutCouponTypes,
  ListCurrencies,
  ListPaymentMethods,
  QuoteExchangePaymentStatus,
  QuotePaymentStatusPicked,
  QuoteSettlementPaymentStatus,
} from "../../wailsjs/go/main/App";
import Calculator from "./Calculator.vue";

const READY = { diffCents: 0, isPaidInFull: true, isCashRounded: false, checkoutReady: true };

let wrapper: VueWrapper<any> | null = null;

beforeEach(() => {
  vi.mocked(ListPaymentMethods).mockResolvedValue([
    { id: 1, name: "Cash $$", currencyCode: "USD" },
    { id: 2, name: "Cash LL", currencyCode: "LBP" },
  ] as any);
  vi.mocked(ListCurrencies).mockResolvedValue([
    { code: "USD", symbol: "$", unitsPerUsd: 1, cashRoundingUnit: 1, isActive: true, isDefault: false },
    { code: "LBP", symbol: "LL", unitsPerUsd: 90000, cashRoundingUnit: 10000, isActive: true, isDefault: false },
  ] as any);
  vi.mocked(ListCheckoutCouponTypes).mockResolvedValue([] as any);
  vi.mocked(QuotePaymentStatusPicked).mockResolvedValue(READY as any);
  vi.mocked(QuoteExchangePaymentStatus).mockResolvedValue(READY as any);
  vi.mocked(QuoteSettlementPaymentStatus).mockResolvedValue(READY as any);
});

afterEach(() => {
  wrapper?.unmount();
  wrapper = null;
  vi.clearAllMocks();
  document.body.innerHTML = "";
});

const MODES = {
  sale: { itemsJson: '[{"code":"SKU-4160","qty":1}]', hasItems: true },
  exchange: { itemsJson: '[{"code":"A","qty":-1},{"code":"SKU-4160","qty":1}]', hasItems: true, exchangeMode: true, exchangeOriginalInvoiceId: 7 },
  settlement: { settlementInvoiceId: 9, hasItems: true },
} as const;

async function mountCalculator(mode: keyof typeof MODES) {
  wrapper = mount(Calculator, {
    props: { totalCents: 4156, roundingMode: "half_up", roundingCurrency: "LBP", overchangeConfirmationEnabled: true, ...MODES[mode] },
    global: { plugins: [ui] },
    attachTo: document.body,
  });
  await flushPromises();
  return wrapper;
}

// The cashier types an amount and taps a payment method ("" taps it with
// nothing typed, which fills in what's left).
async function pay(w: VueWrapper<any>, method: string, typed: string) {
  w.vm.restoreHoldState({ ...w.vm.holdState(), currentInput: typed, activeMethod: method });
  w.vm.selectMethodAndConfirm(method);
  await flushPromises();
}

// SA/CT/2026/03167 at Centro: $41.56, paid $40 and LL 200,000, LL 60,000 back.
describe.each(Object.keys(MODES) as (keyof typeof MODES)[])("Calculator in %s mode", (mode) => {
  it("LL 60,000 back on $40 + LL 200,000 is exactly paid, with no 'too much change' prompt", async () => {
    const w = await mountCalculator(mode);
    await pay(w, "Cash $$", "40");
    await pay(w, "Cash LL", "200000");
    expect(w.vm.diff).toBeCloseTo(0.66, 5);

    await pay(w, "Cash LL", "");
    expect(document.body.textContent).not.toContain("Confirm change amount");
    expect(w.vm.diff).toBe(0);
    expect(w.text()).toContain("Paid");

    const sent = JSON.parse(w.vm.paymentsJSON);
    expect(sent).toEqual([
      { accountId: 1, amountCents: 4000, entryType: "payment" },
      { accountId: 2, amountCents: 222, entryType: "payment", amountUnits: 200000 },
      { accountId: 2, amountCents: -67, entryType: "change", amountUnits: 60000 },
    ]);
  });

  it("asks the backend with the LL it will record", async () => {
    const w = await mountCalculator(mode);
    await pay(w, "Cash LL", "200000");
    const quote =
      mode === "sale" ? QuotePaymentStatusPicked : mode === "exchange" ? QuoteExchangePaymentStatus : QuoteSettlementPaymentStatus;
    const calls = vi.mocked(quote).mock.calls;
    const lastPayments = JSON.parse(String(calls[calls.length - 1]!.find((arg) => typeof arg === "string" && arg.includes("accountId"))));
    expect(lastPayments.at(-1)).toMatchObject({ accountId: 2, amountUnits: 200000 });
  });

  it("still asks before giving more LL back than is owed", async () => {
    const w = await mountCalculator(mode);
    await pay(w, "Cash $$", "40");
    await pay(w, "Cash LL", "200000");
    await pay(w, "Cash LL", "70000");
    expect(document.body.textContent).toContain("Confirm change amount");
  });
});

// The invoice total on the card: only while the big number is something else.
describe("Calculator shows the invoice total only when the big number is not it", () => {
  const total = () => wrapper!.find("[data-test=invoice-total]");

  it("nothing paid: the card shows the total itself, so no Total label", async () => {
    const w = await mountCalculator("sale");
    expect(total().exists()).toBe(false);
    expect(w.text()).toContain("$41.56");
  });

  it("part paid: the card shows what is left and the label keeps the total", async () => {
    const w = await mountCalculator("sale");
    vi.mocked(QuotePaymentStatusPicked).mockResolvedValue({ ...READY, diffCents: -1156, isPaidInFull: false, checkoutReady: false } as any);
    await pay(w, "Cash $$", "30");
    expect(w.vm.diff).toBeCloseTo(-11.56, 5);
    expect(total().text()).toBe("Total $41.56");
    expect(w.text()).toContain("$11.56");
  });

  it("paid in full: Paid, with the total still on the card", async () => {
    const w = await mountCalculator("sale");
    await pay(w, "Cash $$", "41.56");
    expect(w.vm.diff).toBe(0);
    expect(w.text()).toContain("Paid");
    expect(total().text()).toBe("Total $41.56");
  });

  it("a settlement change that starts from what was paid keeps the total", async () => {
    const w = await mountCalculator("settlement");
    await pay(w, "Cash $$", "20");
    expect(total().text()).toBe("Total $41.56");
  });

  it("an exchange never shows it", async () => {
    const w = await mountCalculator("exchange");
    await pay(w, "Cash $$", "20");
    expect(total().exists()).toBe(false);
  });
});

// + and - on the keypad pick the next amount's direction by hand.
// The + and - keys are hidden for now (commented out in Calculator.vue); their
// tests wait here for them to come back.
describe.skip("Calculator + and - keys", () => {
  const key = (sel: string) => document.body.querySelector<HTMLElement>(`[data-test="${sel}"]`)!;
  const digit = (d: string) =>
    [...document.body.querySelectorAll<HTMLElement>(".keypad-number")].find((b) => b.textContent?.trim() === d)!;

  it("after $100 on a $41.56 sale, + 3 adds $3 given instead of $3 change", async () => {
    const w = await mountCalculator("sale");
    await pay(w, "Cash $$", "100");
    key("keypad-plus").click();
    await flushPromises();
    expect(key("keypad-plus").getAttribute("aria-pressed")).toBe("true");
    expect(key("keypad-plus").classList).toContain("calculator-sign--plus-on");
    digit("3").click();
    await flushPromises();
    expect(key("calculator-display").textContent).toBe("+3");
    w.vm.selectMethodAndConfirm("Cash $$");
    await flushPromises();
    expect(JSON.parse(w.vm.paymentsJSON)).toEqual([
      { accountId: 1, amountCents: 10000, entryType: "payment" },
      { accountId: 1, amountCents: 300, entryType: "payment" },
    ]);
    // One amount only: the key lets go and the till decides again.
    expect(key("keypad-plus").getAttribute("aria-pressed")).toBe("false");
  });

  it("- before an amount takes it off as change even while money is still owed", async () => {
    const w = await mountCalculator("sale");
    await pay(w, "Cash $$", "40");
    key("keypad-minus").click();
    digit("5").click();
    await flushPromises();
    expect(key("calculator-display").textContent).toBe("−5");
    expect(key("keypad-minus").classList).toContain("calculator-sign--minus-on");
    w.vm.selectMethodAndConfirm("Cash $$");
    await flushPromises();
    expect(JSON.parse(w.vm.paymentsJSON).at(-1)).toEqual({ accountId: 1, amountCents: -500, entryType: "change" });
  });

  it("pressing the same key again turns it off, and Clear drops it", async () => {
    await mountCalculator("sale");
    key("keypad-plus").click();
    await flushPromises();
    key("keypad-plus").click();
    await flushPromises();
    expect(key("keypad-plus").getAttribute("aria-pressed")).toBe("false");
    key("keypad-minus").click();
    await flushPromises();
    document.body.querySelector<HTMLElement>(".calculator-display-clear")!.click();
    await flushPromises();
    expect(key("keypad-minus").getAttribute("aria-pressed")).toBe("false");
  });
});

// A sale's payment check is priced with the deals the cashier picked, so the
// calculator never says "paid" on a total checkout wouldn't charge.
describe("Calculator + and - keys are hidden", () => {
  it("shows neither", async () => {
    const { readFileSync } = await import("node:fs");
    const { resolve } = await import("node:path");
    const src = readFileSync(resolve(process.cwd(), "src/components/Calculator.vue"), "utf8");
    const live = src.replace(/<!--[\s\S]*?-->/g, "");
    expect(live).not.toContain('data-test="keypad-plus"');
    expect(live).not.toContain('data-test="keypad-minus"');
  });
});

describe("Calculator passes the picked deals to the payment check", () => {
  it("sends them, and asks again when they change", async () => {
    wrapper = mount(Calculator, {
      props: { totalCents: 4156, roundingMode: "half_up", roundingCurrency: "LBP", overchangeConfirmationEnabled: true, ...MODES.sale, picksJson: '["students"]' },
      global: { plugins: [ui] },
      attachTo: document.body,
    });
    await flushPromises();
    await pay(wrapper as VueWrapper<any>, "Cash $$", "40");
    const calls = vi.mocked(QuotePaymentStatusPicked).mock.calls;
    expect(calls.at(-1)![3]).toBe('["students"]');
    const before = calls.length;
    await wrapper.setProps({ picksJson: "" });
    await new Promise((r) => setTimeout(r, 400));
    await flushPromises();
    expect(vi.mocked(QuotePaymentStatusPicked).mock.calls.length).toBeGreaterThan(before);
    expect(vi.mocked(QuotePaymentStatusPicked).mock.calls.at(-1)![3]).toBe("");
  });
});

// Coupons come from kashi only. With none there, the Coupon button opens a
// dialog that says so and offers nothing to add.
describe("Calculator coupon dialog", () => {
  const body = () => document.body.textContent ?? "";

  it("no coupons from kashi: says No coupons found, no type picker, no Add button", async () => {
    const w = await mountCalculator("sale");
    await w.vm.openCouponDialog();
    await flushPromises();
    expect(ListCheckoutCouponTypes).toHaveBeenCalled();
    expect(body()).toContain("No coupons found");
    expect(body()).not.toContain("Add coupon");
    expect(body()).not.toContain("Coupon type");
    expect(JSON.parse(w.vm.paymentsJSON)).toEqual([]);
  });

  it("a coupon from kashi: offers it with the Add button, no empty message", async () => {
    vi.mocked(ListCheckoutCouponTypes).mockResolvedValue([
      { id: 5, name: "Gift 50", valueCents: 5000, currencyCode: "USD", isActive: true, referenceOnly: false, calculateOnCheckout: false, codeRequired: true },
    ] as any);
    const w = await mountCalculator("sale");
    await w.vm.openCouponDialog();
    await flushPromises();
    expect(body()).not.toContain("No coupons found");
    expect(body()).toContain("Add coupon");
  });

  it("the list failing to load counts as no coupons", async () => {
    vi.mocked(ListCheckoutCouponTypes).mockRejectedValue(new Error("db"));
    const w = await mountCalculator("sale");
    await w.vm.openCouponDialog();
    await flushPromises();
    expect(body()).toContain("No coupons found");
  });
});
