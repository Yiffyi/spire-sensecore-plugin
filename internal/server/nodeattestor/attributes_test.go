package nodeattestor

import (
	"slices"
	"testing"

	"github.com/spiffe/go-spiffe/v2/spiffeid"

	"github.com/yiffyi/spire-sensecore-plugin/internal/protocol"
	"github.com/yiffyi/spire-sensecore-plugin/internal/sensecore"
)

func TestAgentAttributes(t *testing.T) {
	cfg := serverConfig{
		domain: spiffeid.RequireTrustDomainFromString("example.org"),
		scope:  sensecore.Scope{Subscription: "sub", ResourceGroup: "group", Zone: "cn-sh-01z"},
	}
	target := sensecore.Target{
		Hint:      protocol.Hint{Platform: "acp", Workspace: "team", Task: "job", Instance: "worker", Container: "train"},
		CreatorID: "user-uid", TaskUID: "task-uid", InstanceUID: "worker-uid",
		TaskMetadata: sensecore.TaskMetadata{
			Zone: "cn-sh-01g", CreatorName: "alice", ImagePath: "registry/image:v1",
			QuotaType: "SPOT", ResourceSpec: "gpu.8",
			TaskCreated: "2027-01-01T01:00:00Z", TaskUpdated: "2027-01-01T02:00:00Z",
			CommandSHA256: "command-digest", EnvSHA256: "env-digest",
		},
	}
	a, err := cfg.attributes(target)
	if err != nil {
		t.Fatal(err)
	}
	const id = "spiffe://example.org/spire/agent/sensecore/sub/group/cn-sh-01g/acp/team/task-uid/worker-uid/train"
	if a.SpiffeId != id {
		t.Errorf("unexpected agent ID %q", a.SpiffeId)
	}
	want := []string{
		"subscription:sub", "resource_group:group", "zone:cn-sh-01g", "platform:acp", "workspace:team",
		"creator_id:user-uid", "creator_name:alice", "task_name:job", "task_uid:task-uid",
		"instance_uid:worker-uid", "container:train", "image_path:registry/image:v1",
		"quota_type:SPOT", "resource_spec:gpu.8", "task_create_time:2027-01-01T01:00:00Z",
		"task_update_time:2027-01-01T02:00:00Z", "command_sha256:command-digest", "env_sha256:env-digest",
	}
	slices.Sort(want)
	slices.Sort(a.SelectorValues)
	if !slices.Equal(a.SelectorValues, want) {
		t.Errorf("unexpected node selectors %v", a.SelectorValues)
	}
}
