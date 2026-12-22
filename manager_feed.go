package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// The Manager page: opened with the manager password, it holds the Sales
// card and what was done to this branch in kashi (commands sent, unknown
// items settled, other changes), read live from kashi's /branch/manager_feed.
// Nothing is stored on the till. kashi keeps it to this branch's own entries.

const managerFeedPageSize = 30

// States a page of the feed can come back in. Only a wrong password or a
// list that doesn't exist is an error; a till that can't ask kashi says so
// calmly on the page.
const (
	managerFeedOK           = "ok"
	managerFeedOffline      = "offline"
	managerFeedKashiTooOld  = "kashi_too_old"
	managerFeedNotConnected = "not_connected"
)

// ManagerFeedEntry is one thing done in kashi. The screen words it from Kind
// and Subject (lib/managerFeed.ts).
type ManagerFeedEntry struct {
	ID int64 `json:"id"`
	// kashi's own timestamp text, kept as it came: with ID it is where the
	// next page starts, so it can't lose a digit on the way.
	At string `json:"at"`
	// command | resolved | auto_resolved | waived | added | edited | deleted | settings
	Kind         string `json:"kind"`
	Subject      string `json:"subject"`
	Detail       string `json:"detail"`
	Status       string `json:"status"`
	RegisterCode string `json:"registerCode"`
	UserName     string `json:"userName"`
	UserColor    string `json:"userColor"`
	Repeat       int64  `json:"repeat"`
}

type ManagerFeedPage struct {
	State   string             `json:"state"`
	Entries []ManagerFeedEntry `json:"entries"`
	HasMore bool               `json:"hasMore"`
}

// GetManagerFeed reads one page of one list ("commands", "unknown",
// "other"), starting after the entry (beforeAt, beforeID), or from the
// newest when beforeAt is "". An admin needs no password.
func (a *App) GetManagerFeed(list, beforeAt string, beforeID int64, managerPassword string) (*ManagerFeedPage, error) {
	return a.getManagerFeedAs(a.cashierCaller(), list, beforeAt, beforeID, managerPassword)
}

// getManagerFeedAs is GetManagerFeed for a given caller: the cashier's till
// screen, or the separate screen's own sign-in (live_virtual_call.go).
func (a *App) getManagerFeedAs(c caller, list, beforeAt string, beforeID int64, managerPassword string) (*ManagerFeedPage, error) {
	if a.store == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if err := a.verifyManagerPasswordAs(c, managerPassword); err != nil {
		return nil, err
	}
	switch list {
	case "commands", "unknown", "other":
	default:
		return nil, fmt.Errorf("unknown list %q", list)
	}

	settings, err := a.store.GetSettings(a.ctx)
	if err != nil {
		return nil, fmt.Errorf("load settings: %w", err)
	}
	client := newCentralClient(settings.CentralApiUrl, settings.BranchCode, settings.ApiKey)
	page, found, err := client.GetManagerFeed(a.ctx, list, beforeAt, beforeID)
	switch {
	case errors.Is(err, errCentralSyncDisabled):
		return emptyManagerFeed(managerFeedNotConnected), nil
	case err != nil:
		return emptyManagerFeed(managerFeedOffline), nil
	case !found:
		return emptyManagerFeed(managerFeedKashiTooOld), nil
	}
	return page, nil
}

func emptyManagerFeed(state string) *ManagerFeedPage {
	return &ManagerFeedPage{State: state, Entries: []ManagerFeedEntry{}}
}

// GetManagerFeed asks kashi for a page of this branch's own feed. A kashi
// that predates the endpoint answers 404, reported as found=false.
func (c *centralClient) GetManagerFeed(ctx context.Context, list, beforeAt string, beforeID int64) (page *ManagerFeedPage, found bool, err error) {
	if !c.enabled() {
		return nil, false, errCentralSyncDisabled
	}
	query := url.Values{"list": {list}, "page_size": {strconv.Itoa(managerFeedPageSize)}}
	if beforeAt != "" {
		query.Set("before_at", beforeAt)
		query.Set("before_id", strconv.FormatInt(beforeID, 10))
	}
	const path = "/branch/manager_feed"
	req, err := c.newRequest(ctx, http.MethodGet, path+"?"+query.Encode(), nil)
	if err != nil {
		return nil, false, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false, responseError(http.MethodGet, path, resp)
	}
	var out struct {
		Entries []struct {
			ID           int64  `json:"id"`
			At           string `json:"at"`
			Kind         string `json:"kind"`
			Subject      string `json:"subject"`
			Detail       string `json:"detail"`
			Status       string `json:"status"`
			RegisterCode string `json:"register_code"`
			UserName     string `json:"user_name"`
			UserColor    string `json:"user_color"`
			Repeat       int64  `json:"repeat"`
		} `json:"entries"`
		HasMore bool `json:"has_more"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, false, fmt.Errorf("decode manager feed: %w", err)
	}
	page = emptyManagerFeed(managerFeedOK)
	page.HasMore = out.HasMore
	for _, e := range out.Entries {
		page.Entries = append(page.Entries, ManagerFeedEntry(e))
	}
	return page, true, nil
}
