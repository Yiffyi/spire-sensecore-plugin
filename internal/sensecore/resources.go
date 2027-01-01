package sensecore

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"time"

	"github.com/yiffyi/spire-sensecore-plugin/internal/protocol"
)

type task struct {
	ID, Name, UID, State string
	Created              time.Time `json:"create_time"`
	Updated              time.Time `json:"update_time"`
	Subscription         string    `json:"subscription_name"`
	ResourceGroup        string    `json:"resource_group_name"`
	Zone                 string    `json:"zone"`
	Workspace            string    `json:"workspace_name"`
	Ownership            struct {
		UserID   string `json:"user_id"`
		UserName string `json:"user_name"`
	} `json:"ownership"`
	ResourcePool struct {
		AvailableZone string `json:"available_zone"`
		Zone          string `json:"zone"`
	} `json:"resource_pool"`
	Scheduling struct {
		QuotaType string `json:"quota_type"`
	}
	Roles []struct {
		Name          string
		ResourceSpec  []resourceSpec `json:"resource_spec"`
		ImagePath     string         `json:"image_path"`
		StartupScript string         `json:"startup_script"`
	}
	Env      []envVar
	Template struct {
		ResourceSpec resourceSpec `json:"resource_spec"`
		Containers   []struct {
			Name      string
			ImagePath string `json:"image_path"`
			Command   []string
			Env       []envVar
		}
	}
}

type instance struct {
	Name, UID string
	Created   time.Time `json:"create_time"`

	// ACP can return historical records for the same Worker name.
	Phase      string
	Updated    time.Time `json:"update_time"`
	Containers []struct {
		Name      string
		Resources resources
	}

	// CCI reports runtime state for both the instance and its containers.
	AppName         string       `json:"app_name"`
	ResourceSpec    resourceSpec `json:"resource_spec"`
	State, Revision string
	Started         string `json:"last_started_time"`
	Restarts        int64  `json:"restart_count"`
	ContainerInfos  []struct {
		Name      string `json:"container_name"`
		ImagePath string `json:"image_path"`
		Type      string `json:"container_type"`
		State     string `json:"container_state"`
		Started   string `json:"last_started_time"`
		Restarts  int64  `json:"restart_count"`
	} `json:"container_infos"`
}

// Resolve only uses the hint for lookup. The scoped parent supplies the creator
// and task UID, and the child list supplies the instance UID and runtime state.
func (c *Client) Resolve(ctx context.Context, hint protocol.Hint) (Target, error) {
	if err := hint.Validate(); err != nil {
		return Target{}, err
	}
	workspace := c.scope.Path() + "/workspaces/" + hint.Workspace
	host := "cci." + c.scope.Region() + ".sensecore.cn"
	id := workspace + "/apps/" + hint.Task
	children := "/instances"
	if hint.Platform == "acp" {
		host = "aec2." + c.scope.Region() + ".sensecoreapi.cn"
		id = workspace + "/trainingJobs/" + hint.Task
		children = "/workers"
	}
	path := "/compute/" + hint.Platform + "/data/v2" + id
	var parent task
	if err := c.query(ctx, host, path, nil, nil, &parent); err != nil {
		return Target{}, err
	}
	if parent.ID != id || parent.Name != hint.Task || !ValidName(parent.UID) ||
		!ValidName(parent.Ownership.UserID) || parent.Created.IsZero() {
		return Target{}, errors.New("unverified task identity or ownership")
	}
	// ACP also returns the individual components of the resource path.
	if hint.Platform == "acp" && (parent.Subscription != c.scope.Subscription ||
		parent.ResourceGroup != c.scope.ResourceGroup || parent.Zone != c.scope.Zone ||
		parent.Workspace != hint.Workspace) {
		return Target{}, errors.New("training job outside requested workspace")
	}
	if parent.State != "RUNNING" {
		return Target{}, errors.New("task is not running")
	}

	child, err := c.runningInstance(ctx, host, path+children, hint)
	if err != nil {
		return Target{}, err
	}
	if child.Created.Before(parent.Created) {
		return Target{}, errors.New("instance predates task")
	}

	target := Target{Hint: hint, CreatorID: parent.Ownership.UserID, TaskUID: parent.UID, InstanceUID: child.UID}
	if err := child.selectContainer(&target, &parent); err != nil {
		return Target{}, err
	}
	if err := parent.metadata(&target); err != nil {
		return Target{}, err
	}
	return target, nil
}

func (c *Client) runningInstance(ctx context.Context, host, path string, hint protocol.Hint) (instance, error) {
	params := url.Values{"page_size": {"100"}}
	acp := hint.Platform == "acp"
	if acp {
		// Filtering by phase would hide later events for a stopped Worker.
		params.Set("name", hint.Instance)
	}

	matches := make(map[string]instance)
	var newest time.Time
	var pages pagination
	for token := "1"; token != ""; {
		params.Set("page_token", token)
		var page struct {
			Workers, Instances []instance
			pageMetadata
		}
		if err := c.query(ctx, host, path, params, nil, &page); err != nil {
			return instance{}, err
		}
		rows := page.Instances
		if acp {
			rows = page.Workers
		}
		for _, row := range rows {
			if row.Name != hint.Instance {
				continue
			}
			if !ValidName(row.UID) || row.Created.IsZero() || (acp && row.Updated.IsZero()) ||
				(!acp && row.AppName != hint.Task) {
				return instance{}, errors.New("unverified instance identity")
			}
			if prev, ok := matches[row.UID]; ok {
				if !acp || !row.Created.Equal(prev.Created) || row.Updated.Equal(prev.Updated) {
					return instance{}, errors.New("ambiguous instance history")
				}
				if row.Updated.Before(prev.Updated) {
					continue
				}
			}
			matches[row.UID] = row
			if row.Created.After(newest) {
				newest = row.Created
			}
		}

		var err error
		token, err = pages.advance(token, page.pageMetadata, len(rows))
		if err != nil {
			return instance{}, err
		}
	}

	var running instance
	for _, row := range matches {
		if (acp && row.Phase != "Running") || (!acp && row.State != "RUNNING") {
			continue
		}
		if running.UID != "" || row.Created.Before(newest) {
			return instance{}, errors.New("ambiguous or stale running instance")
		}
		running = row
	}
	if running.UID == "" {
		return instance{}, ErrNotFound
	}
	return running, nil
}

func (i instance) selectContainer(t *Target, parent *task) error {
	var selected string
	if t.Hint.Platform == "acp" {
		// ACP exposes only Worker-level state. Compare its update time as
		// well as its UID and creation time across the challenge.
		t.InstanceStarted = i.Created.Format(time.RFC3339Nano)
		t.Revision = i.Updated.Format(time.RFC3339Nano)
		for _, container := range i.Containers {
			if t.Hint.Container != "" && t.Hint.Container != container.Name {
				continue
			}
			if selected != "" || !ValidName(container.Name) {
				return errors.New("ambiguous or invalid Worker container")
			}
			selected = container.Name
			if err := parent.workerMetadata(t, container.Resources); err != nil {
				return err
			}
		}
	} else {
		t.Revision, t.InstanceStarted, t.InstanceRestarts = i.Revision, i.Started, i.Restarts
		for _, container := range i.ContainerInfos {
			if container.Type != "MAIN" || (t.Hint.Container != "" && t.Hint.Container != container.Name) {
				continue
			}
			if selected != "" || !ValidName(container.Name) || container.State != "RUNNING" {
				return errors.New("ambiguous or inactive application container")
			}
			selected = container.Name
			t.ContainerStarted, t.ContainerRestarts = container.Started, container.Restarts
			if err := parent.appMetadata(t, selected, container.ImagePath, i.ResourceSpec.Name); err != nil {
				return err
			}
		}
	}
	if selected == "" {
		return ErrNotFound
	}
	t.Hint.Container = selected
	return nil
}

type pageMetadata struct {
	Next  string `json:"next_page_token"`
	Total *int   `json:"total_size"`
}

type pagination struct {
	seen  map[string]bool
	count int
	total *int
}

func (p *pagination) advance(token string, page pageMetadata, count int) (string, error) {
	if p.seen == nil {
		p.seen = make(map[string]bool)
	}
	p.seen[token] = true
	p.count += count
	if page.Total != nil {
		if p.total != nil && *p.total != *page.Total {
			return "", errors.New("SenseCore list changed during pagination")
		}
		p.total = page.Total
	}

	next := page.Next
	if p.total != nil {
		if p.count > *p.total {
			return "", errors.New("inconsistent SenseCore list size")
		}
		if p.count == *p.total && (next == "" || next == "0") {
			return "", nil
		}
		// ACP may omit the next token while more numbered pages remain.
		if next == "" {
			current, err := strconv.Atoi(token)
			if err != nil {
				return "", errors.New("missing SenseCore page token")
			}
			next = strconv.Itoa(current + 1)
		}
	}
	if next == "0" && p.total == nil {
		return "", nil
	}
	if next == "0" || (count == 0 && next != "") || p.seen[next] {
		return "", errors.New("incomplete or repeated SenseCore page")
	}
	return next, nil
}
