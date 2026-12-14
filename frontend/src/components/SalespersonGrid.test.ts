// @vitest-environment happy-dom
import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import ui from "@/ui";
import SalespersonGrid from "./SalespersonGrid.vue";

vi.mock("../../wailsjs/go/main/App", () => ({ GetSalespersonViewPhoto: async (id: number) => `data:image/jpeg;base64,${id}` }));

const PEOPLE = [
  { id: 3, fullName: "Ali A" },
  { id: 5, fullName: "Fatima G" },
  { id: 7, fullName: "Mahdi A" },
];

const mountGrid = (props: Record<string, unknown> = {}) =>
  mount(SalespersonGrid, { props: { salespersons: PEOPLE, modelValue: null, ...props }, global: { plugins: [ui] } });

describe("SalespersonGrid", () => {
  it("shows one tile per salesperson: initials over the name", () => {
    const w = mountGrid();
    const tiles = w.findAll("[role=option]");
    expect(tiles.map((t) => t.find(".sp-name").text())).toEqual(["Ali A", "Fatima G", "Mahdi A"]);
    expect(tiles[1]!.text()).toContain("FG");
    expect(w.find("[data-test=sp-default]").exists()).toBe(false);
  });

  it("tells which one is picked", () => {
    const w = mountGrid({ modelValue: 5 });
    const picked = w.findAll("[aria-selected=true]");
    expect(picked).toHaveLength(1);
    expect(picked[0]!.attributes("data-test")).toBe("sp-5");
  });

  it("emits the id of the tile tapped", async () => {
    const w = mountGrid();
    await w.find("[data-test=sp-7]").trigger("click");
    expect(w.emitted("update:modelValue")).toEqual([[7]]);
  });

  it("offers a default tile (id 0) only when given a label, and picks it", async () => {
    const w = mountGrid({ defaultLabel: "Invoice salesperson", modelValue: 0 });
    const def = w.find("[data-test=sp-default]");
    expect(def.text()).toBe("Invoice salesperson");
    expect(def.attributes("aria-selected")).toBe("true");
    expect(w.findAll("[aria-selected=true]")).toHaveLength(1);
    await w.find("[data-test=sp-3]").trigger("click");
    await def.trigger("click");
    expect(w.emitted("update:modelValue")).toEqual([[3], [0]]);
  });

  it("with no default tile, nothing is picked for null and for 0", () => {
    expect(mountGrid({ modelValue: null }).findAll("[aria-selected=true]")).toHaveLength(0);
    expect(mountGrid({ modelValue: 0 }).findAll("[aria-selected=true]")).toHaveLength(0);
  });

  it("lays out three tiles a row unless told otherwise", () => {
    expect(mountGrid().find(".sp-grid").attributes("style")).toContain("--sp-columns: 3");
    expect(mountGrid({ columns: 4 }).find(".sp-grid").attributes("style")).toContain("--sp-columns: 4");
  });

  it("draws smaller tiles when dense", () => {
    expect(mountGrid().find(".sp-grid--dense").exists()).toBe(false);
    expect(mountGrid({ dense: true }).find(".sp-grid--dense").exists()).toBe(true);
  });

  it("shows a person's viewing picture in black and white, initials for the rest", async () => {
    const w = mountGrid({ salespersons: [{ id: 3, fullName: "Ali A", viewPhotoSha: "abc" }, { id: 5, fullName: "Fatima G" }] });
    await flushPromises();
    const img = w.find("[data-test=sp-3] [data-test=staff-photo] img");
    expect(img.attributes("src")).toBe("data:image/jpeg;base64,3");
    expect(w.find("[data-test=sp-5] [data-test=staff-initials]").exists()).toBe(true);
    expect(w.find("[data-test=sp-5]").text()).toContain("FG");
  });

  it("shows the picked person's picture in colour, the others in black and white", async () => {
    const people = [{ id: 3, fullName: "Ali A", viewPhotoSha: "abc" }, { id: 5, fullName: "Fatima G", viewPhotoSha: "def" }];
    const w = mountGrid({ salespersons: people, modelValue: 3 });
    await flushPromises();
    expect(w.find("[data-test=sp-3] img").classes()).toContain("staff-avatar__img--colored");
    expect(w.find("[data-test=sp-5] img").classes()).not.toContain("staff-avatar__img--colored");
    await w.setProps({ modelValue: 5 });
    expect(w.find("[data-test=sp-3] img").classes()).not.toContain("staff-avatar__img--colored");
    expect(w.find("[data-test=sp-5] img").classes()).toContain("staff-avatar__img--colored");
  });

  it("once someone is picked, the others' pictures lose their coloured ring", async () => {
    const people = [{ id: 3, fullName: "Ali A", viewPhotoSha: "abc" }, { id: 5, fullName: "Fatima G", viewPhotoSha: "def" }];
    const w = mountGrid({ salespersons: people, modelValue: null });
    await flushPromises();
    expect(w.findAll(".staff-avatar--no-border")).toHaveLength(0);
    await w.setProps({ modelValue: 3 });
    expect(w.find("[data-test=sp-3] [data-test=staff-photo]").classes()).not.toContain("staff-avatar--no-border");
    expect(w.find("[data-test=sp-5] [data-test=staff-photo]").classes()).toContain("staff-avatar--no-border");
  });
});
