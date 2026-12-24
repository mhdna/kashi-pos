// @vitest-environment happy-dom
// A punch from someone without a machine id (no attendance_user_id) still
// shows their viewing picture on the day's list.
import { afterEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import { ref } from "vue";
import ui from "@/ui";
import { clearViewPhotos } from "@/lib/viewPhotos";

globalThis.visualViewport ??= { width: 1024, height: 768, offsetTop: 0, offsetLeft: 0, scale: 1, addEventListener() {}, removeEventListener() {} } as any;

const people = [{ id: 9, fullName: "Lama D.", color: "#C2185B", attendanceUserId: "", viewPhotoSha: "20bc" }];
const punches = [
  { id: 1, employeeId: 9, employeeName: "Lama D.", date: "2026-12-13", time: "09:02:00", type: "Face" },
  { id: 2, employeeId: 9, employeeName: "Lama D.", date: "2026-12-13", time: "14:00:00", type: "Face" },
];
const GetSalespersonViewPhoto = vi.fn(async (id: number) => `data:image/jpeg;base64,${id}`);
vi.mock("../../wailsjs/go/main/App", () => ({
  AddAttendanceWithManagerApproval: vi.fn(),
  ApproveAttendanceComplaint: vi.fn(),
  ExportAttendanceMonth: vi.fn(),
  GetAttendanceManagerApprovalEnabled: vi.fn(async () => true),
  ListAttendanceComplaints: vi.fn(async () => []),
  ListAttendance: vi.fn(async () => punches),
  ListSalespersons: vi.fn(async () => people),
  GetAppSettings: vi.fn(async () => ({})),
  GetSalespersonViewPhoto: (id: number) => GetSalespersonViewPhoto(id),
  SubmitAttendanceComplaint: vi.fn(),
  SyncAttendance: vi.fn(async () => ({})),
}));
vi.mock("../../wailsjs/runtime/runtime", () => ({ EventsOn: () => () => {} }));
vi.mock("@/lib/salespersonsSync", () => ({ onSalespersonsSynced: () => () => {} }));
vi.mock("@/stores/auth", () => ({ useAuthStore: () => ({ isAdmin: true, isLoggedIn: true }) }));
vi.mock("@/composables/useAttendanceStatus", () => ({ useAttendanceStatus: () => ({ status: ref({ reachable: true }) }) }));

import AttendancePage from "./attendance.vue";

let wrapper: VueWrapper<any> | null = null;
afterEach(() => {
  wrapper?.unmount();
  wrapper = null;
  document.body.innerHTML = "";
  clearViewPhotos();
});

describe("Attendance page pictures", () => {
  it("shows the picture of someone who punched without a machine id", async () => {
    wrapper = mount(AttendancePage, { global: { plugins: [ui] }, attachTo: document.body });
    await flushPromises();
    await flushPromises();
    const img = document.body.querySelector<HTMLImageElement>("[data-test=staff-photo] img");
    expect(img?.getAttribute("src")).toBe("data:image/jpeg;base64,9");
    expect(GetSalespersonViewPhoto).toHaveBeenCalledWith(9);
  });
});
