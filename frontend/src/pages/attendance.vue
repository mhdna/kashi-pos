<template>
  <div class="attendance-page pa-4">
    <div :class="['status-line mb-4', status.reachable ? 'status-line--ok' : 'status-line--down']">
      <span class="status-line__state">{{ status.reachable ? t("Machine connected") : t("Machine not connected") }}</span>
      <span v-if="!status.reachable" class="text-medium-emphasis">{{ t("Check the cable.") }}</span>
      <span v-if="auth.isAdmin && !status.reachable && status.message" class="text-caption text-medium-emphasis">
        {{ status.message }}
      </span>
    </div>
    <div class="d-flex align-center mb-4 ga-3">
      <k-text-field
        v-if="canBrowseHistory"
        v-model="selectedDate"
        type="date"
        :placeholder="t('Day')"
        variant="outlined"
        density="compact"
        hide-details
        style="max-width: 190px"
        @change="refresh()"
      /><k-text-field
        v-if="auth.isAdmin"
        v-model="selectedMonth"
        type="month"
        :placeholder="t('History month')"
        variant="outlined"
        density="compact"
        hide-details
        style="max-width: 190px"
        @change="loadHistory"
      /><k-spacer /><k-btn
        v-if="auth.isLoggedIn"
        variant="tonal"
        class="me-1"
        :disabled="!rows.length"
        @click="openRequestDialog"
        >{{ t("Request change") }}</k-btn
      ><k-menu v-if="auth.isLoggedIn" :close-on-content-click="false">
        <template #activator="{ props }">
          <k-btn v-bind="props" variant="tonal" class="me-1">
            {{ t("Requests") }}<span v-if="pendingComplaints.length" class="ms-1">({{ pendingComplaints.length }})</span>
          </k-btn>
        </template>
        <k-card min-width="390" max-width="520">
          <k-card-title class="d-flex align-center">{{ t("Attendance requests") }}<k-spacer /><span class="text-caption text-medium-emphasis">{{ t("{n} pending", { n: pendingComplaints.length }) }}</span></k-card-title>
          <k-divider />
          <div v-if="managerApproval && pendingComplaints.length" class="requests-bulk">
            <k-checkbox
              :model-value="allRequestsSelected"
              density="compact"
              hide-details
              :label="t('Select all')"
              data-test="requests-select-all"
              @update:model-value="selectAllRequests"
            />
            <k-spacer />
            <k-btn
              size="small"
              variant="flat"
              color="error"
              :disabled="!selectedRequests.length"
              data-test="requests-reject-selected"
              @click="askManager({ kind: 'review', requests: selectedRequests, approved: false })"
              >{{ t("Reject selected") }}</k-btn
            >
            <k-btn
              size="small"
              variant="flat"
              color="primary"
              :disabled="!selectedRequests.length"
              data-test="requests-approve-selected"
              @click="askManager({ kind: 'review', requests: selectedRequests, approved: true })"
              >{{ t("Approve selected") }}</k-btn
            >
          </div>
          <k-list v-if="pendingComplaints.length" density="compact" class="requests-list">
            <k-list-item v-for="item in pendingComplaints" :key="item.id">
              <template v-if="managerApproval" #prepend>
                <k-checkbox
                  :model-value="selectedRequestIds.has(item.id)"
                  density="compact"
                  hide-details
                  class="me-2"
                  :data-test="`request-select-${item.id}`"
                  @update:model-value="(on: boolean) => toggleRequest(item.id, on)"
                />
              </template>
              <k-list-item-title>{{ item.employeeName }}, {{ item.date }}</k-list-item-title>
              <k-list-item-subtitle>{{ requestSummary(item) }}</k-list-item-subtitle>
              <template v-if="managerApproval" #append>
                <div class="d-flex ga-2">
                  <k-btn size="small" variant="flat" color="error" @click="askManager({ kind: 'review', requests: [item], approved: false })">{{ t("Reject") }}</k-btn>
                  <k-btn size="small" variant="flat" color="primary" @click="askManager({ kind: 'review', requests: [item], approved: true })">{{ t("Approve") }}</k-btn>
                </div>
              </template>
            </k-list-item>
          </k-list>
          <k-card-text v-else class="text-medium-emphasis">{{ t("No pending attendance requests.") }}</k-card-text>
        </k-card>
      </k-menu><k-btn v-if="canBrowseHistory" icon="mdi-chevron-left" variant="text" @click="moveDay(-1)" /><k-btn v-if="canBrowseHistory" icon="mdi-chevron-right" variant="text" @click="moveDay(1)" /><k-btn
        v-if="auth.isAdmin"
        variant="tonal"
        class="me-2"
        @click="exportMonth"
        >{{ t("Export month") }}</k-btn
      ><k-btn icon="mdi-refresh" variant="text" :loading="loading" @click="refresh()" />
    </div>
    <k-card class="attendance-card">
      <k-card-title class="d-flex align-center">
        {{ selectedDate }}<k-spacer /><span class="text-caption text-medium-emphasis"
          >{{ t("{n} employees", { n: presentRows.length }) }}</span
        >
      </k-card-title>
      <k-progress-linear :active="loading" absolute location="top" indeterminate color="primary" />
      <k-list lines="two" class="attendance-list pa-2">
        <k-list-item
          v-for="item in presentRows"
          :key="item.employeeId"
          class="attendance-item"
          rounded="lg"
        >
          <template #prepend>
            <StaffAvatar
              :salesperson-id="item.employeeId"
              :view-photo-sha="item.viewPhotoSha"
              :name="item.employeeName || '?'"
              :color="salespersonColor({ color: item.color, fullName: item.employeeName })"
              :size="60"
              class="me-3"
            />
          </template>
          <div class="attendance-item__main">
            <div class="attendance-identity">
              <k-list-item-title class="font-weight-bold">{{ item.employeeName }}</k-list-item-title>
              <k-list-item-subtitle v-if="item.userId">{{ t("Attendance ID {id}", { id: item.userId }) }}</k-list-item-subtitle>
            </div>
            <div class="attendance-item__body">
              <div class="attendance-events">
                <div
                  v-for="(event, index) in item.events"
                  :key="event.id"
                  class="attendance-event"
                  :class="eventKind(event, Number(index)) === 'IN' ? 'attendance-event--in' : 'attendance-event--out'"
                >
                  <span class="attendance-event__label">{{ eventKind(event, Number(index)) }}</span>
                  <span class="attendance-event__time">{{ event.time }}</span>
                </div>
              </div>
              <div class="attendance-summary">
                <span class="text-caption text-medium-emphasis">{{ item.events.length === 1 ? t("{n} event", { n: item.events.length }) : t("{n} events", { n: item.events.length }) }}</span>
              </div>
            </div>
          </div>
        </k-list-item>
        <k-list-item v-if="!presentRows.length && !loading" class="attendance-empty text-medium-emphasis">
          {{ t("No attendance records for this day.") }}
        </k-list-item>
      </k-list>
    </k-card>
    <k-dialog v-model="complaintDialog" max-width="440"
      ><k-card
        ><k-card-title>{{ t("Request attendance change") }}</k-card-title
        ><k-card-text
          ><k-select
            v-model="complaintAction"
            :items="complaintActionOptions"
            item-title="title"
            item-value="value"
            :placeholder="t('Action')"
            variant="outlined"
            density="compact"
            hide-details
            class="attendance-action-field mb-2"
          /><k-select
            :model-value="complaintEmployee?.employeeId ?? null"
            :items="complaintPeople"
            item-title="employeeName"
            item-value="employeeId"
            :placeholder="t('Person')"
            prepend-inner-icon="mdi-account-outline"
            variant="outlined"
            density="compact"
            hide-details
            class="mb-2"
            @update:model-value="selectComplaintPerson"
          /><k-select
            v-if="complaintAction !== 'add'"
            v-model="complaintEventId"
            :items="complaintEventOptions"
            item-title="title"
            item-value="value"
            :placeholder="t('Attendance scan to modify')"
            variant="outlined"
            density="compact"
            hide-details
            class="mb-2"
            @update:model-value="selectComplaintEvent"
          /><div class="attendance-correction-row mb-2">
            <div v-if="complaintAction !== 'delete'" class="attendance-time-field">
              <span class="attendance-time-field__label">{{ complaintAction === "add" ? t("Time") : t("Corrected time") }}</span>
              <div class="attendance-time-field__controls">
                <NumberPadMenu v-model="complaintHour" :max="23" :max-length="2" preserve-string suffix="h" :aria-label="t('Corrected hour')" />
                <span class="attendance-time-field__separator">:</span>
                <NumberPadMenu v-model="complaintMinute" :max="59" :max-length="2" preserve-string suffix="m" :aria-label="t('Corrected minute')" />
              </div>
            </div><k-select
              v-if="complaintAction !== 'delete'"
              v-model="complaintType"
              :items="['IN', 'OUT']"
              placeholder="IN / OUT"
              variant="outlined"
              density="compact"
              hide-details
              class="attendance-type-field"
            />
          </div></k-card-text
        ><k-card-actions
          ><k-btn variant="text" @click="complaintDialog = false">{{ t("Cancel") }}</k-btn><k-spacer /><k-btn
            v-if="managerApproval && complaintAction === 'add'"
            variant="tonal"
            :title="t('Record it now with the manager password, without waiting for approval')"
            :disabled="!complaintEmployee"
            @click="askManager({ kind: 'add' })"
            >{{ t("Add now (manager)") }}</k-btn
          ><k-btn
            color="primary"
            :loading="savingComplaint"
            :disabled="!complaintEmployee || (complaintAction !== 'add' && !complaintEventId)"
            @click="submitComplaint"
            >{{ t("Submit request") }}</k-btn
          ></k-card-actions
        ></k-card
      ></k-dialog
    >
    <k-dialog v-model="managerDialog.show" max-width="380">
      <k-card>
        <k-card-title>{{ t("Manager approval") }}</k-card-title>
        <k-card-text>
          <p class="mb-3">{{ managerDialogText }}</p>
          <k-text-field
            v-model="managerDialog.password"
            type="password"
            :placeholder="t('Manager password')"
            variant="outlined"
            density="compact"
            autofocus
            :error-messages="managerDialog.error"
            @keyup.enter="confirmManager"
          />
        </k-card-text>
        <k-card-actions>
          <k-btn variant="text" @click="managerDialog.show = false">{{ t("Cancel") }}</k-btn><k-spacer />
          <k-btn color="primary" :loading="managerDialog.saving" @click="confirmManager">{{ t("Confirm") }}</k-btn>
        </k-card-actions>
      </k-card>
    </k-dialog>
  </div>
</template>
<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from "vue";
import {
  AddAttendanceWithManagerApproval,
  ApproveAttendanceComplaint,
  ExportAttendanceMonth,
  GetAttendanceManagerApprovalEnabled,
  ListAttendanceComplaints,
  ListAttendance,
  ListSalespersons,
  GetAppSettings,
  SubmitAttendanceComplaint,
  SyncAttendance,
} from "../../wailsjs/go/main/App";
import { onSalespersonsSynced } from "@/lib/salespersonsSync";
import { useAuthStore } from "@/stores/auth";
import { salespersonColor } from "@/lib/salespersonColor";
import NumberPadMenu from "@/components/NumberPadMenu.vue";
import StaffAvatar from "@/components/StaffAvatar.vue";
import { useAttendanceStatus } from "@/composables/useAttendanceStatus";
import { EventsOn } from "../../wailsjs/runtime/runtime";
import { t } from "@/i18n";
const auth = useAuthStore();
const today = new Date().toISOString().slice(0, 10);
const selectedDate = ref(today);
const selectedMonth = ref(today.slice(0, 7));
const loading = ref(false);
const rows = ref<any[]>([]);
// The day's list shows only people who punched; rows keeps everyone with an
// attendance ID so a missed punch can still be requested for them.
const presentRows = computed(() => rows.value.filter((r: any) => r.events.length));
const complaints = ref<any[]>([]);
const complaintDialog = ref(false);
const complaintTime = ref("");
const complaintHour = ref("00");
const complaintMinute = ref("00");
const complaintEmployee = ref<any>(null);
const complaintEventId = ref<number | null>(null);
const complaintType = ref("IN");
const complaintAction = ref("replace");
const savingComplaint = ref(false);
// The card combines two sources. The live probe (one TCP check a second)
// catches a pulled cable at once. The last door-log sync catches a device
// that answers but fails the request. Either one being down shows down.
const syncStatus = ref<any>({ reachable: true, message: "" });
const { status: liveStatus } = useAttendanceStatus();
const status = computed(() => (liveStatus.value.reachable ? syncStatus.value : liveStatus.value));
// Once the machine is back, sync again so the card doesn't stay red on a
// failure from while it was down.
watch(
  () => liveStatus.value.reachable,
  (up, wasUp) => {
    if (up && !wasUp && !refreshing) void refresh(true, true);
  },
);
const cashierHistory = ref(false);
const canBrowseHistory = computed(() => auth.isAdmin || cashierHistory.value);
const complaintEventOptions = computed(() =>
  (complaintEmployee.value?.events ?? []).map((event: any, index: number) => ({
    title: `${eventKind(event, index)} ${event.time}`,
    value: event.id,
  })),
);
const pendingComplaints = computed(() => complaints.value.filter((item: any) => item.status === "pending"));
let timer: ReturnType<typeof setInterval>;
let offSynced: (() => void) | undefined;
// The refresh in flight, shown or not; a background one waits its turn
// rather than piling up.
let refreshing = false;
// syncDevice=false just reloads what's already imported -- used when the Go
// side has already synced, so we don't pull the door-log again. quiet is for
// the minute timer and the background events: no loading bar, the rows just
// swap in place, so the page doesn't jump while someone reads it.
//
// What's already imported shows first; the door-log pull (up to 15s against
// a machine that doesn't answer) comes after and only swaps in what's new.
// It's skipped while the live probe already says the machine is down.
async function refresh(syncDevice = true, quiet = false) {
  if (quiet && refreshing) return;
  refreshing = true;
  if (!quiet) loading.value = true;
  try {
    await loadRows();
    if (syncDevice && liveStatus.value.reachable) {
      syncStatus.value = await SyncAttendance(selectedDate.value);
      await loadRows();
    }
    await loadHistory();
  } catch {
    syncStatus.value = { reachable: false, message: t("Attendance sync failed") };
  } finally {
    refreshing = false;
    if (!quiet) loading.value = false;
  }
}
onSalespersonsSynced(() => loadRows().catch(() => {}));
// The selected day's stored punches, grouped by employee.
async function loadRows() {
  const [events, employees] = await Promise.all([ListAttendance(selectedDate.value), ListSalespersons()]);
  const configured = employees.filter((u: any) => u.attendanceUserId);
  // Everyone, so a punch from someone without a machine id still gets their
  // name, colour and picture.
  const byId = new Map(employees.map((u: any) => [u.id, u]));
  const grouped = new Map<number, any>();
  configured.forEach((u: any) =>
    grouped.set(u.id, {
      employeeId: u.id,
      employeeName: u.fullName,
      color: u.color,
      viewPhotoSha: u.viewPhotoSha,
      userId: u.attendanceUserId,
      events: [],
    }),
  );
  events.forEach((e: any) => {
    const u = byId.get(e.employeeId);
    if (!grouped.has(e.employeeId))
      grouped.set(e.employeeId, {
        employeeId: e.employeeId,
        employeeName: u?.fullName || e.employeeName,
        color: u?.color,
        viewPhotoSha: u?.viewPhotoSha,
        userId: u?.attendanceUserId,
        events: [],
      });
    grouped.get(e.employeeId).events.push(e);
  });
  rows.value = [...grouped.values()];
}
async function loadAttendanceOptions() {
  try {
    const settings = await GetAppSettings();
    cashierHistory.value = Boolean(settings?.attendance?.cashierHistory);
  } catch {}
}
function moveDay(delta: number) {
  const date = new Date(`${selectedDate.value}T12:00:00`);
  date.setDate(date.getDate() + delta);
  selectedDate.value = date.toISOString().slice(0, 10);
  refresh();
}
function eventKind(event: any, index: number) {
  const type = String(event?.type ?? "").toUpperCase();
  return type === "IN" || type === "OUT" ? type : index % 2 === 0 ? "IN" : "OUT";
}
async function loadHistory() {
  try {
    complaints.value = await ListAttendanceComplaints(selectedMonth.value);
  } catch {}
}
// The action is picked first and decides who can be picked. "add" is for a
// punch the device never recorded, so anyone with an attendance ID; replace
// and delete act on one of the person's punches, so only people who punched
// that day -- and only offered when someone did.
const complaintActionOptions = computed(() => {
  const options = [{ title: t("Add missing punch"), value: "add" }];
  if (presentRows.value.length) {
    options.push({ title: t("Replace"), value: "replace" }, { title: t("Delete"), value: "delete" });
  }
  return options;
});
const complaintPeople = computed(() => (complaintAction.value === "add" ? rows.value : presentRows.value));
// Switching from add to replace/delete: someone with no punches that day
// can't stay picked; someone with punches gets their first one selected.
watch(complaintAction, (action) => {
  if (action === "add") return;
  if (!complaintEmployee.value?.events?.length) {
    complaintEmployee.value = null;
    complaintEventId.value = null;
  } else if (!complaintEventId.value) {
    selectFirstComplaintEvent();
  }
});
function requestSummary(item: any) {
  if (item.action === "add") return t("Add {type} {time}", { type: item.requestedType, time: item.requestedTime });
  if (item.action === "delete") return t("Delete {time}", { time: item.originalTime });
  return t("Replace {from} with {type} {time}", { from: item.originalTime, type: item.requestedType, time: item.requestedTime });
}
// One "Request change" button by Requests; the action and then the person
// are picked in the dialog, and the punch/time follow whoever is picked.
function openRequestDialog() {
  complaintEmployee.value = null;
  complaintEventId.value = null;
  complaintAction.value = "add";
  complaintType.value = "IN";
  setComplaintTime(new Date().toTimeString().slice(0, 5));
  complaintDialog.value = true;
}
function selectComplaintPerson(employeeId: number | null) {
  complaintEmployee.value = rows.value.find((r: any) => r.employeeId === employeeId) ?? null;
  complaintEventId.value = null;
  if (complaintAction.value !== "add") selectFirstComplaintEvent();
}
// Replace/delete start on the person's first punch of the day, its time
// and IN/OUT filled in.
function selectFirstComplaintEvent() {
  const first = complaintEmployee.value?.events?.[0];
  complaintEventId.value = first?.id ?? null;
  if (!first) return;
  setComplaintTime(first.time);
  complaintType.value = eventKind(first, 0);
}
function selectComplaintEvent(id: number | null) {
  const index = (complaintEmployee.value?.events ?? []).findIndex((event: any) => event.id === id);
  const event = complaintEmployee.value?.events?.[index];
  if (!event) return;
  setComplaintTime(event.time);
  complaintType.value = eventKind(event, index);
}
function setComplaintTime(value: string) {
  const [hour = "00", minute = "00"] = value.split(":");
  complaintHour.value = hour.padStart(2, "0").slice(-2);
  complaintMinute.value = minute.padStart(2, "0").slice(-2);
  complaintTime.value = `${complaintHour.value}:${complaintMinute.value}`;
}
function correctedTime() {
  complaintTime.value = `${String(complaintHour.value || "0").padStart(2, "0").slice(-2)}:${String(complaintMinute.value || "0").padStart(2, "0").slice(-2)}`;
  return complaintTime.value;
}
async function submitComplaint() {
  if (!complaintEmployee.value) return;
  if (complaintAction.value !== "add" && !complaintEventId.value) return;
  correctedTime();
  savingComplaint.value = true;
  try {
    await SubmitAttendanceComplaint(
      complaintEmployee.value.employeeId,
      selectedDate.value,
      complaintEventId.value ?? 0,
      complaintTime.value,
      complaintType.value,
      complaintAction.value,
      "",
    );
    complaintDialog.value = false;
    await loadHistory();
  } finally {
    savingComplaint.value = false;
  }
}
async function exportMonth() {
  try {
    const content = await ExportAttendanceMonth(selectedMonth.value);
    const blob = new Blob([content], { type: "application/json;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `attendance-${selectedMonth.value}.json`;
    a.style.display = "none";
    document.body.appendChild(a);
    a.click();
    window.setTimeout(() => {
      URL.revokeObjectURL(url);
      a.remove();
    }, 1000);
  } catch (error) {
    syncStatus.value = { reachable: syncStatus.value.reachable, message: error instanceof Error ? error.message : t("Attendance export failed") };
  }
}
// Manager approval on the till (on by default, switchable here or from
// central): a manager decides requests, or records a missed punch at once,
// with the manager password. Off, requests wait for central.
const managerApproval = ref(false);
async function loadManagerApproval() {
  try {
    managerApproval.value = Boolean(await GetAttendanceManagerApprovalEnabled());
  } catch {
    managerApproval.value = false;
  }
}
type ManagerAction = { kind: "review"; requests: any[]; approved: boolean } | { kind: "add" };
// Requests ticked in the Requests menu, to approve or reject together.
const selectedRequestIds = ref(new Set<number>());
const selectedRequests = computed(() => pendingComplaints.value.filter((item: any) => selectedRequestIds.value.has(item.id)));
const allRequestsSelected = computed(
  () => pendingComplaints.value.length > 0 && selectedRequests.value.length === pendingComplaints.value.length,
);
function toggleRequest(id: number, on: boolean) {
  const next = new Set(selectedRequestIds.value);
  if (on) next.add(id);
  else next.delete(id);
  selectedRequestIds.value = next;
}
function selectAllRequests(on: boolean) {
  selectedRequestIds.value = new Set(on ? pendingComplaints.value.map((item: any) => item.id) : []);
}
const managerDialog = reactive<{ show: boolean; password: string; error: string; saving: boolean; action: ManagerAction | null }>({
  show: false,
  password: "",
  error: "",
  saving: false,
  action: null,
});
const managerDialogText = computed(() => {
  const action = managerDialog.action;
  if (!action) return "";
  if (action.kind === "add") {
    return t("Record {type} {time} on {date} for {name}.", { type: complaintType.value, time: correctedTime(), date: selectedDate.value, name: complaintEmployee.value?.employeeName ?? t("this person") });
  }
  const verb = action.approved ? t("Approve") : t("Reject");
  if (action.requests.length === 1) {
    const request = action.requests[0];
    return t("{verb}: {name}, {date}: {summary}.", { verb, name: request.employeeName, date: request.date, summary: requestSummary(request) });
  }
  return t("{verb} {n} requests.", { verb, n: action.requests.length });
});
function askManager(action: ManagerAction) {
  Object.assign(managerDialog, { show: true, password: "", error: "", saving: false, action });
}
async function confirmManager() {
  const action = managerDialog.action;
  if (!action || !managerDialog.password) return;
  managerDialog.saving = true;
  managerDialog.error = "";
  try {
    if (action.kind === "add") {
      if (!complaintEmployee.value) throw new Error(t("Pick a person first."));
      await AddAttendanceWithManagerApproval(
        complaintEmployee.value.employeeId,
        selectedDate.value,
        correctedTime(),
        complaintType.value,
        managerDialog.password,
      );
      complaintDialog.value = false;
    } else {
      // One at a time, so a failure says how far it got; the ones done stay done.
      let done = 0;
      try {
        for (const request of action.requests) {
          await ApproveAttendanceComplaint(request.id, action.approved, managerDialog.password);
          done++;
          toggleRequest(request.id, false);
        }
      } catch (error) {
        if (done > 0) await Promise.all([loadHistory(), refresh(false)]);
        const message = error instanceof Error ? error.message : String(error);
        throw new Error(done > 0 ? `${t("{done} of {total} done.", { done, total: action.requests.length })} ${message}` : message);
      }
    }
    managerDialog.show = false;
    await Promise.all([loadHistory(), refresh(false)]);
  } catch (error) {
    managerDialog.error = error instanceof Error ? error.message : String(error);
  } finally {
    managerDialog.saving = false;
  }
}
let offSettings: (() => void) | undefined;
onMounted(() => {
  loadAttendanceOptions();
  loadManagerApproval();
  offSettings = EventsOn("settings_changed", () => {
    void loadManagerApproval();
  });
  refresh();
  timer = setInterval(() => refresh(true, true), 60_000);
  // Rows imported outside this page (the device's push, the fallback poll):
  // reload what's stored, without pulling the door-log again.
  offSynced = EventsOn("attendance_recorded", () => {
    void refresh(false, true);
  });
});
onUnmounted(() => {
  clearInterval(timer);
  offSynced?.();
  offSettings?.();
});
</script>
<style scoped>
/* Only the employee list scrolls; status card, toolbar and card title stay put. */
.attendance-page {
  height: 100%;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.attendance-page > * {
  flex-shrink: 0;
}
.attendance-page > .attendance-card {
  position: relative;
  flex: 1 1 auto;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.attendance-list {
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  align-content: start;
  gap: 8px;
}
.attendance-empty {
  grid-column: 1 / -1;
}
.requests-bulk {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 16px 0;
}
.requests-list {
  padding-top: 0;
}
.status-line {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 4px 12px;
}
.status-line__state {
  font-weight: 700;
}
.status-line--ok .status-line__state {
  color: #2e7d32;
}
.status-line--down .status-line__state {
  color: #c62828;
}
/* Flex rather than v-list-item's own grid: inside the two-column list grid,
   the nested grid sized the row before the punches wrapped, so a day with
   many punches spilled onto the card below. As a flex row the card grows
   with them. */
.attendance-item {
  border: 1px solid rgba(var(--k-border-color), var(--k-border-opacity));
  margin: 0;
  display: flex;
  align-items: flex-start;
  height: auto;
}
.attendance-item :deep(.k-list-item__content) {
  flex: 1 1 auto;
  min-width: 0;
  overflow: visible;
}
.attendance-item :deep(.k-list-item__prepend) {
  align-self: flex-start;
  padding-top: 4px;
}
.attendance-item :deep(.k-list-item__content) {
  align-self: flex-start;
}
.attendance-item__main {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 8px;
  width: 100%;
}
.attendance-identity {
  flex: 0 0 auto;
  align-self: flex-start;
  min-width: 0;
  padding-top: 4px;
}
.attendance-item__body {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  width: 100%;
}
.attendance-events {
  display: flex;
  flex: 1 1 auto;
  flex-wrap: wrap;
  gap: 4px;
  min-width: 0;
}
.attendance-event {
  display: flex;
  align-items: baseline;
  gap: 6px;
  flex: 0 0 92px;
  width: 92px;
  padding: 4px 0;
}
.attendance-event__label {
  font-size: 0.75rem;
  font-weight: 700;
}
.attendance-event--in .attendance-event__label {
  color: #2e7d32;
}
.attendance-event--out .attendance-event__label {
  color: #c62828;
}
.attendance-event__time {
  white-space: nowrap;
}
.attendance-time-field {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  min-height: 40px;
  padding: 0 12px;
  border: 1px solid rgba(var(--k-border-color), var(--k-border-opacity));
  border-radius: 4px;
}
.attendance-correction-row {
  display: flex;
  align-items: stretch;
  gap: 8px;
}
.attendance-correction-row .attendance-time-field {
  flex: 1 1 auto;
  margin-bottom: 0;
}
.attendance-type-field {
  flex: 0 0 118px;
}
.attendance-action-field {
  width: 100%;
}
.attendance-time-field__label {
  color: rgba(var(--k-theme-on-surface), 0.7);
  font-size: 0.875rem;
}
.attendance-time-field__controls {
  display: flex;
  align-items: center;
  gap: 4px;
}
.attendance-time-field__separator {
  font-weight: 700;
}
@media (max-width: 420px) {
  .attendance-correction-row {
    flex-direction: column;
  }
  .attendance-type-field,
  .attendance-action-field {
    flex-basis: auto;
  }
}
.attendance-summary {
  display: flex;
  flex: 0 0 72px;
  flex-direction: column;
  gap: 2px;
  align-items: center;
  justify-content: center;
  min-height: 38px;
  text-align: center;
  white-space: nowrap;
}
@media (max-width: 720px) {
  .attendance-list {
    grid-template-columns: minmax(0, 1fr);
  }
  .attendance-item__body {
    align-items: stretch;
    flex-direction: column;
    gap: 8px;
  }
  .attendance-item__main {
    align-items: stretch;
    flex-direction: column;
    gap: 8px;
  }
  .attendance-identity {
    flex-basis: auto;
    padding-top: 0;
  }
  .attendance-events,
  .attendance-summary {
    flex-basis: auto;
    width: 100%;
  }
  .attendance-summary {
    align-items: flex-start;
    justify-content: flex-start;
    min-height: auto;
    text-align: left;
  }
  .attendance-item__body .k-btn {
    align-self: flex-start;
  }
}
</style>
