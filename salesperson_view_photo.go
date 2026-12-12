package main

import (
	"fmt"
	"net/url"
)

// Staff viewing pictures: the avatar the Attendance page shows (in black and
// white) instead of initials, picked in kashi's Staff dialog. Unlike the face
// photo (attendance_staff.go) it never goes to the attendance machine. The
// sha is in the path, so a new picture is a new cache entry and the old one
// is never shown again; the photo cache keeps it on disk for offline days.

func viewPhotoPath(remoteID int64, sha string) string {
	return fmt.Sprintf("/branch/salesperson_view_photos/%d?v=%s", remoteID, url.QueryEscape(sha))
}

// GetSalespersonViewPhoto returns a salesperson's viewing picture as a data:
// URL, "" when they have none, aren't linked to kashi, or it can't be had.
func (a *App) GetSalespersonViewPhoto(id int64) (string, error) {
	if a.store == nil {
		return "", nil
	}
	s, err := a.store.GetSalespersonByID(a.ctx, id)
	if err != nil || !s.RemoteID.Valid || s.ViewPhotoSha == "" {
		return "", nil
	}
	client := a.photoClient()
	if client == nil {
		return "", nil
	}
	p, ok := a.cachedPhoto(client, viewPhotoPath(s.RemoteID.Int64, s.ViewPhotoSha), fmt.Sprintf("salesperson:%d", id))
	return photoDataURL(p, ok), nil
}
