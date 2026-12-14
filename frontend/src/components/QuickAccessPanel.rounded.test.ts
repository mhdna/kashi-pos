import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

// The quick-access product cards are the one rounded card: the kit squares
// every .k-card with !important inside its layer, so a component's own rule
// can't round them; they opt in with .k-card--round.
describe("quick-access cards are rounded", () => {
  it("the kit has a k-card--round that beats its square rule", () => {
    const css = readFileSync(resolve(__dirname, "../ui/ui.css"), "utf8");
    expect(css).toMatch(/\.k-card\.k-card--round \{ border-radius: 8px !important; \}/);
  });
  it("the quick-access card uses it", () => {
    const src = readFileSync(resolve(__dirname, "QuickAccessPanel.vue"), "utf8");
    expect(src).toMatch(/class="quick-access__item k-card--round/);
  });
});
