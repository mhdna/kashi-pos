// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import ui from "@/ui";
import golden from "@/lib/testdata/manager_feed.json";

const GetManagerFeed = vi.fn();
vi.mock("../../../wailsjs/go/main/App", () => ({ GetManagerFeed: (...a: unknown[]) => GetManagerFeed(...a) }));

import ManagerFeedCard from "./ManagerFeedCard.vue";

let wrapper: VueWrapper<any> | null = null;
afterEach(() => { wrapper?.unmount(); wrapper = null; vi.resetAllMocks(); });

async function show(list = "commands") {
  wrapper = mount(ManagerFeedCard, {
    props: { list: list as any, title: "Commands", accent: "red", password: "boss" },
    global: { plugins: [ui] },
    attachTo: document.body,
  });
  await flushPromises();
  return wrapper;
}
/** happy-dom lays nothing out, so give the list a size and a scroll position. */
function sized(w: VueWrapper<any>, scrollTop: number) {
  const el = w.find(".feed-scroll").element;
  for (const [key, value] of Object.entries({ clientHeight: 300, scrollHeight: 900, scrollTop })) {
    Object.defineProperty(el, key, { value, configurable: true });
  }
}
const scroll = async (w: VueWrapper<any>, top: number) => {
  sized(w, top);
  await w.find(".feed-scroll").trigger("scroll");
  await flushPromises();
};
const page = (ids: number[], hasMore: boolean) => ({
  state: "ok", hasMore,
  entries: ids.map((id) => ({ ...golden.commands.entries[0], id, at: `2026-12-14T09:00:00.${String(id).padStart(6, "0")}Z` })),
});

describe("a list", () => {
  it("shows each entry with who, what, the till and the outcome", async () => {
    GetManagerFeed.mockResolvedValue({ ...golden.commands, hasMore: false });
    const w = await show();
    const rows = w.findAll('[data-test="feed-row"]');
    expect(rows).toHaveLength(2);
    expect(rows[0]!.text()).toMatch(/Alex\s+sent "Update settings"/);
    expect(rows[0]!.text()).toContain("Done");
    expect(rows[0]!.text()).toContain("CT1");
  });

  it("counts a change made several times in a row", async () => {
    GetManagerFeed.mockResolvedValue(golden.other);
    expect((await show("other")).text()).toContain("×3");
  });

  it.each([
    ["offline", "Can't reach Kashi right now."],
    ["kashi_too_old", "Available after Kashi's next update."],
    ["not_connected", "This till isn't connected to Kashi."],
    ["ok", "No commands sent to this branch yet."],
  ])("says it calmly when there is nothing to show (%s)", async (state, text) => {
    GetManagerFeed.mockResolvedValue({ state, entries: [], hasMore: false });
    expect((await show()).find('[data-test="feed-notice"]').text()).toBe(text);
  });

  it("a call that fails altogether reads as offline, not as an error", async () => {
    GetManagerFeed.mockRejectedValue("boom: sql: database is closed");
    const text = (await show()).text();
    expect(text).toContain("Can't reach Kashi right now.");
    expect(text).not.toContain("boom");
  });
});

describe("paging", () => {
  it("near the end it asks for what comes after the last entry, once", async () => {
    GetManagerFeed.mockResolvedValueOnce(page([9, 8, 7], true)).mockResolvedValueOnce(page([7, 6, 5], false));
    const w = await show();
    await scroll(w, 100);
    expect(GetManagerFeed).toHaveBeenCalledTimes(1);
    await scroll(w, 590);
    expect(GetManagerFeed).toHaveBeenLastCalledWith("commands", "2026-12-14T09:00:00.000007Z", 7, "boss");
    expect(w.findAll('[data-test="feed-row"]')).toHaveLength(5);
    await scroll(w, 600);
    expect(GetManagerFeed).toHaveBeenCalledTimes(2);
  });

  it("two scrolls while a page is loading ask for it once", async () => {
    GetManagerFeed.mockResolvedValueOnce(page([9, 8], true));
    const w = await show();
    GetManagerFeed.mockReturnValue(new Promise(() => {}));
    await scroll(w, 600);
    await scroll(w, 600);
    expect(GetManagerFeed).toHaveBeenCalledTimes(2);
  });

  it("losing kashi halfway keeps what was read and offers to try again", async () => {
    GetManagerFeed.mockResolvedValueOnce(page([9, 8], true)).mockResolvedValueOnce({ state: "offline", entries: [], hasMore: false }).mockResolvedValueOnce(page([7], false));
    const w = await show();
    await scroll(w, 600);
    expect(w.findAll('[data-test="feed-row"]')).toHaveLength(2);
    await w.find('[data-test="feed-more-retry"]').trigger("click");
    await flushPromises();
    expect(w.findAll('[data-test="feed-row"]')).toHaveLength(3);
  });

  it("a refresh with kashi gone leaves the list as it was", async () => {
    GetManagerFeed.mockResolvedValueOnce(page([9, 8], false)).mockResolvedValueOnce({ state: "offline", entries: [], hasMore: false });
    const w = await show();
    await w.find('[data-test="feed-commands-refresh"]').trigger("click");
    await flushPromises();
    expect(w.findAll('[data-test="feed-row"]')).toHaveLength(2);
  });

  it("an empty page that claims more doesn't ask forever", async () => {
    GetManagerFeed.mockResolvedValueOnce(page([9], true)).mockResolvedValue(page([], true));
    const w = await show();
    await scroll(w, 600);
    await scroll(w, 600);
    expect(GetManagerFeed).toHaveBeenCalledTimes(2);
  });
});
