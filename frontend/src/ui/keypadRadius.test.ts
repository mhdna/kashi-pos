// Every keypad in the app has the same rounded keys: one setting,
// --kashi-key-radius, used by each keypad's key rule.
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

const read = (f: string) => readFileSync(resolve(__dirname, "..", f), "utf8");

describe("keypad keys", () => {
  it("the radius is set once", () => {
    expect(read("styles/typography.scss")).toMatch(/--kashi-key-radius: 14px;/);
  });
  for (const [file, sel] of [
    ["components/calculator/CalculatorKeypad.vue", ".keypad-button"],
    ["components/LoginForm.vue", ".pin-key"],
    ["components/PhonePad.vue", ".phone-pad-key"],
    ["components/UnknownPriceDialog.vue", ".unknown-key"],
    ["components/NumberPadMenu.vue", ".number-pad-key"],
    ["components/InlineKeyboard.vue", ".inline-keyboard-key"],
  ] as const) {
    it(`${sel} uses it`, () => {
      const src = read(file);
      const rule = src.slice(src.indexOf(`${sel} {`), src.indexOf("}", src.indexOf(`${sel} {`)));
      expect(rule).toMatch(/border-radius: var\(--kashi-key-radius\)/);
    });
  }
});
