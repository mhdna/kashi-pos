package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func staffReportByID(t *testing.T, rig *staffRig) map[string]attendanceStaffReport {
	t.Helper()
	out := map[string]attendanceStaffReport{}
	for _, r := range rig.app.attendanceStaffForReport(context.Background()) {
		out[r.AttendanceUserID] = r
	}
	return out
}

// Rama at Centro: added in kashi with a photo, the till failed to write her
// and kept retrying, and nobody could see why. The report carries the error.
func TestAttendanceStaffReportShowsWhyAWriteFailed(t *testing.T) {
	device := newFakeAkuvoxMachine(akuvoxUser{UserID: "6", Name: "Hawraa Yassine"})
	device.refuseAll = true
	rig := newStaffRig(t, device)
	rig.person("Hawraa Yassine", "6", nil)
	rig.person("Rama", "210", testFace)

	before := staffReportByID(t, rig)
	if r := before["210"]; r.OnMachine || r.UpToDate || r.Error != "" || !r.HasPhoto || r.Name != "Rama" {
		t.Fatalf("before any write: %+v", r)
	}
	rig.sync()
	got := staffReportByID(t, rig)
	rama := got["210"]
	if rama.UpToDate || rama.Error != errAttendanceFaceRefused.Error() || rama.TriedAt != rig.now.UTC().Format(time.RFC3339) {
		t.Fatalf("rama = %+v", rama)
	}
	if h := got["6"]; !h.OnMachine || !h.UpToDate || h.Error != "" || h.HasPhoto {
		t.Fatalf("hawraa = %+v", h)
	}

	// Fixed on the next try: the error goes.
	device.mu.Lock()
	device.refuseAll = false
	device.mu.Unlock()
	rig.now = rig.now.Add(attendanceStaffRetryAfter + time.Second)
	rig.sync()
	if r := staffReportByID(t, rig)["210"]; !r.OnMachine || !r.UpToDate || r.Error != "" {
		t.Fatalf("after retry: %+v", r)
	}
}

// An error about an older photo no longer applies once kashi sends a new one,
// and a person made inactive or without an ID isn't listed.
func TestAttendanceStaffReportDropsStaleErrorsAndOthers(t *testing.T) {
	device := newFakeAkuvoxMachine()
	device.refuseAll = true
	rig := newStaffRig(t, device)
	sp := rig.person("Rama", "210", testFace)
	gone := rig.person("Left", "300", nil)
	rig.person("No ID", "", nil)
	rig.sync()
	rig.exec(`UPDATE salespersons SET is_active = 0 WHERE id = ?`, gone.ID)
	rig.setPhoto(sp, []byte("\xff\xd8\xff\xe0 another"), "sha-new")

	got := staffReportByID(t, rig)
	if len(got) != 1 {
		t.Fatalf("listed %v, want only Rama", got)
	}
	if r := got["210"]; r.Error != "" || r.UpToDate {
		t.Fatalf("stale error kept: %+v", r)
	}
}

// Nothing is reported from a till without the machine, and the payload key
// is the one kashi reads.
func TestAttendanceStaffReportOffAndJSON(t *testing.T) {
	rig := newStaffRig(t, newFakeAkuvoxMachine())
	rig.person("Rama", "210", testFace)
	raw, _ := json.Marshal(branchSettingsPayload{AttendanceStaff: rig.app.attendanceStaffForReport(context.Background())})
	if !strings.Contains(string(raw), `"attendance_staff":[{"attendance_user_id":"210"`) {
		t.Fatalf("payload %s", raw)
	}
	rig.exec(`UPDATE attendance_config SET attendance_enabled = 0`)
	if r := rig.app.attendanceStaffForReport(context.Background()); r != nil {
		t.Fatalf("machine off, still reported %+v", r)
	}
}
