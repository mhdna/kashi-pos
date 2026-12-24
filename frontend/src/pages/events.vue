<template>
  <div class="events-page">
    <div class="events-head">
      <k-icon icon="mdi-calendar-month" size="30" color="primary" />
      <h1>{{ t("Events") }}</h1>
    </div>

    <div class="events-body">
      <section class="upcoming">
        <h2>{{ t("Coming up") }}</h2>
        <div v-if="!upcoming.length" class="text-medium-emphasis">{{ t("Nothing in the next {days} days.", { days: UPCOMING_DAYS }) }}</div>
        <div v-for="e in upcoming" :key="e.key" class="upcoming-row">
          <span class="upcoming-icon"><k-icon :icon="e.icon" :color="e.color" size="24" /></span>
          <div class="upcoming-text">
            <div class="font-weight-medium">{{ e.name }}</div>
            <div class="text-caption text-medium-emphasis">{{ rangeLabel(e) }}</div>
          </div>
          <span class="upcoming-when">{{ whenLabel(e) }}</span>
        </div>
      </section>

      <section class="month">
        <div class="month-nav">
          <div class="month-title">{{ monthTitle }}</div>
          <k-btn class="today-btn" variant="tonal" prepend-icon="mdi-calendar-today" @click="goToday">{{ t("Today") }}</k-btn>
        </div>
        <div class="grid-head-row">
          <div v-for="w in weekdays" :key="w" class="grid-head">{{ w }}</div>
        </div>
        <!-- Weeks scroll without end: more are added as either edge comes near. -->
        <div ref="scroller" class="weeks" data-test="weeks" @scroll.passive="onScroll">
          <div v-for="week in weekRows" :key="week[0]?.iso" class="week" :style="{ height: `${ROW}px` }">
            <div
              v-for="cell in week"
              :key="cell.iso"
              class="cell"
              :class="{ 'odd-month': cell.oddMonth, today: cell.isToday }"
            >
              <div class="cell-num">{{ cell.label }}</div>
              <div v-for="e in cell.events.slice(0, 3)" :key="e.key" class="cell-event" dir="auto" :style="chipStyle(e)" :title="e.name">{{ e.name }}</div>
              <div v-if="cell.events.length > 3" class="cell-more">{{ t("+{n} more", { n: cell.events.length - 3 }) }}</div>
            </div>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import { addDays, mondayOf, monthAtTop, startOfDay, weeksFrom } from "@/lib/calendarWeeks";
import { GetCalendarSettings, ListCalendarEvents } from "../../wailsjs/go/main/App";
import { EventsOn } from "../../wailsjs/runtime/runtime";
import {
  DEFAULT_CALENDAR_SETTINGS,
  eventsInRange,
  type CalendarEvent,
  type CalendarSettings,
  type SyncedEvent,
} from "@/lib/retailCalendar";
import { onColor, resolveColor } from "@/ui/colors";
import { t } from "@/i18n";

const UPCOMING_DAYS = 120;
const MS_DAY = 86_400_000;

const synced = ref<SyncedEvent[]>([]);
const settings = ref<CalendarSettings>(DEFAULT_CALENDAR_SETTINGS);
const today = ref(startOfDay(new Date()));
const iso = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;

async function load() {
  synced.value = (await ListCalendarEvents()) as SyncedEvent[];
  settings.value = (await GetCalendarSettings()) as CalendarSettings;
}

const upcoming = computed(() =>
  eventsInRange(today.value, new Date(today.value.getTime() + UPCOMING_DAYS * MS_DAY), synced.value, settings.value),
);

const fmt = (d: Date) => d.toLocaleDateString(undefined, { day: "numeric", month: "short" });
function rangeLabel(e: CalendarEvent) {
  const sameDay = startOfDay(e.start).getTime() === startOfDay(e.end).getTime();
  return sameDay ? fmt(e.start) : t("{from} to {to}", { from: fmt(e.start), to: fmt(e.end) });
}
function whenLabel(e: CalendarEvent) {
  if (e.start <= today.value) return t("Now");
  const days = Math.round((startOfDay(e.start).getTime() - today.value.getTime()) / MS_DAY);
  return days === 1 ? t("Tomorrow") : t("In {days} days", { days });
}

const weekdays = computed(() => ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"].map((d) => t(d)));

// Each week row is this tall; the scroll position in rows gives the month shown.
const ROW = 110;
const MORE = 12; // weeks added when an edge comes near
const scroller = ref<HTMLElement | null>(null);
const firstMonday = ref(addDays(mondayOf(today.value), -8 * 7));
const weekCount = ref(30);
const scrollTop = ref(8 * ROW);

const monthTitle = computed(() =>
  monthAtTop(firstMonday.value, ROW, scrollTop.value).toLocaleDateString(undefined, { month: "long", year: "numeric" }),
);

const weekRows = computed(() => {
  const weeks = weeksFrom(firstMonday.value, weekCount.value);
  const last = addDays(firstMonday.value, weekCount.value * 7 - 1);
  const events = eventsInRange(firstMonday.value, new Date(last.getFullYear(), last.getMonth(), last.getDate(), 23, 59, 59), synced.value, settings.value);
  return weeks.map((days) =>
    days.map((date) => {
      const dayEnd = new Date(date.getFullYear(), date.getMonth(), date.getDate(), 23, 59, 59);
      return {
        iso: iso(date),
        // The 1st says its month, so the month change is easy to see while scrolling.
        label: date.getDate() === 1 ? date.toLocaleDateString(undefined, { day: "numeric", month: "short" }) : String(date.getDate()),
        oddMonth: (date.getFullYear() * 12 + date.getMonth()) % 2 === 1,
        isToday: date.getTime() === today.value.getTime(),
        events: events.filter((e) => e.end >= date && e.start <= dayEnd),
      };
    }),
  );
});

function onScroll() {
  const el = scroller.value;
  if (!el) return;
  if (el.scrollTop < 2 * ROW) {
    firstMonday.value = addDays(firstMonday.value, -MORE * 7);
    weekCount.value += MORE;
    el.scrollTop += MORE * ROW;
  } else if (el.scrollTop + el.clientHeight > el.scrollHeight - 2 * ROW) {
    weekCount.value += MORE;
  }
  scrollTop.value = el.scrollTop;
}

function chipStyle(e: CalendarEvent) {
  return { background: resolveColor(e.color), color: onColor(e.color) };
}
function goToday() {
  today.value = startOfDay(new Date());
  const rows = Math.round((mondayOf(today.value).getTime() - firstMonday.value.getTime()) / (7 * MS_DAY));
  scroller.value?.scrollTo({ top: Math.max(0, rows - 1) * ROW, behavior: "smooth" });
}

let unsub: (() => void) | undefined;
onMounted(() => {
  void load();
  // Start with the week before this one at the top.
  void nextTick(() => {
    if (scroller.value) scroller.value.scrollTop = 7 * ROW;
    scrollTop.value = 7 * ROW;
  });
  const offEvents = EventsOn("sync_applied:calendar_events", () => void load());
  const offSettings = EventsOn("sync_applied:calendar_settings", () => void load());
  unsub = () => {
    offEvents();
    offSettings();
  };
});
onBeforeUnmount(() => unsub?.());
</script>

<style scoped>
.events-page { display: flex; flex-direction: column; height: 100%; min-height: 0; padding: 8px 12px; }
.events-head { display: flex; align-items: center; justify-content: center; gap: 8px; padding-bottom: 4px; }
.events-head h1 { font-size: 1.6rem; font-weight: 600; line-height: 1.2; margin: 0; }
.events-body { display: flex; gap: 16px; flex: 1 1 auto; min-height: 0; }
.upcoming { flex: 0 0 290px; overflow-y: auto; display: flex; flex-direction: column; gap: 8px; }
.upcoming h2 { font-size: 1rem; font-weight: 600; text-align: center; }
.upcoming-row { display: flex; align-items: center; gap: 12px; padding: 8px 4px; }
.upcoming-text { flex: 1 1 auto; min-width: 0; }
/* The event's icon in its colour, its "In 7 days" neutral grey; nothing behind them. */
.upcoming-icon { flex: 0 0 40px; display: inline-flex; justify-content: center; }
.upcoming-when { flex: 0 0 auto; font-size: 0.875rem; font-weight: 600; color: rgba(var(--k-theme-on-surface), 0.7); white-space: nowrap; }
.month { flex: 1 1 auto; min-width: 0; display: flex; flex-direction: column; min-height: 0; }
.month-nav { position: relative; display: flex; align-items: center; justify-content: center; gap: 4px; padding-bottom: 8px; }
.today-btn { position: absolute; inset-inline-end: 0; }
.month-title { font-size: 1.1rem; font-weight: 600; min-width: 170px; text-align: center; }
.grid-head-row { display: grid; grid-template-columns: repeat(7, 1fr); gap: 1px; background: rgba(128, 128, 128, 0.25); border: 1px solid rgba(128, 128, 128, 0.25); border-bottom: 0; border-radius: 8px 8px 0 0; overflow: hidden; }
.grid-head { background: rgb(var(--k-theme-surface)); padding: 4px; text-align: center; font-size: 0.9rem; font-weight: 600; }
.weeks { flex: 1 1 auto; min-height: 0; overflow-y: auto; background: rgba(128, 128, 128, 0.25); border: 1px solid rgba(128, 128, 128, 0.25); border-radius: 0 0 8px 8px; display: flex; flex-direction: column; gap: 1px; }
.week { flex: 0 0 auto; display: grid; grid-template-columns: repeat(7, 1fr); gap: 1px; }
.cell { background: rgb(var(--k-theme-surface)); padding: 3px; min-height: 0; overflow: hidden; display: flex; flex-direction: column; gap: 2px; }
/* Every other month a shade darker, so the months stand apart while scrolling. */
.cell.odd-month { background: color-mix(in srgb, rgb(var(--k-theme-surface)) 92%, #808080); }
.cell.today .cell-num { background: rgb(var(--k-theme-primary)); color: rgb(var(--k-theme-on-primary)); }
.cell-num { align-self: flex-start; font-size: 0.9rem; min-width: 22px; height: 22px; line-height: 22px; text-align: center; border-radius: 11px; }
.cell-event { font-size: 0.85rem; text-align: left; padding: 1px 6px; border-radius: 4px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.cell-more { font-size: 0.8rem; opacity: 0.7; }
</style>
