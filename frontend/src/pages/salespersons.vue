<template>
  <div class="salespersons-page pa-4">
    <div class="d-flex align-center mb-4 ga-3">
      <k-btn icon="mdi-arrow-left" variant="text" :aria-label="t('Back')" data-test="back-to-manager" @click="router.push('/manager')" />
      <h2 class="text-h6 font-weight-bold">{{ t("Salesmen") }}</h2>
      <k-spacer />
      <template v-if="auth.isAdmin">
        <k-text-field
          v-model="fromDate"
          type="date"
          :label="t('From')"
          variant="outlined"
          density="compact"
          hide-details
          style="max-width: 170px"
          @change="refresh"
        />
        <k-text-field
          v-model="toDate"
          type="date"
          :label="t('To')"
          variant="outlined"
          density="compact"
          hide-details
          style="max-width: 170px"
          @change="refresh"
        />
      </template>
      <span v-else class="text-caption text-medium-emphasis">{{ rangeLabel }}</span>
      <k-btn icon="mdi-refresh" variant="text" :loading="loading" @click="refresh" />
    </div>

    <section class="mb-6">
      <div class="d-flex align-center mb-2">
        <span class="text-subtitle-1 font-weight-bold">{{ t("Performance") }}</span>
        <k-spacer />
        <span class="text-caption text-medium-emphasis">{{ t("{n} salespersons", { n: rows.length }) }}</span>
      </div>
      <k-progress-linear v-if="loading" indeterminate color="primary" class="mb-2" />
      <k-list class="pa-0" bg-color="transparent">
        <k-list-item v-for="row in rows" :key="row.salespersonId" class="performance-item mb-2" rounded="lg">
          <template #prepend>
            <InitialsAvatar
              :name="row.salespersonName"
              :color="salespersonColor({ color: colorById.get(row.salespersonId), fullName: row.salespersonName })"
              class="me-3"
            />
          </template>
          <div class="performance-item__main">
            <div class="d-flex align-center mb-1">
              <span class="font-weight-bold">{{ row.salespersonName }}</span>
              <k-spacer />
              <span class="text-body-2 text-medium-emphasis">{{ money(row.netAmount) }}</span>
              <span class="font-weight-bold ms-3" style="min-width: 40px; text-align: right">{{ Math.round(row.score) }}</span>
            </div>
            <k-progress-linear :model-value="row.score" height="10" rounded color="primary" />
          </div>
        </k-list-item>
        <k-list-item v-if="!rows.length && !loading" class="text-medium-emphasis">
          {{ t("No sales recorded for this range.") }}
        </k-list-item>
      </k-list>
    </section>

    <k-table class="salespersons-table">
      <thead>
        <tr>
          <th>{{ t("Salesman") }}</th>
          <th class="text-right">{{ t("Amount Sold") }}</th>
          <th class="text-right">{{ t("Invoices") }}</th>
          <th class="text-right">{{ t("Items Sold") }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="row in rows" :key="row.salespersonId">
          <td>{{ row.salespersonName }}</td>
          <td class="text-right">{{ money(row.netAmount) }}</td>
          <td class="text-right">{{ row.invoiceCount }}</td>
          <td class="text-right">{{ row.itemsSold }}</td>
        </tr>
        <tr v-if="!rows.length && !loading">
          <td colspan="4" class="text-medium-emphasis">{{ t("No sales recorded for this range.") }}</td>
        </tr>
      </tbody>
    </k-table>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { useRouter } from "vue-router";
import { t } from "@/i18n";
import { ListSalespersonSalesSummary, ListSalespersons } from "../../wailsjs/go/main/App";
import { onSalespersonsSynced } from "@/lib/salespersonsSync";
import { salespersonColor } from "@/lib/salespersonColor";
import { useAuthStore } from "@/stores/auth";
import InitialsAvatar from "@/components/InitialsAvatar.vue";

type SummaryRow = {
  salespersonId: number;
  salespersonName: string;
  invoiceCount: number;
  itemsSold: number;
  grossAmount: number;
  returnAmount: number;
  netAmount: number;
  discountAmount: number;
  subtotalAmount: number;
};

type ScoredRow = SummaryRow & { score: number };

const auth = useAuthStore();
const router = useRouter();

function monthStart() {
  const now = new Date();
  return new Date(now.getFullYear(), now.getMonth(), 1).toISOString().slice(0, 10);
}
function today() {
  return new Date().toISOString().slice(0, 10);
}

const fromDate = ref(monthStart());
const toDate = ref(today());
const loading = ref(false);
const rows = ref<ScoredRow[]>([]);

const rangeLabel = computed(() => `${fromDate.value} – ${toDate.value}`);

function money(cents: number) {
  return `$${((Number(cents) || 0) / 100).toFixed(2)}`;
}

/**
 * Composite 0-100 performance score, normalized against the best
 * performer in the fetched range on each sub-metric: net sales (55%),
 * average basket size (20%), return rate inverted (15%), discount rate
 * inverted (10%). A sub-metric contributes full marks to everyone when
 * nobody in the range triggers it (e.g. no returns at all).
 */
function scoreRows(summary: SummaryRow[]): ScoredRow[] {
  const withBasket = summary.map((row) => ({
    ...row,
    avgBasket: row.invoiceCount > 0 ? row.netAmount / row.invoiceCount : 0,
    returnRate: row.grossAmount > 0 ? row.returnAmount / row.grossAmount : 0,
    discountRate: row.subtotalAmount > 0 ? row.discountAmount / row.subtotalAmount : 0,
  }));
  const maxNet = Math.max(0, ...withBasket.map((r) => r.netAmount));
  const maxBasket = Math.max(0, ...withBasket.map((r) => r.avgBasket));
  const maxReturnRate = Math.max(0, ...withBasket.map((r) => r.returnRate));
  const maxDiscountRate = Math.max(0, ...withBasket.map((r) => r.discountRate));

  return withBasket
    .map((row) => {
      const netScore = maxNet > 0 ? (Math.max(0, row.netAmount) / maxNet) * 100 : 100;
      const basketScore = maxBasket > 0 ? (row.avgBasket / maxBasket) * 100 : 100;
      const returnScore = maxReturnRate > 0 ? (1 - row.returnRate / maxReturnRate) * 100 : 100;
      const discountScore = maxDiscountRate > 0 ? (1 - row.discountRate / maxDiscountRate) * 100 : 100;
      const score = netScore * 0.55 + basketScore * 0.2 + returnScore * 0.15 + discountScore * 0.1;
      return { ...row, score: Math.max(0, Math.min(100, score)) };
    })
    .sort((a, b) => b.score - a.score);
}

// Avatar colors by salesperson id; the sales summary itself doesn't carry them.
const colorById = ref(new Map<number, string>());

onSalespersonsSynced(refresh);

async function refresh() {
  loading.value = true;
  try {
    const people = await ListSalespersons().catch(() => []);
    colorById.value = new Map(people.map((p: any) => [p.id, p.color]));
    const summary = (await ListSalespersonSalesSummary(fromDate.value, toDate.value)) as SummaryRow[];
    rows.value = scoreRows(summary);
  } catch {
    rows.value = [];
  } finally {
    loading.value = false;
  }
}

onMounted(refresh);
</script>

<style scoped>
.salespersons-page {
  height: 100%;
  overflow: auto;
}
.performance-item {
  border: 1px solid rgba(var(--k-border-color), var(--k-border-opacity));
}
.performance-item__main {
  width: 100%;
}
.salespersons-table {
  background: transparent !important;
}
</style>
