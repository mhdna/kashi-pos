package main

import (
	"fmt"
	"math/rand"
	"testing"
	"time"
)

func (r *accessLogRig) historyState() (oldestID int64, oldestDate string, done bool, lastID int64) {
	r.t.Helper()
	var d int64
	if err := r.app.conn.QueryRow(`SELECT access_log_oldest_id, access_log_oldest_date, access_log_history_done, access_log_last_id
		FROM attendance_config WHERE id = 1`).Scan(&oldestID, &oldestDate, &d, &lastID); err != nil {
		r.t.Fatal(err)
	}
	return oldestID, oldestDate, d != 0, lastID
}

// passUntilHistoryDone runs passes until the history is read, at most max.
func (r *accessLogRig) passUntilHistoryDone(max int) int {
	r.t.Helper()
	for i := 1; i <= max; i++ {
		r.pass()
		if _, _, done, _ := r.historyState(); done {
			return i
		}
		r.now = r.now.Add(accessLogInterval)
	}
	r.t.Fatalf("history not done after %d passes", max)
	return 0
}

func assertKashiHasExactly(t *testing.T, rig *accessLogRig, ids []int64) {
	t.Helper()
	if len(rig.kashi.order) != len(rig.kashi.entries) {
		t.Fatalf("kashi got %d posts for %d entries", len(rig.kashi.order), len(rig.kashi.entries))
	}
	if len(rig.kashi.entries) != len(ids) {
		t.Fatalf("kashi has %d entries, want %d", len(rig.kashi.entries), len(ids))
	}
	for _, id := range ids {
		if _, ok := rig.kashi.entries[id]; !ok {
			t.Fatalf("entry %d never reached kashi", id)
		}
	}
}

// The reported case: the machine holds months of entries, the Access log
// had three days. The history arrives over a few passes, a page budget at a
// time, and new punches keep arriving at once meanwhile.
func TestAccessLogHistoryReadsMonthsBack(t *testing.T) {
	rig := newAccessLogRig(t)
	var all []int64
	id := int64(1000)
	for day := 200; day >= 0; day-- {
		for k := 0; k < 12; k++ {
			at := rig.now.AddDate(0, 0, -day).Add(time.Duration(k-12) * 30 * time.Minute)
			user := "9"
			if k%4 == 0 {
				user = "-"
			}
			rig.panel.add(id, user, "N", k%5/4, at, false)
			all = append(all, id)
			id++
		}
	}
	first := rig.pass()
	if first.Read == 0 || first.Read > 3*12 {
		t.Fatalf("the new read took %d entries, want the last two days only", first.Read)
	}
	if first.HistoryRead == 0 {
		t.Fatal("the history read did not start on the first pass")
	}
	_, _, _, lastID := rig.historyState()
	if lastID != id-1 {
		t.Fatalf("last id %d, want the newest %d", lastID, id-1)
	}

	// A punch during the history read reaches kashi on the next pass.
	rig.now = rig.now.Add(accessLogInterval)
	rig.panel.add(id, "9", "Just now", 0, rig.now, false)
	all = append(all, id)
	rig.panel.pagesServed = 0
	r := rig.pass()
	if _, ok := rig.kashi.entries[id]; !ok || r.Read != 1 {
		t.Fatalf("a new punch waited for the history (read %d)", r.Read)
	}
	if rig.panel.pagesServed > 1+accessLogHistoryPages {
		t.Fatalf("one pass read %d pages, budget is %d", rig.panel.pagesServed, 1+accessLogHistoryPages)
	}
	passes := rig.passUntilHistoryDone(20)
	if passes < 2 {
		t.Fatalf("2400 entries in %d passes: the page budget is not applied", passes)
	}
	assertKashiHasExactly(t, rig, all)
	oldestID, oldestDate, _, lastAfter := rig.historyState()
	if oldestID != 1000 || oldestDate != rig.now.AddDate(0, 0, -200).Format("2006-01-02") {
		t.Fatalf("oldest %d on %s", oldestID, oldestDate)
	}
	if lastAfter != id {
		t.Fatalf("the history moved the new-entry cursor to %d", lastAfter)
	}
	status := rig.app.accessLogStatusForReport(rig.app.ctx)
	if !status.HistoryDone || status.HistoryOldestDay != oldestDate {
		t.Fatalf("report %+v", status)
	}

	// Once done, a pass reads one page and nothing older.
	rig.panel.pagesServed = 0
	rig.panel.starts = nil
	rig.now = rig.now.Add(accessLogInterval)
	if r := rig.pass(); r.HistoryRead != 0 || rig.panel.pagesServed != 1 {
		t.Fatalf("an idle pass after the history read %d pages (history %d)", rig.panel.pagesServed, r.HistoryRead)
	}
}

// A till with nothing in the last two days still reads the older log.
func TestAccessLogHistoryWithNothingRecent(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.panel.add(1, "9", "A", 0, rig.now.AddDate(0, 0, -40), false)
	rig.panel.add(2, "-", "V", 1, rig.now.AddDate(0, 0, -39), false)
	r := rig.pass()
	if r.Read != 0 || r.HistoryRead != 2 {
		t.Fatalf("result %+v", r)
	}
	assertKashiHasExactly(t, rig, []int64{1, 2})
	if _, _, done, last := rig.historyState(); !done || last != 0 {
		t.Fatalf("done %v last %d", done, last)
	}
	// The first new entry is read normally afterwards.
	rig.panel.add(3, "9", "New", 0, rig.now, false)
	rig.pass()
	assertKashiHasExactly(t, rig, []int64{1, 2, 3})
}

// The machine stopping mid-history loses nothing: the cursor only moves
// with what was saved, and the next pass goes on.
func TestAccessLogHistorySurvivesAMachineThatStops(t *testing.T) {
	rig := newAccessLogRig(t)
	var all []int64
	for i := int64(1); i <= 300; i++ {
		rig.panel.add(i, "9", "A", 0, rig.now.AddDate(0, 0, -int(300-i)/5), false)
		all = append(all, i)
	}
	rig.panel.failPage = 4
	_, _ = rig.app.syncAccessLog(rig.app.ctx)
	if status := rig.app.accessLogStatusForReport(rig.app.ctx); status.ReadError == "" || status.HistoryDone {
		t.Fatalf("the failure is not reported: %+v", status)
	}
	if oldest, _, _, _ := rig.historyState(); oldest != 0 {
		t.Fatalf("the cursor moved to %d without saving anything", oldest)
	}
	rig.passUntilHistoryDone(10)
	assertKashiHasExactly(t, rig, all)
}

// A wiped machine numbers from 1 again: its history is read anew.
func TestAccessLogHistoryRestartsOnAWipedMachine(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.panel.add(500, "9", "Before", 0, rig.now.AddDate(0, 0, -5), false)
	rig.panel.add(501, "9", "Before", 0, rig.now, false)
	rig.passUntilHistoryDone(3)
	rig.panel.entries = nil
	rig.panel.add(1, "9", "After, old", 0, rig.now.AddDate(0, 0, -6), false)
	rig.panel.add(2, "9", "After", 0, rig.now, false)
	rig.now = rig.now.Add(accessLogInterval)
	rig.pass()
	if _, ok := rig.kashi.entries[1]; !ok {
		t.Fatalf("the wiped machine's older entry was not read: %v", rig.kashi.order)
	}
	if _, ok := rig.kashi.entries[2]; !ok {
		t.Fatal("the wiped machine's new entry was not read")
	}
}

// Old pictures are usually gone from the machine: one miss gives up, so a
// long history doesn't ask for each three times. A new entry's picture is
// still asked for a few times (it may not be written yet).
func TestAccessLogOldPictureGivesUpAtOnce(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.panel.add(1, "9", "Old", 0, rig.now.AddDate(0, 0, -30), true)
	rig.panel.add(2, "9", "Old with picture", 0, rig.now.AddDate(0, 0, -29), true)
	rig.panel.add(3, "9", "New", 0, rig.now.Add(-time.Minute), true)
	oldName, newName := rig.panel.entries[0].Picture, rig.panel.entries[2].Picture
	delete(rig.panel.pictures, oldName)
	delete(rig.panel.pictures, newName)
	for i := 0; i < accessLogPictureMissingTries+1; i++ {
		rig.pass()
		rig.now = rig.now.Add(accessLogInterval)
	}
	if got := rig.panel.pictureAsks[oldName]; got != 2 {
		t.Fatalf("old picture asked %d times, want once (2 requests: with and without the session)", got)
	}
	if got := rig.panel.pictureAsks[newName]; got != 2*accessLogPictureMissingTries {
		t.Fatalf("new picture asked %d times, want %d", got, 2*accessLogPictureMissingTries)
	}
	if _, ok := rig.kashi.pictures[2]; !ok {
		t.Fatal("an old picture the machine still has should reach kashi")
	}
	assertKashiHasExactly(t, rig, []int64{1, 2, 3})
}

// Random histories, random punches during the read, random machine
// failures: every entry reaches kashi exactly once and the new-entry cursor
// always ends on the newest.
func TestAccessLogHistoryRandomized(t *testing.T) {
	for seed := int64(1); seed <= 12; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			rng := rand.New(rand.NewSource(seed))
			rig := newAccessLogRig(t)
			var all []int64
			id := int64(rng.Intn(5000) + 1)
			days := rng.Intn(120)
			for day := days; day >= 0; day-- {
				for k := rng.Intn(25); k > 0; k-- {
					rig.panel.add(id, "9", "A", rng.Intn(2), rig.now.AddDate(0, 0, -day).Add(-time.Duration(k)*time.Minute), false)
					all = append(all, id)
					id++
				}
			}
			for pass := 0; pass < 60; pass++ {
				if rng.Intn(3) == 0 {
					rig.panel.add(id, "-", "V", 1, rig.now, false)
					all = append(all, id)
					id++
				}
				if rng.Intn(5) == 0 {
					rig.panel.failPage = rig.panel.pagesServed + 1 + rng.Intn(10)
				}
				_, _ = rig.app.syncAccessLog(rig.app.ctx)
				rig.panel.failPage = 0
				rig.now = rig.now.Add(accessLogInterval)
			}
			rig.pass()
			rig.pass()
			if _, _, done, last := rig.historyState(); !done || (len(all) > 0 && last != id-1) {
				t.Fatalf("done %v, last %d, want %d", done, last, id-1)
			}
			assertKashiHasExactly(t, rig, all)
		})
	}
}
