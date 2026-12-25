// @vitest-environment happy-dom
//
// Picking what an exchange returns: by the variant, the price and what it was
// sold as, so two colours of one code, or one barcode from two stands, are
// two items.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("../../wailsjs/go/main/App", () => ({ GetExchangeInvoice: vi.fn(), GetAppSettings: vi.fn() }));

import { GetAppSettings, GetExchangeInvoice } from "../../wailsjs/go/main/App";
import { effectiveExchangePrice, soldItemName } from "@/lib/exchange";
import { useExchangeDialog } from "./useExchangeDialog";

const getSale = vi.mocked(GetExchangeInvoice);
const line = (over: Record<string, unknown>) => ({
  code: "CA24", barcode: "111", name: "Lady Pants", price: 30, discount: 0, available: 1, dealDiscount: 0, ...over,
});

async function load(items: any[]) {
  getSale.mockResolvedValue({ id: 7, invoiceCode: "SA/CT/2026/00007", client: { name: "Walk-In" }, items } as any);
  const d = useExchangeDialog(() => "half_up");
  d.invoiceCode.value = "SA/CT/2026/00007";
  await d.loadInvoice();
  return d;
}
const picked = (d: any) => d.returned.value.map((r: any) => [r.barcode, r.saleOption ?? "", r.qty, r.price]);

beforeEach(() => vi.clearAllMocks());

describe("useExchangeDialog", () => {
  it("picks the second colour of a code, not one more of the first", async () => {
    const d = await load([line({ barcode: "111", color: "Black" }), line({ barcode: "222", color: "Red" })]);
    d.selectReturned(d.invoice.value!.items[0]!);
    d.selectReturned(d.invoice.value!.items[1]!);
    expect(d.scanError.value).toBe("");
    expect(picked(d)).toEqual([["111", "", 1, 30], ["222", "", 1, 30]]);
    d.removeReturned(d.invoice.value!.items[0]!);
    expect(picked(d)).toEqual([["222", "", 1, 30]]);
  });

  it("keeps two stands apart, each at what was paid", async () => {
    const d = await load([
      line({ saleOption: "Window" }),
      line({ saleOption: "$10 stand", deal: "$10 each", dealDiscount: 20 }),
    ]);
    expect(d.invoice.value!.items).toHaveLength(2);
    d.selectReturned(d.invoice.value!.items[1]!);
    expect(picked(d)).toEqual([["111", "$10 stand", 1, 10]]);
    expect(d.selectedFor(d.invoice.value!.items[0]!)).toBeUndefined();
    expect(d.returned.value[0]).toMatchObject({ soldUnitPrice: 30, soldUnitDiscount: 0 });
  });

  it("scans the same barcode again onto the stand that still has units", async () => {
    const d = await load([line({ saleOption: "50% stand", discount: 50 }), line({ saleOption: "Table", discount: 50 })]);
    for (let i = 0; i < 2; i++) {
      d.scanValue.value = "111";
      d.scanItem();
    }
    expect(d.scanError.value).toBe("");
    expect(picked(d)).toEqual([["111", "50% stand", 1, 15], ["111", "Table", 1, 15]]);
    d.scanValue.value = "111";
    d.scanItem();
    expect(d.scanError.value).toBe("All available units of this item are already selected.");
  });

  it("scans a barcode exactly before reading it as a code", async () => {
    const d = await load([line({ code: "222", barcode: "111" }), line({ barcode: "222" })]);
    d.scanValue.value = "222";
    d.scanItem();
    expect(picked(d)).toEqual([["222", "", 1, 30]]);
  });

  it("still shows a deal's free and paid units as one item, at the shelf price", async () => {
    const d = await load([
      line({ deal: "Buy 1 get 1", free: true, dealDiscount: 30 }),
      line({ deal: "Buy 1 get 1", free: false, dealDiscount: 0 }),
    ]);
    const [item, ...rest] = d.invoice.value!.items;
    expect(rest).toEqual([]);
    expect(item).toMatchObject({ available: 2, freeQty: 1 });
    expect(effectiveExchangePrice(item!)).toBe(30);
  });
});

describe("soldItemName", () => {
  it("says what it was sold as, like the receipt", () => {
    expect(soldItemName({ name: "Lady Pants", saleOption: "$10 stand" })).toBe("Lady Pants ($10 stand)");
    expect(soldItemName({ name: "Lady Pants", saleOption: "" })).toBe("Lady Pants");
    expect(soldItemName({})).toBe("");
  });
});

// The till is asked for real sales by their full code; only these exist.
describe("a typed 5-digit number", () => {
  const settings = vi.mocked(GetAppSettings);
  let sales: string[] = [];
  let refuse: Record<string, string> = {};

  async function type(number: string, today: string) {
    vi.useFakeTimers({ now: new Date(`${today}T12:00:00`), toFake: ["Date"] });
    settings.mockResolvedValue({ branchCode: "ct" } as any);
    getSale.mockImplementation((async (code: string) => {
      if (refuse[code]) throw refuse[code];
      if (!sales.includes(code)) throw "sales invoice not found";
      return { id: 1, invoiceCode: code, client: { name: "Walk-In" }, items: [line({})] };
    }) as any);
    const d = useExchangeDialog(() => "half_up");
    d.invoiceCode.value = number;
    await d.loadInvoice();
    return { found: d.invoice.value?.invoiceCode, error: d.invoiceError.value, asked: getSale.mock.calls.map((c) => c[0]) };
  }
  beforeEach(() => {
    sales = [];
    refuse = {};
  });
  afterEach(() => vi.useRealTimers());

  it("finds a December sale on 1 January", async () => {
    sales = ["SA/CT/2026/03512"];
    expect((await type("03512", "2027-01-01")).found).toBe("SA/CT/2026/03512");
  });

  it("takes this year's sale when both years have the number", async () => {
    sales = ["SA/CT/2026/00005", "SA/CT/2027/00005"];
    const r = await type("00005", "2027-01-02");
    expect(r.found).toBe("SA/CT/2027/00005");
    expect(r.asked).toEqual(["SA/CT/2027/00005"]);
  });

  it("still finds this year's sale on 31 December", async () => {
    sales = ["SA/CT/2026/03512"];
    expect((await type("03512", "2026-12-31")).found).toBe("SA/CT/2026/03512");
  });

  it("does not look at last year when this year's sale was refused", async () => {
    sales = ["SA/CT/2026/00005"];
    refuse = { "SA/CT/2027/00005": "the exchange time has passed" };
    const r = await type("00005", "2027-01-20");
    expect(r.found).toBeUndefined();
    expect(r.error).toBe("the exchange time has passed");
    expect(r.asked).toHaveLength(1);
  });

  it("says not found when neither year has it", async () => {
    expect((await type("09999", "2027-01-01")).error).toBe("sales invoice not found");
  });

  it("asks for a full code as typed, once", async () => {
    sales = ["SA/CT/2026/03512"];
    expect((await type("SA/CT/2026/03512", "2027-01-01")).asked).toEqual(["SA/CT/2026/03512"]);
  });
});
