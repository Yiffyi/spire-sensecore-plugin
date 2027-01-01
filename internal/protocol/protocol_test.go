package protocol_test

import (
	"encoding/json"
	"testing"

	"github.com/yiffyi/spire-sensecore-plugin/internal/protocol"
)

func TestRejectUnsafeLocator(t *testing.T) {
	for _, value := range []string{"", ".", "..", "../other", "job%2Fworkers", "pod.*", "name:other", "pod\n"} {
		payload, err := json.Marshal(protocol.Hint{Platform: "acp", Workspace: "team", Task: "train", Instance: value})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := protocol.ParseHint(payload); err == nil {
			t.Errorf("accepted non-literal instance %q", value)
		}
	}
}
