<template>
  <div class="close-shift-content">
    <h1 class="text-h5 close-shift-title">{{ t("Shift Summary") }}{{ shiftId ? ` (#${shiftId})` : "" }}</h1>
    <div v-if="shiftCreatedAt" class="shift-times text-caption text-medium-emphasis">
      <span>{{ t("Opened: {time}", { time: formatServerDateTime(shiftCreatedAt) }) }}</span>
      <span>{{ t("Closing: {time}", { time: closingTime }) }}</span>
    </div>
    <div class="close-shift-body">
      <template v-if="balanceRows.length">
        <div class="balance-summary-grid">
          <div
            v-for="b in balanceRows"
            :key="b.accountId"
            class="py-1"
            data-test="close-balance"
          >
            <div class="d-flex justify-space-between">
              <span>
                {{ b.accountName }}
              </span>
              <!-- What is left to count; what was spent is under it. -->
              <span class="font-weight-bold" :class="{ 'text-error': hasSpend(b) && b.leftAmount < 0 }" data-test="close-balance-amount">
                {{ hasSpend(b) ? formatLeft(b, currencies) : formatBalance(b.balance, b.currencyCode ?? "USD", currencies, roundingMode) }}
              </span>
            </div>
            <div v-if="hasSpend(b)" class="balance-spent" data-test="close-balance-spent">
              <span class="text-medium-emphasis">{{ t("Before: {amount}", { amount: formatBalance(b.balance, b.currencyCode ?? "USD", currencies, roundingMode) }) }}</span>
              <span class="balance-spent-pill"><k-icon icon="mdi-cash-minus" size="15" />{{ t("Spent") }} {{ formatSpent(b, currencies) }}</span>
            </div>
          </div>
        </div>
      </template>
      <div v-else class="text-center text-medium-emphasis py-4">{{ t("No transactions this shift") }}</div>
      <!-- Each payout of the shift. The balances above already have them
           taken off. -->
      <div v-if="shiftSpend.length" class="shift-spend mt-3">
        <div class="text-caption font-weight-bold text-error mb-1">{{ t("Expenses & loans this shift") }}</div>
        <div v-for="row in shiftSpend" :key="row.key" class="d-flex justify-space-between py-1">
          <span class="text-truncate">
            <k-icon :icon="row.kind === 'loan' ? 'mdi-hand-coin-outline' : 'mdi-receipt-text-outline'" size="16" class="me-1" />
            {{ row.label }}
          </span>
          <span class="font-weight-bold text-error">−{{ formatSpendAmount(row.amount, row.currencyCode, currencies) }}</span>
        </div>
      </div>
      <k-select
        v-model="closingPersonId"
        :items="salespersons"
        item-title="fullName"
        item-value="id"
        :placeholder="t('Closing person')"
        active
        :menu-props="{ transition: false }"
        variant="outlined"
        density="comfortable"
        class="mt-4"
      />
      <div class="autofill-actions d-flex justify-end align-end flex-column">
        <k-btn
          size="small"
          variant="tonal"
          prepend-icon="mdi-autorenew"
          :loading="autofilling"
          @click="autofillFromExpected"
        >
          {{ t("Autofill (Estimated Amount)") }}
        </k-btn>
      </div>
      <k-alert v-if="autofillError" type="error" variant="tonal" density="compact" class="mb-3">
        {{ t("Autofill failed: {error}", { error: autofillError }) }}
      </k-alert>
      <div class="usd-bill-grid">
        <NumberPadMenu
          v-for="denomination in usdDenominations"
          :key="denomination"
          :model-value="usdBillCounts[denomination] || 0"
          :aria-label="t('Count {amount} bills', { amount: `$${denomination}` })"
          :transition="false"
          :min="0"
          :max="999"
          @update:model-value="
            (value) => {
              usdBillCounts[denomination] = String(value);
              autofilledBills[denomination] = false;
              editedBills[denomination] = true;
            }
          "
        >
          <template #activator="{ props: activatorProps }">
            <k-text-field
              v-bind="activatorProps"
              :model-value="usdBillCounts[denomination]"
              :label="`$${denomination}`"
              active
              :suffix="t('bills')"
              prepend-inner-icon="mdi-cash"
              readonly
              hide-details
              variant="outlined"
              density="compact"
              :class="{
                'autofilled-field': autofilledBills[denomination],
                'manually-edited-field': editedBills[denomination],
              }"
            />
          </template>
        </NumberPadMenu>
      </div>
      <div class="d-flex justify-space-between align-center mb-4 px-1">
        <span class="text-body-2">{{ t("USD counted total") }}</span>
        <span class="font-weight-bold">{{ formatUsd(countedUsdTotal / 100) }}</span>
      </div>
      <div class="counted-lbp-row">
        <NumberPadMenu
          :model-value="countedLbp"
          :aria-label="t('Total LBP counted')"
          :transition="false"
          :max="999999999999"
          allow-negative
          suffix="LBP"
          @update:model-value="
            (value) => {
              countedLbp = String(value);
              autofilledLbp = false;
              editedLbp = true;
            }
          "
        >
          <template #activator="{ props: activatorProps }">
            <k-text-field
              v-bind="activatorProps"
              :model-value="countedLbp"
              label="LBP"
              active
              suffix="LBP"
              prepend-inner-icon="mdi-cash"
              readonly
              variant="outlined"
              density="comfortable"
              :class="{ 'autofilled-field': autofilledLbp, 'manually-edited-field': editedLbp }"
            />
          </template>
        </NumberPadMenu>
        <div class="d-flex justify-space-between align-center mb-2 px-1">
          <span class="text-body-2">{{ t("LBP counted total") }}</span>
          <span class="font-weight-bold">{{ countedLbpTotal }}</span>
        </div>
      </div>
      <div class="electronic-count-grid">
        <NumberPadMenu
          :model-value="countedVisa"
          :aria-label="t('Counted Visa')"
          :transition="false"
          allow-decimal
          allow-negative
          :max="999999999.99"
          prefix="$"
          @update:model-value="
            (value) => {
              countedVisa = String(value);
              autofilledVisa = false;
              editedVisa = true;
            }
          "
        >
          <template #activator="{ props: activatorProps }">
            <k-text-field
              v-bind="activatorProps"
              :model-value="countedVisa"
              label="Visa"
              active
              prefix="$"
              prepend-inner-icon="mdi-credit-card-outline"
              readonly
              variant="outlined"
              density="comfortable"
              :class="{ 'autofilled-field': autofilledVisa, 'manually-edited-field': editedVisa }"
            />
          </template>
        </NumberPadMenu>
        <NumberPadMenu
          :model-value="countedWhish"
          :aria-label="t('Counted Whish')"
          :transition="false"
          allow-decimal
          allow-negative
          :max="999999999.99"
          prefix="$"
          @update:model-value="
            (value) => {
              countedWhish = String(value);
              autofilledWhish = false;
              editedWhish = true;
            }
          "
        >
          <template #activator="{ props: activatorProps }">
            <k-text-field
              v-bind="activatorProps"
              :model-value="countedWhish"
              label="Whish"
              active
              prefix="$"
              prepend-inner-icon="mdi-cellphone"
              readonly
              variant="outlined"
              density="comfortable"
              :class="{ 'autofilled-field': autofilledWhish, 'manually-edited-field': editedWhish }"
            />
          </template>
        </NumberPadMenu>
        <k-text-field
          :model-value="(countedCouponCents / 100).toFixed(2)"
          :label="t('Coupon')"
          active
          prefix="$"
          prepend-inner-icon="mdi-ticket-percent-outline"
          persistent-hint
          readonly
          variant="outlined"
          density="comfortable"
        />
      </div>
      <div class="d-flex justify-space-between align-center mb-2 px-1">
        <span class="text-body-2">{{ t("Non-cash payments counted") }}</span>
        <span class="font-weight-bold">{{
          formatUsd((countedVisaCents + countedWhishCents + countedCouponCents) / 100)
        }}</span>
      </div>
    </div>
    <div class="close-shift-actions">
      <k-btn variant="text" @click="emit('close')">{{ t("Cancel") }}</k-btn>
      <k-btn
        color="error"
        variant="elevated"
        :loading="closing"
        :disabled="!formValid"
        @click="doCloseShift"
      >
        {{ t("Close Shift") }}
      </k-btn>
    </div>

    <CloseShiftSyncDialog ref="syncDialog" />

    <k-dialog v-model="receiptDialog" max-width="420" persistent scrollable>
      <k-card class="text-center">
        <template v-if="receiptState === 'scan'">
          <k-card-title class="pt-4">{{ t("Upload the shift receipt") }}</k-card-title>
          <k-card-text class="pb-4">
            <div class="text-body-2">
              {{ t("Scan with a phone and take one photo of the printed receipt and the handwritten receipt.") }}
            </div>
            <div class="text-body-2 mb-3" dir="rtl" lang="ar">
              امسح الرمز بالهاتف والتقط صورة واحدة للإيصال المطبوع والإيصال المكتوب بخط اليد.
            </div>
            <img
              v-if="receiptQr"
              :src="receiptQr"
              :alt="t('Upload QR code')"
              style="width: 240px; height: 240px"
            />
            <div class="text-caption text-medium-emphasis mt-3" style="word-break: break-all">
              {{ receiptUrl }}
            </div>
            <div class="d-flex align-center justify-center ga-2 mt-4 text-medium-emphasis">
              <k-progress-circular indeterminate size="18" width="2" />
              <span class="text-caption">{{ t("Waiting for the photo…") }}</span>
            </div>

            <template v-if="!showSkip">
              <k-btn
                v-if="receiptMode === 'central'"
                block
                class="mt-4"
                :loading="switchingLocal"
                size="small"
                variant="text"
                @click="switchToLocalUpload"
              >
                {{ t("Phone can't reach the server? Use local Wi-Fi") }}
              </k-btn>
              <k-btn block class="mt-2" size="small" variant="text" @click="showSkip = true">
                {{ t("Can't upload now") }}
              </k-btn>
            </template>

            <div v-else class="d-flex flex-column ga-3 mt-4 text-left">
              <k-text-field
                v-model="adminPassword"
                autofocus
                density="compact"
                hide-details="auto"
                :placeholder="t('Admin password')"
                type="password"
                variant="outlined"
                @update:model-value="skipError = ''"
              />
              <k-text-field
                v-model="skipReason"
                density="compact"
                hide-details="auto"
                :placeholder="t('Reason (optional)')"
                variant="outlined"
              />
              <div v-if="skipError" class="text-caption text-error">{{ skipError }}</div>
              <div class="d-flex ga-2 justify-space-between">
                <k-btn size="small" variant="text" @click="showSkip = false">{{ t("Back") }}</k-btn>
                <k-btn
                  color="error"
                  :disabled="!adminPassword"
                  :loading="skipping"
                  size="small"
                  @click="submitSkip"
                >
                  {{ t("Skip & finish") }}
                </k-btn>
              </div>
            </div>
          </k-card-text>
        </template>

        <!-- The shift is done: say goodbye, and offer to turn the till off. -->
        <template v-else>
          <k-card-text class="pt-6">
            <k-icon color="success" icon="mdi-check-circle" size="72" />
            <div class="text-h5 font-weight-bold mt-2">
              {{ closerFirstName ? t("Well done, {name}!", { name: closerFirstName }) : t("Well done!") }}
            </div>
            <div class="text-body-1 mt-3">
              {{ receiptPhotoReceived ? t("Your shift is closed and the receipt photo is in.") : t("Your shift is closed.") }}
            </div>
            <div class="text-body-1 mt-1">{{ t("Thank you for today's work.") }}</div>
            <k-divider class="my-4" />
            <div class="text-subtitle-1 font-weight-medium">{{ t("Shut down the computer?") }}</div>
            <div v-if="shutdownError" class="text-caption text-error mt-2">{{ shutdownError }}</div>
          </k-card-text>
          <k-card-actions class="flex-column ga-2 px-4 pb-4">
            <k-btn
              block
              color="error"
              :loading="shuttingDown"
              prepend-icon="mdi-power"
              size="large"
              variant="flat"
              @click="shutDownAfterShift"
            >
              {{ t("Yes, shut down") }}
            </k-btn>
            <k-btn block :disabled="shuttingDown" prepend-icon="mdi-logout" variant="text" @click="finishReceipt">
              {{ t("No, just log out") }}
            </k-btn>
          </k-card-actions>
        </template>
      </k-card>
    </k-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, onMounted } from "vue";
import { t } from "@/i18n";
import { useRouter } from "vue-router";
import { useAuthStore } from "@/stores/auth";
import { formatBalance, formatUsd } from "@/lib/format";
import { formatServerDateTime } from "@/lib/datetime";
import { playErrorSound, playSuccessSound } from "@/lib/sound";
import { useCurrencies } from "@/composables/useCurrencies";
import NumberPadMenu from "@/components/NumberPadMenu.vue";
import CloseShiftSyncDialog from "@/components/shifts/CloseShiftSyncDialog.vue";
import QRCode from "qrcode";
import {
  GetOpenShift,
  ListShiftBalances,
  ListSalespersons,
  CloseShiftByID,
  OpenShift,
  GetShiftExpectedTotals,
  CheckShiftReceiptCaptured,
  ShutDownComputer,
  SkipShiftReceiptUpload,
  SwitchShiftReceiptToLocal,
  GetSpendSummary,
} from "../../wailsjs/go/main/App";
import { onSalespersonsSynced } from "@/lib/salespersonsSync";
import { formatSpendAmount } from "@/lib/spend";
import { formatLeft, formatSpent, hasSpend } from "@/lib/shiftIncome";
import { autofillCounts, countValid, fieldCents, usdDenominations } from "@/lib/closeShiftCount";
import { EventsOn } from "../../wailsjs/runtime/runtime";

const emit = defineEmits(["close"]);
const auth = useAuthStore();
const router = useRouter();
const closing = ref(false);
const balanceRows = ref<any[]>([]);
const salespersons = ref<any[]>([]);
const closingPersonId = ref<number | null>(null);
const countedLbp = ref("");
const countedVisa = ref("");
const countedWhish = ref("");
const usdBillCounts = ref<Record<number, string>>(
  Object.fromEntries(usdDenominations.map((denomination) => [denomination, ""])),
);
const { currencies, roundingMode } = useCurrencies();
const shiftId = ref(0);
const shiftCreatedAt = ref<string | null>(null);
const closingTime = ref(formatServerDateTime(new Date().toISOString()));
let closingClockTimer: ReturnType<typeof setInterval> | undefined;
const countedUsdTotal = computed(() =>
  usdDenominations.reduce(
    (total, denomination) =>
      total + denomination * Number(usdBillCounts.value[denomination] || 0) * 100,
    0,
  ),
);
const countedLbpTotal = computed(
  () => `${Math.round(Number(countedLbp.value || 0)).toLocaleString()} LBP`,
);
const countedVisaCents = computed(() => fieldCents(countedVisa.value));
const countedWhishCents = computed(() => fieldCents(countedWhish.value));
const countedCouponCents = computed(() =>
  balanceRows.value
    .filter(
      (balance) => balance.isOnCoupon || balance.accountName?.trim().toLowerCase() === "on coupon",
    )
    .reduce((total, balance) => total + Number(balance.balance || 0), 0),
);
// LBP, Visa and Whish may be negative (see lib/closeShiftCount).
const formValid = computed(
  () =>
    Boolean(closingPersonId.value) &&
    countValid({
      lbp: countedLbp.value,
      visa: countedVisa.value,
      whish: countedWhish.value,
      bills: usdBillCounts.value,
    }),
);

const autofilling = ref(false);
const autofillError = ref("");
const autofilledLbp = ref(false);
const autofilledVisa = ref(false);
const autofilledWhish = ref(false);
const autofilledBills = ref<Record<number, boolean>>(
  Object.fromEntries(usdDenominations.map((denomination) => [denomination, false])),
);
const editedLbp = ref(false);
const editedVisa = ref(false);
const editedWhish = ref(false);
const editedBills = ref<Record<number, boolean>>(
  Object.fromEntries(usdDenominations.map((denomination) => [denomination, false])),
);

// Prefills counted fields with the system's live expected totals (from
// transactions recorded so far) as a starting point - every field stays
// editable via its NumberPadMenu, since this is only a suggestion, not a
// substitute for actually counting the drawer.
async function autofillFromExpected() {
  if (!shiftId.value) return;
  autofilling.value = true;
  autofillError.value = "";
  try {
    // Expected can be negative (more LBP went out as change than came in,
    // a card refund bigger than the card sales): autofill keeps the minus
    // sign, so the count matches the drawer and the shift closes even.
    const fields = autofillCounts(await GetShiftExpectedTotals(shiftId.value));
    countedLbp.value = fields.lbp;
    autofilledLbp.value = true;
    editedLbp.value = false;
    countedVisa.value = fields.visa;
    autofilledVisa.value = true;
    editedVisa.value = false;
    countedWhish.value = fields.whish;
    autofilledWhish.value = true;
    editedWhish.value = false;
    for (const denomination of usdDenominations) {
      const count = fields.bills[denomination] ?? "";
      usdBillCounts.value[denomination] = count;
      autofilledBills.value[denomination] = count !== "";
      editedBills.value[denomination] = false;
    }
  } catch (error) {
    countedLbp.value = "";
    autofilledLbp.value = false;
    editedLbp.value = false;
    countedVisa.value = "";
    autofilledVisa.value = false;
    editedVisa.value = false;
    countedWhish.value = "";
    autofilledWhish.value = false;
    editedWhish.value = false;
    for (const denomination of usdDenominations) {
      usdBillCounts.value[denomination] = "";
      autofilledBills.value[denomination] = false;
      editedBills.value[denomination] = false;
    }
    autofillError.value = error instanceof Error ? error.message : String(error);
  } finally {
    autofilling.value = false;
  }
}

// The shift's expenses and loans, listed under its balances.
const shiftSpend = ref<{ key: string; kind: "expense" | "loan"; label: string; amount: number; currencyCode: string }[]>([]);
async function loadShiftSpend() {
  try {
    const summary = await GetSpendSummary(shiftId.value);
    shiftSpend.value = [
      ...((summary.shiftExpenses ?? []) as any[]).map((e) => ({
        key: `e-${e.id}`, kind: "expense" as const, label: e.description || e.category || t("Expense"),
        amount: e.amount, currencyCode: e.currencyCode,
      })),
      ...((summary.shiftLoans ?? []) as any[]).map((l) => ({
        key: `l-${l.id}`, kind: "loan" as const, label: l.description || l.category || t("Loan"),
        amount: l.amount, currencyCode: l.currencyCode,
      })),
    ];
  } catch {
    shiftSpend.value = [];
  }
}

onMounted(async () => {
  try {
    const shift = await GetOpenShift();
    shiftId.value = shift.id as number;
    shiftCreatedAt.value = shift.createdAt ?? null;
    const b = await ListShiftBalances(shiftId.value);
    balanceRows.value = (b as any[]) ?? [];
    void loadShiftSpend();
    // The till's own leftovers aren't offered once central manages the staff.
    await loadSalespersons();
    await autofillFromExpected();
  } catch {}
});

async function loadSalespersons() {
  // The till's own leftovers aren't offered once central manages the staff.
  salespersons.value = (((await ListSalespersons()) as any[]) ?? []).filter((s) => s.isCurrent !== false);
}
onSalespersonsSynced(() => loadSalespersons().catch(() => {}));

onMounted(() => {
  closingClockTimer = setInterval(() => {
    closingTime.value = formatServerDateTime(new Date().toISOString());
  }, 1000);
});

onBeforeUnmount(() => {
  if (closingClockTimer) clearInterval(closingClockTimer);
});

type ReceiptUpload = { token: string; url: string; required: boolean; mode?: string };

const syncDialog = ref<InstanceType<typeof CloseShiftSyncDialog> | null>(null);

// With "upload everything before closing" on, nothing is closed or printed
// until the office has every sale -- the sync dialog uploads and shows
// progress first. It resolves straight away when the mode is off.
async function syncBeforeClose(): Promise<boolean> {
  try {
    return (await syncDialog.value?.run(shiftId.value)) ?? true;
  } catch (e) {
    console.error("close shift sync:", e);
    playErrorSound();
    window.alert(t("Couldn't check what's left to upload: {error}", { error: e instanceof Error ? e.message : String(e) }));
    return false;
  }
}

async function doCloseShift() {
  closing.value = true;
  if (!(await syncBeforeClose())) {
    closing.value = false;
    return;
  }
  let receiptUpload: ReceiptUpload | null = null;
  let shiftClosed = false;
  try {
    if (shiftId.value && closingPersonId.value) {
      const result = await CloseShiftByID(
        shiftId.value,
        closingPersonId.value,
        Math.round(Number(countedLbp.value)),
        countedVisaCents.value,
        countedWhishCents.value,
        JSON.stringify(
          Object.fromEntries(
            usdDenominations.map((denomination) => [
              denomination.toString(),
              Number(usdBillCounts.value[denomination] || 0),
            ]),
          ),
        ),
      );
      shiftClosed = true;
      if (result?.receiptError) {
        window.alert(t("Shift closed, but the receipt could not be printed: {error}", { error: result.receiptError }));
      }
      receiptUpload = (result?.receiptUpload ?? null) as ReceiptUpload | null;
    }
    await OpenShift();
    playSuccessSound();
  } catch (e) {
    console.error("close shift:", e);
    playErrorSound();
    if (!shiftClosed) {
      // Still open: stay here so the cashier can retry (e.g. a sale was
      // rung up on another screen after the upload finished).
      closing.value = false;
      window.alert(t("The shift was not closed: {error}", { error: e instanceof Error ? e.message : String(e) }));
      return;
    }
  }
  closing.value = false;

  // The shift is closed. If a printed receipt exists, block the return to
  // login until the cashier uploads one photo of it (or a manager overrides).
  // The photo is buffered on this machine and forwarded to the office in the
  // background, so this step works with no internet.
  if (receiptUpload?.required) {
    openReceiptDialog(receiptUpload);
    return;
  }
  // No photo to take: straight to the goodbye, if the shift really closed.
  if (shiftClosed) {
    showGoodbye(false);
    return;
  }
  auth.logout();
  router.push("/login");
}

// ----------------------- Close-shift receipt photo -----------------------

const receiptDialog = ref(false);
const receiptState = ref<"scan" | "goodbye">("scan");
const receiptPhotoReceived = ref(false);
const shuttingDown = ref(false);
const shutdownError = ref("");

// The closing salesperson's first name, for the goodbye.
const closerFirstName = computed(() => {
  const closer = salespersons.value.find((s) => s.id === closingPersonId.value);
  return String(closer?.fullName ?? "").trim().split(/\s+/)[0] ?? "";
});

// The end of a closed shift: a thank-you, and the choice to turn the till
// off or just log out.
function showGoodbye(photoReceived: boolean) {
  stopReceiptWatchers();
  receiptPhotoReceived.value = photoReceived;
  shutdownError.value = "";
  receiptState.value = "goodbye";
  receiptDialog.value = true;
}

async function shutDownAfterShift() {
  shuttingDown.value = true;
  shutdownError.value = "";
  try {
    await ShutDownComputer();
    auth.logout();
  } catch (e: any) {
    shutdownError.value = t("Couldn't shut down: {error}", { error: e?.message ?? e });
    shuttingDown.value = false;
  }
}
const receiptUrl = ref("");
const receiptQr = ref("");
const receiptMode = ref<"central" | "local">("local");
const switchingLocal = ref(false);
const showSkip = ref(false);
const skipping = ref(false);
const adminPassword = ref("");
const skipReason = ref("");
const skipError = ref("");
let receiptToken = "";
let receiptPoll: ReturnType<typeof setInterval> | null = null;
let receiptUnsub: (() => void) | null = null;

async function renderReceiptQr(url: string) {
  try {
    receiptQr.value = await QRCode.toDataURL(url, { width: 240, margin: 1 });
  } catch {
    receiptQr.value = "";
  }
}

function stopReceiptWatchers() {
  if (receiptPoll !== null) {
    clearInterval(receiptPoll);
    receiptPoll = null;
  }
  receiptUnsub?.();
  receiptUnsub = null;
}

function markReceiptCaptured() {
  // The event and the poll can both report it.
  if (receiptState.value === "goodbye") return;
  playSuccessSound();
  showGoodbye(true);
}

async function openReceiptDialog(upload: { token: string; url: string; mode?: string }) {
  stopReceiptWatchers();
  receiptToken = upload.token;
  receiptUrl.value = upload.url;
  receiptMode.value = upload.mode === "central" ? "central" : "local";
  receiptState.value = "scan";
  showSkip.value = false;
  adminPassword.value = "";
  skipReason.value = "";
  skipError.value = "";
  receiptDialog.value = true;

  await renderReceiptQr(upload.url);

  receiptUnsub = EventsOn(`shift_receipt_captured:${receiptToken}`, markReceiptCaptured);
  receiptPoll = setInterval(async () => {
    try {
      if (await CheckShiftReceiptCaptured(receiptToken)) markReceiptCaptured();
    } catch {
      // Offline / transient -- keep polling; the event or a later tick gets there.
    }
  }, 4000);
}

function finishReceipt() {
  stopReceiptWatchers();
  receiptDialog.value = false;
  auth.logout();
  router.push("/login");
}

// Fallback for when the phone can't reach the central server (shop internet
// dropped after close): re-point the QR at this POS's own upload server.
async function switchToLocalUpload() {
  switchingLocal.value = true;
  try {
    const res = await SwitchShiftReceiptToLocal(receiptToken);
    receiptToken = (res?.token as string) ?? receiptToken;
    receiptUrl.value = (res?.url as string) ?? receiptUrl.value;
    receiptMode.value = "local";
    await renderReceiptQr(receiptUrl.value);
  } catch (e) {
    console.error("switch to local upload:", e);
  } finally {
    switchingLocal.value = false;
  }
}

async function submitSkip() {
  skipError.value = "";
  skipping.value = true;
  try {
    await SkipShiftReceiptUpload(receiptToken, adminPassword.value, skipReason.value);
    showGoodbye(false);
  } catch (e: any) {
    skipError.value = e?.message ?? String(e);
  } finally {
    skipping.value = false;
  }
}

onBeforeUnmount(stopReceiptWatchers);
</script>

<style scoped>
.close-shift-content {
  width: 100%;
  height: 100%;
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.close-shift-title {
  padding: 4px 16px 4px;
}

.shift-times {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 16px;
  padding: 0 16px 4px;
}

.close-shift-body {
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
  padding: 0 16px 2px;
}

.close-shift-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  flex: 0 0 auto;
  padding: 8px 16px 8px;
}

.autofilled-field :deep(.k-field) {
  background-color: rgba(255, 235, 59, 0.3);
}

.manually-edited-field :deep(.k-field) {
  background-color: rgba(76, 175, 80, 0.25);
}

.autofill-actions {
  margin-bottom: 32px;
}

.usd-bill-grid {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 12px;
  margin-bottom: 12px;
}

.balance-summary-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 24px;
  margin-bottom: 12px;
}

.balance-spent {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 4px 12px;
  padding-top: 2px;
  font-size: 0.85rem;
  font-variant-numeric: tabular-nums;
}

.balance-spent-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 2px 10px;
  background: rgba(var(--k-theme-error), 0.12);
  color: rgb(var(--k-theme-error));
  font-weight: 700;
  white-space: nowrap;
}

/* Money out: a red-tinted box, so it can't be read as more income. */
.shift-spend {
  padding: 8px 12px;
  background: rgba(var(--k-theme-error), 0.07);
}

.electronic-count-grid {
  display: grid;
  gap: 0 12px;
  grid-template-columns: repeat(3, minmax(0, 1fr));
}

@media (max-width: 700px) {
  .usd-bill-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }

  .balance-summary-grid {
    grid-template-columns: minmax(0, 1fr);
  }

  .electronic-count-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
