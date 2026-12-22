<template>
  <!-- One list of what was done in kashi, in the look of its home page's
       IT Management cards: a dot and a title, then rows that load more as
       they scroll. -->
  <k-card class="feed-card" rounded="lg" variant="outlined" :data-test="`feed-${list}`">
    <div class="feed-head">
      <span class="feed-dot" :style="{ background: accent }" />
      <span class="feed-title">{{ title }}</span>
      <k-spacer />
      <k-btn
        icon="mdi-refresh"
        variant="text"
        size="small"
        :loading="loading"
        :aria-label="t('Refresh')"
        :data-test="`feed-${list}-refresh`"
        @click="reload"
      />
    </div>

    <div ref="scroller" class="feed-scroll" @scroll.passive="onScroll">
      <div v-if="!loaded" class="feed-notice"><k-progress-circular indeterminate size="28" /></div>
      <div v-else-if="!entries.length" class="feed-notice" data-test="feed-notice">
        <k-icon :icon="notice.icon" size="30" />
        <span>{{ notice.text }}</span>
      </div>
      <template v-else>
        <div v-for="entry in entries" :key="entry.id" class="feed-row" data-test="feed-row">
          <InitialsAvatar
            v-if="feedActor(entry)"
            :name="entry.userName || '?'"
            :color="entry.userColor || undefined"
            :size="34"
          />
          <span v-else class="feed-row-icon"><k-icon icon="mdi-check" size="26" /></span>
          <div class="feed-row-main">
            <div class="feed-sentence">
              <b v-if="feedActor(entry)">{{ feedActor(entry) }}</b>
              {{ feedSentence(entry) }}
            </div>
            <div class="feed-meta">
              <k-chip size="x-small" label variant="tonal" :color="feedTag(entry).color" :text="feedTag(entry).label" />
              <b v-if="entry.repeat > 1">×{{ entry.repeat }}</b>
              <span v-if="feedDetail(entry)" class="feed-detail">{{ feedDetail(entry) }}</span>
            </div>
          </div>
          <span class="feed-time">{{ timeAgo(entry.at) }}</span>
        </div>
        <div v-if="moreFailed" class="feed-more">
          <span>{{ feedNotice("offline", list) }}</span>
          <k-btn size="small" variant="text" :text="t('Try again')" data-test="feed-more-retry" @click="loadMore" />
        </div>
        <div v-else-if="hasMore" class="feed-more"><k-progress-circular indeterminate size="22" /></div>
      </template>
    </div>
  </k-card>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from "vue";
import { t } from "@/i18n";
import { GetManagerFeed } from "../../../wailsjs/go/main/App";
import InitialsAvatar from "@/components/InitialsAvatar.vue";
import {
  appendEntries,
  feedActor,
  feedDetail,
  feedNotice,
  feedSentence,
  feedTag,
  timeAgo,
  type FeedEntry,
  type FeedList,
} from "@/lib/managerFeed";

const props = defineProps<{ list: FeedList; title: string; accent: string; password: string }>();

const entries = ref<FeedEntry[]>([]);
const hasMore = ref(false);
const loaded = ref(false);
const loading = ref(false);
const moreFailed = ref(false);
const state = ref("ok");
const scroller = ref<HTMLElement | null>(null);

const notice = computed(() => ({
  text: feedNotice(state.value, props.list),
  icon: state.value === "ok" ? "mdi-check" : "mdi-cloud-off-outline",
}));

async function fetchPage(after?: FeedEntry) {
  loading.value = true;
  try {
    return await GetManagerFeed(props.list, after?.at ?? "", after?.id ?? 0, props.password);
  } catch {
    return { state: "offline", entries: [], hasMore: false };
  } finally {
    loading.value = false;
  }
}

async function reload() {
  if (loading.value) return;
  const page = await fetchPage();
  state.value = page.state;
  // Offline on a refresh: what was already read is still true.
  if (page.state === "ok" || !entries.value.length) {
    entries.value = page.entries ?? [];
    hasMore.value = page.hasMore;
    moreFailed.value = false;
  }
  loaded.value = true;
  await fillCard();
}

async function loadMore() {
  if (loading.value || !hasMore.value) return;
  moreFailed.value = false;
  const page = await fetchPage(entries.value[entries.value.length - 1]);
  if (page.state !== "ok") {
    moreFailed.value = true;
    return;
  }
  entries.value = appendEntries(entries.value, page.entries ?? []);
  // An empty page can't move the cursor: stop rather than ask forever.
  hasMore.value = page.hasMore && (page.entries ?? []).length > 0;
  await fillCard();
}

function nearEnd() {
  const el = scroller.value;
  return !!el && el.clientHeight > 0 && el.scrollHeight - el.scrollTop - el.clientHeight < 160;
}
function onScroll() {
  if (nearEnd() && !moreFailed.value) void loadMore();
}
/** A page too short to scroll would never ask for the next one. */
async function fillCard() {
  await nextTick();
  if (nearEnd() && hasMore.value && !moreFailed.value) await loadMore();
}

onMounted(reload);
</script>

<style scoped>
.feed-card {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
}
.feed-head {
  display: flex;
  flex: 0 0 auto;
  align-items: center;
  gap: 10px;
  padding: 6px 6px 6px 16px;
  border-bottom: 1px solid rgba(var(--k-border-color), var(--k-border-opacity));
}
.feed-dot {
  flex: 0 0 auto;
  width: 10px;
  height: 10px;
  border-radius: 50%;
}
.feed-title {
  font-size: 1rem;
  font-weight: 700;
}
.feed-scroll {
  flex: 1 1 0;
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  touch-action: pan-y;
}
.feed-row {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 11px 14px;
}
.feed-row + .feed-row {
  border-top: 1px solid rgba(var(--k-border-color), var(--k-border-opacity));
}
.feed-row-icon {
  display: inline-flex;
  flex: 0 0 34px;
  align-items: center;
  justify-content: center;
  height: 34px;
  color: rgb(var(--k-theme-success));
}
.feed-row-main {
  flex: 1 1 auto;
  min-width: 0;
}
.feed-sentence {
  font-size: 0.92rem;
  line-height: 1.35;
  overflow-wrap: anywhere;
}
.feed-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 5px;
  font-size: 0.78rem;
  color: rgba(var(--k-theme-on-surface), var(--k-medium-emphasis-opacity));
}
.feed-meta :deep(.k-chip) {
  flex: 0 0 auto;
}
.feed-detail {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.feed-time {
  flex: 0 0 auto;
  font-size: 0.78rem;
  white-space: nowrap;
  color: rgba(var(--k-theme-on-surface), var(--k-medium-emphasis-opacity));
}
.feed-notice {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  height: 100%;
  min-height: 90px;
  padding: 20px;
  text-align: center;
  color: rgba(var(--k-theme-on-surface), var(--k-medium-emphasis-opacity));
}
.feed-more {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 10px;
  font-size: 0.85rem;
}
</style>
