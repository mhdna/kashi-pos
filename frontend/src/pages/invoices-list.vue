<template>
  <div class="invoices-page" @scroll.passive.capture="onTableScroll">
    <k-data-table-virtual
      ref="invoicesTable"
      class="invoices-table"
      :headers="headers"
      :items="items"
      :loading="loading && !replacingRows"
      height="100%"
      :item-height="52"
      fixed-header
      item-value="id"
      hover
      @click:row="openInvoiceRow"
    >
      <template
        v-for="filterHeader in filterableHeaders"
        :key="filterHeader.headerKey"
        #[`header.${filterHeader.headerKey}`]="{ column }"
      >
        <k-menu
          v-model="filterMenus[filterHeader.filterKey]"
          :close-on-content-click="false"
          location="bottom start"
        >
          <template #activator="{ props }">
            <button
              v-bind="props"
              class="invoice-filter-button"
              type="button"
              @click.stop
            >
              <span>{{ column.title }}</span>
              <k-icon
                :icon="filters[filterHeader.filterKey] ? 'mdi-filter' : 'mdi-filter-outline'"
                :color="filters[filterHeader.filterKey] ? 'primary' : undefined"
                size="15"
              />
            </button>
          </template>
          <k-card class="invoice-filter-menu" width="250" @click.stop>
            <k-card-text class="pa-3 pb-2">
              <k-text-field
                v-model="filterDrafts[filterHeader.filterKey]"
                autofocus
                clearable
                density="compact"
                hide-details
                :placeholder="t(filterHeader.placeholder)"
                variant="outlined"
                @keydown.enter="applyFilter(filterHeader.filterKey)"
              />
            </k-card-text>
            <k-card-actions class="px-3 pt-0">
              <k-btn
                size="small"
                variant="text"
                :disabled="!filters[filterHeader.filterKey] && !filterDrafts[filterHeader.filterKey]"
                @click="clearFilter(filterHeader.filterKey)"
              >
                {{ t("Clear") }}
              </k-btn>
              <k-spacer />
              <k-btn size="small" color="primary" variant="flat" @click="applyFilter(filterHeader.filterKey)">
                {{ t("Apply") }}
              </k-btn>
            </k-card-actions>
          </k-card>
        </k-menu>
      </template>
      <template #item.syncState="{ item }">
        <!-- A k-tooltip, not a title attribute: the till's web view
             shows no native tooltips. It opens on a tap too, for touch tills. -->
        <k-tooltip :text="syncDotTitle(item)" location="end" open-on-click max-width="480">
          <template #activator="{ props: tip }">
            <span v-bind="tip" class="d-inline-flex pa-1" @click.stop>
              <k-progress-circular
                v-if="item.syncState === 'pending'"
                indeterminate
                size="12"
                width="2"
                color="warning"
              />
              <k-icon
                v-else
                icon="mdi-circle"
                size="10"
                :color="syncDotColor(item.syncState)"
              />
            </span>
          </template>
        </k-tooltip>
      </template>
      <template #item.invoiceCode="{ item }">
        <span class="font-weight-bold invoice-code">
          {{ item.invoiceCode || t("Invoice #{id}", { id: item.id }) }}
        </span>
        <k-chip v-if="item.cancelled" size="x-small" color="error" variant="tonal" class="ml-2">{{ t("Cancelled") }}</k-chip>
      </template>
      <template #item.clientId="{ item }">
        <span class="invoice-cell-truncate" :title="item.clientName || t('Walk-In')">
          {{ item.clientName || t("Walk-In") }}
        </span>
      </template>
      <template #item.salespersonName="{ item }">
        <k-chip
          size="small"
          variant="text"
          prepend-icon="mdi-account-tie"
          :title="item.salespersonName || t('No salesman')"
        >
          {{ salespersonFirstName(item.salespersonName) }}
        </k-chip>
      </template>
      <template #item.settlementAccounts="{ item }">
        <span
          class="invoice-cell-truncate"
          :class="{ 'text-medium-emphasis': !item.settlementAccounts?.length }"
          :title="settlementAccountsLabel(item.settlementAccounts)"
        >
          {{ settlementAccountsLabel(item.settlementAccounts) }}
        </span>
      </template>
      <template #item.createdAt="{ item }">{{ formatDate(item.createdAt) }}</template>
      <template #item.rating="{ item }">
        <k-tooltip
          v-if="ratingOf(item)"
          :text="ratingOf(item)?.answer || ratingEmoji(ratingOf(item)?.rating ?? 0)"
          location="start"
          open-on-click
        >
          <template #activator="{ props: tip }">
            <span v-bind="tip" class="invoice-rating" @click.stop>
              {{ ratingEmoji(ratingOf(item)?.rating ?? 0) }}
            </span>
          </template>
        </k-tooltip>
      </template>
      <template #item.grandTotal="{ item }">
        <span class="font-weight-bold">${{ money(item.grandTotal) }}</span>
      </template>
      <template #item.actions="{ item }">
        <k-btn
          icon="mdi-printer-outline"
          variant="text"
          density="comfortable"
          :loading="printingId === item.id"
          :title="t('Print receipt again')"
          @click.stop="reprint(item)"
        />
        <k-menu v-model="actionMenus[item.id]" location="bottom end">
          <template #activator="{ props }">
            <k-btn v-bind="props" icon="mdi-dots-vertical" variant="text" density="comfortable" @click.stop />
          </template>
          <k-list density="compact" min-width="190">
            <k-list-item prepend-icon="mdi-account-edit" :title="t('Change Client')" @click.stop="startChange('client', item)" />
            <k-list-item prepend-icon="mdi-account-tie" :title="t('Change Salesman')" @click.stop="startLineSalespersons(item)" />
            <k-list-item prepend-icon="mdi-cash-sync" :title="t('Change Settlement')" :disabled="settlementLoading" @click.stop="startSettlementChange(item)" />
            <k-list-item v-if="auth.isAdmin" prepend-icon="mdi-cash-check" :title="t('Fix Rounding')" @click.stop="requestRounding(item)" />
            <k-list-item v-if="auth.isAdmin && item.isSale && !item.cancelled" prepend-icon="mdi-cancel" :title="t('Cancel Invoice')" base-color="error" @click.stop="requestCancel(item)" />
            <k-list-item v-if="auth.isAdmin && !item.cancelled" prepend-icon="mdi-delete-outline" :title="t('Delete Invoice')" base-color="error" @click.stop="requestDelete(item)" />
          </k-list>
        </k-menu>
      </template>
      <template #no-data>
        <div class="invoices-empty pa-8 text-center">
          <k-icon icon="mdi-cash-register" size="48" class="mb-3 text-medium-emphasis" />
          <div class="text-subtitle-1 font-weight-bold">{{ t("No invoices found") }}</div>
          <div class="text-body-2 text-medium-emphasis">{{ t("Completed invoices will appear here.") }}</div>
        </div>
      </template>
    </k-data-table-virtual>

    <k-dialog v-model="detailOpen" max-width="700">
      <k-card v-if="selected">
        <k-card-title class="invoice-detail-header d-flex align-center">
          <div>
            <div class="text-h6">{{ selected.invoiceCode }}</div>
            <div class="text-caption text-medium-emphasis">
              {{ formatDate(selected.createdAt) }}
            </div>
          </div>
          <k-spacer />
          <k-btn icon="mdi-printer-outline" variant="text" :loading="printingId === selected.id" :title="t('Print receipt')" @click="reprint(selected)" />
          <k-btn icon="mdi-close" variant="text" :aria-label="t('Close invoice details')" @click="detailOpen = false" />
        </k-card-title>
        <k-card-text class="invoice-detail-content">
          <!-- Who and what, as plain labelled facts: no boxes, no coloured icons. -->
          <dl class="invoice-facts mb-5" data-test="invoice-facts">
            <div>
              <dt>{{ t("Client") }}</dt>
              <dd>
                {{ selected.clientName || t("Walk-In") }}
                <span class="invoice-facts-sub">{{ selected.clientPhone ? formatLebanesePhone(selected.clientPhone) : t("No phone number") }}</span>
              </dd>
            </div>
            <div>
              <dt>{{ t("Salesman") }}</dt>
              <dd>{{ selected.salespersonName || t("No salesman") }}</dd>
            </div>
            <div>
              <dt>{{ t("Points earned") }}</dt>
              <dd>{{ Number(selected.loyaltyPointsEarned ?? Math.floor(Number(selected.grandTotal || 0) / 100)).toLocaleString() }}</dd>
            </div>
            <div>
              <dt>{{ t("Note") }}</dt>
              <dd :class="{ 'text-medium-emphasis': !selected.notes?.trim() }">{{ selected.notes?.trim() || t("None") }}</dd>
            </div>
          </dl>

          <section class="invoice-detail-section mb-4">
            <div v-if="selected.payments?.length" class="settlement-list">
              <div v-for="payment in selected.payments" :key="`${payment.accountId}-${payment.amount}`" class="settlement-row">
                <span>{{ settlementAccountName(payment) }}</span>
                <span class="payment-amount" data-test="payment-amount">
                  <span v-if="paymentLabels(payment).equivalent" class="payment-equivalent text-medium-emphasis">{{ paymentLabels(payment).equivalent }}</span>
                  <span class="font-weight-bold">{{ paymentLabels(payment).main }}</span>
                </span>
              </div>
              <div class="settlement-row settlement-total"><span>{{ t("Total paid") }}</span><span>${{ cents(selectedPaid) }}</span></div>
            </div>
            <div v-else class="text-body-2 text-medium-emphasis">{{ t("No settlement recorded.") }}</div>
          </section>

          <div class="invoice-detail-scroll">
            <div class="section-label mb-2">{{ t("Items") }}</div>
            <k-list class="invoice-items-list pa-0 mb-4" density="compact">
              <k-list-item v-for="line in selected.items" :key="line.lineId ?? `${line.barcode}-${line.price}-${line.discount}`">
                <template #title>
                  {{ soldItemName(line) }}
                  <k-chip
                    v-if="line.deal && (line.free || line.dealDiscount)"
                    class="ms-1"
                    :color="line.free ? 'success' : 'deep-purple'"
                    label
                    size="x-small"
                    :text="line.free ? `FREE, ${line.deal}` : line.deal"
                    variant="flat"
                  />
                </template>
                <template #subtitle>{{ line.qty }} × ${{ Number(line.price).toFixed(2) }}<span v-if="line.discount"> · {{ t("{discount}% discount", { discount: line.discount }) }}</span><span v-if="line.salespersonName"> · {{ t("Sold by {name}", { name: line.salespersonName }) }}</span></template>
                <InvoiceLineDetails :line="line" />
                <template #append>
                  <k-tooltip v-if="line.note" :text="line.note" location="top"><template #activator="{ props: tooltipProps }"><k-icon v-bind="tooltipProps" icon="mdi-note-text-outline" size="18" color="primary" class="me-3" /></template></k-tooltip>
                  <span class="font-weight-bold">${{ Number(line.lineTotal).toFixed(2) }}</span>
                </template>
              </k-list-item>
            </k-list>
            <div class="totals invoice-totals">
              <div><span>{{ t("Subtotal") }}</span><span>${{ cents(selected.subtotal) }}</span></div>
              <div><span>{{ t("Discount") }}</span><span class="text-red">-${{ cents(Number(selected.subtotal) - Number(selected.discountedTotal)) }}</span></div>
              <k-divider class="my-2" />
              <div class="text-body-1 font-weight-bold"><span>{{ t("Total") }}</span><span>${{ cents(selected.grandTotal) }}</span></div>
            </div>
          </div>
        </k-card-text>
      </k-card>
    </k-dialog>

    <k-dialog v-model="cancelOpen" max-width="460">
      <k-card>
        <k-card-title>{{ t("Cancel invoice?") }}</k-card-title>
        <k-card-text>
          <p class="mb-3">
            {{ t("{invoice} is returned in full: the ${amount} is refunded to its payment account and the items come back. Both stay on record marked Cancelled, and neither counts in sales stats, here or in central.", { invoice: cancelTarget?.invoiceCode || t("This invoice"), amount: money(cancelTarget?.grandTotal) }) }}
          </p>
          <k-text-field v-model="cancelReason" :placeholder="t('Reason (optional)')" density="compact" hide-details />
        </k-card-text>
        <k-card-actions>
          <k-spacer />
          <k-btn variant="text" @click="cancelOpen = false">{{ t("Keep") }}</k-btn>
          <k-btn color="error" :loading="cancelling" @click="cancelSelected">{{ t("Cancel invoice") }}</k-btn>
        </k-card-actions>
      </k-card>
    </k-dialog>

    <k-dialog v-model="deleteOpen" max-width="420">
      <k-card
        ><k-card-title>{{ t("Delete invoice?") }}</k-card-title
        ><k-card-text
          >{{ t("This permanently deletes {invoice} and its payment records. Only an invoice that hasn't been uploaded to central can be deleted; for a sale that has, use Cancel Invoice.", { invoice: deleteInvoice?.invoiceCode || t("this invoice") }) }}</k-card-text
        ><k-card-actions
          ><k-spacer /><k-btn variant="text" @click="deleteOpen = false">{{ t("Cancel") }}</k-btn
          ><k-btn color="error" :loading="deleting" @click="deleteSelected"
            >{{ t("Delete") }}</k-btn
          ></k-card-actions
        ></k-card
      >
    </k-dialog>
    <k-dialog v-model="roundingOpen" max-width="420">
      <k-card>
        <k-card-title>{{ t("Fix invoice rounding?") }}</k-card-title>
        <k-card-text>
          {{ t("This applies the current rounding settings to {invoice} and updates its payments, balances, income, and receipt total.", { invoice: roundingInvoice?.invoiceCode || t("this invoice") }) }}
        </k-card-text>
        <k-card-actions>
          <k-spacer /><k-btn variant="text" @click="roundingOpen = false">{{ t("Cancel") }}</k-btn>
          <k-btn color="primary" :loading="rounding" @click="roundSelected">{{ t("Fix rounding") }}</k-btn>
        </k-card-actions>
      </k-card>
    </k-dialog>
    <InvoiceChangeDialog
      v-model="changeOpen"
      :type="changeType"
      :invoice="changeInvoice"
      @saved="onChangeSaved"
      @error="notify($event, 'error')"
    />
    <InvoiceLineSalespersonDialog
      v-model="lineSalespersonsOpen"
      :invoice="changeInvoice"
      @saved="onChangeSaved"
      @error="notify($event, 'error')"
    />
    <k-snackbar
      v-model="snackbar.show"
      class="app-snackbar"
      timeout="3500"
      location="top"
      variant="flat"
      >{{ snackbar.text }}</k-snackbar
    >
  </div>
</template>

<script lang="ts">
// The unfiltered list's first page as it was last shown, kept for as long
// as the app runs: opening the page paints it at once and the fresh page
// replaces it in place, instead of an empty table and a loading bar.
const pageCache: { firstPage: { items: any[]; total: number; endReached: boolean } | null } = {
  firstPage: null,
};
</script>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, shallowRef } from "vue";
import { soldItemName } from "@/lib/exchange";
import { paymentLabels } from "@/lib/paymentDisplay";
import { useRouter } from "vue-router";
import {
  CancelInvoice,
  DeleteInvoice,
  RoundInvoice,
  GetInvoiceDetails,
  GetInvoiceForSettlementChange,
  GetInvoiceSyncStates,
  GetInvoiceRatings,
  GetAppSettings,
  ListInvoicesFilteredPage,
  ReprintInvoice,
} from "../../wailsjs/go/main/App";
import { EventsOn } from "../../wailsjs/runtime/runtime";
import { notifyIncomeChanged } from "@/lib/incomeEvents";
import { pendingSettlementInvoice } from "@/composables/useNavActions";
import { toClient } from "@/lib/client";
import { formatLebanesePhone } from "@/lib/phone";
import { prefetchInvoiceEditOptions } from "@/lib/invoiceEditOptions";
import InvoiceChangeDialog from "@/components/InvoiceChangeDialog.vue";
import InvoiceLineSalespersonDialog from "@/components/InvoiceLineSalespersonDialog.vue";
import InvoiceLineDetails from "@/components/InvoiceLineDetails.vue";
import { formatServerDateTime } from "@/lib/datetime";
import { useAuthStore } from "../stores/auth";
import { t } from "@/i18n";

const PAGE_SIZE = 20;
const PRELOAD_DISTANCE_PX = 600;
type InvoiceFilterKey = "invoiceCode" | "customer" | "salesperson" | "paidTo" | "date" | "total";
type InvoiceFilterValues = Record<InvoiceFilterKey, string>;

const emptyInvoiceFilters = (): InvoiceFilterValues => ({
  invoiceCode: "",
  customer: "",
  salesperson: "",
  paidTo: "",
  date: "",
  total: "",
});
const filters = reactive<InvoiceFilterValues>(emptyInvoiceFilters());
const filterDrafts = reactive<InvoiceFilterValues>(emptyInvoiceFilters());
const filterMenus = reactive<Record<InvoiceFilterKey, boolean>>({
  invoiceCode: false,
  customer: false,
  salesperson: false,
  paidTo: false,
  date: false,
  total: false,
});
const filterableHeaders: {
  headerKey: string;
  filterKey: InvoiceFilterKey;
  placeholder: string;
}[] = [
  { headerKey: "invoiceCode", filterKey: "invoiceCode", placeholder: "Invoice code contains…" },
  { headerKey: "clientId", filterKey: "customer", placeholder: "Customer contains…" },
  { headerKey: "salespersonName", filterKey: "salesperson", placeholder: "Salesman contains…" },
  { headerKey: "settlementAccounts", filterKey: "paidTo", placeholder: "Payment account contains…" },
  { headerKey: "createdAt", filterKey: "date", placeholder: "Date, e.g. 2026-08-21" },
  { headerKey: "grandTotal", filterKey: "total", placeholder: "Amount, e.g. 25.00" },
];
const cachedPage = pageCache.firstPage;
let endReached = cachedPage?.endReached ?? false;
const loadedIds = new Set<number>(cachedPage?.items.map((item) => item.id));
const items = shallowRef<any[]>(cachedPage?.items ?? []),
  totalItems = ref(cachedPage?.total ?? 0),
  loading = ref(false),
  initialized = ref(Boolean(cachedPage)),
  // The rows on screen stay until the first fresh page replaces them.
  replacingRows = ref(false);
const hasMore = computed(
  () => !initialized.value || (!endReached && items.value.length < totalItems.value),
);
const invoicesTable = ref<{ scrollToIndex: (index: number) => void } | null>(null);
const auth = useAuthStore();
const router = useRouter();
const selected = ref<any>(null),
  detailOpen = ref(false),
  changeOpen = ref(false),
  lineSalespersonsOpen = ref(false),
  printingId = ref<number | null>(null);
const deleteOpen = ref(false),
  deleting = ref(false),
  deleteInvoice = ref<any>(null);
const cancelOpen = ref(false),
  cancelling = ref(false),
  cancelTarget = ref<any>(null),
  cancelReason = ref("");
const roundingOpen = ref(false),
  rounding = ref(false),
  roundingInvoice = ref<any>(null);
const actionMenus = reactive<Record<number, boolean>>({});
const changeType = ref<"client" | "salesperson">("client"),
  changeInvoice = ref<any>(null);
const snackbar = reactive({ show: false, text: "", color: "success" });
const settlementLoading = ref(false);
const selectedPaid = computed(() =>
  (selected.value?.payments ?? []).reduce((sum: number, payment: any) => sum + Number(payment.amount || 0), 0),
);
function money(value: number | undefined) {
  return ((Number(value) || 0) / 100).toFixed(2);
}
function cents(value: number | undefined) {
  return ((Number(value) || 0) / 100).toFixed(2);
}
function settlementAccountName(payment: any): string {
  const name = String(payment.accountName || t("Cash"));
  const normalizedName = name.trim().toLowerCase();
  if (normalizedName.startsWith("on account")) return t("On Account");
  if (normalizedName.startsWith("on coupon")) return t("On Coupon");
  return name;
}
function formatDate(value?: string) {
  return value ? formatServerDateTime(value) : t("Date unavailable");
}
function settlementAccountsLabel(accounts?: string[]) {
  return accounts?.length ? accounts.join(", ") : "—";
}
function salespersonFirstName(name?: string) {
  const trimmed = name?.trim();
  return trimmed ? trimmed.split(/\s+/)[0] : t("No salesman");
}
// The first column is each invoice's sync state with central, shown to every
// user so cashiers can see their sales upload.
const baseHeaders = computed(() => [
  { title: "", key: "syncState", sortable: false, width: "28px" },
  { title: t("Invoice"), key: "invoiceCode", width: "165px" },
  { title: t("Customer"), key: "clientId", width: "120px" },
  { title: t("Salesman"), key: "salespersonName", width: "120px" },
  { title: t("Paid To"), key: "settlementAccounts", sortable: false, width: "120px" },
  { title: t("Date"), key: "createdAt", width: "170px" },
  { title: "", key: "rating", sortable: false, width: "36px", align: "center" as const },
  { title: t("Total"), key: "grandTotal", width: "80px", align: "end" as const },
  {
    title: "",
    key: "actions",
    sortable: false,
    width: "90px",
    align: "end" as const,
  },
]);
// The sync dot column is for admins only.
const headers = computed(() =>
  baseHeaders.value.filter(
    (header) =>
      (ratingsEnabled.value || header.key !== "rating") && (auth.isAdmin || header.key !== "syncState"),
  ),
);

// How the client rated the sale in central's WhatsApp poll (invoice_ratings.go):
// the answers live in central, so they're fetched for the invoices loaded here.
// The invoice_ratings setting (Behaviour, on by default) hides the column.
type InvoiceRating = { rating: number; answer: string };
const ratingsEnabled = ref(true);
const ratings = reactive<Record<string, InvoiceRating>>({});
function ratingOf(item: { invoiceCode?: string }): InvoiceRating | undefined {
  return item.invoiceCode ? ratings[item.invoiceCode] : undefined;
}
function ratingEmoji(rating: number): string {
  if (rating >= 4) return "😍";
  if (rating === 3) return "🙂";
  return "😕";
}
async function loadRatings(rows: Array<{ invoiceCode?: string }>) {
  if (!ratingsEnabled.value) return;
  const codes = [...new Set(rows.map((row) => row.invoiceCode).filter((code): code is string => Boolean(code)))];
  for (let i = 0; i < codes.length; i += 200) {
    try {
      const found = (await GetInvoiceRatings(codes.slice(i, i + 200))) ?? {};
      if (!pageActive) return;
      Object.assign(ratings, found);
    } catch {
      // No ratings is fine: offline, or a central without them.
    }
  }
}
async function loadRatingsSetting() {
  try {
    const settings: any = await GetAppSettings();
    ratingsEnabled.value = settings?.invoiceRatingsEnabled !== false;
  } catch {}
  if (ratingsEnabled.value) void loadRatings(items.value);
}

function syncDotColor(state?: string) {
  if (state === "synced") return "success";
  if (state === "failed") return "error";
  if (state === "pending") return "warning";
  return "grey-lighten-1";
}
function syncDotTitle(item: { syncState?: string; syncError?: string }) {
  const reason = item.syncError ? ` (${item.syncError})` : "";
  if (item.syncState === "synced") return t("Confirmed on central");
  if (item.syncState === "failed") return `${t("Rejected by central")}${reason}`;
  if (item.syncState === "pending") return item.syncError ? `${t("Uploading — retrying")}${reason}` : t("Uploading to central…");
  return t("Not synced");
}

// Live sync column: whenever the outbox moves (an upload lands, fails, or
// is retried), re-read just the invoices still showing a spinner and swap
// in their new state -- not a full refresh(), which would reset the scroll
// position and the loaded pages. sync_state_changed only fires on a real
// transition, so this costs nothing while the till is idle or offline.
let syncStatesInFlight = false;
let syncStatesAgain = false;
async function refreshSyncStates() {
  if (syncStatesInFlight) {
    syncStatesAgain = true;
    return;
  }
  const pendingIds = items.value.filter((item) => item.syncState === "pending").map((item) => item.id);
  if (pendingIds.length === 0) return;
  syncStatesInFlight = true;
  try {
    const states = await GetInvoiceSyncStates(pendingIds);
    if (!pageActive) return;
    const byId = new Map(states.map((s) => [s.invoiceId, s]));
    items.value = items.value.map((item) => {
      const next = byId.get(item.id);
      if (!next || (next.state === item.syncState && next.error === item.syncError)) return item;
      return { ...item, syncState: next.state, syncError: next.error };
    });
  } catch {
    // Best-effort: the next sync_state_changed tries again.
  } finally {
    syncStatesInFlight = false;
    if (syncStatesAgain) {
      syncStatesAgain = false;
      void refreshSyncStates();
    }
  }
}
async function openInvoice(item: any) {
  try {
    selected.value = await GetInvoiceDetails(item.id);
    detailOpen.value = true;
  } catch {
    notify(t("Could not load invoice details"), "error");
  }
}
function openInvoiceRow(_event: any, row: { item: any }) {
  openInvoice(row.item);
}
async function reprint(item: any) {
  printingId.value = item.id;
  try {
    await ReprintInvoice(item.id);
    notify(t("Receipt sent to the default receipt printer"));
  } catch (e: any) {
    notify(e?.toString() || t("Could not print receipt"), "error");
  } finally {
    printingId.value = null;
  }
}
function startLineSalespersons(item: any) {
  actionMenus[item.id] = false;
  changeInvoice.value = item;
  lineSalespersonsOpen.value = true;
}
function startChange(type: "client" | "salesperson", item: any) {
  actionMenus[item.id] = false;
  changeType.value = type;
  changeInvoice.value = item;
  changeOpen.value = true;
}

async function startSettlementChange(item: any) {
  actionMenus[item.id] = false;
  settlementLoading.value = true;
  try {
    const details = await GetInvoiceForSettlementChange(item.id);
    pendingSettlementInvoice.value = {
      id: details.id,
      invoiceCode: details.invoiceCode,
      items: details.items ?? [],
      client: toClient({ id: details.clientId, name: details.clientName, phone: details.clientPhone }),
      salesperson:
        details.salespersonId > 0
          ? { id: details.salespersonId, fullName: details.salespersonName }
          : null,
      notes: details.notes ?? "",
      grandTotalCents: Number(details.grandTotal ?? 0),
      entries: details.entries ?? [],
    };
    await router.push("/home");
  } catch (e: any) {
    notify(e?.toString() || t("Could not load invoice for settlement change"), "error");
  } finally {
    settlementLoading.value = false;
  }
}
function requestCancel(item: any) {
  actionMenus[item.id] = false;
  cancelTarget.value = item;
  cancelReason.value = "";
  cancelOpen.value = true;
}
async function cancelSelected() {
  if (!cancelTarget.value || !auth.isAdmin) return;
  cancelling.value = true;
  try {
    await CancelInvoice(cancelTarget.value.id, cancelReason.value);
    notifyIncomeChanged();
    cancelOpen.value = false;
    notify(t("Invoice cancelled"));
    await refresh(true);
  } catch (e: any) {
    notify(e?.toString() || t("Could not cancel invoice"), "error");
  } finally {
    cancelling.value = false;
  }
}
function requestDelete(item: any) {
  actionMenus[item.id] = false;
  deleteInvoice.value = item;
  deleteOpen.value = true;
}
function requestRounding(item: any) {
  actionMenus[item.id] = false;
  roundingInvoice.value = item;
  roundingOpen.value = true;
}
async function roundSelected() {
  if (!roundingInvoice.value || !auth.isAdmin) return;
  rounding.value = true;
  try {
    await RoundInvoice(roundingInvoice.value.id);
    notifyIncomeChanged();
    roundingOpen.value = false;
    notify(t("Invoice rounding fixed"));
    await refresh(true);
  } catch (e: any) {
    notify(e?.toString() || t("Could not fix invoice rounding"), "error");
  } finally {
    rounding.value = false;
  }
}
async function deleteSelected() {
  if (!deleteInvoice.value || !auth.isAdmin) return;
  deleting.value = true;
  try {
    await DeleteInvoice(deleteInvoice.value.id);
    notifyIncomeChanged();
    deleteOpen.value = false;
    notify(t("Invoice deleted"));
    await refresh(true);
  } catch (e: any) {
    notify(e?.toString() || t("Could not delete invoice"), "error");
  } finally {
    deleting.value = false;
  }
}
async function onChangeSaved() {
  notify(t("Invoice updated"));
  await refresh(true);
}
function notify(text: string, color = "success") {
  snackbar.text = text;
  snackbar.color = color;
  snackbar.show = true;
}
let pageActive = true;
// Keyset cursor: id of the last invoice we've loaded. 0 asks for the first
// page. Each fetch is an indexed `id < cursor` seek, so scrolling deep
// stays as cheap as the first page (no OFFSET re-scan).
let nextCursor = cachedPage?.items.at(-1)?.id ?? 0;
let loadGeneration = 0;
let activeLoad: Promise<void> | null = null;
let scrollFrame: number | null = null;

function loadMore(): Promise<void> {
  if (!pageActive || activeLoad || !hasMore.value) return activeLoad ?? Promise.resolve();

  const generation = loadGeneration;
  const cursor = nextCursor;
  loading.value = true;
  activeLoad = (async () => {
    try {
      const result = await ListInvoicesFilteredPage(cursor, PAGE_SIZE, JSON.stringify(filters));
      if (!pageActive || generation !== loadGeneration) return;

      const pageItems = result.items ?? [];
      const newItems = pageItems.filter((item: any) => {
        if (loadedIds.has(item.id)) return false;
        loadedIds.add(item.id);
        return true;
      });
      items.value = replacingRows.value ? newItems : [...items.value, ...newItems];
      void loadRatings(newItems);
      replacingRows.value = false;
      // The backend only counts on the first page (cursor 0) and returns
      // total = -1 ("unchanged") thereafter, so infinite scroll never
      // re-runs COUNT(*) over the whole filtered set.
      if (typeof result.total === "number" && result.total >= 0) totalItems.value = result.total;
      initialized.value = true;
      endReached = pageItems.length < PAGE_SIZE;
      if (pageItems.length > 0) nextCursor = pageItems[pageItems.length - 1].id;
      if (cursor === 0 && !Object.values(filters).some(Boolean)) {
        pageCache.firstPage = { items: items.value, total: totalItems.value, endReached };
      }
    } catch (error: any) {
      if (!pageActive || generation !== loadGeneration) return;
      initialized.value = true;
      replacingRows.value = false;
      notify(error?.toString() || t("Could not load invoices"), "error");
    }
  })().finally(() => {
    if (generation === loadGeneration) loading.value = false;
    activeLoad = null;
  });
  return activeLoad;
}

function onTableScroll(event: Event) {
  if (scrollFrame !== null || loading.value || !hasMore.value) return;
  const target = event.target;
  if (!(target instanceof HTMLElement) || !target.classList.contains("k-table__wrapper")) return;

  scrollFrame = requestAnimationFrame(() => {
    scrollFrame = null;
    const remaining = target.scrollHeight - target.scrollTop - target.clientHeight;
    if (remaining <= PRELOAD_DISTANCE_PX) void loadMore();
  });
}

// keepRows leaves what's on screen up until the first fresh page replaces
// it - for coming back to the page and for edits to a row. A filter change
// clears the table instead, as the old rows no longer match it.
async function refresh(keepRows = false) {
  const previousLoad = activeLoad;
  loadGeneration++;
  replacingRows.value = keepRows && items.value.length > 0;
  if (!replacingRows.value) {
    items.value = [];
    totalItems.value = 0;
    initialized.value = false;
    invoicesTable.value?.scrollToIndex(0);
  }
  endReached = false;
  loadedIds.clear();
  nextCursor = 0;
  if (previousLoad) await previousLoad;
  if (pageActive) await loadMore();
}

function applyFilter(key: InvoiceFilterKey) {
  filters[key] = filterDrafts[key].trim();
  filterMenus[key] = false;
  void refresh();
}

function clearFilter(key: InvoiceFilterKey) {
  const wasActive = Boolean(filters[key]);
  filterDrafts[key] = "";
  filters[key] = "";
  filterMenus[key] = false;
  if (wasActive) void refresh();
}

let stopSyncStateListener: (() => void) | null = null;
let stopSettingsListener: (() => void) | null = null;

onMounted(() => {
  void loadRatingsSetting();
  void refresh(true);
  // So the first Change Client / Change Salesperson opens with its list.
  prefetchInvoiceEditOptions();
  stopSyncStateListener = EventsOn("sync_state_changed", () => void refreshSyncStates());
  stopSettingsListener = EventsOn("settings_changed", () => void loadRatingsSetting());
});

onBeforeUnmount(() => {
  stopSyncStateListener?.();
  stopSettingsListener?.();
  pageActive = false;
  loadGeneration++;
  if (scrollFrame !== null) cancelAnimationFrame(scrollFrame);
});
</script>

<style scoped>
.invoice-rating {
  cursor: default;
  font-size: 18px;
  line-height: 1;
}
.invoices-page {
  box-sizing: border-box;
  height: 100%;
  min-height: 0;
  overflow: hidden;
}
.invoices-table {
  height: 100%;
}
.invoices-table :deep(.k-table__wrapper) {
  overflow-x: hidden;
}
.invoices-table :deep(.k-table__wrapper > table) {
  width: 100% !important;
  table-layout: fixed;
}
.invoices-table :deep(th),
.invoices-table :deep(td) {
  padding-inline: 8px !important;
}
.invoice-filter-button {
  display: inline-flex;
  width: 100%;
  height: 100%;
  align-items: center;
  padding: 0;
  border: 0;
  background: none;
  gap: 4px;
  color: inherit;
  cursor: pointer;
  font: inherit;
  text-align: inherit;
}
.invoice-filter-menu {
  overflow: visible;
}
.invoice-cell-truncate {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.invoice-code {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.invoice-item {
  border-bottom: 1px solid rgba(var(--k-border-color), 0.08);
  cursor: pointer;
}
.invoice-item:last-child {
  border-bottom: 0;
}
.invoice-total {
  min-width: 100px;
}
.invoices-empty {
  margin: auto;
}
.totals > div {
  display: flex;
  justify-content: space-between;
  margin: 4px 0;
}
.invoice-detail-header {
  border-bottom: 1px solid rgba(var(--k-border-color), 0.08);
}
.invoice-detail-content {
  display: flex;
  flex-direction: column;
  max-height: min(72vh, 760px);
  min-height: 0;
  overflow: hidden;
}
.invoice-detail-scroll {
  min-height: 0;
  overflow-y: auto;
  padding-inline: 2px;
}
.invoice-facts {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
  margin: 0;
}
.invoice-facts dt {
  margin-bottom: 2px;
  font-size: 0.75rem;
  color: rgba(var(--k-theme-on-surface), 0.6);
}
.invoice-facts dd {
  margin: 0;
  font-size: 0.92rem;
  font-weight: 700;
  overflow-wrap: anywhere;
}
.invoice-facts-sub {
  display: block;
  font-size: 0.75rem;
  font-weight: 400;
  color: rgba(var(--k-theme-on-surface), 0.62);
}
.section-label {
  margin-bottom: 8px;
  color: rgb(var(--k-theme-on-surface));
  font-size: 0.78rem;
  font-weight: 700;
  letter-spacing: 0.04em;
  text-transform: uppercase;
}
.settlement-list { border: 1px solid rgba(var(--k-border-color), 0.12); border-radius: 10px; overflow: hidden; }
.settlement-row { display: flex; justify-content: space-between; align-items: center; gap: 16px; padding: 10px 13px; }
.settlement-row + .settlement-row { border-top: 1px solid rgba(var(--k-border-color), 0.08); }
.settlement-total { font-weight: 700; background: rgba(var(--k-theme-on-surface), 0.035); }
.invoice-items-list { border-top: 1px solid rgba(var(--k-border-color), 0.1); border-bottom: 1px solid rgba(var(--k-border-color), 0.1); }
.invoice-totals { max-width: 360px; margin-left: auto; }
@media (max-width: 560px) {
  .invoice-facts { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
.payment-amount {
  display: inline-flex;
  align-items: baseline;
  gap: 12px;
}
.payment-equivalent {
  font-size: 0.85em;
}
</style>
