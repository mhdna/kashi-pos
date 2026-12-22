// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import { ref } from "vue";
import ui from "@/ui";

globalThis.visualViewport ??= { width: 1024, height: 768, offsetTop: 0, offsetLeft: 0, scale: 1, addEventListener() {}, removeEventListener() {} } as any;

const push = vi.fn();
const logout = vi.fn();
const route = { path: "/home" };
vi.mock("vue-router", () => ({ useRoute: () => route, useRouter: () => ({ push }) }));
const auth = { isAdmin: true, logout };
vi.mock("@/stores/auth", () => ({ useAuthStore: () => auth }));
vi.mock("@/composables/usePageUnlocks", () => ({ usePageUnlocks: () => ({ pageUnlocks: ref({}) }) }));
vi.mock("@/composables/useVisitorCounter", () => ({
  useVisitorCounter: () => ({ enabled: ref(false), count: ref(0), adjust: vi.fn() }),
}));
vi.mock("@/composables/useDeviceStatus", () => ({ useDeviceStatus: () => ({ devices: ref([]) }) }));
vi.mock("@/composables/useAttendanceStatus", () => ({ useAttendanceStatus: () => ({ status: ref({ reachable: true }) }) }));
vi.mock("@/components/SyncIndicator.vue", () => ({ default: { template: "<div />" } }));
vi.mock("@/components/ConnectionIcons.vue", () => ({ default: { template: '<span data-test="connection-icons" />' } }));
vi.mock("@/components/DevicesDialog.vue", () => ({ default: { template: "<div />" } }));
const Quit = vi.fn();
vi.mock("../../wailsjs/runtime/runtime", () => ({ Quit: (...a: unknown[]) => Quit(...a) }));
const RestartApp = vi.fn();
const RestartComputer = vi.fn();
const ShutDownComputer = vi.fn();
vi.mock("../../wailsjs/go/main/App", () => ({
  RestartApp: (...a: unknown[]) => RestartApp(...a),
  RestartComputer: (...a: unknown[]) => RestartComputer(...a),
  ShutDownComputer: (...a: unknown[]) => ShutDownComputer(...a),
}));

import NavDrawer from "./NavDrawer.vue";

let wrapper: VueWrapper<any> | null = null;
afterEach(() => {
  wrapper?.unmount();
  wrapper = null;
  document.body.innerHTML = "";
  route.path = "/home";
  auth.isAdmin = true;
  vi.clearAllMocks();
});

async function openQuitMenu() {
  wrapper = mount(NavDrawer, { global: { plugins: [ui] }, attachTo: document.body });
  await flushPromises();
  (document.body.querySelector(".options-item") as HTMLElement).click();
  await flushPromises();
}
const q = (sel: string) => document.body.querySelector(sel) as HTMLElement | null;
const click = async (sel: string) => {
  q(sel)!.click();
  await flushPromises();
};

describe("Quit menu", () => {
  it("lists the options in three colour-coded groups, with no captions", async () => {
    await openQuitMenu();
    expect(document.body.querySelector(".options-group-title")).toBeNull();
    const tones = [...document.body.querySelectorAll(".options-group")].map((e) => e.className.match(/options-group--(\w+)/)?.[1]);
    expect(tones).toEqual(["shift", "app", "computer"]);
    expect(document.body.textContent).not.toContain("This app");
    expect(document.body.textContent).not.toContain("This computer");
    const labels = [...document.body.querySelectorAll(".option-card")].map((e) => e.textContent?.trim());
    expect(labels).toEqual(["Close Shift", "Logout", "Reload App", "Close App", "Restart PC", "Shut Down PC"]);
  });

  it("Reload App asks first, then reloads the app, and not the computer", async () => {
    await openQuitMenu();
    await click('[data-test="quit-reload-app"]');
    expect(q('[data-test="reload-app-dialog"]')!.textContent).toContain("Reload the app?");
    expect(RestartApp).not.toHaveBeenCalled();
    await click('[data-test="reload-app-confirm"]');
    expect(RestartApp).toHaveBeenCalledTimes(1);
    expect(RestartComputer).not.toHaveBeenCalled();
    expect(ShutDownComputer).not.toHaveBeenCalled();
  });

  it("cancelling the reload does nothing", async () => {
    await openQuitMenu();
    await click('[data-test="quit-reload-app"]');
    const cancel = [...q('[data-test="reload-app-dialog"]')!.querySelectorAll("button")].find((b) => b.textContent?.trim() === "Cancel")!;
    cancel.click();
    await flushPromises();
    expect(RestartApp).not.toHaveBeenCalled();
  });

  it("shows why when the app can't reload (a development build, say)", async () => {
    RestartApp.mockRejectedValueOnce("not from a development build");
    await openQuitMenu();
    await click('[data-test="quit-reload-app"]');
    await click('[data-test="reload-app-confirm"]');
    expect(q('[data-test="reload-app-error"]')!.textContent).toContain("not from a development build");
  });

  it("Restart PC is the computer restart, behind its own confirmation", async () => {
    await openQuitMenu();
    await click('[data-test="quit-restart-pc"]');
    expect(document.body.textContent).toContain("Restart this computer now?");
    expect(RestartComputer).not.toHaveBeenCalled();
  });

  it("Close App still asks before quitting", async () => {
    await openQuitMenu();
    await click('[data-test="quit-close-app"]');
    expect(document.body.textContent).toContain("Close the app and go to Windows?");
    expect(Quit).not.toHaveBeenCalled();
  });

  it("Close Shift and Logout still do what they did", async () => {
    await openQuitMenu();
    await click('[data-test="quit-close-shift"]');
    expect(push).toHaveBeenCalledWith("/close-shift");
    await openQuitMenu();
    await click('[data-test="quit-logout"]');
    expect(logout).toHaveBeenCalled();
    expect(push).toHaveBeenCalledWith("/login");
  });
});

describe("Devices box", () => {
  it("holds the internet and live-link icons with the devices", async () => {
    wrapper = mount(NavDrawer, { global: { plugins: [ui] }, attachTo: document.body });
    await flushPromises();
    const panel = q(".device-panel")!;
    expect(panel.querySelector('[data-test="connection-icons"]')).toBeTruthy();
    expect(panel.querySelector(".device-status")!.contains(panel.querySelector('[data-test="connection-icons"]'))).toBe(true);
  });

  it("has square corners", async () => {
    const { readFileSync } = await import("node:fs");
    const { resolve } = await import("node:path");
    const src = readFileSync(resolve(__dirname, "NavDrawer.vue"), "utf8");
    expect(src).toMatch(/\.device-panel \{[^}]*border-radius: 8px;/);
  });

  it("the selected tab is one flat colour, not a gradient", async () => {
    const { readFileSync } = await import("node:fs");
    const { resolve } = await import("node:path");
    const src = readFileSync(resolve(__dirname, "NavDrawer.vue"), "utf8");
    const rule = src.match(/\.nav-item\.k-list-item--active \{[^}]*\}/)![0];
    expect(rule).not.toContain("gradient");
    expect(rule).toMatch(/background-color: rgba\(79, 140, 255, 0\.2\)/);
  });

  it("has no Devices title, just the icons", async () => {
    wrapper = mount(NavDrawer, { global: { plugins: [ui] }, attachTo: document.body });
    await flushPromises();
    expect(q(".device-panel")!.textContent).not.toContain("Devices");
  });
});

describe("Manager button", () => {
  async function labels() {
    wrapper = mount(NavDrawer, { global: { plugins: [ui] }, attachTo: document.body });
    await flushPromises();
    return [...document.body.querySelectorAll(".nav-items-group .nav-item")].map((e) => e.textContent!.trim());
  }
  const button = () => [...document.body.querySelectorAll<HTMLElement>(".nav-items-group .nav-item")].find((e) => e.textContent!.trim() === "Manager")!;

  it("takes the place of Sales, and Stats stays", async () => {
    const shown = await labels();
    expect(shown).not.toContain("Sales");
    expect(shown.indexOf("Stats")).toBe(shown.indexOf("Manager") + 1);
  });

  it("is there for a cashier too (the page asks for the password)", async () => {
    auth.isAdmin = false;
    expect(await labels()).toContain("Manager");
    button().click();
    expect(push).toHaveBeenCalledWith("/manager");
  });

  it.each([["/manager", true], ["/salespersons", true], ["/home", false]])("on %s it is lit: %s", async (path, lit) => {
    route.path = path as string;
    await labels();
    expect(button().classList.contains("k-list-item--active")).toBe(lit);
  });

  it("has its own icon, not the chart Stats uses", async () => {
    const { readFileSync } = await import("node:fs");
    const { resolve } = await import("node:path");
    expect(readFileSync(resolve(__dirname, "NavDrawer.vue"), "utf8")).toMatch(/also: "\/salespersons",\s*icon: "mdi-shield-account"/);
  });
});
