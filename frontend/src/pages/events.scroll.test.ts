// @vitest-environment happy-dom
// The Events calendar scrolls through weeks without end: no month arrows,
// and more weeks are added as the cashier nears either edge.
import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import ui from "@/ui";

vi.mock("../../wailsjs/go/main/App", () => ({
  ListCalendarEvents: vi.fn().mockResolvedValue([]),
  GetCalendarSettings: vi.fn().mockResolvedValue({}),
}));
vi.mock("../../wailsjs/runtime/runtime", () => ({ EventsOn: vi.fn(() => () => {}) }));

import Events from "./events.vue";

describe("events calendar", () => {
  it("has no previous or next month buttons", async () => {
    const w = mount(Events, { global: { plugins: [ui] } });
    await flushPromises();
    expect(w.find('[aria-label="Previous month"]').exists()).toBe(false);
    expect(w.find('[aria-label="Next month"]').exists()).toBe(false);
    expect(w.findAll(".week").length).toBe(30);
    w.unmount();
  });

  it("adds weeks at the bottom and at the top as you scroll", async () => {
    const w = mount(Events, { global: { plugins: [ui] } });
    await flushPromises();
    const el = w.find('[data-test="weeks"]').element as HTMLElement;
    Object.defineProperty(el, "clientHeight", { value: 600, configurable: true });
    Object.defineProperty(el, "scrollHeight", { value: 30 * 110, configurable: true });
    el.scrollTop = 30 * 110 - 600;
    await w.find('[data-test="weeks"]').trigger("scroll");
    expect(w.findAll(".week").length).toBe(42);
    const firstBefore = w.findAll(".week")[0]!.find(".cell").text();
    el.scrollTop = 0;
    await w.find('[data-test="weeks"]').trigger("scroll");
    expect(w.findAll(".week").length).toBe(54);
    expect(w.findAll(".week")[0]!.find(".cell").text()).not.toBe(firstBefore);
    w.unmount();
  });
});
