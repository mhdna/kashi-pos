// @vitest-environment happy-dom
//
// Closing a shift that money was spent from: the balances at the top say what
// is left to count, with the money spent shown as a minus. They used to show
// what came in ($250) while the count under them expected $230.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import ui from "@/ui";

vi.mock("vue-router", () => ({ useRouter: () => ({ push: vi.fn() }) }));
vi.mock("@/stores/auth", () => ({ useAuthStore: () => ({ logout: vi.fn() }) }));
vi.mock("@/lib/sound", () => ({ playErrorSound: vi.fn(), playSuccessSound: vi.fn() }));
vi.mock("../../wailsjs/runtime/runtime", () => ({ EventsOn: vi.fn(() => () => {}) }));
vi.mock("../../wailsjs/go/main/App", () => ({
  GetOpenShift: vi.fn(),
  ListShiftBalances: vi.fn(),
  ListSalespersons: vi.fn(),
  CloseShiftByID: vi.fn(),
  OpenShift: vi.fn(),
  GetShiftExpectedTotals: vi.fn(),
  CheckShiftReceiptCaptured: vi.fn(),
  ShutDownComputer: vi.fn(),
  SkipShiftReceiptUpload: vi.fn(),
  SwitchShiftReceiptToLocal: vi.fn(),
  GetSpendSummary: vi.fn(),
  ListCurrencies: vi.fn().mockResolvedValue([]),
  GetAppSettings: vi.fn().mockResolvedValue({}),
  GetSettings: vi.fn().mockResolvedValue({}),
  GetCloseShiftSyncGate: vi.fn().mockResolvedValue({ required: false }),
  BypassCloseShiftSyncGate: vi.fn(),
  CancelSyncFlush: vi.fn(),
  FlushSyncOutbox: vi.fn(),
}));

import * as App from "../../wailsjs/go/main/App";
import CloseShiftCard from "./CloseShiftCard.vue";

const api = vi.mocked(App) as any;
let wrapper: VueWrapper<any> | null = null;

beforeEach(() => {
  api.GetOpenShift.mockResolvedValue({ id: 42, createdAt: "2026-12-22 08:00:00" });
  api.ListSalespersons.mockResolvedValue([{ id: 7, fullName: "Rami", isCurrent: true }]);
  api.ListCurrencies.mockResolvedValue([
    { code: "USD", symbol: "$", unitsPerUsd: 1, cashRoundingUnit: 1 },
    { code: "LBP", symbol: "LL", unitsPerUsd: 90000, cashRoundingUnit: 10000 },
  ]);
  api.CloseShiftByID.mockResolvedValue({ receiptPrinted: false });
});

afterEach(() => {
  wrapper?.unmount();
  wrapper = null;
  document.body.innerHTML = "";
  vi.clearAllMocks();
});

async function show() {
  wrapper = mount(CloseShiftCard, { global: { plugins: [ui] }, attachTo: document.body });
  await flushPromises();
  // The till has one closing person to pick.
  (wrapper.vm as any).closingPersonId = 7;
  await flushPromises();
  return wrapper;
}

const balances = () => wrapper!.findAll('[data-test="close-balance"]');
const amount = (i: number) => balances()[i]!.find('[data-test="close-balance-amount"]').text();

describe("close shift after spending", () => {
  it("the reported case: $250 with $20 spent shows $230, and the −$20", async () => {
    api.ListShiftBalances.mockResolvedValue([
      { accountId: 1, accountName: "Cash $$", balance: 25000, currencyCode: "USD", spentCents: 2000, spentAmount: 2000, leftAmount: 23000 },
      { accountId: 2, accountName: "Visa", balance: 4000, currencyCode: "USD" },
    ]);
    api.GetSpendSummary.mockResolvedValue({ shiftExpenses: [{ id: 1, description: "Tape", amount: 2000, currencyCode: "USD" }] });
    api.GetShiftExpectedTotals.mockResolvedValue({
      expectedUsd: 23000, expectedLbp: 0, expectedVisa: 4000, expectedWhish: 0, usdBillCounts: { "100": 2, "20": 1, "10": 1 },
    });
    await show();
    expect(amount(0)).toBe("$230.00");
    const spent = balances()[0]!.find('[data-test="close-balance-spent"]').text();
    expect(spent).toContain("Before: $250.00");
    expect(spent).toContain("−$20.00");
    // What the count is filled in with is the same $230, not $210.
    expect(wrapper!.text()).toContain("USD counted total$230.00");
    // Nothing was spent from Visa: no extra line.
    expect(amount(1)).toBe("$40.00");
    expect(balances()[1]!.find('[data-test="close-balance-spent"]').exists()).toBe(false);
  });

  it("LL is taken off in LL, and an account below zero says so", async () => {
    api.ListShiftBalances.mockResolvedValue([
      { accountId: 2, accountName: "Cash LL", balance: 1000, currencyCode: "LBP", spentCents: 222, spentAmount: 20000000, leftAmount: 70000000 },
      { accountId: 3, accountName: "Whish", balance: 0, currencyCode: "USD", spentCents: 1500, spentAmount: 1500, leftAmount: -1500 },
    ]);
    api.GetSpendSummary.mockResolvedValue({});
    api.GetShiftExpectedTotals.mockResolvedValue({
      expectedUsd: 0, expectedLbp: 700000, expectedVisa: 0, expectedWhish: -1500, usdBillCounts: {},
    });
    await show();
    expect(balances()[0]!.text()).toMatch(/−(LL|LBP) 200,000/);
    expect(amount(0)).toMatch(/^(LL|LBP) 700,000$/);
    expect(amount(1)).toBe("−$15.00");
    expect(wrapper!.text()).toContain("700,000 LBP");
  });
});
