import { describe, expect, it } from "vitest";
import { collectedTotalCents, formatAccountAmount, formatLeft, formatSpent, hasSpend, netIncomeCents, onAccountTotalCents } from "./shiftIncome";
import golden from "./testdata/shift_account_spend.json";

describe("shift income totals", () => {
  it("the reported case: Cash $243.00 is an income total of $243.00, not $0.00", () => {
    expect(collectedTotalCents([{ total: 24300 }])).toBe(24300);
  });

  it("is zero for nothing, and ignores junk amounts", () => {
    expect(collectedTotalCents([])).toBe(0);
    expect(collectedTotalCents([{ total: NaN }, { total: undefined as unknown as number }])).toBe(0);
  });

  it("keeps sales on account out of what was collected, and counts them on their own", () => {
    const rows = [{ total: 10000 }, { total: 5000 }, { total: 7000, isOnAccount: true }];
    expect(collectedTotalCents(rows)).toBe(15000);
    expect(onAccountTotalCents(rows)).toBe(7000);
  });

  it("net income is collected minus what went out", () => {
    expect(netIncomeCents(24300, 3000)).toBe(21300);
    expect(netIncomeCents(0, 500)).toBe(-500);
  });

  // The identity the screen promises: the total is exactly the sum of its
  // collected lines, and collected + on account is everything.
  it("randomised: total equals its lines", () => {
    let seed = 7;
    const rnd = () => ((seed = (seed * 1103515245 + 12345) & 0x7fffffff) / 0x7fffffff);
    for (let i = 0; i < 500; i++) {
      const rows = Array.from({ length: Math.floor(rnd() * 8) }, () => ({
        total: Math.floor(rnd() * 100000),
        isOnAccount: rnd() < 0.25,
      }));
      const collected = rows.filter((r) => !r.isOnAccount).reduce((s, r) => s + r.total, 0);
      const owed = rows.filter((r) => r.isOnAccount).reduce((s, r) => s + r.total, 0);
      expect(collectedTotalCents(rows)).toBe(collected);
      expect(onAccountTotalCents(rows)).toBe(owed);
      expect(collectedTotalCents(rows) + onAccountTotalCents(rows)).toBe(rows.reduce((s, r) => s + r.total, 0));
    }
  });
});

describe("what was spent from an account", () => {
  const currencies = [
    { code: "USD", symbol: "$", unitsPerUsd: 1, cashRoundingUnit: 1 },
    { code: "LBP", symbol: "LL", unitsPerUsd: 90000, cashRoundingUnit: 10000 },
  ] as any;

  it("the reported case: $250 in, $20 spent, $230 left", () => {
    const row = { currencyCode: "USD", spentCents: 2000, spentAmount: 2000, leftAmount: 23000 };
    expect(hasSpend(row)).toBe(true);
    expect(formatSpent(row, currencies)).toBe("−$20.00");
    expect(formatLeft(row, currencies)).toBe("$230.00");
  });

  it("writes LL in LL, and a minus in front of everything", () => {
    expect(formatAccountAmount(70000000, "LBP", currencies)).toBe("LL 700,000");
    expect(formatAccountAmount(-70000000, "LBP", currencies)).toBe("−LL 700,000");
    expect(formatAccountAmount(-1500, "USD", currencies)).toBe("−$15.00");
    // Before the rates have loaded it is still LL, never dollars.
    expect(formatAccountAmount(70000000, "LBP", [])).toBe("LBP 700,000");
  });

  it("nothing spent, no line", () => {
    expect(hasSpend({})).toBe(false);
    expect(hasSpend({ spentAmount: 0 })).toBe(false);
  });

  // Real rows from the backend (TestShiftAccountSpendGolden).
  it("both of the backend's lists say what closing expects to count", () => {
    const expected = golden.expected as Record<string, number>;
    for (const rows of [golden.balances, golden.income] as any[][]) {
      const spent = rows.filter(hasSpend);
      expect(spent.map((r) => r.accountName).sort()).toEqual(["Cash", "Cash LL", "Whish"]);
      for (const row of spent) expect(row.leftAmount, row.accountName).toBe(expected[row.accountName]);
    }
    // In minus spent, in USD: the net income under the list, taken off once.
    const collected = collectedTotalCents(golden.income as any);
    const spentCents = (golden.income as any[]).reduce((s, r) => s + (r.spentCents ?? 0), 0);
    const perAccount = (golden.income as any[]).reduce((s, r) => s + r.total - (r.spentCents ?? 0), 0);
    expect(netIncomeCents(collected, spentCents)).toBe(perAccount);
  });
});
