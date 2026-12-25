// @vitest-environment happy-dom
//
// Check Out on the real sale screen, its parts stubbed: one sale however often
// it is tapped, and nothing scanned meanwhile is lost with the paid cart.
import { flushPromises, shallowMount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h, nextTick, ref } from "vue";

vi.hoisted(() => {
  const kept = new Map<string, string>();
  Object.defineProperty(globalThis, "localStorage", { configurable: true, value: {
    getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v),
    removeItem: (k: string) => void kept.delete(k), clear: () => kept.clear(),
  } });
});
vi.mock("../../wailsjs/go/main/App", async (original) => {
  const real = (await original()) as Record<string, unknown>;
  return Object.fromEntries(Object.keys(real).map((name) => [name, vi.fn(async () => null)]));
});
vi.mock("../../wailsjs/runtime/runtime", () => ({ EventsOn: () => () => {}, EventsEmit: () => {} }));
vi.mock("@/lib/sound", () => ({
  playClickSound: vi.fn(), playErrorSound: vi.fn(), playSuccessSound: vi.fn(), playWarningSound: vi.fn(),
}));

import * as App from "../../wailsjs/go/main/App";
import ActionBar from "@/components/ActionBar.vue";
import { useClient } from "@/composables/useClient";
import { useSalesperson } from "@/composables/useSalesperson";
import ui from "@/ui";
import Home from "./home.vue";

const api = App as unknown as Record<string, ReturnType<typeof vi.fn>>;
const product = (code: string) => ({ code, barcode: code, name: code, category: "", price: 10, discount: 0, qty: 1 });

let cart: ReturnType<typeof ref<any[]>>;
let closeReminder: (() => void) | null;
const InvoiceItems = defineComponent({
  setup(_, { expose }) {
    expose({
      items: cart, flushChanges: async () => true, applyListPricing() {}, applyRemoteOverrides() {},
      addItem: (item: any) => cart.value!.push(item), clearItems: () => (cart.value = []),
    });
    return () => h("div");
  },
});
const Calculator = defineComponent({
  setup(_, { expose }) {
    expose({ checkoutReady: true, paymentsJSON: "[]", cashTotalCents: 0, clearAll() {}, holdState: () => ({}), restoreHoldState() {} });
    return () => h("div");
  },
});
const reminderShows = vi.fn();
const PaymentReminderDialog = defineComponent({
  setup(_, { expose }) {
    expose({
      open: false,
      show: () => (reminderShows(), closeReminder === null ? Promise.resolve() : new Promise<void>((r) => (closeReminder = r))),
    });
    return () => h("div");
  },
});

const KTextField = defineComponent({
  name: "KTextField", props: ["modelValue"], emits: ["update:modelValue"],
  setup(_, { expose }) {
    expose({ focus() {}, blur() {} });
    return () => h("input", { "data-test": "field" });
  },
});

let wrapper: ReturnType<typeof shallowMount>;
async function open() {
  wrapper = shallowMount(Home as any, { global: { plugins: [ui], stubs: { InvoiceItems, Calculator, PaymentReminderDialog, KTextField }, renderStubDefaultSlot: true } });
  await flushPromises();
  useClient().setClient({ id: 5, name: "Maya", phone: "" } as any);
  useSalesperson().selectedSalesperson.value = { id: 1, fullName: "Lama" } as any;
  cart.value = [product("shirt")];
  await nextTick();
  await vi.waitFor(() => expect(wrapper.findComponent(ActionBar).props("canCheckout")).toBe(true));
}
const tap = () => wrapper.findComponent(ActionBar).vm.$emit("checkout");
async function scan(code: string) {
  api.FindProductsForScan!.mockResolvedValueOnce([product(code)]);
  const field = wrapper.findAllComponents(KTextField).find((f) => String(f.attributes("placeholder")).includes("barcode"))!;
  field.vm.$emit("update:modelValue", code);
  await nextTick();
  await field.trigger("keydown", { key: "Enter" });
  await flushPromises();
}
const codes = () => cart.value!.map((i) => i.code);
const soldCodes = () => api.CheckoutInvoicePicked!.mock.calls.map((c) => JSON.parse(c[0]).map((i: any) => i.code));

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  cart = ref<any[]>([]);
  closeReminder = null;
  api.QuoteInvoiceTotalPicked!.mockResolvedValue({ grandTotalCents: 1000, lines: [] });
});
afterEach(() => wrapper?.unmount());

describe("Check Out", () => {
  it("makes one sale when tapped again while the first is saving", async () => {
    await open();
    let save!: (r: any) => void;
    api.CheckoutInvoicePicked!.mockReturnValue(new Promise((r) => (save = r)));
    tap();
    tap();
    await flushPromises();
    tap();
    await flushPromises();
    expect(soldCodes()).toEqual([["shirt"]]);
    expect(wrapper.find(".home-panes--saving").exists()).toBe(true);
    save({ invoiceCode: "SA/CT/2026/1" });
    await flushPromises();
    expect(codes()).toEqual([]);
    expect(wrapper.find(".home-panes--saving").exists()).toBe(false);
  });

  it("keeps an item scanned while saving for the next sale", async () => {
    await open();
    let save!: (r: any) => void;
    api.CheckoutInvoicePicked!.mockReturnValue(new Promise((r) => (save = r)));
    tap();
    await flushPromises();
    await scan("socks");
    save({ invoiceCode: "SA/CT/2026/1" });
    await flushPromises();
    expect(soldCodes()).toEqual([["shirt"]]);
    expect(codes()).toEqual(["socks"]);
  });

  it("keeps an item scanned while the reminder card waits", async () => {
    closeReminder = () => {};
    await open();
    api.CheckoutInvoicePicked!.mockResolvedValue({ invoiceCode: "SA/CT/2026/1" });
    tap();
    await flushPromises();
    await scan("socks");
    tap();
    await flushPromises();
    expect(reminderShows).toHaveBeenCalledTimes(1);
    expect(soldCodes()).toEqual([]);
    closeReminder!();
    await flushPromises();
    expect(soldCodes()).toEqual([["shirt"]]);
    expect(codes()).toEqual(["socks"]);
  });

  it("gives the cart back, with what was scanned, when checkout fails, and can try again", async () => {
    await open();
    let refuse!: (e: any) => void;
    api.CheckoutInvoicePicked!.mockReturnValueOnce(new Promise((_, r) => (refuse = r)));
    tap();
    await flushPromises();
    await scan("socks");
    refuse("no open shift");
    await flushPromises();
    expect(codes()).toEqual(["shirt", "socks"]);
    expect(wrapper.find(".home-panes--saving").exists()).toBe(false);
    await vi.waitFor(() => expect(wrapper.findComponent(ActionBar).props("canCheckout")).toBe(true));
    api.CheckoutInvoicePicked!.mockResolvedValue({ invoiceCode: "SA/CT/2026/1" });
    tap();
    await flushPromises();
    expect(soldCodes()).toEqual([["shirt"], ["shirt", "socks"]]);
  });
});
