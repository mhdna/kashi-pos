import { describe, expect, it } from "vitest";
import { createCartGate } from "./cartGate";

const later = () => {
  let done!: () => void;
  let fail!: (e: unknown) => void;
  const promise = new Promise<void>((resolve, reject) => ((done = resolve), (fail = reject)));
  return { promise, done, fail };
};
function till() {
  const cart: string[] = [];
  const sold: string[][] = [];
  const gate = createCartGate<string>((item) => cart.push(item));
  const sell = (wait: Promise<void>) =>
    gate.run(async () => {
      const sale = [...cart];
      await wait;
      sold.push(sale);
      cart.length = 0;
    });
  return { cart, sold, gate, sell };
}

describe("cart gate", () => {
  it("sells once however often Check Out is tapped", async () => {
    const t = till();
    t.gate.put("shirt");
    const save = later();
    const first = t.sell(save.promise);
    expect(await t.sell(save.promise)).toBe(false);
    expect(await t.sell(save.promise)).toBe(false);
    save.done();
    expect(await first).toBe(true);
    expect(t.sold).toEqual([["shirt"]]);
  });

  it("puts what was scanned meanwhile into the next sale, in order", async () => {
    const t = till();
    t.gate.put("shirt");
    const save = later();
    const sale = t.sell(save.promise);
    t.gate.put("socks");
    t.gate.put("belt");
    expect(t.cart).toEqual(["shirt"]);
    save.done();
    await sale;
    expect(t.sold).toEqual([["shirt"]]);
    expect(t.cart).toEqual(["socks", "belt"]);
  });

  it("puts it in the same cart when the checkout stopped or failed", async () => {
    const t = till();
    t.gate.put("shirt");
    const save = later();
    const sale = t.sell(save.promise);
    t.gate.put("socks");
    save.fail(new Error("no"));
    await expect(sale).rejects.toThrow("no");
    expect(t.cart).toEqual(["shirt", "socks"]);
    expect(t.gate.busy.value).toBe(false);
  });

  it("over 2,000 random runs, every item scanned is sold once or still in the cart", async () => {
    let seed = 7;
    const random = (n: number) => (seed = (seed * 1103515245 + 12345) % 2147483648) % n;
    for (let run = 0; run < 2000; run++) {
      const t = till();
      const scanned: string[] = [];
      let open: { save: ReturnType<typeof later>; sale: Promise<unknown> } | null = null;
      for (let step = 0; step < 12; step++) {
        const what = random(4);
        if (what < 2) {
          scanned.push(`${step}`);
          t.gate.put(`${step}`);
        } else if (what === 2) {
          const save = later();
          const sale = t.sell(save.promise).catch(() => {});
          if (!open) open = { save, sale };
        } else if (open) {
          if (random(3)) open.save.done();
          else open.save.fail(new Error("failed"));
          await open.sale;
          open = null;
        }
      }
      if (open) {
        open.save.done();
        await open.sale;
      }
      expect([...t.sold.flat(), ...t.cart]).toEqual(scanned);
    }
  });
});
