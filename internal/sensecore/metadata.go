package sensecore

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"time"
)

type resources struct {
	Limits, Requests map[string]string
}

type resourceSpec struct {
	Name string
	resources
}

type envVar struct {
	Key   string // ACP
	Name  string // CCI
	Value string
}

func (p *task) metadata(t *Target) error {
	t.Zone = p.ResourcePool.AvailableZone
	if t.Hint.Platform == "acp" {
		// The ACP v2 Job API calls the pool's available zone "zone".
		t.Zone = cmp.Or(t.Zone, p.ResourcePool.Zone)
	}
	t.CreatorName = p.Ownership.UserName
	t.QuotaType = p.Scheduling.QuotaType
	if !ValidName(t.Zone) || t.CreatorName == "" || t.QuotaType == "" ||
		t.ImagePath == "" || t.ResourceSpec == "" || p.Updated.IsZero() {
		return errors.New("incomplete task metadata")
	}
	t.TaskCreated = p.Created.UTC().Format(time.RFC3339Nano)
	t.TaskUpdated = p.Updated.UTC().Format(time.RFC3339Nano)
	return nil
}

func (p *task) workerMetadata(t *Target, allocated resources) error {
	// ACP exposes one Worker role. A heterogeneous job may request multiple
	// specifications, so use the allocation to disambiguate them.
	if len(p.Roles) != 1 || p.Roles[0].Name != "Worker" {
		return errors.New("cannot identify Worker role")
	}
	role := p.Roles[0]
	for _, spec := range role.ResourceSpec {
		if len(role.ResourceSpec) > 1 && (!maps.Equal(spec.Limits, allocated.Limits) ||
			!maps.Equal(spec.Requests, allocated.Requests)) {
			continue
		}
		if spec.Name == "" || t.ResourceSpec != "" {
			return errors.New("ambiguous Worker resource specification")
		}
		t.ResourceSpec = spec.Name
	}
	if role.StartupScript == "" {
		return errors.New("missing Worker startup script")
	}
	t.ImagePath = role.ImagePath
	t.CommandSHA256 = digest([]byte(role.StartupScript))
	var err error
	t.EnvSHA256, err = envDigest(p.Env)
	return err
}

func (p *task) appMetadata(t *Target, name, image, spec string) error {
	t.ResourceSpec = p.Template.ResourceSpec.Name
	if spec != "" && spec != t.ResourceSpec {
		return errors.New("instance resource specification differs from template")
	}
	for _, container := range p.Template.Containers {
		if container.Name != name {
			continue
		}
		if t.ImagePath != "" || container.ImagePath == "" || container.ImagePath != image {
			return errors.New("ambiguous or inconsistent application container image")
		}
		t.ImagePath = container.ImagePath
		var err error
		t.CommandSHA256, err = commandDigest(container.Command)
		if err != nil {
			return err
		}
		t.EnvSHA256, err = envDigest(container.Env)
		if err != nil {
			return err
		}
	}
	if t.ImagePath == "" {
		return errors.New("container missing from application template")
	}
	return nil
}

// Preserve API order and write one LF only between entries.
func envDigest(env []envVar) (string, error) {
	h := sha256.New()
	for i, item := range env {
		key := cmp.Or(item.Key, item.Name)
		if key == "" {
			return "", errors.New("missing environment variable name")
		}
		if i > 0 {
			h.Write([]byte{'\n'})
		}
		h.Write([]byte(key))
		h.Write([]byte{'='})
		h.Write([]byte(item.Value))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func commandDigest(values []string) (string, error) {
	if values == nil {
		values = []string{}
	}
	data, err := json.Marshal(values)
	if err != nil {
		return "", errors.New("cannot encode task configuration")
	}
	return digest(data), nil
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
