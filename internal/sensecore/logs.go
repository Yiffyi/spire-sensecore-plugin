package sensecore

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"
)

const (
	workspaceType = "compute.workspace.v1.instance"
	stationType   = "monitor.ts.v1.telemetryStation"
)

type logResource struct {
	ID, RID, Name, Type, Properties string
	Deleted                         bool
}

// The RM workspace ID is the CMS resource ID. The tenant station's RID
// supplies the token path. Require both to belong to the configured scope.
func (c *Client) logResource(ctx context.Context, kind, workspace string) (logResource, error) {
	prefix := c.scope.Path()
	filter := `resource_type="` + kind + `" AND zone="` + c.scope.Zone + `"`
	if kind == workspaceType {
		prefix += "/workspaces/" + workspace
		filter += ` AND rid="` + prefix + `"`
	}
	params := url.Values{"page_size": {"100"}, "filter": {filter}}
	var match logResource
	var pages pagination
	for token := "1"; token != ""; {
		params.Set("page_token", token)
		var page struct {
			Resources []logResource
			pageMetadata
		}
		if err := c.query(ctx, "management.sensecoreapi.cn", "/rmh/v1/resources", params, nil, &page); err != nil {
			return logResource{}, err
		}
		for _, r := range page.Resources {
			if r.Deleted || r.Type != kind {
				continue
			}
			if kind == workspaceType {
				if r.RID != prefix || r.Name != workspace {
					continue
				}
			} else {
				if r.RID != prefix+"/telemetryStations/"+r.Name {
					continue
				}
				var props struct {
					Type string `json:"station_type"`
				}
				if json.Unmarshal([]byte(r.Properties), &props) != nil || props.Type != "TENANT" {
					continue
				}
			}
			if match.ID != "" || !ValidName(r.ID) || !ValidName(r.Name) {
				return logResource{}, errors.New("ambiguous or invalid log resource")
			}
			match = r
		}
		var err error
		token, err = pages.advance(token, page.pageMetadata, len(page.Resources))
		if err != nil {
			return logResource{}, err
		}
	}
	if match.ID == "" {
		return logResource{}, ErrNotFound
	}
	return match, nil
}

type logToken struct {
	Token, Endpoint string
	Expires         time.Time `json:"expire_time"`
}

// CMS binds workload-uid to the App or Job. It selects a specific running
// instance by pod name. The caller rechecks the instance UID after the match.
func (c *Client) logToken(ctx context.Context, target Target, workspaceID, stationRID string) (logToken, error) {
	h := target.Hint
	body := map[string]any{
		"resource_id":   workspaceID,
		"resource_type": "resource_type." + workspaceType,
		"filters": []map[string]string{
			{"key": "pod", "val": h.Instance},
			{"key": "container", "val": h.Container},
			{"key": "lepton.sensetime.com/workload-name", "val": h.Task},
			{"key": "lepton.sensetime.com/workload-uid", "val": target.TaskUID},
			{"key": "lepton.sensetime.com/workload-type", "val": h.Platform},
		},
	}
	var tok logToken
	path := "/monitor/ts/data/v1" + stationRID + "/logLivestream/token"
	if err := c.query(ctx, "monitor.sensecoreapi.cn", path, nil, body, &tok); err != nil {
		return logToken{}, err
	}
	if tok.Token == "" || !tok.Expires.After(time.Now()) {
		return logToken{}, errors.New("missing or expired log token")
	}
	return tok, nil
}

type logEntry struct {
	Type    string
	Content []byte
}

type logPage struct {
	Entries []logEntry
	Last    string `json:"last_entry_id"`
}

// CMS returns base64 content including the line terminator. Never join
// fragments or search for the record inside application output.
func (p logPage) hasRecord(record string) bool {
	line := record + "\n"
	for _, entry := range p.Entries {
		if entry.Type == "LOG" && string(entry.Content) == line {
			return true
		}
	}
	return false
}

func (c *Client) pollLogs(ctx context.Context, token logToken, workspaceID, cursor string) (logPage, error) {
	body := map[string]any{"token": token.Token, "resource_id": workspaceID}
	if cursor == "" {
		body["tail"] = 1000
	} else {
		body["last_entry_id"] = cursor
	}
	var page logPage
	err := c.poll(ctx, token.Endpoint, workspaceID, body, &page)
	return page, err
}

// WaitRecord follows the resolved container's stream until a complete record
// appears or the attestation deadline elapses.
func (c *Client) WaitRecord(ctx context.Context, target Target, record string) error {
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("log verification requires a deadline")
	}
	if target.Hint.Validate() != nil || target.Hint.Container == "" || !ValidName(target.TaskUID) ||
		!ValidName(target.InstanceUID) || record == "" || strings.ContainsAny(record, "\r\n") {
		return errors.New("invalid log verification target or record")
	}
	workspace, err := c.logResource(ctx, workspaceType, target.Hint.Workspace)
	if err != nil {
		return err
	}
	station, err := c.logResource(ctx, stationType, "")
	if err != nil {
		return err
	}
	var token logToken
	var cursor string
	var refreshed bool
	for {
		if !token.Expires.After(time.Now()) {
			token, err = c.logToken(ctx, target, workspace.ID, station.RID)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
		}
		if token.Token != "" {
			page, err := c.pollLogs(ctx, token, workspace.ID, cursor)
			switch {
			case errors.Is(err, ErrDenied) && !refreshed:
				refreshed = true
				token = logToken{}
			case errors.Is(err, ErrNotFound):
				token = logToken{}
			case err != nil:
				return err
			case page.hasRecord(record):
				return ctx.Err()
			case page.Last != "":
				cursor = page.Last
			}
		}
		// A new pod can be visible to the compute API before CMS indexes it.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}
