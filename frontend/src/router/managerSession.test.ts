// @vitest-environment happy-dom
// The real router: who gets to the Manager and Sales pages, and when the
// manager password is forgotten.
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ref } from "vue";

const auth = { isLoggedIn: true, isAdmin: false };
const pageUnlocks = ref<Record<string, boolean>>({});
vi.mock("@/stores/auth", () => ({ useAuthStore: () => auth }));
vi.mock("@/composables/usePageUnlocks", () => ({ usePageUnlocks: () => ({ pageUnlocks }) }));
const page = vi.hoisted(() => () => ({ default: { template: "<div />" } }));
vi.mock("@/pages/home.vue", page);
vi.mock("@/pages/manager.vue", page);
vi.mock("@/pages/salespersons.vue", page);
vi.mock("@/pages/invoices-list.vue", page);
vi.mock("@/pages/shifts.vue", page);
vi.mock("@/pages/login.vue", page);
vi.mock("@/layouts/DefaultLayout.vue", page);
vi.mock("@/layouts/AuthLayout.vue", page);

import router from "./index";
import { closeManagerSession, managerSessionOpen, openManagerSession } from "@/composables/useManagerSession";

const go = async (path: string) => {
  await router.push(path);
  return router.currentRoute.value.path;
};

beforeEach(async () => {
  auth.isAdmin = false;
  auth.isLoggedIn = true;
  pageUnlocks.value = {};
  await go("/home");
  closeManagerSession();
});

describe("a cashier", () => {
  it("reaches the Manager page, which asks for the password, but not Sales", async () => {
    expect(await go("/salespersons")).toBe("/home");
    expect(await go("/manager")).toBe("/manager");
    expect(await go("/salespersons")).not.toBe("/salespersons");
  });

  it("with the password typed, goes to Sales and back without typing it again", async () => {
    await go("/manager");
    openManagerSession("boss");
    expect(await go("/salespersons")).toBe("/salespersons");
    expect(managerSessionOpen()).toBe(true);
    expect(await go("/manager")).toBe("/manager");
    expect(managerSessionOpen()).toBe(true);
  });

  it.each(["/home", "/invoices-list", "/shifts"])("leaving to %s forgets it", async (path) => {
    await go("/manager");
    openManagerSession("boss");
    await go(path);
    expect(managerSessionOpen()).toBe(false);
    expect(await go("/salespersons")).not.toBe("/salespersons");
  });

  it("logging out forgets it", async () => {
    await go("/manager");
    openManagerSession("boss");
    auth.isLoggedIn = false;
    expect(await go("/login")).toBe("/login");
    expect(managerSessionOpen()).toBe(false);
  });

  it("the password opens Sales only, no other locked or admin page", async () => {
    for (const path of ["/clients", "/inventory", "/products", "/transfers", "/settings"]) {
      await go("/manager");
      openManagerSession("boss");
      expect(await go(path), path).toBe("/home");
    }
  });

  it("still gets to Sales when the admin unlocked it for everyone", async () => {
    pageUnlocks.value = { salespersons: true };
    expect(await go("/salespersons")).toBe("/salespersons");
  });
});

it("an admin needs no password for either", async () => {
  auth.isAdmin = true;
  expect(await go("/manager")).toBe("/manager");
  expect(await go("/salespersons")).toBe("/salespersons");
});
