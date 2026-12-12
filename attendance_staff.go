package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Staff on the attendance machine. kashi is where people are added and
// edited (name, attendance ID, face photo); this till, which shares a network
// with the Akuvox machine, writes them to it through the machine's HTTP API,
// so nobody has to use the machine's own admin panel.
//
// What was last written is kept per person in attendance_machine_staff, so
// the machine is only touched when the name, ID or photo changed. The photo
// is handed over by link: the machine downloads it from this till's
// attendance listener (/attendance/face/<token>, the same port the machine
// already reports punches to), which serves it only to the machine and only
// for a few minutes.
//
// The till only adds and edits. It never deletes someone from the machine or
// wipes a face: a person made inactive in kashi keeps their place on it.

const (
	// A failed write of the same thing is tried again after this pause.
	attendanceStaffRetryAfter = 15 * time.Minute
	// How often the till looks for staff to write when nothing kicks it.
	attendanceStaffInterval = 2 * time.Minute
	attendanceFaceTTL       = 5 * time.Minute
	// The machine's own form allows names up to 63 characters.
	attendanceNameMaxRunes = 63
	// What the machine's own Add User form sends for a plain user: relay 1
	// at all times (schedule 1001), no PIN, no card.
	akuvoxDefaultSchedule = "1001-1"
)

var errAttendanceFaceRefused = errors.New("the attendance machine could not use the photo (it needs one clear face)")

// akuvoxUser is one user as the machine's /api/user/get lists it. ID is the
// machine's own row id; UserID is the attendance ID punches carry.
type akuvoxUser struct {
	ID      string `json:"ID"`
	UserID  string `json:"UserID"`
	Name    string `json:"Name"`
	FaceURL string `json:"FaceUrl"`
}

type akuvoxClient struct {
	base, username, password string
	http                     *http.Client
}

func newAkuvoxClient(ip, username, password string) *akuvoxClient {
	return &akuvoxClient{
		base:     "http://" + strings.TrimRight(strings.TrimSpace(ip), "/"),
		username: username,
		password: password,
		http:     &http.Client{Timeout: 20 * time.Second},
	}
}

type akuvoxReply struct {
	Retcode int    `json:"retcode"`
	Message string `json:"message"`
	Data    struct {
		Items []akuvoxUser `json:"item"`
	} `json:"data"`
}

func (c *akuvoxClient) do(ctx context.Context, method, path string, body any) (akuvoxReply, error) {
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return akuvoxReply{}, err
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return akuvoxReply{}, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.username != "" {
		req.SetBasicAuth(c.username, c.password)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return akuvoxReply{}, fmt.Errorf("the attendance machine is unreachable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return akuvoxReply{}, fmt.Errorf("the attendance machine answered HTTP %d", resp.StatusCode)
	}
	var reply akuvoxReply
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		return akuvoxReply{}, fmt.Errorf("the attendance machine's answer could not be read: %w", err)
	}
	return reply, nil
}

func (c *akuvoxClient) listUsers(ctx context.Context) ([]akuvoxUser, error) {
	reply, err := c.do(ctx, http.MethodGet, "/api/user/get", nil)
	if err != nil {
		return nil, err
	}
	if reply.Retcode < 0 {
		return nil, fmt.Errorf("the attendance machine refused to list users: %s", reply.Message)
	}
	return reply.Data.Items, nil
}

func akuvoxUserCall(action string, item map[string]string) map[string]any {
	return map[string]any{"target": "user", "action": action, "data": map[string]any{"item": []map[string]string{item}}}
}

// addUser creates a user. The machine answers 0 or 1 for a user it saved.
func (c *akuvoxClient) addUser(ctx context.Context, userID, name string) error {
	reply, err := c.do(ctx, http.MethodPost, "/api/user/add", akuvoxUserCall("add", map[string]string{
		"Name": name, "UserID": userID, "WebRelay": "0", "ScheduleRelay": akuvoxDefaultSchedule,
		"LiftFloorNum": "0", "PrivatePIN": "", "CardCode": "", "Type": "0",
	}))
	if err != nil {
		return err
	}
	if reply.Retcode < 0 {
		return fmt.Errorf("the attendance machine refused to add %s: %s", name, reply.Message)
	}
	return nil
}

// setUser edits the user with the machine's row id. With a face URL the
// machine downloads the photo; -2 ("Only face failed") means everything but
// the face was saved.
func (c *akuvoxClient) setUser(ctx context.Context, rowID, userID, name, faceURL string) error {
	item := map[string]string{"ID": rowID, "UserID": userID, "Name": name}
	if faceURL != "" {
		item["FaceUrl"] = faceURL
	}
	reply, err := c.do(ctx, http.MethodPost, "/api/user/set", akuvoxUserCall("set", item))
	if err != nil {
		return err
	}
	if reply.Retcode == -2 && faceURL != "" {
		return errAttendanceFaceRefused
	}
	if reply.Retcode < 0 {
		return fmt.Errorf("the attendance machine refused to save %s: %s", name, reply.Message)
	}
	return nil
}

// validAttendanceUserID is what the machine accepts as a user ID: 1 to 11
// digits.
func validAttendanceUserID(id string) bool {
	if id == "" || len(id) > 11 {
		return false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func attendanceMachineName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if utf8.RuneCountInString(name) <= attendanceNameMaxRunes {
		return name
	}
	return string([]rune(name)[:attendanceNameMaxRunes])
}

// staffWant is what should be on the machine for one person.
type staffWant struct {
	salespersonID int64
	remoteID      sql.NullInt64
	userID, name  string
	photoSha      string
}

func (w staffWant) key() string { return w.userID + "|" + w.name + "|" + w.photoSha }

// photoShaOf reads the photo part back out of a stored key.
func photoShaOf(key string) string {
	if i := strings.LastIndex(key, "|"); i >= 0 {
		return key[i+1:]
	}
	return ""
}

type staffState struct {
	pushed, deviceUserID, tried, err, triedAt string
}

// attendanceFaces holds the photos the machine is about to download, by
// one-time token.
type attendanceFaces struct {
	mu    sync.Mutex
	items map[string]attendanceFace
}

type attendanceFace struct {
	data        []byte
	contentType string
	expires     time.Time
}

func (f *attendanceFaces) put(data []byte, contentType string, now time.Time) string {
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	token := hex.EncodeToString(raw[:])
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.items == nil {
		f.items = map[string]attendanceFace{}
	}
	for k, v := range f.items {
		if now.After(v.expires) {
			delete(f.items, k)
		}
	}
	f.items[token] = attendanceFace{data: data, contentType: contentType, expires: now.Add(attendanceFaceTTL)}
	return token
}

func (f *attendanceFaces) get(token string, now time.Time) (attendanceFace, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	face, ok := f.items[token]
	if !ok || now.After(face.expires) {
		return attendanceFace{}, false
	}
	return face, true
}

func (f *attendanceFaces) drop(token string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.items, token)
}

// handleAttendanceFace serves a photo the machine was told to download, and
// only to the machine.
func (a *App) handleAttendanceFace(w http.ResponseWriter, r *http.Request) {
	ip, _, _, enabled, _, err := a.attendanceConfig()
	if err != nil || !enabled || !sameHost(r.RemoteAddr, ip) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	token := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/attendance/face/"), ".jpg")
	face, ok := a.attendanceFaces.get(token, a.attendanceStaffNow())
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", face.contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(face.data)))
	_, _ = w.Write(face.data)
}

// attendanceFaceBase is where the machine can reach this till's attendance
// listener: the till's own address on the machine's network.
func (a *App) attendanceFaceBase(deviceIP string) (string, error) {
	if a.attendanceFaceBaseOverride != "" {
		return a.attendanceFaceBaseOverride, nil
	}
	conn, err := net.Dial("udp", attendanceDialAddr(deviceIP))
	if err != nil {
		return "", fmt.Errorf("find this till's address: %w", err)
	}
	defer conn.Close()
	local := conn.LocalAddr().(*net.UDPAddr).IP.String()
	_, port, err := net.SplitHostPort(a.attendancePushListenAddr())
	if err != nil {
		return "", err
	}
	return "http://" + net.JoinHostPort(local, port), nil
}

func (a *App) kickAttendanceStaff() {
	if a.attendanceStaffKick == nil {
		return
	}
	select {
	case a.attendanceStaffKick <- struct{}{}:
	default:
	}
}

// startAttendanceStaffSync runs syncAttendanceStaff on start, after each
// salespersons pull that changed something, and every few minutes.
func (a *App) startAttendanceStaffSync() {
	if a.store == nil || a.conn == nil {
		return
	}
	a.attendanceStaffKick = make(chan struct{}, 1)
	stop := make(chan struct{})
	a.attendanceStaffStop = stop
	a.backgroundWG.Add(1)
	go func() {
		defer a.backgroundWG.Done()
		select {
		case <-a.ready:
		case <-stop:
			return
		}
		ticker := time.NewTicker(attendanceStaffInterval)
		defer ticker.Stop()
		for {
			if _, err := a.syncAttendanceStaff(a.ctx); err != nil {
				log.Printf("attendance staff: %v", err)
			}
			select {
			case <-stop:
				return
			case <-ticker.C:
			case <-a.attendanceStaffKick:
			}
		}
	}()
}

func (a *App) stopAttendanceStaffSync() {
	if a.attendanceStaffStop != nil {
		close(a.attendanceStaffStop)
		a.attendanceStaffStop = nil
	}
}

// attendanceStaffResult counts one pass, for logs and tests.
type attendanceStaffResult struct {
	Written, Adopted, Failed int
}

// syncAttendanceStaff writes every active person with an attendance ID whose
// name, ID or photo changed since the till last wrote them.
func (a *App) syncAttendanceStaff(ctx context.Context) (attendanceStaffResult, error) {
	a.attendanceStaffMu.Lock()
	defer a.attendanceStaffMu.Unlock()
	var result attendanceStaffResult
	ip, username, password, enabled, _, err := a.attendanceConfig()
	if err != nil || !enabled || ip == "" {
		return result, err
	}
	now := a.attendanceStaffNow()
	// The machine's users are read every pass, so kashi can offer to add
	// people enrolled at the machine itself (machine_users in the report).
	device := newAkuvoxClient(ip, username, password)
	users, err := device.listUsers(ctx)
	if err != nil {
		return result, err
	}
	a.machineUsers.set(users, now)
	pending, states, err := a.pendingAttendanceStaff(ctx, now)
	if err != nil || len(pending) == 0 {
		return result, err
	}
	for _, want := range pending {
		state := states[want.salespersonID]
		adopted, err := a.writeAttendanceStaff(ctx, device, ip, &users, want, state, now)
		switch {
		case err != nil:
			result.Failed++
			log.Printf("attendance staff: %s (ID %s): %v", want.name, want.userID, err)
			if saveErr := a.saveAttendanceStaffFailure(ctx, want, err, now); saveErr != nil {
				return result, saveErr
			}
		case adopted:
			result.Adopted++
		default:
			result.Written++
		}
	}
	return result, nil
}

func (a *App) attendanceStaffNow() time.Time {
	if a.attendanceStaffClock != nil {
		return a.attendanceStaffClock()
	}
	return time.Now()
}

func (a *App) pendingAttendanceStaff(ctx context.Context, now time.Time) ([]staffWant, map[int64]staffState, error) {
	rows, err := a.conn.QueryContext(ctx, `SELECT s.id, s.remote_id, s.attendance_user_id, s.full_name, s.photo_sha,
		COALESCE(m.pushed, ''), COALESCE(m.device_user_id, ''), COALESCE(m.tried, ''), COALESCE(m.error, ''), COALESCE(m.tried_at, '')
		FROM salespersons s LEFT JOIN attendance_machine_staff m ON m.salesperson_id = s.id
		WHERE s.is_active = 1 AND trim(s.attendance_user_id) <> ''
		ORDER BY s.id`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var pending []staffWant
	states := map[int64]staffState{}
	for rows.Next() {
		var w staffWant
		var st staffState
		if err := rows.Scan(&w.salespersonID, &w.remoteID, &w.userID, &w.name, &w.photoSha, &st.pushed, &st.deviceUserID, &st.tried, &st.err, &st.triedAt); err != nil {
			return nil, nil, err
		}
		w.userID = strings.TrimSpace(w.userID)
		w.name = attendanceMachineName(w.name)
		if w.key() == st.pushed {
			continue
		}
		if st.err != "" && st.tried == w.key() {
			if at, err := time.Parse(time.RFC3339, st.triedAt); err == nil && now.Sub(at) < attendanceStaffRetryAfter {
				continue
			}
		}
		pending = append(pending, w)
		states[w.salespersonID] = st
	}
	return pending, states, rows.Err()
}

func findAkuvoxUser(users []akuvoxUser, userID string) *akuvoxUser {
	if userID == "" {
		return nil
	}
	for i := range users {
		if strings.TrimSpace(users[i].UserID) == userID {
			return &users[i]
		}
	}
	return nil
}

// writeAttendanceStaff puts one person on the machine. adopted is true when
// they were already there under that ID and there was nothing to change yet
// (the first pass after this feature arrives leaves existing users as they
// are, rather than renaming all of them to kashi's spelling).
func (a *App) writeAttendanceStaff(ctx context.Context, device *akuvoxClient, deviceIP string, users *[]akuvoxUser, want staffWant, state staffState, now time.Time) (adopted bool, err error) {
	if !validAttendanceUserID(want.userID) {
		return false, fmt.Errorf("the attendance ID %q is not a number of 1 to 11 digits", want.userID)
	}
	if want.name == "" {
		return false, errors.New("no name")
	}
	current := findAkuvoxUser(*users, state.deviceUserID)
	if current == nil {
		current = findAkuvoxUser(*users, want.userID)
	}
	if current != nil && current.UserID != want.userID {
		if other := findAkuvoxUser(*users, want.userID); other != nil {
			return false, fmt.Errorf("ID %s is already used on the attendance machine by %s", want.userID, other.Name)
		}
	}

	if state.pushed == "" && current != nil && current.UserID == want.userID && want.photoSha == "" {
		return true, a.saveAttendanceStaffPushed(ctx, want)
	}

	if current == nil {
		if err := device.addUser(ctx, want.userID, want.name); err != nil {
			return false, err
		}
		fresh, err := device.listUsers(ctx)
		if err != nil {
			return false, err
		}
		*users = fresh
		current = findAkuvoxUser(*users, want.userID)
		if current == nil {
			return false, errors.New("the attendance machine did not keep the new user")
		}
	} else if current.UserID != want.userID || current.Name != want.name {
		if err := device.setUser(ctx, current.ID, want.userID, want.name, ""); err != nil {
			return false, err
		}
		current.UserID, current.Name = want.userID, want.name
	}
	// Remember the machine row before the photo: a refused face still leaves
	// the person under their new ID.
	if err := a.saveAttendanceStaffDeviceUserID(ctx, want); err != nil {
		return false, err
	}

	if want.photoSha != "" && (photoShaOf(state.pushed) != want.photoSha || state.pushed == "") {
		if err := a.sendAttendanceFace(ctx, device, deviceIP, current.ID, want, now); err != nil {
			return false, err
		}
	}
	return false, a.saveAttendanceStaffPushed(ctx, want)
}

func (a *App) sendAttendanceFace(ctx context.Context, device *akuvoxClient, deviceIP, rowID string, want staffWant, now time.Time) error {
	if !want.remoteID.Valid {
		return errors.New("this person is not linked to kashi, so there is no photo to fetch")
	}
	client := a.photoClient()
	if client == nil {
		return errors.New("this till is not connected to kashi")
	}
	photo, _, err := client.fetchPhoto(ctx, fmt.Sprintf("/branch/salesperson_photos/%d", want.remoteID.Int64), "")
	if err != nil {
		return fmt.Errorf("fetch the photo from kashi: %w", err)
	}
	if photo.Missing || len(photo.Body) == 0 {
		return errors.New("kashi has no photo for this person")
	}
	// With the panel password the photo is uploaded like the machine's own
	// panel does; the Centro machine never downloads a FaceUrl.
	if cfg, err := a.accessLogConfig(ctx); err == nil && cfg.panelPassword != "" {
		return a.uploadFaceThroughPanel(ctx, deviceIP, cfg.panelPassword, want.userID, photo.Body, photo.ContentType, now)
	}
	base, err := a.attendanceFaceBase(deviceIP)
	if err != nil {
		return err
	}
	token := a.attendanceFaces.put(photo.Body, photo.ContentType, now)
	defer a.attendanceFaces.drop(token)
	return device.setUser(ctx, rowID, want.userID, want.name, base+"/attendance/face/"+token+".jpg")
}

// uploadFaceThroughPanel logs in to the panel (one session at a time with the
// access log, which shares the lock and the wrong-password pause) and uploads
// the face.
func (a *App) uploadFaceThroughPanel(ctx context.Context, deviceIP, password, userID string, photo []byte, contentType string, now time.Time) error {
	a.accessLogMu.Lock()
	defer a.accessLogMu.Unlock()
	if a.accessLogGate.blocked(password, now) {
		return errAkuvoxPanelLoginRefused
	}
	panel := newAkuvoxPanel(deviceIP)
	if err := panel.login(ctx, password); err != nil {
		if errors.Is(err, errAkuvoxPanelLoginRefused) || errors.Is(err, errAkuvoxPanelLocked) {
			a.accessLogGate.block(password, now)
		}
		return err
	}
	defer panel.logout(context.WithoutCancel(ctx))
	return panel.uploadFace(ctx, userID, photo, contentType)
}

func (a *App) saveAttendanceStaffDeviceUserID(ctx context.Context, want staffWant) error {
	_, err := a.conn.ExecContext(ctx, `INSERT INTO attendance_machine_staff (salesperson_id, device_user_id) VALUES (?, ?)
		ON CONFLICT(salesperson_id) DO UPDATE SET device_user_id = excluded.device_user_id`, want.salespersonID, want.userID)
	return err
}

func (a *App) saveAttendanceStaffPushed(ctx context.Context, want staffWant) error {
	_, err := a.conn.ExecContext(ctx, `INSERT INTO attendance_machine_staff (salesperson_id, pushed, device_user_id) VALUES (?, ?, ?)
		ON CONFLICT(salesperson_id) DO UPDATE SET pushed = excluded.pushed, device_user_id = excluded.device_user_id,
		tried = '', error = '', tried_at = ''`, want.salespersonID, want.key(), want.userID)
	return err
}

func (a *App) saveAttendanceStaffFailure(ctx context.Context, want staffWant, failure error, now time.Time) error {
	_, err := a.conn.ExecContext(ctx, `INSERT INTO attendance_machine_staff (salesperson_id, tried, error, tried_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(salesperson_id) DO UPDATE SET tried = excluded.tried, error = excluded.error, tried_at = excluded.tried_at`,
		want.salespersonID, want.key(), failure.Error(), now.UTC().Format(time.RFC3339))
	return err
}

// GetAttendanceMachineStaff lists who is waiting to go on the attendance
// machine and why the last try failed, for the Attendance settings.
func (a *App) GetAttendanceMachineStaff() ([]map[string]any, error) {
	if a.conn == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	rows, err := a.conn.QueryContext(a.ctx, `SELECT s.full_name, s.attendance_user_id, s.photo_sha <> '', COALESCE(m.pushed, ''), COALESCE(m.error, ''), COALESCE(m.tried_at, '')
		FROM salespersons s LEFT JOIN attendance_machine_staff m ON m.salesperson_id = s.id
		WHERE s.is_active = 1 AND trim(s.attendance_user_id) <> ''
		ORDER BY s.full_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var name, userID, pushed, failure, triedAt string
		var hasPhoto bool
		if err := rows.Scan(&name, &userID, &hasPhoto, &pushed, &failure, &triedAt); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"name": name, "attendanceUserId": userID, "hasPhoto": hasPhoto, "onMachine": pushed != "", "error": failure, "triedAt": triedAt})
	}
	return out, rows.Err()
}

// attendanceStaffReport is one person in the till's settings report, so
// kashi's Staff list can say who is on the attendance machine and why a
// write failed (the till keeps no log file a manager can read).
type attendanceStaffReport struct {
	AttendanceUserID string `json:"attendance_user_id"`
	Name             string `json:"name"`
	HasPhoto         bool   `json:"has_photo"`
	OnMachine        bool   `json:"on_machine"` // written at least once
	UpToDate         bool   `json:"up_to_date"` // the machine has the current name, ID and photo
	Error            string `json:"error"`      // the last failed write of what kashi has now
	TriedAt          string `json:"tried_at"`   // RFC3339, when that write failed
}

// attendanceStaffForReport is nil when the machine isn't set up on this till.
func (a *App) attendanceStaffForReport(ctx context.Context) []attendanceStaffReport {
	if a.conn == nil {
		return nil
	}
	ip, _, _, enabled, _, err := a.attendanceConfig()
	if err != nil || !enabled || ip == "" {
		return nil
	}
	rows, err := a.conn.QueryContext(ctx, `SELECT s.attendance_user_id, s.full_name, s.photo_sha,
		COALESCE(m.pushed, ''), COALESCE(m.tried, ''), COALESCE(m.error, ''), COALESCE(m.tried_at, '')
		FROM salespersons s LEFT JOIN attendance_machine_staff m ON m.salesperson_id = s.id
		WHERE s.is_active = 1 AND trim(s.attendance_user_id) <> ''
		ORDER BY s.id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []attendanceStaffReport{}
	for rows.Next() {
		var w staffWant
		var pushed, tried, failure, triedAt string
		if err := rows.Scan(&w.userID, &w.name, &w.photoSha, &pushed, &tried, &failure, &triedAt); err != nil {
			return nil
		}
		w.userID = strings.TrimSpace(w.userID)
		w.name = attendanceMachineName(w.name)
		r := attendanceStaffReport{AttendanceUserID: w.userID, Name: w.name, HasPhoto: w.photoSha != "",
			OnMachine: pushed != "", UpToDate: pushed == w.key()}
		// An error about an older name, ID or photo no longer applies.
		if !r.UpToDate && tried == w.key() {
			r.Error = scrubAccessLogError(failure)
			r.TriedAt = triedAt
		}
		out = append(out, r)
	}
	if rows.Err() != nil {
		return nil
	}
	return out
}

// machineUsersCache is the machine's user list from the last staff pass.
type machineUsersCache struct {
	mu    sync.Mutex
	users []akuvoxUser
	at    time.Time
}

func (c *machineUsersCache) set(users []akuvoxUser, at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.users = append([]akuvoxUser(nil), users...)
	c.at = at
}

// machineUserReport is one person enrolled on the attendance machine.
type machineUserReport struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
}

// machineUsersForReport lists the machine's users with a usable attendance
// ID, or nil before the first good read.
func (a *App) machineUsersForReport() []machineUserReport {
	a.machineUsers.mu.Lock()
	defer a.machineUsers.mu.Unlock()
	if a.machineUsers.at.IsZero() {
		return nil
	}
	out := []machineUserReport{}
	for _, u := range a.machineUsers.users {
		id := strings.TrimSpace(u.UserID)
		if !validAttendanceUserID(id) {
			continue
		}
		out = append(out, machineUserReport{UserID: id, Name: strings.Join(strings.Fields(u.Name), " ")})
	}
	return out
}
