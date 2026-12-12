package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"regexp"
	"strconv"
	"sync"
	"time"
)

// The attendance machine's access log in kashi. Every face, card or PIN at
// the door (staff punches, visitors, refused faces) is read from the
// machine's web panel with its camera snapshot, kept in
// attendance_access_log_outbox, and sent to kashi: the entries first, then
// each picture. kashi ignores an entry it already has, so a resend is
// harmless, and an offline till keeps everything until kashi answers.
//
// The panel needs its admin password (set in the till's Attendance
// settings, never sent anywhere). Three wrong passwords lock the panel for
// a few minutes, so after a refused login the till waits before trying the
// same password again.

const (
	accessLogInterval = time.Minute
	// After a refused panel login, the same password is not tried again for
	// this long; a new password is tried at once.
	accessLogLoginRetryAfter = 15 * time.Minute
	// The first read only goes this many days back, not months of history.
	accessLogFirstDays = 2
	// A till off for longer than this does not go back further.
	accessLogMaxDays = 30
	// Pages read in one pass at most (15 entries each).
	accessLogMaxPages = 400
	// Pictures fetched from the machine in one pass at most.
	accessLogPicturesPerPass = 300
	// Pages of older history read in one pass at most, after the new
	// entries: about 600 entries a pass, so months of history arrive within
	// an hour without holding the panel for long.
	accessLogHistoryPages = 40
	// The history read starts here: anything the machine keeps.
	accessLogHistoryStart = "2000-01-01"
	// A picture of an entry older than this that the machine doesn't have is
	// gone (it keeps fewer pictures than entries): given up after one try.
	accessLogOldPictureAge = 24 * time.Hour
	// Entries per request to kashi.
	accessLogSendBatch = 200
	// A picture the machine doesn't have is asked for again on this many
	// passes (it may not be written yet) before giving up.
	accessLogPictureMissingTries = 3
	accessLogPictureFailTries    = 5
	// Sent rows are kept this long, then dropped.
	accessLogKeepSent = 3 * 24 * time.Hour

	accessLogTimeLayout = "2006-01-02 15:04:05"
)

// accessLogLoginGate remembers a refused panel password, so it isn't tried
// again before accessLogLoginRetryAfter.
type accessLogLoginGate struct {
	mu        sync.Mutex
	password  string
	until     time.Time
	lastError string
	// sendError is the last failure sending to kashi; lastReadAt the last
	// pass that read the machine without an error.
	sendError  string
	lastReadAt time.Time
}

func (g *accessLogLoginGate) setSendError(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sendError = ""
	if err != nil {
		g.sendError = err.Error()
	}
}

func (g *accessLogLoginGate) markRead(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.lastReadAt = now
}

func (g *accessLogLoginGate) report() (readError, sendError string, lastReadAt time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.lastError, g.sendError, g.lastReadAt
}

func (g *accessLogLoginGate) blocked(password string, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.password == password && now.Before(g.until)
}

func (g *accessLogLoginGate) block(password string, now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.password, g.until = password, now.Add(accessLogLoginRetryAfter)
}

func (g *accessLogLoginGate) setError(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err == nil {
		g.lastError = ""
	} else {
		g.lastError = err.Error()
	}
}

func (g *accessLogLoginGate) errorText() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.lastError
}

type accessLogConfig struct {
	ip, panelPassword string
	enabled           bool
	lastID            int64
	lastDate          string
	// The history read going backwards: the oldest entry read so far (0
	// before it starts) and whether the machine has nothing older.
	oldestID    int64
	oldestDate  string
	historyDone bool
}

func (a *App) accessLogConfig(ctx context.Context) (accessLogConfig, error) {
	var c accessLogConfig
	var enabled, historyDone int64
	err := a.conn.QueryRowContext(ctx, `SELECT akuvox_ip, attendance_enabled, akuvox_panel_password, access_log_last_id, access_log_last_date,
		access_log_oldest_id, access_log_oldest_date, access_log_history_done
		FROM attendance_config WHERE id = 1`).Scan(&c.ip, &enabled, &c.panelPassword, &c.lastID, &c.lastDate,
		&c.oldestID, &c.oldestDate, &historyDone)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	c.enabled = enabled != 0
	c.historyDone = historyDone != 0
	return c, err
}

// UpdateAttendancePanelPassword saves the attendance machine's web panel
// admin password, which the till needs to read the access log. An empty
// password stops reading the log.
func (a *App) UpdateAttendancePanelPassword(password string) error {
	if a.conn == nil {
		return fmt.Errorf("database not initialized")
	}
	if _, err := a.conn.ExecContext(a.ctx, `INSERT INTO attendance_config(id, akuvox_panel_password) VALUES (1, ?)
		ON CONFLICT(id) DO UPDATE SET akuvox_panel_password = excluded.akuvox_panel_password`, password); err != nil {
		return err
	}
	a.kickAccessLog()
	return nil
}

// GetAttendanceAccessLogStatus says whether the access log is being read and
// sent, for the Attendance settings.
func (a *App) GetAttendanceAccessLogStatus() (map[string]any, error) {
	if a.conn == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	cfg, err := a.accessLogConfig(a.ctx)
	if err != nil {
		return nil, err
	}
	var waiting, picturesWaiting int64
	if err := a.conn.QueryRowContext(a.ctx, `SELECT
		COALESCE(SUM(sent_at = ''), 0),
		COALESCE(SUM(picture_state = 'fetched' AND picture_sent_at = ''), 0)
		FROM attendance_access_log_outbox`).Scan(&waiting, &picturesWaiting); err != nil {
		return nil, err
	}
	return map[string]any{
		"panelPasswordSet": cfg.panelPassword != "",
		"lastEntryId":      cfg.lastID,
		"waiting":          waiting,
		"picturesWaiting":  picturesWaiting,
		"error":            a.accessLogGate.errorText(),
		"historyDone":      cfg.historyDone,
		"historyOldestDay": cfg.oldestDate,
	}, nil
}

func (a *App) kickAccessLog() {
	if a.accessLogKick == nil {
		return
	}
	select {
	case a.accessLogKick <- struct{}{}:
	default:
	}
}

// startAccessLogSync runs syncAccessLog on start, after each punch the
// machine reports, and every accessLogInterval.
func (a *App) startAccessLogSync() {
	if a.store == nil || a.conn == nil {
		return
	}
	a.accessLogKick = make(chan struct{}, 1)
	stop := make(chan struct{})
	a.accessLogStop = stop
	a.backgroundWG.Add(1)
	go func() {
		defer a.backgroundWG.Done()
		select {
		case <-a.ready:
		case <-stop:
			return
		}
		ticker := time.NewTicker(accessLogInterval)
		defer ticker.Stop()
		for {
			if _, err := a.syncAccessLog(a.ctx); err != nil {
				log.Printf("attendance access log: %v", err)
			}
			select {
			case <-stop:
				return
			case <-ticker.C:
			case <-a.accessLogKick:
			}
		}
	}()
}

func (a *App) stopAccessLogSync() {
	if a.accessLogStop != nil {
		close(a.accessLogStop)
		a.accessLogStop = nil
	}
}

// accessLogResult counts one pass, for logs and tests.
type accessLogResult struct {
	Read, HistoryRead, PicturesFetched, PicturesMissing, Sent, PicturesSent int
}

// syncAccessLog reads what is new on the machine, then sends whatever kashi
// doesn't have yet. A machine that can't be reached still lets the till send
// what it read before.
func (a *App) syncAccessLog(ctx context.Context) (accessLogResult, error) {
	a.accessLogMu.Lock()
	defer a.accessLogMu.Unlock()
	var result accessLogResult
	cfg, err := a.accessLogConfig(ctx)
	if err != nil {
		return result, err
	}
	if cfg.enabled && cfg.ip != "" && cfg.panelPassword != "" {
		readErr := a.readAccessLog(ctx, cfg, &result)
		a.accessLogGate.setError(readErr)
		if readErr != nil {
			log.Printf("attendance access log: %v", readErr)
		} else {
			a.accessLogGate.markRead(a.attendanceStaffNow())
		}
	}
	if client := a.photoClient(); client != nil {
		err := a.sendAccessLog(ctx, client, &result)
		a.accessLogGate.setSendError(err)
		if err != nil {
			return result, err
		}
	}
	return result, a.pruneAccessLog(ctx)
}

func (a *App) readAccessLog(ctx context.Context, cfg accessLogConfig, result *accessLogResult) error {
	now := a.attendanceStaffNow()
	if a.accessLogGate.blocked(cfg.panelPassword, now) {
		return errAkuvoxPanelLoginRefused
	}
	panel := newAkuvoxPanel(cfg.ip)
	if err := panel.login(ctx, cfg.panelPassword); err != nil {
		if errors.Is(err, errAkuvoxPanelLoginRefused) || errors.Is(err, errAkuvoxPanelLocked) {
			a.accessLogGate.block(cfg.panelPassword, now)
		}
		return err
	}
	defer panel.logout(context.WithoutCancel(ctx))

	entries, wiped, err := readNewAccessEntries(ctx, panel, cfg, now.In(time.Local))
	if err != nil {
		return err
	}
	if wiped {
		// A wiped log numbers from 1 again: its history is read anew.
		if err := a.resetAccessHistory(ctx); err != nil {
			return err
		}
		cfg.oldestID, cfg.oldestDate, cfg.historyDone = 0, "", false
	}
	if err := a.saveAccessEntries(ctx, entries); err != nil {
		return err
	}
	result.Read = len(entries)
	if !cfg.historyDone {
		if err := a.readAccessHistory(ctx, panel, cfg, now.In(time.Local), result); err != nil {
			return err
		}
	}
	return a.fetchAccessPictures(ctx, panel, now, result)
}

func (a *App) resetAccessHistory(ctx context.Context) error {
	_, err := a.conn.ExecContext(ctx, `UPDATE attendance_config SET access_log_oldest_id = 0, access_log_oldest_date = '',
		access_log_history_done = 0 WHERE id = 1`)
	return err
}

// readAccessHistory reads the machine's older history, a few pages a pass,
// going backwards from the oldest entry read so far, and keeps it for
// sending like new entries. The forward read (access_log_last_id) is never
// touched, so new entries keep arriving at once while the history fills in.
func (a *App) readAccessHistory(ctx context.Context, panel *akuvoxPanel, cfg accessLogConfig, now time.Time, result *accessLogResult) error {
	oldestID, oldestDate := cfg.oldestID, cfg.oldestDate
	if oldestID == 0 {
		var err error
		oldestID, oldestDate, err = a.accessHistoryStart(ctx, cfg, now)
		if err != nil {
			return err
		}
	}
	older, done, err := readOlderAccessEntries(ctx, panel, oldestID, oldestDate)
	if err != nil {
		return err
	}
	tx, err := a.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := insertAccessEntries(ctx, tx, older); err != nil {
		return err
	}
	for _, e := range older {
		if e.ID < oldestID {
			oldestID, oldestDate = e.ID, e.Date
		}
	}
	doneFlag := 0
	if done {
		doneFlag = 1
	}
	if _, err := tx.ExecContext(ctx, `UPDATE attendance_config SET access_log_oldest_id = ?, access_log_oldest_date = ?,
		access_log_history_done = ? WHERE id = 1`, oldestID, oldestDate, doneFlag); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	result.HistoryRead = len(older)
	if done {
		log.Printf("attendance access log: the machine's whole history is read, back to %s", oldestDate)
	}
	return nil
}

// accessHistoryStart is where the history read begins: below the oldest
// entry the till still holds, or below the newest one read, or (nothing read
// yet) below everything.
func (a *App) accessHistoryStart(ctx context.Context, cfg accessLogConfig, now time.Time) (int64, string, error) {
	var id sql.NullInt64
	var happened sql.NullString
	err := a.conn.QueryRowContext(ctx, `SELECT device_entry_id, happened_at FROM attendance_access_log_outbox
		ORDER BY device_entry_id LIMIT 1`).Scan(&id, &happened)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, "", err
	}
	if id.Valid && len(happened.String) >= 10 {
		return id.Int64, happened.String[:10], nil
	}
	if cfg.lastID > 0 && cfg.lastDate != "" {
		return cfg.lastID + 1, cfg.lastDate, nil
	}
	return math.MaxInt64, now.Format("2006-01-02"), nil
}

// readOlderAccessEntries pages through the entries up to oldestDate, newest
// first, keeping those older than oldestID, for at most
// accessLogHistoryPages pages. done is true when it reached the end of the
// machine's log.
func readOlderAccessEntries(ctx context.Context, panel *akuvoxPanel, oldestID int64, oldestDate string) ([]akuvoxAccessEntry, bool, error) {
	var out []akuvoxAccessEntry
	for page := 1; page <= accessLogHistoryPages; page++ {
		got, err := panel.listAccessLog(ctx, accessLogHistoryStart, oldestDate, page)
		if err != nil {
			return nil, false, err
		}
		for _, e := range got.Entries {
			if e.ID < oldestID {
				out = append(out, e)
			}
		}
		if len(got.Entries) == 0 || page*akuvoxAccessLogPageSize >= got.Sum {
			return out, true, nil
		}
	}
	return out, false, nil
}

// readNewAccessEntries pages through the log, newest first, until it meets
// an entry already read. A log whose newest id is below the last one read
// was wiped on the machine (wiped): it is read again from the start.
func readNewAccessEntries(ctx context.Context, panel *akuvoxPanel, cfg accessLogConfig, now time.Time) (entries []akuvoxAccessEntry, wiped bool, err error) {
	today := now.Format("2006-01-02")
	earliest := now.AddDate(0, 0, -accessLogMaxDays).Format("2006-01-02")
	start := cfg.lastDate
	if cfg.lastID == 0 || start == "" {
		start = now.AddDate(0, 0, -(accessLogFirstDays - 1)).Format("2006-01-02")
	}
	if start < earliest {
		start = earliest
	}
	lastID := cfg.lastID
	var out []akuvoxAccessEntry
	for page := 1; page <= accessLogMaxPages; page++ {
		got, err := panel.listAccessLog(ctx, start, today, page)
		if err != nil {
			return nil, false, err
		}
		if page == 1 && len(got.Entries) > 0 && lastID > 0 && got.Entries[0].ID < lastID {
			log.Printf("attendance access log: newest entry %d is below the last one read (%d); the machine's log was reset, reading it again", got.Entries[0].ID, lastID)
			lastID = 0
			wiped = true
		}
		done := len(got.Entries) == 0
		for _, e := range got.Entries {
			if e.ID <= lastID {
				done = true
				break
			}
			out = append(out, e)
		}
		if done || page*akuvoxAccessLogPageSize >= got.Sum {
			return out, wiped, nil
		}
	}
	log.Printf("attendance access log: stopped after %d pages; older entries were skipped", accessLogMaxPages)
	return out, wiped, nil
}

// saveAccessEntries keeps new entries for sending and moves the last read
// entry forward, in one transaction.
func (a *App) saveAccessEntries(ctx context.Context, entries []akuvoxAccessEntry) error {
	if len(entries) == 0 {
		return nil
	}
	tx, err := a.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := insertAccessEntries(ctx, tx, entries); err != nil {
		return err
	}
	newest := entries[0]
	for _, e := range entries {
		if e.ID > newest.ID {
			newest = e
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE attendance_config SET access_log_last_id = ?, access_log_last_date = ? WHERE id = 1`,
		newest.ID, newest.Date); err != nil {
		return err
	}
	return tx.Commit()
}

// insertAccessEntries keeps entries for sending; one already kept is left.
func insertAccessEntries(ctx context.Context, tx *sql.Tx, entries []akuvoxAccessEntry) error {
	for _, e := range entries {
		state := ""
		if e.Picture == "" {
			state = "none"
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO attendance_access_log_outbox
			(device_entry_id, device_user_id, name, method, door, status, happened_at, picture_name, picture_state)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			e.ID, accessUserID(e.UserID), e.Name, e.Type, e.Relay, e.Status, e.Date+" "+e.Time, e.Picture, state); err != nil {
			return err
		}
	}
	return nil
}

// accessUserID is "" for an entry of nobody known (the machine writes "-").
func accessUserID(id string) string {
	if id == "-" {
		return ""
	}
	return id
}

func (a *App) fetchAccessPictures(ctx context.Context, panel *akuvoxPanel, now time.Time, result *accessLogResult) error {
	oldBefore := now.In(time.Local).Add(-accessLogOldPictureAge).Format(accessLogTimeLayout)
	rows, err := a.conn.QueryContext(ctx, `SELECT device_entry_id, picture_name, picture_tries, happened_at < ? FROM attendance_access_log_outbox
		WHERE picture_state = '' ORDER BY device_entry_id DESC LIMIT ?`, oldBefore, accessLogPicturesPerPass)
	if err != nil {
		return err
	}
	type want struct {
		id    int64
		name  string
		tries int
		old   bool
	}
	var wants []want
	for rows.Next() {
		var w want
		if err := rows.Scan(&w.id, &w.name, &w.tries, &w.old); err != nil {
			rows.Close()
			return err
		}
		wants = append(wants, w)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, w := range wants {
		data, err := panel.fetchAccessPicture(ctx, w.name)
		switch {
		case err == nil:
			result.PicturesFetched++
			if _, err := a.conn.ExecContext(ctx, `UPDATE attendance_access_log_outbox SET picture = ?, picture_state = 'fetched', last_error = ''
				WHERE device_entry_id = ?`, data, w.id); err != nil {
				return err
			}
		case errors.Is(err, errAccessPictureMissing):
			result.PicturesMissing++
			state := ""
			// A new entry's picture may not be written yet; an old one's is gone.
			if w.old || w.tries+1 >= accessLogPictureMissingTries {
				state = "missing"
				log.Printf("attendance access log: picture %s of entry %d is not at /Image/DoorPicture/ (with or without the panel session); giving up on it", w.name, w.id)
			}
			if err := a.notePictureTry(ctx, w.id, state, err); err != nil {
				return err
			}
		default:
			state := ""
			if w.tries+1 >= accessLogPictureFailTries {
				state = "failed"
			}
			if err := a.notePictureTry(ctx, w.id, state, err); err != nil {
				return err
			}
			// The machine stopped answering: leave the rest for the next pass.
			return fmt.Errorf("fetch access picture %s: %w", w.name, err)
		}
	}
	return nil
}

func (a *App) notePictureTry(ctx context.Context, id int64, state string, failure error) error {
	_, err := a.conn.ExecContext(ctx, `UPDATE attendance_access_log_outbox SET picture_tries = picture_tries + 1,
		picture_state = ?, last_error = ? WHERE device_entry_id = ?`, state, failure.Error(), id)
	return err
}

// accessLogEntryPayload is one entry as kashi's POST /branch/access_log takes it.
type accessLogEntryPayload struct {
	DeviceEntryID int64  `json:"device_entry_id"`
	DeviceUserID  string `json:"device_user_id"`
	Name          string `json:"name"`
	Method        int    `json:"method"`
	Door          string `json:"door"`
	Status        int    `json:"status"`
	HappenedAt    string `json:"happened_at"`
	Day           string `json:"day"`
	HasPicture    bool   `json:"has_picture"`
}

func (a *App) sendAccessLog(ctx context.Context, client *centralClient, result *accessLogResult) error {
	now := a.attendanceStaffNow().UTC().Format(time.RFC3339)
	for {
		batch, err := a.unsentAccessEntries(ctx)
		if err != nil || len(batch) == 0 {
			if err != nil {
				return err
			}
			break
		}
		raw, err := json.Marshal(map[string]any{"entries": batch})
		if err != nil {
			return err
		}
		if err := client.sendJSON(ctx, http.MethodPost, "/branch/access_log", raw); err != nil {
			return fmt.Errorf("send the access log to kashi: %w", err)
		}
		for _, e := range batch {
			if _, err := a.conn.ExecContext(ctx, `UPDATE attendance_access_log_outbox SET sent_at = ? WHERE device_entry_id = ?`, now, e.DeviceEntryID); err != nil {
				return err
			}
		}
		result.Sent += len(batch)
	}
	return a.sendAccessPictures(ctx, client, now, result)
}

func (a *App) unsentAccessEntries(ctx context.Context) ([]accessLogEntryPayload, error) {
	rows, err := a.conn.QueryContext(ctx, `SELECT device_entry_id, device_user_id, name, method, door, status, happened_at, picture_state
		FROM attendance_access_log_outbox WHERE sent_at = '' ORDER BY device_entry_id LIMIT ?`, accessLogSendBatch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []accessLogEntryPayload
	for rows.Next() {
		var e accessLogEntryPayload
		var happened, pictureState string
		if err := rows.Scan(&e.DeviceEntryID, &e.DeviceUserID, &e.Name, &e.Method, &e.Door, &e.Status, &happened, &pictureState); err != nil {
			return nil, err
		}
		at, err := time.ParseInLocation(accessLogTimeLayout, happened, time.Local)
		if err != nil {
			// The machine's own text is kept for the day; the time is a guess.
			at = time.Time{}
		}
		if len(happened) >= 10 {
			e.Day = happened[:10]
		}
		if !at.IsZero() {
			e.HappenedAt = at.Format(time.RFC3339)
		}
		e.HasPicture = pictureState == "" || pictureState == "fetched"
		out = append(out, e)
	}
	return out, rows.Err()
}

func (a *App) sendAccessPictures(ctx context.Context, client *centralClient, now string, result *accessLogResult) error {
	for {
		var id int64
		var data []byte
		err := a.conn.QueryRowContext(ctx, `SELECT device_entry_id, picture FROM attendance_access_log_outbox
			WHERE picture_state = 'fetched' AND picture_sent_at = '' AND sent_at <> '' ORDER BY device_entry_id LIMIT 1`).Scan(&id, &data)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		err = client.putAccessPicture(ctx, id, data)
		if err != nil && !isPermanentSyncError(err) {
			return fmt.Errorf("send access picture %d to kashi: %w", id, err)
		}
		if err != nil {
			var pe *permanentError
			if errors.As(err, &pe) && pe.status == http.StatusNotFound {
				// An older kashi without the access log: keep it for later.
				return fmt.Errorf("send access picture %d to kashi: %w", id, err)
			}
			log.Printf("attendance access log: kashi refused picture %d: %v", id, err)
			if _, err := a.conn.ExecContext(ctx, `UPDATE attendance_access_log_outbox SET picture = NULL, picture_state = 'failed', last_error = ?
				WHERE device_entry_id = ?`, err.Error(), id); err != nil {
				return err
			}
			continue
		}
		result.PicturesSent++
		if _, err := a.conn.ExecContext(ctx, `UPDATE attendance_access_log_outbox SET picture = NULL, picture_sent_at = ?
			WHERE device_entry_id = ?`, now, id); err != nil {
			return err
		}
	}
}

func (a *App) pruneAccessLog(ctx context.Context) error {
	cutoff := a.attendanceStaffNow().Add(-accessLogKeepSent).UTC().Format(time.RFC3339)
	_, err := a.conn.ExecContext(ctx, `DELETE FROM attendance_access_log_outbox
		WHERE sent_at <> '' AND sent_at < ?
		  AND (picture_sent_at <> '' OR picture_state IN ('none', 'missing', 'failed'))`, cutoff)
	return err
}

// putAccessPicture sends one entry's snapshot as the multipart field "picture".
func (c *centralClient) putAccessPicture(ctx context.Context, deviceEntryID int64, data []byte) error {
	if !c.enabled() {
		return errCentralSyncDisabled
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="picture"; filename="snapshot.jpg"`)
	header.Set("Content-Type", http.DetectContentType(data))
	part, err := mw.CreatePart(header)
	if err != nil {
		return err
	}
	if _, err := part.Write(data); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}
	path := "/branch/access_log/" + strconv.FormatInt(deviceEntryID, 10) + "/picture"
	req, err := c.newRequest(ctx, http.MethodPut, path, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return responseError(http.MethodPut, path, resp)
	}
	return nil
}

// accessLogStatusReport is the access log's state as the till reports it to
// kashi in its settings report, so the Access log page can say why nothing
// arrives. It never carries the password.
type accessLogStatusReport struct {
	Enabled          bool   `json:"enabled"`
	PanelPasswordSet bool   `json:"panel_password_set"`
	LastEntryID      int64  `json:"last_entry_id"`
	Waiting          int64  `json:"waiting"`
	PicturesWaiting  int64  `json:"pictures_waiting"`
	ReadError        string `json:"read_error"`
	SendError        string `json:"send_error"`
	LastReadAt       string `json:"last_read_at"` // RFC3339, "" before the first good read
	// The history read: done when the machine has nothing older, and the
	// oldest day read so far ("" before it starts).
	HistoryDone      bool   `json:"history_done"`
	HistoryOldestDay string `json:"history_oldest_day"`
}

// A network error quotes the URL, which can hold the panel session token.
var accessLogSessionParam = regexp.MustCompile(`session=[^&\s"']*`)

func scrubAccessLogError(text string) string {
	return accessLogSessionParam.ReplaceAllString(text, "session=hidden")
}

// accessLogStatusForReport is nil when there is no attendance config yet.
func (a *App) accessLogStatusForReport(ctx context.Context) *accessLogStatusReport {
	if a.conn == nil {
		return nil
	}
	cfg, err := a.accessLogConfig(ctx)
	if err != nil {
		return nil
	}
	out := &accessLogStatusReport{
		Enabled:          cfg.enabled && cfg.ip != "",
		PanelPasswordSet: cfg.panelPassword != "",
		LastEntryID:      cfg.lastID,
		HistoryDone:      cfg.historyDone,
		HistoryOldestDay: cfg.oldestDate,
	}
	_ = a.conn.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(sent_at = ''), 0),
		COALESCE(SUM(picture_state = 'fetched' AND picture_sent_at = ''), 0)
		FROM attendance_access_log_outbox`).Scan(&out.Waiting, &out.PicturesWaiting)
	readErr, sendErr, readAt := a.accessLogGate.report()
	out.ReadError = scrubAccessLogError(readErr)
	out.SendError = scrubAccessLogError(sendErr)
	if !readAt.IsZero() {
		out.LastReadAt = readAt.Format(time.RFC3339)
	}
	return out
}
