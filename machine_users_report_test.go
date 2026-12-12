package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// Staff enrolled at the machine itself (most of Centro's 42) reach kashi in
// the settings report, so kashi can add the ones it doesn't have. The list is
// read on every staff pass, even with nobody to write.
func TestMachineUsersReachTheReport(t *testing.T) {
	device := newFakeAkuvoxMachine(
		akuvoxUser{UserID: "9", Name: "Mahdi A."},
		akuvoxUser{UserID: "105", Name: "Lana "},
		akuvoxUser{UserID: "38", Name: "Fatima  Ballita"},
		akuvoxUser{UserID: "x1", Name: "Bad ID"},
		akuvoxUser{UserID: "", Name: "No ID"},
	)
	rig := newStaffRig(t, device)
	if got := rig.app.machineUsersForReport(); got != nil {
		t.Fatalf("before any read: %v", got)
	}
	if res := rig.sync(); res != (attendanceStaffResult{}) {
		t.Fatalf("nothing to write, got %+v", res)
	}
	got := rig.app.machineUsersForReport()
	want := []machineUserReport{{"9", "Mahdi A."}, {"105", "Lana"}, {"38", "Fatima Ballita"}}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	raw, _ := json.Marshal(branchSettingsPayload{MachineUsers: got})
	if !strings.Contains(string(raw), `"machine_users":[{"user_id":"9","name":"Mahdi A."}`) {
		t.Fatalf("payload %s", raw)
	}

	// Someone enrolled at the machine later shows on the next pass.
	device.mu.Lock()
	device.users = append(device.users, akuvoxUser{ID: "99", UserID: "211", Name: "New"})
	device.mu.Unlock()
	rig.sync()
	if got := rig.app.machineUsersForReport(); len(got) != 4 || got[3].UserID != "211" {
		t.Fatalf("after enrolment: %v", got)
	}
}
