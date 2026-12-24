<template>
  <k-sheet class="shift-income-card shifts-card py-4 px-0" style="flex: 1; min-width: 0">
    <k-card-title class="shift-income-title text-body-1 font-weight-bold" data-test="income-title">
      {{ title || t("Shift Income") }}{{ shiftId ? ` (#${shiftId})` : "" }}
    </k-card-title>
    <!-- Everything between the title and the buttons scrolls on its own, so
         the buttons stay at the bottom of the card however long it gets. -->
    <div class="shift-income-body">
    <k-progress-linear v-if="loading" indeterminate />
    <template v-else-if="items.length">
      <k-list density="compact" class="pa-0">
        <template v-for="item in collectedItems" :key="item.accountName">
        <k-list-item>
        <template #prepend>
          <!-- The method's icon in its colour, with no tinted circle behind it. -->
          <span class="payment-icon-slot">
            <k-icon
              :icon="paymentIcon(item.accountName)"
              :color="paymentAccentColor({ name: item.accountName, color: item.color })"
              size="20"
              data-test="payment-icon"
            />
          </span>
        </template>
        <template #title>
          {{ item.accountName }}
        </template>
        <template #append>
          <span class="font-weight-bold text-medium-emphasis">
            {{ formatBalance(item.total, item.currencyCode ?? "USD", currencies, roundingMode) }}
          </span>
        </template>
        </k-list-item>
        <AccountSpentRow class="income-spent" :row="item" :currencies="currencies" />
        </template>
      </k-list>
      <div class="shift-total" data-test="income-total">
        <span class="shift-total-label">{{ t("Total collected") }}</span>
        <span class="shift-total-amount">{{ formatBalance(collectedTotal, "USD", currencies, roundingMode) }}</span>
      </div>
    </template>
    <div v-else class="shift-income-empty pa-3 text-caption text-medium-emphasis">
      <div class="shift-income-empty-message d-flex align-center justify-center">
        <k-icon icon="mdi-information-outline" size="18" class="me-1" />
        {{ shiftId ? t("No income found for the current shift.") : t("No open shift found.") }}
      </div>
    </div>
    <!-- Sold on account (not collected, so it's kept out of the income total
         above), then money that went out during the shift, then income minus
         that. Display only (see GetShiftTotals). -->
    <div v-if="shiftId && (onAccountTotal || shiftExpenses.length || shiftLoans.length)" class="px-0 pt-2">
      <div v-if="onAccountTotal" class="spend-row text-medium-emphasis">
        <span class="text-truncate"><k-icon icon="mdi-account-clock" size="16" class="me-1" />{{ t("On account, not collected") }}</span>
        <span>{{ formatBalance(onAccountTotal, "USD", currencies, roundingMode) }}</span>
      </div>
      <div v-for="row in shiftExpenses" :key="`e-${row.id}`" class="spend-row">
        <span class="text-truncate"><k-icon icon="mdi-receipt-text-outline" size="16" class="me-1" />{{ row.description || row.category || t("Expense") }}</span>
        <span class="text-error">−{{ formatSpendAmount(row.amount, row.currencyCode, currencies) }}</span>
      </div>
      <div v-for="row in shiftLoans" :key="`l-${row.id}`" class="spend-row">
        <span class="text-truncate"><k-icon icon="mdi-hand-coin-outline" size="16" class="me-1" />{{ row.description || row.category || t("Loan") }}</span>
        <span class="text-error">−{{ formatSpendAmount(row.amount, row.currencyCode, currencies) }}</span>
      </div>
      <!-- Only when something came off; otherwise it just repeats the total. -->
      <div v-if="shiftExpenses.length || shiftLoans.length" class="d-flex justify-space-between align-center pt-2 mt-1 border-t" data-test="net-income">
        <!-- Same size as Total collected: it's the other number that matters. -->
        <span class="shift-total-label">{{ t("Net income") }}</span>
        <span class="shift-total-amount" data-test="net-income-amount">{{ formatBalance(netIncome, "USD", currencies, roundingMode) }}</span>
      </div>
    </div>
    </div>
    <div v-if="shiftId" class="shift-income-actions mt-auto">
      <k-btn
        v-if="balanceSources.length > 0"
        block
        prepend-icon="mdi-swap-horizontal"
        variant="tonal"
        @click="replacementOpen = true"
      >
        {{ t("Swap balance") }}
      </k-btn>
      <k-btn
        v-if="openingFloatEnabled"
        block
        prepend-icon="mdi-cash-plus"
        variant="tonal"
        @click="openingFloatOpen = true"
      >
        {{ t("Set opening cash") }}
      </k-btn>
      <div
        v-if="openingFloatEnabled && (openingFloatUsd || openingFloatLbp)"
        class="shift-income-opening text-caption text-medium-emphasis px-1"
      >
        {{ t("Opening amount: {usd} / {lbp} LBP", { usd: formatUsd((openingFloatUsd ?? 0) / 100), lbp: Math.round(openingFloatLbp ?? 0).toLocaleString() }) }}
      </div>
      <!-- Manager only: each asks for the manager password before opening. -->
      <div class="spend-buttons">
        <k-btn class="spend-button" variant="tonal" @click="openManagerPage('/expenses')">
          <span class="spend-button-label"><k-icon icon="mdi-receipt-text-outline" size="18" class="me-1" />{{ t("Expenses") }}</span>
        </k-btn>
        <k-btn class="spend-button" variant="tonal" @click="openManagerPage('/loans')">
          <span class="spend-button-label"><k-icon icon="mdi-hand-coin-outline" size="18" class="me-1" />{{ t("Loans") }}</span>
        </k-btn>
        <!-- On Account button, hidden for now. Put it back by removing this comment.
        <k-btn class="spend-button spend-button--wide" variant="tonal" @click="openManagerPage('/on-account')">
          <span class="spend-button-label"><k-icon icon="mdi-account-clock" size="18" class="me-1" />On Account</span>
        </k-btn>
        -->
      </div>
    </div>
  </k-sheet>
  <BalanceReplacementDialog v-model="replacementOpen" :shift-id="shiftId" :sources="balanceSources" :payment-methods="paymentMethods" @saved="emit('balance-replaced', $event)" />
  <SetOpeningFloatDialog
    v-if="openingFloatEnabled"
    v-model="openingFloatOpen"
    :shift-id="shiftId"
    :opening-float-usd-cents="openingFloatUsd"
    :opening-float-lbp="openingFloatLbp"
    @saved="emit('opening-float-set')"
  />
  <k-dialog v-model="managerDialog.show" max-width="380">
    <k-card class="manager-dialog">
      <k-card-text class="manager-dialog-body">
        <h2 class="manager-dialog-title">{{ t("Manager password") }}</h2>
        <k-text-field
          v-model="managerDialog.password"
          autofocus
          class="manager-dialog-field"
          :placeholder="t('Manager password')"
          :type="managerDialog.reveal ? 'text' : 'password'"
          variant="outlined"
          density="comfortable"
          :append-inner-icon="managerDialog.reveal ? 'mdi-eye-off' : 'mdi-eye'"
          :error-messages="managerDialog.error"
          @click:append-inner="managerDialog.reveal = !managerDialog.reveal"
          @keyup.enter="confirmManager"
        />
        <k-btn block color="primary" size="large" :loading="managerDialog.checking" @click="confirmManager">{{ t("Open") }}</k-btn>
        <k-btn block variant="text" class="mt-1" @click="managerDialog.show = false">{{ t("Cancel") }}</k-btn>
      </k-card-text>
    </k-card>
  </k-dialog>
</template>

<script setup lang="ts">
import { t } from "@/i18n";
import { computed, onMounted, reactive, ref, watch } from "vue";
import { useRouter } from "vue-router";
import { GetSpendSummary, VerifyManagerPassword } from "../../../wailsjs/go/main/App";
import { formatSpendAmount, sumToUsdCents } from "@/lib/spend";
import { collectedTotalCents, netIncomeCents, onAccountTotalCents } from "@/lib/shiftIncome";
import type { Balance, IncomeRow, PaymentMethod } from "@/types/shifts";
import { formatBalance, formatUsd } from "@/lib/format";
import { paymentAccentColor, paymentIcon } from "@/lib/paymentColor";
import { useCurrencies } from "@/composables/useCurrencies";
import { grantManagerPass } from "@/composables/useManagerPass";
import { useAuthStore } from "@/stores/auth";
import AccountSpentRow from "@/components/shifts/AccountSpentRow.vue";
import BalanceReplacementDialog from "@/components/shifts/BalanceReplacementDialog.vue";
import SetOpeningFloatDialog from "@/components/shifts/SetOpeningFloatDialog.vue";

const { currencies, roundingMode } = useCurrencies();
const router = useRouter();
const auth = useAuthStore();

const props = defineProps<{
  items: IncomeRow[];
  title?: string;
  shiftId?: number;
  paymentMethods: PaymentMethod[];
  balanceSources: Balance[];
  loading: boolean;
  openingFloatUsd?: number;
  openingFloatLbp?: number;
  openingFloatEnabled?: boolean;
}>();
const emit = defineEmits<{
  "balance-replaced": [shiftId: number];
  "opening-float-set": [];
}>();
const replacementOpen = ref(false);
const openingFloatOpen = ref(false);

const shiftExpenses = ref<any[]>([]);
const shiftLoans = ref<any[]>([]);
async function loadSpend() {
  try {
    const summary = await GetSpendSummary(props.shiftId ?? 0);
    shiftExpenses.value = summary.shiftExpenses ?? [];
    shiftLoans.value = summary.shiftLoans ?? [];
  } catch {
    // The lists just stay as they were; the buttons still work.
  }
}
onMounted(loadSpend);
// The rows carry what was spent per account, so the lists and the net are read
// again with them and never show an older figure than the rows.
watch(() => [props.shiftId, props.items], loadSpend);
// On-account sales are owed, not in the drawer: they stay out of the income
// total and the net, and get their own line under the total instead.
const collectedItems = computed(() => props.items.filter((item) => !item.isOnAccount));
const onAccountTotal = computed(() => onAccountTotalCents(props.items));
const collectedTotal = computed(() => collectedTotalCents(props.items));
const netIncome = computed(() =>
  netIncomeCents(
    collectedTotal.value,
    sumToUsdCents(shiftExpenses.value, currencies.value) + sumToUsdCents(shiftLoans.value, currencies.value),
  ),
);
const balanceSources = computed<Balance[]>(() => props.balanceSources
  .filter((item) => !item.isOnAccount && !item.isOnCoupon && item.accountId && Number(item.balance) !== 0));

// Admins go straight in; anyone else types the manager password, checked
// by the server, every time they open the page.
const managerDialog = reactive({ show: false, path: "", password: "", error: "", checking: false, reveal: false });
function openManagerPage(path: string) {
  if (auth.isAdmin) {
    void router.push(path);
    return;
  }
  Object.assign(managerDialog, { show: true, path, password: "", error: "", checking: false, reveal: false });
}
async function confirmManager() {
  if (!managerDialog.password || managerDialog.checking) return;
  managerDialog.checking = true;
  managerDialog.error = "";
  try {
    await VerifyManagerPassword(managerDialog.password);
    managerDialog.show = false;
    grantManagerPass(managerDialog.path);
    void router.push(managerDialog.path);
  } catch (error) {
    managerDialog.error = String(error).includes("password") ? t("Wrong password") : String(error);
  } finally {
    managerDialog.checking = false;
  }
}
</script>

<style scoped>
/* Manager-password dialog: same look as the Conversion unlock screen. */
.manager-dialog-body {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 28px 24px 20px;
  text-align: center;
}
.manager-dialog-title {
  margin: 12px 0 20px;
  font-size: 1.25rem;
  font-weight: 700;
}
.manager-dialog-field {
  width: 100%;
}
.manager-dialog-field :deep(input) {
  text-align: center;
}
.shifts-card {
  height: 100%;
  min-height: 0;
}

.shift-income-card {
  display: flex;
  flex-direction: column;
  /* How far the content (title, rows, total, buttons) is from the card's edges.
     The title divider and the total band run edge to edge outside of it. */
  --income-inset: 20px;
}

/* Invisible: it only makes the middle scroll and keeps the buttons in view.
   It spans the card edge to edge and keeps the content inset by --income-inset,
   so the total band can fill the width. */
.shift-income-body {
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  padding-inline: var(--income-inset);
}

/* The payment rows start and end where the total band and the buttons do:
   the list item's own 16px side padding made the amounts stop short of them. */
.shift-income-card :deep(.k-list-item) {
  padding-inline: 0;
}

/* A centred header across the top of the card, no background, with a divider
   under it; the card has no side padding, so the divider runs edge to edge. */
.shift-income-title {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 48px;
  margin: -16px 0 8px;
  padding: 8px var(--income-inset);
  border-bottom: 1px solid rgba(var(--k-border-color), var(--k-border-opacity));
}

.shift-income-empty {
  display: flex;
  align-items: center;
  flex-direction: column;
}

.shift-income-empty-message {
  width: 100%;
}

.shift-income-actions {
  padding-inline: var(--income-inset);
  display: flex;
  flex-direction: column;
  flex-shrink: 0;
  gap: 8px;
}

/* A block button is `flex: 1 0 auto`; stop the buttons stretching
   to fill the card's free space so the action group stays compact. */
.shift-income-actions > .k-btn {
  flex: 0 0 auto;
}

/* The total: a square tinted band across the card under a divider, bigger than
   the lines it adds up. */
.shift-total {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  margin: 12px calc(var(--income-inset) * -1) 4px;
  padding: 14px var(--income-inset);
  border-top: 1px solid rgba(var(--k-border-color), var(--k-border-opacity));
  border-radius: 8px;
  background: rgba(67, 160, 71, 0.13);
}
/* Lines up with the method's name, past its icon. */
.income-spent {
  padding-inline-start: 48px;
}
.payment-icon-slot {
  display: inline-flex;
  justify-content: center;
  width: 32px;
  margin-inline-end: 16px;
}
.shift-total-label {
  font-size: 0.95rem;
  font-weight: 600;
  letter-spacing: 0.02em;
  opacity: 0.8;
}
.shift-total-amount {
  font-size: 1.3rem;
  font-weight: 800;
  line-height: 1.1;
  font-variant-numeric: tabular-nums;
}

.shift-income-opening {
  margin-top: -2px;
}

.spend-row {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  font-size: 0.85rem;
  padding: 2px 0;
}

.spend-buttons {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
}

.spend-button {
  height: auto !important;
  min-height: 56px;
  padding: 8px 6px !important;
}

.spend-button--wide {
  grid-column: 1 / -1;
}

.spend-button-label {
  display: inline-flex;
  align-items: center;
  font-weight: 700;
}

.dialog-close-row {
  display: flex;
  justify-content: flex-end;
}

.spend-options {
  display: grid;
  gap: 12px;
  grid-template-columns: repeat(2, minmax(0, 1fr));
}

.spend-option {
  align-items: center;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  font-size: var(--kashi-font-size-lg);
  font-weight: 600;
  gap: 12px;
  justify-content: center;
  min-height: 144px;
  padding: 18px 12px;
  text-align: center;
  transition: background-color 0.15s ease;
}

.spend-option:hover {
  background-color: rgba(var(--k-theme-primary), 0.12);
}
</style>
