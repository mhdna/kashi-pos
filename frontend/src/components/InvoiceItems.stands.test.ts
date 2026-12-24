// @vitest-environment happy-dom
//
// One barcode sold from several stands: each is its own cart line, named on
// it, and each follows its own stand when the lists change.
import { afterEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import ui from "@/ui";

vi.mock("../../wailsjs/go/main/App", () => ({
  ListCategoryIcons: vi.fn().mockResolvedValue([]),
  ListSalespersons: vi.fn().mockResolvedValue([]),
}));
vi.mock("@/lib/display", async () => {
  const { ref } = await import("vue");
  return { animationsEnabled: ref(false) };
});

import InvoiceItems from "./InvoiceItems.vue";

let wrapper: VueWrapper<any> | null = null;
afterEach(() => {
  wrapper?.unmount();
  wrapper = null;
  document.body.innerHTML = "";
});
async function cart(lines: any[]) {
  wrapper = mount(InvoiceItems, { global: { plugins: [ui] }, attachTo: document.body });
  await flushPromises();
  const vm = wrapper.vm as any;
  for (const line of lines) vm.addItem(line);
  await flushPromises();
  return vm;
}
const pants = (saleOption: string, discount = 0) => ({
  name: "Lady Pants", code: "CA24", barcode: "111", price: 30, originalPrice: 30, originalDiscount: discount, discount, qty: 1, saleOption,
});
const names = () => Array.from(document.body.querySelectorAll("[data-test=line-sale-option]")).map((el) => el.textContent!.trim());

describe("stands in the cart", () => {
  it("keeps one barcode from two stands on two lines, adding to the right one", async () => {
    const vm = await cart([pants("50% stand", 50), pants("$10 stand"), pants("$10 stand")]);
    expect(vm.items.map((i: any) => [i.saleOption, i.qty, i.discount])).toEqual([["50% stand", 1, 50], ["$10 stand", 2, 0]]);
    expect(names()).toEqual(["$10 stand", "50% stand"]); // newest first
  });

  it("names the stand in plain text, not a chip", async () => {
    await cart([pants("$10 stand")]);
    const el = document.body.querySelector("[data-test=line-sale-option]")!;
    expect(el.closest(".k-chip")).toBeNull();
  });

  it("shows a season as its icon only", async () => {
    await cart([pants("Spring"), pants("Summer", 90)]);
    expect(names()).toEqual([]);
    expect(document.body.querySelectorAll(".invoice-item-sale-option[title]")).toHaveLength(2);
  });

  it("follows its own stand when the list changes", async () => {
    const vm = await cart([pants("50% stand", 50), pants("$10 stand")]);
    vm.applyListPricing([{ barcode: "111", price: 30, discount: 50, saleOptions: [
      { name: "50% stand", discount: 40, dealLabel: "" }, { name: "$10 stand", discount: 0, dealLabel: "$12" },
    ] }]);
    expect(vm.items.map((i: any) => i.discount)).toEqual([40, 0]);
  });
});
