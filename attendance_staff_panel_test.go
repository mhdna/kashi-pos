package main

import (
	"bytes"
	"strconv"
	"testing"
)

func (r *staffRig) panelPassword(pw string) {
	r.t.Helper()
	r.exec(`UPDATE attendance_config SET akuvox_panel_password = ? WHERE id = 1`, pw)
}

// Rama at Centro: on the machine already (added by an earlier try) without a
// face, because the machine never downloads a FaceUrl. With the panel
// password the till uploads the photo like the machine's Edit page, and every
// other field goes back as the machine listed it.
func TestAttendanceStaffPanelUploadsRamasFace(t *testing.T) {
	device := newFakeAkuvoxMachine(akuvoxUser{UserID: "9", Name: "Mahdi A."}, akuvoxUser{UserID: "210", Name: "Rama"})
	device.panelPassword = "pw"
	rig := newStaffRig(t, device)
	rig.panelPassword("pw")
	rig.person("Rama", "210", testFace)

	res := rig.sync()
	if res.Written != 1 || res.Failed != 0 {
		t.Fatalf("result %+v, report %+v", res, staffReportByID(t, rig)["210"])
	}
	u, face, n := rig.device.byUserID("210")
	if n != 1 || !bytes.Equal(face, testFace) || device.faceIDs[u.ID] <= 0 {
		t.Fatalf("on machine: %+v face %q count %d", u, face, n)
	}
	if device.lastFace != "" {
		t.Fatalf("FaceUrl used: %q", device.lastFace)
	}
	if len(device.panelEdits) != 1 {
		t.Fatalf("%d edits", len(device.panelEdits))
	}
	q := device.panelEdits[0]
	want := map[string]string{"UserID": "210", "name": "Rama", "id": u.ID, "Schedule": "1001-1", "relay": "1",
		"Floor": "0", "WebRelay": "0", "Group": "", "FaceStatus": "1", "faceupload": "1", "faceID": "0"}
	for k, v := range want {
		if !q.Has(k) || q.Get(k) != v {
			t.Fatalf("edit %s = %q (present %v), want %q; all %v", k, q.Get(k), q.Has(k), v, q)
		}
	}
	if len(device.panelTokens) != 0 {
		t.Fatal("panel session left open")
	}
	if r := staffReportByID(t, rig)["210"]; !r.UpToDate || r.Error != "" {
		t.Fatalf("report %+v", r)
	}
	// Nothing to do on the next pass.
	if res := rig.sync(); res != (attendanceStaffResult{}) || len(device.panelEdits) != 1 {
		t.Fatalf("second pass %+v, edits %d", res, len(device.panelEdits))
	}
}

// A new person is added through the API, then gets the face through the
// panel; found past the first page of a long user list.
func TestAttendanceStaffPanelNewPersonOnALongList(t *testing.T) {
	var existing []akuvoxUser
	for i := 1; i <= 23; i++ {
		existing = append(existing, akuvoxUser{UserID: strconv.Itoa(i), Name: "P" + strconv.Itoa(i)})
	}
	device := newFakeAkuvoxMachine(existing...)
	device.panelPassword = "pw"
	rig := newStaffRig(t, device)
	rig.panelPassword("pw")
	rig.person("Rama", "210", testFace)
	if res := rig.sync(); res.Written != 1 || res.Failed != 0 {
		t.Fatalf("result %+v", res)
	}
	if _, face, n := device.byUserID("210"); n != 1 || !bytes.Equal(face, testFace) {
		t.Fatalf("face %q count %d", face, n)
	}
}

// The machine says ok but keeps no face: the till says so and tries again
// later instead of calling it done.
func TestAttendanceStaffPanelFaceNotKept(t *testing.T) {
	device := newFakeAkuvoxMachine()
	device.panelPassword = "pw"
	device.panelNoFace = true
	rig := newStaffRig(t, device)
	rig.panelPassword("pw")
	rig.person("Rama", "210", testFace)
	if res := rig.sync(); res.Failed != 1 {
		t.Fatalf("result %+v", res)
	}
	r := staffReportByID(t, rig)["210"]
	if r.UpToDate || r.Error != errAkuvoxPanelFaceNotKept.Error() {
		t.Fatalf("report %+v", r)
	}
}

// A wrong panel password is reported, and not tried again on the next pass
// (three wrong passwords lock the machine's panel).
func TestAttendanceStaffPanelWrongPassword(t *testing.T) {
	device := newFakeAkuvoxMachine()
	device.panelPassword = "right"
	rig := newStaffRig(t, device)
	rig.panelPassword("wrong")
	rig.person("Rama", "210", testFace)
	rig.sync()
	if r := staffReportByID(t, rig)["210"]; r.Error != errAkuvoxPanelLoginRefused.Error() {
		t.Fatalf("report %+v", r)
	}
	rig.now = rig.now.Add(attendanceStaffRetryAfter + 1)
	rig.sync()
	if len(device.panelTokens) != 0 || len(device.panelEdits) != 0 {
		t.Fatal("logged in with a wrong password")
	}
}
