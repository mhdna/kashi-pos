// @vitest-environment happy-dom
//
// The question a product asks before it goes into the cart (its season, or the
// stand it came from), with the choices as the backend really sends them:
// testdata/stand_choices.json is written by stands_test.go.
import { readFileSync } from "node:fs";
import { afterEach, describe, expect, it } from "vitest";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import ui from "@/ui";
import choices from "@/lib/testdata/stand_choices.json";
import { saleOptionGives, saleOptionLook } from "@/lib/saleOptions";
import SaleOptionPicker from "./SaleOptionPicker.vue";

let wrapper: VueWrapper<any> | null = null;
afterEach(() => {
  wrapper?.unmount();
  wrapper = null;
  document.body.innerHTML = "";
});

async function open(saleOptions: any[], over: Record<string, unknown> = {}) {
  wrapper = mount(SaleOptionPicker, {
    props: { modelValue: true, product: { name: "Lady Pants", code: "CA24", color: "Black", size: "M", saleOptions, ...over } },
    global: { plugins: [ui] },
    attachTo: document.body,
  });
  await flushPromises();
  return wrapper;
}
const tiles = () => Array.from(document.body.querySelectorAll<HTMLElement>(".sale-option-tile"));
const text = (el: Element | null | undefined) => el?.textContent?.trim() ?? "";
const shown = () => tiles().map((el) => [text(el.querySelector(".sale-option-name")), text(el.querySelector(".sale-option-gives"))]);

describe("SaleOptionPicker", () => {
  it("shows each stand with what it gives, in the list's order", async () => {
    await open(choices.PANTS);
    expect(shown()).toEqual([["50% stand", "-50%"], ["$10 stand", "$10"]]);
  });

  it("shows the lower shelf price, not the stand's", async () => {
    await open(choices.CHEAP);
    expect(shown()[1]).toEqual(["$10 stand", "$8"]);
  });

  it("shows seasons and a buy 1 get 2", async () => {
    await open(choices.TOP);
    expect(shown()).toEqual([["Summer", "-90%"], ["Winter", "-50%"], ["Spring", "B1G2"]]);
  });

  it("says nothing under a choice that gives nothing", async () => {
    await open([{ name: "Other", discount: 0 }, { name: "Rail", discount: 0, dealLabel: "" }]);
    expect(shown()).toEqual([["Other", ""], ["Rail", ""]]);
    expect(document.body.querySelector(".sale-option-gives")).toBeNull();
  });

  it("hands back the choice tapped, whole", async () => {
    const w = await open(choices.PANTS);
    tiles()[1]!.click();
    await flushPromises();
    expect(w.emitted("select")).toEqual([[choices.PANTS[1]]]);
  });

  it("closes on Cancel without choosing", async () => {
    const w = await open(choices.PANTS);
    Array.from(document.body.querySelectorAll<HTMLElement>("button")).find((b) => text(b) === "Cancel")!.click();
    await flushPromises();
    expect(w.emitted("update:modelValue")).toEqual([[false]]);
    expect(w.emitted("select")).toBeUndefined();
  });

  it("names the variant with commas, leaving out what it lacks", async () => {
    await open(choices.PANTS);
    expect(text(document.body.querySelector("[data-test=sale-option-details]"))).toBe("CA24, Black, M");
    wrapper!.unmount();
    document.body.innerHTML = "";
    await open(choices.PANTS, { color: "", size: undefined });
    expect(text(document.body.querySelector("[data-test=sale-option-details]"))).toBe("CA24");
  });

  it("shows nothing without a product", async () => {
    await open([], {});
    await wrapper!.setProps({ product: null });
    expect(tiles()).toHaveLength(0);
  });

  it("lets a long stand name wrap inside its tile", () => {
    const src = readFileSync("src/components/SaleOptionPicker.vue", "utf8");
    expect(src).toMatch(/\.sale-option-tile \{[^}]*white-space: normal/);
    expect(src).not.toMatch(/[·•—–]|999px/);
  });
});

describe("saleOptions", () => {
  it("prefers the deal over a percent", () => {
    expect(saleOptionGives({ name: "x", discount: 20, dealLabel: "$10" })).toBe("$10");
    expect(saleOptionGives({ name: "x", discount: 20 })).toBe("-20%");
    expect(saleOptionGives({ name: "x", discount: 0 })).toBe("");
  });

  it("gives each season its own look and a stand the plain one", () => {
    const icons = ["Summer", "winter", "SPRING", "$10 stand"].map((n) => saleOptionLook(n).icon);
    expect(new Set(icons).size).toBe(4);
    expect(saleOptionLook("$10 stand").icon).toBe("mdi-tag-outline");
    const registered = readFileSync("src/lib/icons.ts", "utf8");
    for (const icon of icons) expect(registered).toContain(`"${icon}":`);
  });
});
