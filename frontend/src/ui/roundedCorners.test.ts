// The till has rounded corners: cards, buttons, fields, dialogs and menus.
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

const css = readFileSync(resolve(__dirname, "ui.css"), "utf8");
const card = readFileSync(resolve(__dirname, "KCard.vue"), "utf8");

describe("rounded corners", () => {
  it("cards are 8px round, whatever rounded= or rounded-* a page asks for", () => {
    expect(css).toMatch(/\.k-card \{[^}]*border-radius: 8px !important;/);
    expect(card).not.toMatch(/roundedStyle/);
  });
  it("buttons, fields and alerts are 8px round", () => {
    for (const sel of [".k-btn", ".k-field", ".k-alert"]) {
      const rule = css.match(new RegExp(`^\\s*${sel.replace(/[.]/g, "\\.")} \\{[^}]*\\}`, "m"))![0];
      expect(rule, sel).toMatch(/border-radius: 8px;/);
    }
  });
  it("dialogs and menus are round", () => {
    expect(css).toMatch(/\.k-dialog > \.k-overlay__content \{[^}]*border-radius: 12px;/);
    expect(css).toMatch(/\.k-menu > \.k-overlay__content \{[^}]*border-radius: 8px;/);
  });
  it("product search tiles are round", () => {
    const src = readFileSync(resolve(__dirname, "../components/ProductSearchResults.vue"), "utf8");
    expect(src).toMatch(/\.product-cell \{[^}]*border-radius: 8px;/);
  });
});

describe("visitor counter", () => {
  it("keeps its rounded corners", () => {
    const nav = readFileSync(resolve(__dirname, "../components/NavDrawer.vue"), "utf8");
    const flip = readFileSync(resolve(__dirname, "../components/FlipNumber.vue"), "utf8");
    expect(nav).toMatch(/\.visitor-counter \{[^}]*border-radius: 12px;/);
    expect(nav).toMatch(/\.visitor-counter-btn \{[^}]*border-radius: 8px !important;/);
    expect(flip).toMatch(/border-radius: 8px;/);
  });
});
