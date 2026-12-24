// Check Out is a raised green key (amber for an exchange, grey while blocked),
// and the hold and cancel Confirm is the primary button.
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

const src = readFileSync(resolve(__dirname, "ActionBar.vue"), "utf8");
const checkout = src.slice(src.indexOf('class="checkout-button"'), src.indexOf("</button>", src.indexOf('class="checkout-button"')));
const rule = (sel: string) => src.slice(src.indexOf(`${sel} {`), src.indexOf("}", src.indexOf(`${sel} {`)));

describe("action bar buttons", () => {
  it("Check Out is a raised green key that sinks when pressed", () => {
    expect(checkout).toMatch(/checkout-button--\$\{mode === 'exchange' \? 'exchange' : 'sale'\}/);
    expect(rule(".checkout-button")).toMatch(/--key-bottom: #2e7d32;/);
    expect(rule(".checkout-button")).toMatch(/0 6px 0 var\(--key-lip\)/);
    expect(rule(".checkout-button:active")).toMatch(/translateY\(5px\)/);
  });

  it("an exchange is amber and a blocked checkout grey", () => {
    expect(rule(".checkout-button--exchange")).toMatch(/--key-bottom: #ef6c00;/);
    expect(rule(".checkout-button--blocked")).toMatch(/--key-bottom: #9e9e9e;/);
  });

  it("the hold and cancel Confirm is the primary button", () => {
    const confirm = src.slice(src.indexOf("<k-card-actions>"), src.indexOf("</k-card-actions>"));
    expect(confirm).toMatch(/color="primary"/);
    expect(confirm).not.toMatch(/brown|blue-grey/);
  });
});

describe("Check Out corners", () => {
  it("are rounded like the keypad and payment cards", () => {
    const src = readFileSync(resolve(__dirname, "ActionBar.vue"), "utf8");
    expect(src).toMatch(/\.checkout-button \{[^}]*border-radius: 16px;/);
  });
});
