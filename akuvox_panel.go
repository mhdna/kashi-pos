package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The attendance machine's web panel. Its user API (/api/user/*) needs no
// login, but the access log and its camera snapshots are only behind the
// panel, which logs in like the machine's own web page does (checked on the
// Centro E16C, firmware 216.30.10.36):
//
//   POST /web {"target":"login","action":"set","data":{"password":<prefix+password>}}
//     answers data.encrypt;
//   POST /web {"target":"login","action":"login","data":{"userName":"admin","password":<encrypt>}}
//     answers data.token, which every later call carries as session=<token>&web=1.
//
// Three wrong passwords lock the panel login for three minutes (retcode -3),
// so a refused login is never retried in the same pass.

const (
	// The machine's web page puts this in front of the password it sends.
	akuvoxPanelPasswordPrefix = "rBd3mQ68jfEGo3K3"
	akuvoxPanelUser           = "admin"
	// Entries the machine returns per access log page.
	akuvoxAccessLogPageSize = 15
	// Snapshots are small JPEGs; anything past this is not one.
	maxAccessPictureBytes = 4 << 20
)

var (
	errAkuvoxPanelLoginRefused = errors.New("the attendance machine refused the panel password")
	errAkuvoxPanelLocked       = errors.New("the attendance machine's panel login is locked for a few minutes after wrong passwords")
	errAccessPictureMissing    = errors.New("the attendance machine has no such picture")
)

type akuvoxPanel struct {
	base  string
	http  *http.Client
	token string
}

func newAkuvoxPanel(ip string) *akuvoxPanel {
	return &akuvoxPanel{
		base: "http://" + strings.TrimRight(strings.TrimSpace(ip), "/"),
		http: &http.Client{Timeout: 20 * time.Second},
	}
}

type akuvoxPanelReply struct {
	Retcode int             `json:"retcode"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func (p *akuvoxPanel) post(ctx context.Context, body map[string]any) (akuvoxPanelReply, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return akuvoxPanelReply{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/web", bytes.NewReader(raw))
	if err != nil {
		return akuvoxPanelReply{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	return p.send(req)
}

func (p *akuvoxPanel) send(req *http.Request) (akuvoxPanelReply, error) {
	resp, err := p.http.Do(req)
	if err != nil {
		return akuvoxPanelReply{}, fmt.Errorf("the attendance machine is unreachable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return akuvoxPanelReply{}, fmt.Errorf("the attendance machine's panel answered HTTP %d", resp.StatusCode)
	}
	var reply akuvoxPanelReply
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		return akuvoxPanelReply{}, fmt.Errorf("the attendance machine's panel answer could not be read: %w", err)
	}
	return reply, nil
}

// login opens a panel session. A wrong password is errAkuvoxPanelLoginRefused
// and a locked login errAkuvoxPanelLocked; neither should be retried soon.
func (p *akuvoxPanel) login(ctx context.Context, password string) error {
	reply, err := p.post(ctx, map[string]any{
		"target": "login", "action": "set", "session": "", "web": "1",
		"data": map[string]any{"password": akuvoxPanelPasswordPrefix + password},
	})
	if err != nil {
		return err
	}
	var set struct {
		Encrypt string `json:"encrypt"`
	}
	_ = json.Unmarshal(reply.Data, &set)
	if reply.Retcode < 0 || set.Encrypt == "" {
		return fmt.Errorf("the attendance machine did not start a panel login (retcode %d %s)", reply.Retcode, reply.Message)
	}
	reply, err = p.post(ctx, map[string]any{
		"target": "login", "action": "login", "session": "", "web": "1",
		"data": map[string]any{"userName": akuvoxPanelUser, "password": set.Encrypt},
	})
	if err != nil {
		return err
	}
	if reply.Retcode == -3 {
		return errAkuvoxPanelLocked
	}
	var login struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(reply.Data, &login)
	if reply.Retcode < 0 || login.Token == "" {
		return errAkuvoxPanelLoginRefused
	}
	p.token = login.Token
	return nil
}

// logout ends the session; a failure only means it times out on its own.
func (p *akuvoxPanel) logout(ctx context.Context) {
	if p.token == "" {
		return
	}
	_, _ = p.post(ctx, map[string]any{"target": "login", "action": "logout", "session": p.token, "web": "1"})
	p.token = ""
}

// akuvoxAccessEntry is one access log row as the panel lists it.
type akuvoxAccessEntry struct {
	ID      int64  `json:"id"`
	UserID  string `json:"userID"`
	Name    string `json:"name"`
	Code    string `json:"code"`
	Relay   string `json:"relay"`
	Type    int    `json:"type"`
	Date    string `json:"date"`
	Time    string `json:"time"`
	Status  int    `json:"status"`
	Picture string `json:"picture"`
}

// UnmarshalJSON takes numbers the machine may send as strings either way.
func (e *akuvoxAccessEntry) UnmarshalJSON(raw []byte) error {
	var v struct {
		ID      json.Number `json:"id"`
		UserID  any         `json:"userID"`
		Name    string      `json:"name"`
		Code    any         `json:"code"`
		Relay   string      `json:"relay"`
		Type    json.Number `json:"type"`
		Date    string      `json:"date"`
		Time    string      `json:"time"`
		Status  json.Number `json:"status"`
		Picture string      `json:"picture"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return err
	}
	id, err := strconv.ParseInt(string(v.ID), 10, 64)
	if err != nil {
		return fmt.Errorf("access log entry id %q: %w", v.ID, err)
	}
	typ, _ := strconv.Atoi(string(v.Type))
	status, _ := strconv.Atoi(string(v.Status))
	*e = akuvoxAccessEntry{
		ID: id, UserID: anyText(v.UserID), Name: v.Name, Code: anyText(v.Code), Relay: v.Relay,
		Type: typ, Date: v.Date, Time: v.Time, Status: status, Picture: v.Picture,
	}
	return nil
}

func anyText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case json.Number:
		return t.String()
	default:
		return fmt.Sprint(t)
	}
}

type akuvoxAccessPage struct {
	Entries []akuvoxAccessEntry
	Sum     int
}

// listAccessLog reads one page (1-based) of the log between two days,
// newest first.
func (p *akuvoxPanel) listAccessLog(ctx context.Context, start, end string, page int) (akuvoxAccessPage, error) {
	q := url.Values{}
	q.Set("page", strconv.Itoa(page))
	q.Set("search", "")
	q.Set("logstatus", "3")
	q.Set("starttime", start)
	q.Set("endtime", end)
	q.Set("session", p.token)
	q.Set("web", "1")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/web/accesslog/get?"+q.Encode(), nil)
	if err != nil {
		return akuvoxAccessPage{}, err
	}
	reply, err := p.send(req)
	if err != nil {
		return akuvoxAccessPage{}, err
	}
	if reply.Retcode < 0 {
		return akuvoxAccessPage{}, fmt.Errorf("the attendance machine refused to list its access log (retcode %d %s)", reply.Retcode, reply.Message)
	}
	// The machine at Centro names the list "accesslogList"; older firmware
	// called it "item". Both are read.
	var data struct {
		Sum  json.Number         `json:"sum"`
		List []akuvoxAccessEntry `json:"accesslogList"`
		Item []akuvoxAccessEntry `json:"item"`
	}
	if len(reply.Data) > 0 {
		if err := json.Unmarshal(reply.Data, &data); err != nil {
			return akuvoxAccessPage{}, fmt.Errorf("the attendance machine's access log could not be read: %w", err)
		}
	}
	sum, _ := strconv.Atoi(string(data.Sum))
	entries := data.List
	if len(entries) == 0 {
		entries = data.Item
	}
	return akuvoxAccessPage{Entries: entries, Sum: sum}, nil
}

// fetchAccessPicture downloads a snapshot. The panel's own page loads it from
// ../Image/DoorPicture/<name>; it is tried without the session first, then
// with it. errAccessPictureMissing means the machine answered but has no
// picture there.
func (p *akuvoxPanel) fetchAccessPicture(ctx context.Context, name string) ([]byte, error) {
	if name == "" || strings.ContainsAny(name, "/\\?#") || strings.Contains(name, "..") {
		return nil, errAccessPictureMissing
	}
	path := p.base + "/Image/DoorPicture/" + url.PathEscape(name)
	var lastErr error
	for _, suffix := range []string{"", "?session=" + url.QueryEscape(p.token) + "&web=1"} {
		data, err := p.getPicture(ctx, path+suffix)
		if err == nil {
			return data, nil
		}
		lastErr = err
		if !errors.Is(err, errAccessPictureMissing) {
			return nil, err
		}
	}
	return nil, lastErr
}

func (p *akuvoxPanel) getPicture(ctx context.Context, link string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the attendance machine is unreachable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
		return nil, errAccessPictureMissing
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("the attendance machine answered HTTP %d for a picture", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAccessPictureBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxAccessPictureBytes {
		return nil, errors.New("the attendance machine sent a picture that is too large")
	}
	// A web server that can't find a file often answers its own HTML page.
	if ct := http.DetectContentType(data); ct != "image/jpeg" && ct != "image/png" {
		return nil, errAccessPictureMissing
	}
	return data, nil
}
