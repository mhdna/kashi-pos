<template>
  <!-- Under an account's amount: what was spent from it, then what is left. -->
  <div v-if="hasSpend(row)" class="account-spent" data-test="account-spent">
    <span class="account-spent-pill" data-test="account-spent-amount">
      <k-icon icon="mdi-cash-minus" size="15" />
      {{ t("Spent") }} {{ formatSpent(row, currencies) }}
    </span>
    <span class="account-left" data-test="account-left">
      {{ t("Left") }} <strong :class="{ 'text-error': Number(row.leftAmount) < 0 }">{{ formatLeft(row, currencies) }}</strong>
    </span>
  </div>
</template>

<script setup lang="ts">
import { t } from "@/i18n";
import { formatLeft, formatSpent, hasSpend, type AccountSpend } from "@/lib/shiftIncome";
import type { CurrencyRate } from "@/lib/money";

defineProps<{ row: AccountSpend; currencies: CurrencyRate[] }>();
</script>

<style scoped>
.account-spent {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 4px 12px;
  padding: 0 0 8px;
  font-variant-numeric: tabular-nums;
}
.account-spent-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 2px 10px;
  background: rgba(var(--k-theme-error), 0.12);
  color: rgb(var(--k-theme-error));
  font-size: 0.85rem;
  font-weight: 700;
  white-space: nowrap;
}
.account-left {
  margin-inline-start: auto;
  white-space: nowrap;
}
</style>
