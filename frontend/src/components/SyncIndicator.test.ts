// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { defineComponent, h, ref } from "vue";
import ui from "@/ui";
import { ACTIVITY_HOLD_MS } from "@/lib/linkStatus";

const nowIso = () => new Date().toISOString();
const baseLink = () => ({
  internet: "up", kashi: "up", kashiError: "", kashiLastOk: nowIso(), kashiDownForSeconds: 0, updating: false, updatingForSeconds: 0,
  live: true, liveSince: nowIso(), liveLastBeat: nowIso(), liveError: "", liveRetryAt: "", liveEverUp: true,
  phase: "idle", label: "", detail: "", done: 0, total: 0, lastPullAt: nowIso(), lastPushAt: nowIso(), lastPullError: "",
});
const linkRef = ref<any>(baseLink());
const queueRef = ref<any>({ configured: true, pending: 0, failed: 0, confirmedElsewhere: 0 });
const isAdmin = ref(true);
const push = vi.fn();

vi.mock("@/composables/useLinkStatus", () => ({ useLinkStatus: () => ({ link: linkRef, now: ref(Date.now()), refresh: vi.fn() }) }));
vi.mock("@/composables/useSyncStatus", () => ({ useSyncStatus: () => ({ status: queueRef, loading: ref(false), refresh: vi.fn() }) }));
vi.mock("@/stores/auth", () => ({ useAuthStore: () => ({ get isAdmin() { return isAdmin.value; } }) }));
vi.mock("@/stores/resync", () => ({ useResyncStore: () => ({ running: false, progress: "" }) }));
vi.mock("vue-router", () => ({ useRouter: () => ({ push }) }));
const reminderRef = ref<any>(null);
vi.mock("@/composables/usePaymentReminder", () => ({ usePaymentReminder: () => ({ reminder: reminderRef, refresh: vi.fn() }) }));

import SyncIndicator from "./SyncIndicator.vue";
import ConnectionIcons from "./ConnectionIcons.vue";

// The sync light and, in the Devices box, the internet and live-link icons:
// mounted together, as the nav rail shows them.
const Rail = defineComponent({ render: () => h("div", [h(SyncIndicator), h(ConnectionIcons)]) });

let wrapper: VueWrapper<any> | null = null;
afterEach(() => {
  wrapper?.unmount();
  wrapper = null;
  document.body.innerHTML = "";
  linkRef.value = baseLink();
  queueRef.value = { configured: true, pending: 0, failed: 0, confirmedElsewhere: 0 };
  isAdmin.value = true;
  reminderRef.value = null;
  push.mockClear();
});

function show() {
  setActivePinia(createPinia());
  wrapper = mount(Rail, { global: { plugins: [ui] }, attachTo: document.body });
  return wrapper;
}
const text = (sel: string) => wrapper!.find(`[data-test="${sel}"]`).text();

describe("SyncIndicator", () => {
  it("leaves the internet and live-link icons to the Devices box", () => {
    setActivePinia(createPinia());
    wrapper = mount(SyncIndicator, { global: { plugins: [ui] }, attachTo: document.body });
    expect(wrapper.find('[data-test="sync-internet"]').exists()).toBe(false);
    expect(wrapper.find('[data-test="sync-live"]').exists()).toBe(false);
  });

  it("says Payment required instead of Synced while kashi's payment reminder is on", async () => {
    reminderRef.value = { logo: "", badge: "", title: "VPS", subtitle: "", message: "", lockSeconds: 5 };
    show();
    await flushPromises();
    expect(text("sync-word")).toBe("Payment required");
    expect(wrapper!.find('[data-test="sync-indicator"]').classes()).toContain("sync-status--bad");
    await wrapper!.find('[data-test="sync-indicator"]').trigger("click");
    await flushPromises();
    const row = document.querySelector('[data-test="sync-row-payment"]');
    expect(row?.textContent).toContain("Server hosting");
    expect(row?.textContent).toContain("Unpaid");
    expect(row?.className).toContain("sync-row--bad");
    expect(document.querySelector('[data-test="sync-row-internet"]')?.textContent).toContain("Connected");
    reminderRef.value = null;
    await flushPromises();
    expect(text("sync-word")).toBe("Synced");
  });

  it("the reminder hides a sync problem too: Payment required, not No central and 2 waiting", async () => {
    linkRef.value = { ...baseLink(), kashi: "down", kashiError: "can't connect to the server", live: false };
    queueRef.value = { configured: true, pending: 2, failed: 0, confirmedElsewhere: 0 };
    reminderRef.value = { logo: "", badge: "", title: "VPS", subtitle: "", message: "", lockSeconds: 5 };
    show();
    await flushPromises();
    expect(text("sync-word")).toBe("Payment required");
    expect(wrapper!.find('[data-test="sync-sub"]').exists()).toBe(false);
    expect(wrapper!.find('[data-test="sync-spinner"]').exists()).toBe(false);
    reminderRef.value = null;
    await flushPromises();
    expect(text("sync-word")).toBe("No central");
  });

  it("healthy: Synced, both link icons green, no spinner or extra line", () => {
    show();
    expect(text("sync-word")).toBe("Synced");
    expect(wrapper!.find('[data-test="sync-sub"]').exists()).toBe(false);
    expect(wrapper!.find('[data-test="sync-spinner"]').exists()).toBe(false);
    expect(wrapper!.find('[data-test="sync-internet"]').classes()).toContain("link-dot--ok");
    expect(wrapper!.find('[data-test="sync-live"]').classes()).toContain("link-dot--ok");
  });

  it("central being upgraded: says Upgrading with a spinner, apart from Not live", () => {
    linkRef.value = { ...baseLink(), live: false, liveError: "bad handshake", updating: true, updatingForSeconds: 20 };
    show();
    expect(text("sync-word")).toBe("Upgrading");
    expect(text("sync-word")).not.toBe("Not live");
    expect(wrapper!.find('[data-test="sync-spinner"]').exists()).toBe(true);
    expect(text("sync-sub")).toBe("central is updating");
    expect(wrapper!.find('[data-test="sync-live"]').classes()).not.toContain("link-dot--ok");
  });

  it("the reported case: synced but not live shows amber and says Not live", () => {
    linkRef.value = { ...baseLink(), live: false, liveError: "read: closed" };
    show();
    expect(text("sync-word")).toBe("Not live");
    expect(wrapper!.find('[data-test="sync-live"]').classes()).toContain("link-dot--attention");
    expect(wrapper!.find('[data-test="sync-internet"]').classes()).toContain("link-dot--ok");
  });

  it("a pull shows a spinner and the entity it is on", () => {
    linkRef.value = { ...baseLink(), phase: "pulling", label: "Products", done: 2, total: 21 };
    show();
    expect(wrapper!.find('[data-test="sync-spinner"]').exists()).toBe(true);
    expect(text("sync-word")).toBe("Updating");
    expect(text("sync-sub")).toBe("Products");
    expect(wrapper!.find('[data-test="sync-spinner"]').classes()).toContain("sync-status-icon--down");
  });

  it("the reported case: a long clients pull shows Clients, not a climbing count, and no step ring", () => {
    linkRef.value = { ...baseLink(), phase: "pulling", label: "Clients", done: 4, total: 21, detail: "399 changes" };
    show();
    expect(text("sync-sub")).toBe("Clients");
    expect(wrapper!.find(".k-progress-circular").exists()).toBe(false);
  });

  it("sending drifts upward and says how far through the queue it is", () => {
    linkRef.value = { ...baseLink(), phase: "pushing", label: "Sending to central", done: 3, total: 12 };
    show();
    expect(text("sync-word")).toBe("Sending");
    expect(text("sync-sub")).toBe("3 of 12");
    expect(wrapper!.find('[data-test="sync-spinner"]').classes()).toContain("sync-status-icon--up");
  });

  it("no internet shows the wifi-off state in red", () => {
    linkRef.value = { ...baseLink(), internet: "down", kashi: "down", kashiError: "can't find the server", live: false };
    queueRef.value = { configured: true, pending: 2, failed: 0, confirmedElsewhere: 0 };
    show();
    expect(text("sync-word")).toBe("No internet");
    expect(text("sync-sub")).toBe("2 waiting");
    expect(wrapper!.find('[data-test="sync-internet"]').classes()).toContain("link-dot--bad");
  });

  it("tapping opens the detail with every row, for any user", async () => {
    isAdmin.value = false;
    linkRef.value = { ...baseLink(), live: false, liveError: "read: closed", liveRetryAt: new Date(Date.now() + 8000).toISOString() };
    show();
    await wrapper!.find('[data-test="sync-indicator"]').trigger("click");
    await flushPromises();
    const dialog = document.body.querySelector('[data-test="sync-dialog"]');
    expect(dialog).toBeTruthy();
    for (const key of ["internet", "kashi", "live", "now", "received", "sent", "queue"]) {
      expect(dialog!.querySelector(`[data-test="sync-row-${key}"]`), key).toBeTruthy();
    }
    expect(dialog!.querySelector('[data-test="sync-row-live"]')!.textContent).toContain("Not connected");
    expect(dialog!.querySelector('[data-test="sync-row-live"]')!.textContent).toContain("Trying again in");
    expect(dialog!.querySelector('[data-test="sync-open-settings"]')).toBeNull();
  });

  it("an admin can jump from the detail to the sync settings", async () => {
    show();
    await wrapper!.find('[data-test="sync-indicator"]').trigger("click");
    await flushPromises();
    (document.body.querySelector('[data-test="sync-open-settings"]') as HTMLElement).click();
    expect(push).toHaveBeenCalledWith({ path: "/settings", query: { panel: "general-sync" } });
  });

  it("one checkout reads as Sending, then Synced a moment later, not a flicker", async () => {
    vi.useFakeTimers();
    try {
      show();
      expect(text("sync-word")).toBe("Synced");

      // A pass sends records...
      linkRef.value = { ...baseLink(), phase: "pushing", label: "Sending to central", done: 0, total: 3 };
      await flushPromises();
      expect(text("sync-word")).toBe("Sending");

      // ...is idle for a beat between passes: the light must not flash Synced.
      linkRef.value = baseLink();
      await flushPromises();
      expect(text("sync-word")).toBe("Sending");

      // A second pass starts inside the hold: still busy.
      vi.advanceTimersByTime(1000);
      linkRef.value = { ...baseLink(), phase: "pulling", label: "Stock", done: 0, total: 1 };
      await flushPromises();
      expect(text("sync-word")).toBe("Updating");

      // Quiet for the whole hold: now it settles.
      linkRef.value = baseLink();
      await flushPromises();
      expect(text("sync-word")).toBe("Updating");
      vi.advanceTimersByTime(ACTIVITY_HOLD_MS + 100);
      await flushPromises();
      expect(text("sync-word")).toBe("Synced");
    } finally {
      vi.useRealTimers();
    }
  });

  it("the reported case: a big backlog reads Updating, Sending, not Waiting in every gap", async () => {
    vi.useFakeTimers();
    try {
      queueRef.value = { configured: true, pending: 81979, failed: 0, confirmedElsewhere: 0 };
      show();
      expect(text("sync-word")).toBe("Waiting");

      for (let pass = 0; pass < 5; pass++) {
        linkRef.value = { ...baseLink(), phase: "pulling", label: "Clients", detail: `${(pass + 1) * 1000} changes`, done: 4, total: 21 };
        await flushPromises();
        expect(text("sync-word")).toBe("Updating");
        // The gap between passes: still Updating, no Waiting flash.
        linkRef.value = baseLink();
        await flushPromises();
        expect(text("sync-word"), `pass ${pass}`).toBe("Updating");
        vi.advanceTimersByTime(800);
        linkRef.value = { ...baseLink(), phase: "pushing", label: "Sending to central", done: 0, total: 500 };
        await flushPromises();
        expect(text("sync-word")).toBe("Sending");
        linkRef.value = baseLink();
        await flushPromises();
        expect(text("sync-word"), `pass ${pass}`).toBe("Sending");
        vi.advanceTimersByTime(800);
      }

      // Nothing moves for the whole hold: Waiting, with the count.
      vi.advanceTimersByTime(ACTIVITY_HOLD_MS + 100);
      await flushPromises();
      expect(text("sync-word")).toBe("Waiting");
      expect(text("sync-sub")).toBe("81979 to send");
    } finally {
      vi.useRealTimers();
    }
  });

  it("from Synced, a queued sale shows Waiting at once (nothing to hold)", async () => {
    show();
    expect(text("sync-word")).toBe("Synced");
    queueRef.value = { configured: true, pending: 1, failed: 0, confirmedElsewhere: 0 };
    await flushPromises();
    expect(text("sync-word")).toBe("Waiting");
  });

  it("a problem shows at once, even right after work", async () => {
    vi.useFakeTimers();
    try {
      show();
      linkRef.value = { ...baseLink(), phase: "pushing", label: "Sending to central", done: 0, total: 3 };
      await flushPromises();
      linkRef.value = { ...baseLink(), internet: "down", kashi: "down", kashiError: "can't connect to the server", live: false };
      await flushPromises();
      expect(text("sync-word")).toBe("No internet");
    } finally {
      vi.useRealTimers();
    }
  });
});
