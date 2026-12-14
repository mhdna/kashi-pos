// @vitest-environment happy-dom
// location="center" puts the snackbar in the middle of the screen (home's
// "Price error" and other checkout-blocked notices), not at the bottom.
import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import ui from "@/ui";
import KSnackbar from "./KSnackbar.vue";

describe("centred snackbar", () => {
  it("goes in the centre host", async () => {
    const w = mount(KSnackbar, { props: { modelValue: true, location: "center" }, slots: { default: "Price error" }, global: { plugins: [ui] }, attachTo: document.body });
    await w.vm.$nextTick();
    const host = document.getElementById("k-snackbar-center");
    expect(host).not.toBeNull();
    expect(host!.className).toContain("k-snackbar-host--center");
    expect(host!.textContent).toContain("Price error");
    w.unmount();
  });
  it("the centre host fills the height and centres", () => {
    const css = readFileSync(resolve(__dirname, "ui.css"), "utf8");
    expect(css).toMatch(/\.k-snackbar-host--center \{[^}]*justify-content: center;/);
  });
});
