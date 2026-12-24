<template>
  <div class="records-page" @scroll.passive.capture="list.onScroll">
    <div class="records-head">
      <div class="records-title">
        <h1>{{ t("Expenses") }}</h1>
      </div>
      <k-spacer />
      <k-btn color="primary" variant="flat" prepend-icon="mdi-plus" @click="openAdd">{{ t("Add expense") }}</k-btn>
    </div>

    <k-data-table-virtual
      class="records-table"
      :headers="headers"
      :items="list.items.value"
      :loading="list.loading.value"
      height="100%"
      :item-height="60"
      fixed-header
      item-value="id"
      hover
      :no-data-text="t('No expenses yet.')"
      @click:row="(_e: unknown, row: any) => openDetail(row.item)"
    >
      <template #item.photo="{ item }">
        <RecordPhoto :cache-key="`expense-thumb-${item.clientRef}-${photoVersion[item.clientRef] ?? 0}`" :load="() => firstExpensePhoto(item.clientRef, 96)" />
      </template>
      <template #item.description="{ item }">
        <span class="font-weight-medium" :class="{ 'text-decoration-line-through': item.cancelledAt }">{{ item.description || "—" }}</span>
        <k-chip v-if="item.cancelledAt" size="x-small" color="error" variant="text" class="ml-2">{{ t("Cancelled") }}</k-chip>
      </template>
      <template #item.category="{ item }">
        <k-chip v-if="item.category" size="small" variant="text" :color="categoryOf(item.category)?.color || 'blue-grey'" :prepend-icon="categoryOf(item.category)?.icon || 'mdi-tag-outline'">
          {{ item.category }}
        </k-chip>
        <span v-else class="text-medium-emphasis">—</span>
      </template>
      <template #item.fromCentral="{ item }">
        <k-chip v-if="item.fromCentral" size="small" color="primary" variant="text" prepend-icon="mdi-domain">{{ t("From central") }}</k-chip>
        <span v-else class="text-medium-emphasis">—</span>
      </template>
      <template #item.amount="{ item }">
        <span class="font-weight-bold" :class="{ 'text-decoration-line-through text-medium-emphasis': item.cancelledAt }">{{ formatCents(item.amount) }} {{ item.currencyCode }}</span>
      </template>
      <template #item.occurredAt="{ item }">{{ formatServerDateTime(item.occurredAt) }}</template>
    </k-data-table-virtual>

    <!-- Detail: same shape as the invoice dialog, photos in place of items. -->
    <k-dialog v-model="detailOpen" max-width="700">
      <k-card v-if="selected">
        <k-card-title class="d-flex align-center">
          <div>
            <div class="text-h6">{{ selected.description || t("Expense") }}</div>
            <div class="text-caption text-medium-emphasis">{{ formatServerDateTime(selected.occurredAt) }}</div>
          </div>
          <k-spacer />
          <k-btn icon="mdi-close" variant="text" :aria-label="t('Close')" @click="detailOpen = false" />
        </k-card-title>
        <k-card-text>
          <div class="overview-grid mb-5">
            <!-- Tap to change the category; central gets the change too. -->
            <k-menu location="bottom start">
              <template #activator="{ props: menuProps }">
                <button type="button" class="overview-card overview-card--edit" v-bind="menuProps" :disabled="categorySaving">
                  <span class="category-icon">
                    <k-icon :icon="categoryOf(selected.category)?.icon || 'mdi-tag-outline'" :color="categoryOf(selected.category)?.color || 'blue-grey'" size="24" />
                  </span>
                  <div class="overview-value">{{ selected.category || t("No category") }}</div>
                  <k-progress-circular v-if="categorySaving" indeterminate size="16" width="2" class="ms-auto" />
                  <k-icon v-else icon="mdi-pencil-outline" size="18" class="ms-auto text-medium-emphasis" />
                </button>
              </template>
              <k-list density="compact" max-height="360">
                <k-list-item :title="t('No category')" prepend-icon="mdi-tag-outline" :active="!selected.category" @click="setCategory('')" />
                <k-list-item
                  v-for="category in expenseCategories"
                  :key="category.id"
                  :title="category.name"
                  :prepend-icon="category.icon || 'mdi-tag-outline'"
                  :base-color="category.color || undefined"
                  :active="selected.category === category.name"
                  @click="setCategory(category.name)"
                />
              </k-list>
            </k-menu>
            <div class="overview-card">
              <k-icon icon="mdi-cash" color="error" />
              <div class="overview-value">{{ formatCents(selected.amount) }} {{ selected.currencyCode }}</div>
            </div>
            <div class="overview-card">
              <k-icon icon="mdi-wallet-outline" color="primary" />
              <div class="overview-value">{{ accountName(selected.cashboxAccountId) }}</div>
            </div>
            <!-- Who paid: central or this till. An admin can switch it; the
                 shift only takes the till's off the drawer. -->
            <component
              :is="canEditFromCentral ? 'button' : 'div'"
              type="button"
              class="overview-card"
              :class="{ 'overview-card--edit': canEditFromCentral }"
              :disabled="fromCentralSaving"
              @click="toggleFromCentral"
            >
              <k-icon :icon="selected.fromCentral ? 'mdi-domain' : 'mdi-cash-register'" :color="selected.fromCentral ? 'primary' : undefined" />
              <div class="overview-value">{{ selected.fromCentral ? t("From central") + " من المركزي" : t("From the till") }}</div>
              <k-progress-circular v-if="fromCentralSaving" indeterminate size="16" width="2" class="ms-auto" />
              <k-icon v-else-if="canEditFromCentral" icon="mdi-swap-horizontal" size="18" class="ms-auto text-medium-emphasis" />
            </component>
          </div>

          <div class="section-label mb-2">{{ t("Photos") }}</div>
          <div v-if="detailPhotosLoading" class="d-flex justify-center pa-6"><k-progress-circular indeterminate /></div>
          <div v-else-if="detailPhotos.length" class="photo-strip">
            <img v-for="(src, i) in detailPhotos" :key="i" :src="src" :alt="t('Expense photo')" class="photo-full" @click="openViewer(i)" />
          </div>
          <div v-else class="empty-photos">
            <k-icon icon="mdi-image-off-outline" size="32" color="grey" />
            <div class="text-body-2 text-medium-emphasis">{{ noPhotoText }}</div>
          </div>
          <!-- More photos: scan the QR with a phone, or pick files on this
               computer. Central takes up to 3 in all. -->
          <div v-if="!detailPhotosLoading && selected.clientRef && detailPhotos.length < 3" class="d-flex justify-center flex-wrap ga-2 mt-3">
            <k-btn color="primary" variant="flat" prepend-icon="mdi-camera-outline" @click="openUploadDialog(selected.clientRef, 'resend')">
              {{ detailPhotos.length ? t("Add with phone") : t("Send photo with phone") }}
            </k-btn>
            <k-btn color="primary" variant="flat" prepend-icon="mdi-upload" :loading="computerUploading" @click="uploadFromComputer">
              {{ t("From this computer") }}
            </k-btn>
          </div>
          <div v-if="photoError" class="text-body-2 text-error text-center mt-2">{{ photoError }}</div>
        </k-card-text>
        <k-card-actions v-if="auth.isAdmin && !selected.cancelledAt" class="px-5 pb-4">
          <k-spacer />
          <k-btn color="error" variant="flat" @click="requestCancel">{{ t("Cancel expense") }}</k-btn>
        </k-card-actions>
      </k-card>
    </k-dialog>

    <!-- Add: central's categories (with their icon and colour) as tiles, then
         description, amount in the paying account's currency, and the
         account itself. -->
    <k-dialog v-model="cancelOpen" max-width="420">
      <k-card v-if="selected">
        <k-card-title class="pt-4 px-5">{{ t("Cancel this expense?") }}</k-card-title>
        <k-card-text class="px-5">
          {{ t('"{name}" ({amount} {currency}) stays in the list marked cancelled, and the shift and central stop counting it.', { name: selected.description || t("Expense"), amount: formatCents(selected.amount), currency: selected.currencyCode }) }}
          <div v-if="cancelError" class="text-body-2 text-error mt-2">{{ cancelError }}</div>
        </k-card-text>
        <k-card-actions class="px-5 pb-4">
          <k-spacer />
          <k-btn variant="text" @click="cancelOpen = false">{{ t("Keep it") }}</k-btn>
          <k-btn color="error" variant="flat" :loading="cancelling" @click="cancelSelected">{{ t("Cancel expense") }}</k-btn>
        </k-card-actions>
      </k-card>
    </k-dialog>

    <k-dialog v-model="dialog" max-width="720">
      <k-card class="add-card">
        <k-card-title class="d-flex align-center ga-2 pt-4 px-5">
          <k-icon icon="mdi-cash-minus" color="error" />
          <span>{{ t("Add expense") }}</span>
          <k-spacer />
          <k-btn icon="mdi-close" variant="text" size="small" :aria-label="t('Close')" @click="dialog = false" />
        </k-card-title>
        <k-card-text class="px-5">
          <k-form ref="formRef">
            <div class="section-label mb-2">{{ t("Category") }}</div>
            <div v-if="expenseCategories.length" class="category-grid mb-4">
              <button
                v-for="category in expenseCategories"
                :key="category.id"
                type="button"
                class="category-tile"
                :class="{ 'category-tile--on': form.category === category.name }"
                @click="form.category = category.name"
              >
                <span class="category-icon">
                  <k-icon :icon="category.icon || 'mdi-tag-outline'" :color="category.color || 'blue-grey'" size="24" />
                </span>
                <span class="category-name">{{ category.name }}</span>
              </button>
            </div>
            <div v-else class="text-body-2 text-medium-emphasis mb-4">
              {{ t("No expense categories yet -- they're set up in central and appear here after the next sync.") }}
            </div>

            <k-text-field
              v-model="form.description"
              :placeholder="t('Description')"
              prepend-inner-icon="mdi-text"
              variant="outlined"
              density="comfortable"
              :rules="[required]"
            />
            <!-- One line per account it was paid from ($100 + 200,000 LL is
                 two lines). Each line is saved as its own expense, in that
                 account's currency, so every drawer balance stays exact. -->
            <div class="section-label mb-2">{{ t("Paid from") }}</div>
            <div v-for="(line, index) in form.payments" :key="line.key" class="payment-line mb-2">
              <k-select
                v-model="line.cashboxAccountId"
                :items="accountChoices(index)"
                item-title="displayName"
                item-value="id"
                :placeholder="t('Account')"
                variant="outlined"
                density="comfortable"
                hide-details
                class="payment-account"
              />
              <k-text-field
                v-model="line.amount"
                :placeholder="t('Amount')"
                inputmode="decimal"
                :suffix="accountOf(line.cashboxAccountId)?.currencyCode || ''"
                variant="outlined"
                density="comfortable"
                hide-details
                class="payment-amount"
                @update:model-value="(v: string) => (line.amount = cleanAmount(v))"
              />
              <k-btn
                v-if="form.payments.length > 1"
                icon="mdi-close"
                variant="text"
                size="small"
                :aria-label="t('Remove this payment')"
                @click="form.payments.splice(index, 1)"
              />
            </div>
            <k-btn
              v-if="form.payments.length < paymentMethods.length"
              variant="text"
              size="small"
              prepend-icon="mdi-plus"
              class="mb-1"
              @click="addPaymentLine"
            >
              {{ t("Add payment method") }}
            </k-btn>
            <div v-if="totalsLabel" class="text-body-2 font-weight-bold mt-1">{{ t("Total: {total}", { total: totalsLabel }) }}</div>
            <!-- Central paid it: still this branch's expense, but the shift
                 doesn't take it off the drawer. -->
            <k-switch
              v-model="form.fromCentral"
              color="primary"
              density="comfortable"
              class="mt-2"
              :label="t('From central') + ' من المركزي'"
              :hint="form.fromCentral ? t('Paid by central: the shift won\'t take it out of the drawer.') : ''"
              :persistent-hint="form.fromCentral"
            />
          </k-form>
        </k-card-text>
        <k-card-actions class="px-5 pb-4">
          <k-spacer />
          <k-btn variant="text" @click="dialog = false">{{ t("Cancel") }}</k-btn>
          <k-btn color="primary" variant="flat" :loading="saving" :disabled="!canSave" @click="submit">{{ t("Save expense") }}</k-btn>
        </k-card-actions>
      </k-card>
    </k-dialog>

    <PhotoViewer v-model="viewerOpen" v-model:index="viewerIndex" :photos="detailPhotos" />
    <PhotoUploadDialog
      v-model="uploadOpen"
      kind="expense"
      :client-ref="uploadRef"
      :mode="uploadMode"
      @uploaded="onPhotosUploaded(uploadRef)"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, ref, onMounted, onBeforeUnmount } from "vue";
import {
  AddExpensePhotosFromComputer,
  CancelExpense,
  CreateExpense,
  GetExpenseFirstPhoto,
  GetExpensePhoto,
  ListExpenseCategories,
  ListExpensePhotoIDs,
  ListExpenses,
  ListPaymentMethods,
  SetExpenseFromCentral,
  UpdateExpenseCategory,
} from "../../wailsjs/go/main/App";
import { EventsOn } from "../../wailsjs/runtime/runtime";
import PhotoUploadDialog from "@/components/PhotoUploadDialog.vue";
import PhotoViewer from "@/components/PhotoViewer.vue";
import RecordPhoto from "@/components/RecordPhoto.vue";
import { detailPhotoWidth } from "@/lib/photos";
import { onRecordPhotosChanged } from "@/lib/recordPhotos";
import { useInfiniteList } from "@/composables/useInfiniteList";
import { formatServerDateTime } from "@/lib/datetime";
import { isSpecialPaymentMethod } from "@/lib/paymentMethods";
import { notifyIncomeChanged } from "@/lib/incomeEvents";
import { useAuthStore } from "../stores/auth";
import { t } from "@/i18n";

const headers = computed(() => [
  { title: t("Photo"), key: "photo", sortable: false, width: 72 },
  { title: t("Description"), key: "description", sortable: false },
  { title: t("Category"), key: "category", sortable: false },
  { title: t("From central"), key: "fromCentral", sortable: false },
  { title: t("Amount"), key: "amount", sortable: false, align: "end" as const },
  { title: t("Date"), key: "occurredAt", sortable: false },
]);

const list = useInfiniteList<any>((pageSize, pageIndex) => ListExpenses(pageSize, pageIndex));
const paymentMethods = ref<any[]>([]);
const allAccounts = ref<any[]>([]);
const expenseCategories = ref<any[]>([]);

function categoryOf(name: string) {
  return expenseCategories.value.find((c) => c.name === name);
}
function accountName(id: number) {
  return allAccounts.value.find((m) => m.id === id)?.displayName || "—";
}
function formatCents(cents: number): string {
  return (Number(cents ?? 0) / 100).toFixed(2);
}

// The first photo, as a thumbnail, for the row; "" shows the no-photo icon.
async function firstExpensePhoto(clientRef: string, width: number): Promise<string> {
  return GetExpenseFirstPhoto(clientRef, width);
}

// ---- detail ------------------------------------------------------------
const detailOpen = ref(false);
const selected = ref<any>(null);
const detailPhotos = ref<string[]>([]);
const detailPhotosLoading = ref(false);
const noPhotoText = computed(() =>
  selected.value?.clientRef ? t("No photo attached") : t("No photo attached (not synced yet)"),
);

async function openDetail(item: any) {
  selected.value = item;
  photoError.value = "";
  detailOpen.value = true;
  detailPhotos.value = [];
  detailPhotosLoading.value = true;
  try {
    const ids = (await ListExpensePhotoIDs(item.clientRef)) ?? [];
    const photos = await Promise.all(ids.map((id: number) => GetExpensePhoto(item.clientRef, id, detailPhotoWidth)));
    if (selected.value === item) detailPhotos.value = photos.filter(Boolean);
  } finally {
    detailPhotosLoading.value = false;
  }
}

// ---- add ---------------------------------------------------------------
// Cancelling keeps the row, marked cancelled, and tells central (admin only).
const auth = useAuthStore();
const cancelOpen = ref(false);
const cancelling = ref(false);
const cancelError = ref("");
function requestCancel() {
  cancelError.value = "";
  cancelOpen.value = true;
}
async function cancelSelected() {
  const item = selected.value;
  if (!item || !auth.isAdmin) return;
  cancelling.value = true;
  cancelError.value = "";
  try {
    await CancelExpense(item.id);
    notifyIncomeChanged();
    cancelOpen.value = false;
    detailOpen.value = false;
    await list.refresh();
  } catch (err) {
    cancelError.value = String(err);
  } finally {
    cancelling.value = false;
  }
}

const dialog = ref(false);
const saving = ref(false);
const formRef = ref();
type PaymentLine = { key: number; cashboxAccountId: number | null; amount: string };
let lineKey = 0;
const form = ref({ description: "", category: "", fromCentral: false, payments: [] as PaymentLine[] });
const required = (v: unknown) => (v !== null && v !== undefined && v !== "") || t("Required");

function accountOf(id: number | null) {
  return paymentMethods.value.find((m) => m.id === id);
}
// Each account once: a line can't pick one another line already uses.
function accountChoices(index: number) {
  const taken = new Set(form.value.payments.filter((_, i) => i !== index).map((p) => p.cashboxAccountId));
  return paymentMethods.value.filter((m) => !taken.has(m.id));
}
// Digits and one decimal point only (a plain text field: no spinner arrows,
// and the on-screen keypad stays numeric).
function cleanAmount(value: string) {
  const digits = String(value ?? "").replace(/[^\d.]/g, "");
  const [whole = "", ...rest] = digits.split(".");
  return rest.length ? `${whole}.${rest.join("")}` : whole;
}
function addPaymentLine() {
  const next = accountChoices(form.value.payments.length)[0];
  form.value.payments.push({ key: ++lineKey, cashboxAccountId: next?.id ?? null, amount: "" });
}
const filledLines = computed(() =>
  form.value.payments.filter((p) => p.cashboxAccountId && Number(p.amount) > 0),
);
const totalsLabel = computed(() => {
  const byCurrency = new Map<string, number>();
  for (const p of filledLines.value) {
    const code = accountOf(p.cashboxAccountId)?.currencyCode || "";
    byCurrency.set(code, (byCurrency.get(code) ?? 0) + Number(p.amount));
  }
  return [...byCurrency].map(([code, sum]) => `${sum.toLocaleString()} ${code}`.trim()).join(" + ");
});
// Every line that was started must be complete; at least one is needed.
const canSave = computed(
  () =>
    Boolean(form.value.description?.trim()) &&
    filledLines.value.length > 0 &&
    form.value.payments.every((p) => (p.amount === "" ? false : Number(p.amount) > 0) && p.cashboxAccountId),
);

function openAdd() {
  form.value = { description: "", category: "", fromCentral: false, payments: [] };
  addPaymentLine();
  dialog.value = true;
}

// One expense per payment line, same category and description; the photo
// prompt goes with the first, since a receipt covers the whole purchase.
async function submit() {
  const valid = await formRef.value?.validate();
  if (!valid?.valid || !canSave.value) return;
  saving.value = true;
  try {
    let firstRef = "";
    let syncConfigured = false;
    for (const line of filledLines.value) {
      const created = await CreateExpense(
        form.value.description.trim(),
        form.value.category,
        Math.round(Number(line.amount) * 100),
        accountOf(line.cashboxAccountId)?.currencyCode ?? "USD",
        line.cashboxAccountId as number,
        form.value.fromCentral,
      );
      if (!firstRef && created?.clientRef) {
        firstRef = created.clientRef;
        syncConfigured = Boolean(created.syncConfigured);
      }
    }
    dialog.value = false;
    await list.refresh();
    if (syncConfigured && firstRef) {
      openUploadDialog(firstRef);
    }
  } finally {
    saving.value = false;
  }
}

// ---- photos: QR upload after saving, or a new link later -------------
const uploadOpen = ref(false);
const uploadRef = ref("");
const uploadMode = ref<"new" | "resend">("new");
// Bumped per expense when photos arrive, so its row thumbnail refetches.
const photoVersion = ref<Record<string, number>>({});

function openUploadDialog(clientRef: string, mode: "new" | "resend" = "new") {
  uploadRef.value = clientRef;
  uploadMode.value = mode;
  uploadOpen.value = true;
}

function onPhotosUploaded(clientRef: string) {
  photoVersion.value = { ...photoVersion.value, [clientRef]: (photoVersion.value[clientRef] ?? 0) + 1 };
  if (selected.value?.clientRef === clientRef && detailOpen.value) void openDetail(selected.value);
}

// ---- detail edits: category, photos from this computer -------------------
const categorySaving = ref(false);
const viewerOpen = ref(false);
const viewerIndex = ref(0);
function openViewer(i: number) {
  viewerIndex.value = i;
  viewerOpen.value = true;
}
const computerUploading = ref(false);
const photoError = ref("");

async function setCategory(name: string) {
  const item = selected.value;
  if (!item || item.category === name) return;
  categorySaving.value = true;
  try {
    await UpdateExpenseCategory(item.id, name);
    // The row in the table is this same object, so it updates too.
    item.category = name;
  } catch (err) {
    photoError.value = t("Couldn't change the category: {error}", { error: String(err) });
  } finally {
    categorySaving.value = false;
  }
}

// Admin only, like cancelling; central gets the change too.
const fromCentralSaving = ref(false);
const canEditFromCentral = computed(() => auth.isAdmin && !selected.value?.cancelledAt);
async function toggleFromCentral() {
  const item = selected.value;
  if (!item || !canEditFromCentral.value) return;
  fromCentralSaving.value = true;
  photoError.value = "";
  try {
    const updated = await SetExpenseFromCentral(item.id, !item.fromCentral);
    // The row in the table is this same object, so it updates too.
    item.fromCentral = Boolean(updated?.fromCentral);
    notifyIncomeChanged();
  } catch (err) {
    photoError.value = t("Couldn't change who paid: {error}", { error: String(err) });
  } finally {
    fromCentralSaving.value = false;
  }
}

async function uploadFromComputer() {
  const item = selected.value;
  if (!item?.clientRef) return;
  photoError.value = "";
  computerUploading.value = true;
  try {
    const sent = await AddExpensePhotosFromComputer(item.clientRef, 3 - detailPhotos.value.length);
    if (sent > 0) onPhotosUploaded(item.clientRef);
  } catch (err) {
    photoError.value = String(err);
  } finally {
    computerUploading.value = false;
  }
}

// ---- loading -------------------------------------------------------------
async function loadPaymentMethods() {
  try {
    const all = (await ListPaymentMethods()) as any[];
    allAccounts.value = all;
    paymentMethods.value = all.filter((m) => !isSpecialPaymentMethod(m.name));
  } catch {
    paymentMethods.value = [];
  }
}

async function loadExpenseCategories() {
  try {
    expenseCategories.value = (await ListExpenseCategories()) as any[];
  } catch {
    expenseCategories.value = [];
  }
}

let categorySyncUnsub: (() => void) | null = null;
let recordSyncUnsub: (() => void) | null = null;
let photosChangedUnsub: (() => void) | null = null;

onMounted(async () => {
  await Promise.all([list.loadMore(), loadPaymentMethods(), loadExpenseCategories()]);
  categorySyncUnsub = EventsOn("sync_applied:expense_categories", loadExpenseCategories);
  recordSyncUnsub = EventsOn("sync_applied:expenses", () => void list.refresh());
  // A photo turned, replaced or added in central: redraw that expense.
  photosChangedUnsub = onRecordPhotosChanged(onPhotosUploaded);
});

onBeforeUnmount(() => {
  categorySyncUnsub?.();
  recordSyncUnsub?.();
  photosChangedUnsub?.();
});
</script>

<style scoped>
@import "@/styles/records-page.css";

.category-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(104px, 1fr));
  gap: 8px;
  /* The tiles scroll in their own block, so the dialog stays as tall as the form needs. */
  max-height: 330px;
  overflow-y: auto;
  padding: 2px;
}
.category-tile {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  padding: 10px 6px;
  border-radius: 12px;
  border: 1px solid rgba(var(--k-theme-on-surface), 0.12);
  background: transparent;
  cursor: pointer;
  color: inherit;
}
.category-tile--on {
  border-color: rgb(var(--k-theme-primary));
  background: rgba(var(--k-theme-primary), 0.08);
}
.category-name {
  font-size: 0.8rem;
  font-weight: 600;
  text-align: center;
  line-height: 1.15;
}
.payment-line {
  display: flex;
  align-items: center;
  gap: 8px;
}
.payment-account {
  flex: 1 1 55%;
}
.payment-amount {
  flex: 1 1 45%;
}
/* A category's icon in its colour, with no tinted circle behind it. */
.category-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  flex: 0 0 auto;
}
</style>
