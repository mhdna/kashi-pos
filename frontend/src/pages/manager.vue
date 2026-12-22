<template>
  <div class="manager-page">
    <!-- Nothing shows until the manager password is right. Admins go straight in. -->
    <form v-if="!unlocked" class="unlock" data-test="manager-lock" @submit.prevent="unlock">
      <k-icon icon="mdi-lock" size="72" class="unlock-lock" />
      <h2 class="unlock-title">{{ t("Manager password") }}</h2>
      <k-text-field
        v-model="typed"
        autofocus
        class="unlock-field"
        density="comfortable"
        :error-messages="error"
        :placeholder="t('Password')"
        type="password"
        variant="outlined"
        data-test="manager-password"
      />
      <k-btn
        class="unlock-open"
        color="primary"
        size="large"
        type="submit"
        :loading="checking"
        :text="t('Open')"
        data-test="manager-open"
      />
    </form>

    <!-- Three rows: the Sales card takes the first, the lists the other two. -->
    <div v-else class="manager-grid" data-test="manager-grid">
      <k-card class="sales-card" rounded="lg" variant="outlined" data-test="manager-sales" @click="router.push('/salespersons')">
        <k-icon icon="mdi-chart-bar" size="60" class="sales-icon" />
        <span class="sales-text">
          <span class="sales-title">{{ t("Sales") }}</span>
          <span class="sales-hint">{{ t("Sales by salesman") }}</span>
        </span>
        <k-icon icon="mdi-chevron-right" size="32" class="sales-arrow" />
      </k-card>
      <ManagerFeedCard
        v-for="feed in FEEDS"
        :key="feed.list"
        :list="feed.list"
        :title="t(feed.title)"
        :accent="feed.accent"
        :password="password"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";
import { useRouter } from "vue-router";
import { t } from "@/i18n";
import { VerifyManagerPassword } from "../../wailsjs/go/main/App";
import { useAuthStore } from "@/stores/auth";
import { openManagerSession, useManagerSession } from "@/composables/useManagerSession";
import ManagerFeedCard from "@/components/manager/ManagerFeedCard.vue";
import type { FeedList } from "@/lib/managerFeed";

const FEEDS: { list: FeedList; title: string; accent: string }[] = [
  { list: "commands", title: "Commands", accent: "rgb(var(--k-theme-primary))" },
  { list: "unknown", title: "Unknown items", accent: "rgb(var(--k-theme-warning))" },
  { list: "other", title: "Other changes", accent: "rgba(var(--k-theme-on-surface), 0.35)" },
];

const auth = useAuthStore();
const router = useRouter();
const { open, password } = useManagerSession();
const unlocked = computed(() => auth.isAdmin || open.value);

const typed = ref("");
const error = ref("");
const checking = ref(false);

async function unlock() {
  if (!typed.value || checking.value) return;
  checking.value = true;
  error.value = "";
  try {
    await VerifyManagerPassword(typed.value);
    openManagerSession(typed.value);
  } catch (e) {
    error.value = String(e).includes("password") ? t("Wrong password") : String(e);
  } finally {
    typed.value = "";
    checking.value = false;
  }
}
</script>

<style scoped>
.manager-page {
  box-sizing: border-box;
  height: 100%;
  padding: 16px;
}
.unlock {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  width: 344px;
  max-width: 100%;
  height: 100%;
  margin: 0 auto;
  text-align: center;
}
.unlock-lock {
  color: #f5b301;
}
.unlock-title {
  margin: 18px 0 14px;
  font-size: 1.25rem;
  font-weight: 700;
}
.unlock-field {
  flex: 0 0 auto;
  width: 100%;
  margin-bottom: 8px;
}
/* Its own height: a block button in a column would stretch down the page. */
.unlock-open {
  flex: 0 0 auto;
  width: 100%;
}
.unlock-field :deep(input) {
  text-align: center;
}
.manager-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  grid-template-rows: minmax(0, 1fr) minmax(0, 2fr);
  gap: 14px;
  height: 100%;
}
.sales-card {
  grid-column: 1 / -1;
  display: flex;
  align-items: center;
  gap: 20px;
  padding: 0 28px;
  cursor: pointer;
}
.sales-icon {
  flex: 0 0 auto;
  color: rgb(var(--k-theme-success));
}
.sales-text {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.sales-title {
  font-size: 1.6rem;
  font-weight: 700;
  line-height: 1.2;
}
.sales-hint {
  color: rgba(var(--k-theme-on-surface), var(--k-medium-emphasis-opacity));
}
.sales-arrow {
  opacity: 0.55;
}
</style>
