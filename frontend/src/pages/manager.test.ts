// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import ui from "@/ui";
import golden from "@/lib/testdata/manager_feed.json";

const push = vi.fn();
const auth = { isAdmin: false };
vi.mock("vue-router", () => ({ useRouter: () => ({ push }) }));
vi.mock("@/stores/auth", () => ({ useAuthStore: () => auth }));
const VerifyManagerPassword = vi.fn();
const GetManagerFeed = vi.fn();
vi.mock("../../wailsjs/go/main/App", () => ({
  VerifyManagerPassword: (p: string) => VerifyManagerPassword(p),
  GetManagerFeed: (...a: unknown[]) => GetManagerFeed(...a),
}));

import Manager from "./manager.vue";
import { closeManagerSession, managerSessionOpen } from "@/composables/useManagerSession";

let wrapper: VueWrapper<any> | null = null;
beforeEach(() => {
  auth.isAdmin = false;
  VerifyManagerPassword.mockImplementation(async (p: string) => {
    if (p !== "boss") throw "invalid manager password";
  });
  GetManagerFeed.mockImplementation(async (list: keyof typeof golden) => ({ ...golden[list], hasMore: false }));
});
afterEach(() => {
  wrapper?.unmount();
  wrapper = null;
  closeManagerSession();
  vi.clearAllMocks();
});

async function show() {
  wrapper = mount(Manager, { global: { plugins: [ui] }, attachTo: document.body });
  await flushPromises();
  return wrapper;
}
async function type(w: VueWrapper<any>, password: string) {
  await w.find('[data-test="manager-lock"] input').setValue(password);
  await w.find('[data-test="manager-lock"]').trigger("submit");
  await flushPromises();
}

describe("the lock", () => {
  it("shows a lock and the password field, and nothing of the page", async () => {
    const w = await show();
    expect(w.find(".unlock-lock").exists()).toBe(true);
    expect(w.text()).toContain("Manager password");
    expect(w.find('[data-test="manager-grid"]').exists()).toBe(false);
    expect(GetManagerFeed).not.toHaveBeenCalled();
  });

  it("a wrong password says so, clears the field and opens nothing", async () => {
    const w = await show();
    await type(w, "nope");
    expect(w.text()).toContain("Wrong password");
    expect((w.find("input").element as HTMLInputElement).value).toBe("");
    expect(managerSessionOpen()).toBe(false);
    expect(w.find('[data-test="manager-grid"]').exists()).toBe(false);
  });

  it("an empty password isn't even sent", async () => {
    const w = await show();
    await type(w, "");
    expect(VerifyManagerPassword).not.toHaveBeenCalled();
  });

  it("the right one opens the page, and every list is asked with it", async () => {
    const w = await show();
    await type(w, "boss");
    expect(w.find('[data-test="manager-grid"]').exists()).toBe(true);
    expect(GetManagerFeed.mock.calls).toEqual([["commands", "", 0, "boss"], ["unknown", "", 0, "boss"], ["other", "", 0, "boss"]]);
  });

  it("an admin goes straight in", async () => {
    auth.isAdmin = true;
    const w = await show();
    expect(w.find('[data-test="manager-grid"]').exists()).toBe(true);
    expect(VerifyManagerPassword).not.toHaveBeenCalled();
  });

  it("coming back from Sales doesn't ask again", async () => {
    const first = await show();
    await type(first, "boss");
    first.unmount();
    const again = await show();
    expect(again.find('[data-test="manager-grid"]').exists()).toBe(true);
  });
});

describe("the page", () => {
  beforeEach(() => { auth.isAdmin = true; });

  it("has one Sales card on top that opens the sales page, then the three lists in order", async () => {
    const w = await show();
    const cards = w.find('[data-test="manager-grid"]').element.children;
    expect([...cards].map((c) => c.getAttribute("data-test"))).toEqual(["manager-sales", "feed-commands", "feed-unknown", "feed-other"]);
    await w.find('[data-test="manager-sales"]').trigger("click");
    expect(push).toHaveBeenCalledWith("/salespersons");
  });

  it("is laid out in thirds: Sales the first row, three columns over the other two", () => {
    const src = readFileSync(resolve(__dirname, "manager.vue"), "utf8");
    const grid = src.match(/\.manager-grid \{[^}]*\}/)![0];
    expect(grid).toMatch(/grid-template-columns: repeat\(3, minmax\(0, 1fr\)\)/);
    expect(grid).toMatch(/grid-template-rows: minmax\(0, 1fr\) minmax\(0, 2fr\)/);
    expect(src).toMatch(/\.sales-card \{\s*grid-column: 1 \/ -1;/);
  });
});
