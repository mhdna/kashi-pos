import { nextTick, ref } from "vue";
import { GetAppSettings, GetExchangeInvoice } from "../../wailsjs/go/main/App";
import {
  mergeDealUnits,
  isSaleNotFound,
  normalizeExchangeCode,
  shortCodeCandidates,
  type ExchangeInvoice,
  type ExchangeItem,
  type ExchangeSelection,
} from "@/lib/exchange";
import { saleItemKey, selectedKey, selectionItem } from "@/lib/exchangeReturns";

// Selecting returned items is the dialog's only job - replacements are
// scanned/searched on the home screen itself after "Start exchange", with
// full discount/custom-price editing (see home.vue's onExchange).
export function useExchangeDialog(roundingMode: () => string) {
  const loading = ref(false);
  const invoiceCode = ref("");
  const scanValue = ref("");
  const invoice = ref<ExchangeInvoice | null>(null);
  const returned = ref<ExchangeItem[]>([]);
  const invoiceError = ref("");
  const scanError = ref("");
  const invoiceInput = ref<InstanceType<typeof import("@/ui").KTextField> | null>(
    null,
  );
  const scanInput = ref<InstanceType<typeof import("@/ui").KTextField> | null>(null);

  function focusInvoiceInput() {
    nextTick(() => invoiceInput.value?.focus());
  }

  function focusScanInput() {
    nextTick(() => scanInput.value?.focus());
  }

  async function loadInvoice() {
    const code = invoiceCode.value.trim();
    if (!code || loading.value) return;
    loading.value = true;
    invoiceError.value = "";
    try {
      const loaded = (await findSale(code)) as ExchangeInvoice;
      invoiceCode.value = loaded.invoiceCode;
      invoice.value = {
        ...loaded,
        items: mergeDealUnits((loaded.items ?? []).map((item) => ({
          ...item,
          price: Number(item.price),
          discount: Number(item.discount),
          available: Number(item.available),
        }))),
      };
      returned.value = [];
      scanValue.value = "";
      focusScanInput();
    } catch (error: any) {
      invoice.value = null;
      invoiceError.value = error?.toString() || "Sales invoice not found.";
      focusInvoiceInput();
    } finally {
      loading.value = false;
    }
  }

  // What is picked of this sold item. By variant, price and what it was sold
  // as: two colours of one code are two items, and so are two stands.
  function selectedFor(item: ExchangeItem): ExchangeItem | undefined {
    return returned.value.find((candidate) => selectedKey(candidate) === saleItemKey(item));
  }

  function selectReturned(item: ExchangeItem) {
    const existing = selectedFor(item);
    if (existing) {
      if (Number(existing.qty || 1) >= Number(item.available || 1)) {
        scanError.value = "All available units of this item are already selected.";
        return;
      }
      existing.qty = Number(existing.qty || 1) + 1;
    } else {
      returned.value.push(selectionItem(item, 1, roundingMode()));
    }
    scanError.value = "";
    scanValue.value = "";
    focusScanInput();
  }

  function scanItem() {
    const value = scanValue.value.trim();
    if (!value) return;
    scanError.value = "";

    const scanned = normalizeExchangeCode(value);
    const items = invoice.value?.items ?? [];
    let matches = items.filter((candidate) => normalizeExchangeCode(candidate.barcode || "") === scanned);
    if (!matches.length) matches = items.filter((candidate) => normalizeExchangeCode(candidate.code) === scanned);
    // Sold at two prices, the next scan takes the one with units left.
    const item =
      matches.find((candidate) => Number(selectedFor(candidate)?.qty || 0) < Number(candidate.available || 1)) ??
      matches[0];
    if (!item) {
      scanError.value = "This product is not available to return on the loaded invoice.";
      scanValue.value = "";
      focusScanInput();
      return;
    }
    selectReturned(item);
  }

  function removeReturned(item: ExchangeItem) {
    returned.value = returned.value.filter((picked) => selectedKey(picked) !== saleItemKey(item));
    focusScanInput();
  }

  function changeInvoice() {
    invoice.value = null;
    returned.value = [];
    scanValue.value = "";
    scanError.value = "";
    invoiceError.value = "";
    focusInvoiceInput();
  }

  function createSelection(): ExchangeSelection | null {
    if (!invoice.value || returned.value.length === 0) return null;
    return {
      originalInvoiceId: invoice.value.id,
      originalInvoiceCode: invoice.value.invoiceCode,
      client: { ...invoice.value.client },
      returned: returned.value.map((item) => ({ ...item })),
    };
  }

  function clearForm() {
    invoiceCode.value = "";
    invoice.value = null;
    returned.value = [];
    scanValue.value = "";
    invoiceError.value = "";
    scanError.value = "";
    loading.value = false;
  }

  return {
    loading,
    invoiceCode,
    scanValue,
    invoice,
    returned,
    invoiceError,
    scanError,
    invoiceInput,
    scanInput,
    focusInvoiceInput,
    loadInvoice,
    selectReturned,
    selectedFor,
    scanItem,
    removeReturned,
    changeInvoice,
    createSelection,
    clearForm,
  };
}

// A typed 5-digit number has no year on it, and numbers start again at 00001
// every January: it is this year's sale, or last year's when this year has none
// (a December sale brought back in January).
async function findSale(value: string) {
  if (!/^\d{5}$/.test(value)) return GetExchangeInvoice(value);

  const settings = await GetAppSettings();
  const branchCode = String(settings?.branchCode ?? "").trim().toUpperCase();
  if (!branchCode) throw new Error("Branch code is not configured.");

  const [thisYear, lastYear] = shortCodeCandidates(branchCode, value, new Date());
  try {
    return await GetExchangeInvoice(thisYear);
  } catch (error) {
    if (!isSaleNotFound(error)) throw error;
    return GetExchangeInvoice(lastYear);
  }
}
