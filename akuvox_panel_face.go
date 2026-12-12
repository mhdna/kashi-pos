package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
)

// Faces through the web panel. The Centro E16C never downloads a FaceUrl
// handed to /api/user/set (it answers -2 "Only face failed" without
// connecting), so a face goes up the way the panel's own Directory, User,
// Edit, Photo does: the person's row as web/user/get lists it, sent back to
// web/user/edit with faceupload=1 and the photo as the multipart field
// "file". Checked on Centro 2026-12-12 (Rama, faceID 0 -> 42).

// Rows the machine returns per web/user/get page are few (10); this bounds
// the search for one person on a machine with many users.
const akuvoxPanelUserPages = 60

var errAkuvoxPanelFaceNotKept = errors.New("the attendance machine took the photo but kept no face (it needs one clear face)")

// akuvoxPanelUserRow is one row of web/user/get, kept as the machine sent it
// so every field goes back unchanged.
type akuvoxPanelUserRow map[string]any

func (r akuvoxPanelUserRow) text(key string) string { return anyText(r[key]) }

func (r akuvoxPanelUserRow) faceID() int {
	n, _ := strconv.Atoi(r.text("faceID"))
	return n
}

// findUser pages through the panel's user list for one attendance ID.
func (p *akuvoxPanel) findUser(ctx context.Context, userID string) (akuvoxPanelUserRow, error) {
	for page := 1; page <= akuvoxPanelUserPages; page++ {
		q := url.Values{}
		q.Set("page", strconv.Itoa(page))
		q.Set("search", "")
		q.Set("type", "0")
		q.Set("facestatus", "0")
		q.Set("session", p.token)
		q.Set("web", "1")
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/web/user/get?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		reply, err := p.send(req)
		if err != nil {
			return nil, err
		}
		if reply.Retcode < 0 {
			return nil, fmt.Errorf("the attendance machine refused to list its users (retcode %d %s)", reply.Retcode, reply.Message)
		}
		var data struct {
			UserList []akuvoxPanelUserRow `json:"userList"`
		}
		dec := json.NewDecoder(bytes.NewReader(reply.Data))
		dec.UseNumber()
		if len(reply.Data) > 0 {
			if err := dec.Decode(&data); err != nil {
				return nil, fmt.Errorf("the attendance machine's user list could not be read: %w", err)
			}
		}
		if len(data.UserList) == 0 {
			return nil, nil
		}
		for _, row := range data.UserList {
			if strings.TrimSpace(row.text("userID")) == userID {
				return row, nil
			}
		}
	}
	return nil, nil
}

// akuvoxPanelEditFields is what the panel's Edit form sends, in its order,
// mapped from the list row's names.
var akuvoxPanelEditFields = [][2]string{
	{"UserID", "userID"}, {"name", "name"}, {"PrivatePIN", "privatePIN"}, {"RFcard", "card"},
	{"Floor", "Floor"}, {"WebRelay", "webRelay"}, {"id", "id"}, {"faceID", "faceID"},
	{"Phone", "Phone"}, {"Group", "Group"}, {"Priority", "Priority"}, {"DialAccount", "DialAccount"},
	{"relay", "relay"}, {"Schedule", "Schedule"}, {"Schedule_SRelay", "Schedule_SRelay"},
}

// uploadFace sends a photo for an existing user and checks the machine kept a
// face for them.
func (p *akuvoxPanel) uploadFace(ctx context.Context, userID string, photo []byte, contentType string) error {
	row, err := p.findUser(ctx, userID)
	if err != nil {
		return err
	}
	if row == nil {
		return fmt.Errorf("ID %s is not on the attendance machine", userID)
	}
	parts := make([]string, 0, len(akuvoxPanelEditFields)+4)
	for _, f := range akuvoxPanelEditFields {
		parts = append(parts, f[0]+"="+url.QueryEscape(row.text(f[1])))
	}
	parts = append(parts, "FaceStatus=1", "faceupload=1", "session="+url.QueryEscape(p.token), "web=1")

	ext := ".jpg"
	if strings.Contains(contentType, "png") {
		ext = ".png"
	} else {
		contentType = "image/jpeg"
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="file"; filename="face`+ext+`"`)
	header.Set("Content-Type", contentType)
	part, err := mw.CreatePart(header)
	if err != nil {
		return err
	}
	if _, err := part.Write(photo); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/web/user/edit?"+strings.Join(parts, "&"), &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	reply, err := p.send(req)
	if err != nil {
		return err
	}
	if reply.Retcode != 0 {
		return fmt.Errorf("the attendance machine refused the photo (retcode %d %s)", reply.Retcode, reply.Message)
	}
	after, err := p.findUser(ctx, userID)
	if err != nil {
		return err
	}
	if after == nil || after.faceID() <= 0 {
		return errAkuvoxPanelFaceNotKept
	}
	return nil
}
