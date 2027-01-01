package nodeattestor_test

import (
	"context"
	"os"
	"testing"
	"time"

	nodeattestorv1 "github.com/spiffe/spire-plugin-sdk/proto/spire/plugin/server/nodeattestor/v1"
	configv1 "github.com/spiffe/spire-plugin-sdk/proto/spire/service/common/config/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TestLiveProofRequired reads a real target's metadata and log stream. It never
// writes the challenge to that container. Neither exchange may issue an ID.
func TestLiveProofRequired(t *testing.T) {
	data := os.Getenv("SENSECORE_TEST_SCOPE")
	payload := os.Getenv("SENSECORE_TEST_HINT")
	if data == "" && payload == "" {
		t.Skip("requires SENSECORE_TEST_SCOPE and SENSECORE_TEST_HINT")
	}
	client, config := startPlugin(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	_, err := config.Configure(ctx, &configv1.ConfigureRequest{
		CoreConfiguration: &configv1.CoreConfiguration{TrustDomain: "example.org"},
		ConfigFormat:      configv1.ConfigFormat_CONFIG_FORMAT_HCL,
		Configuration:     data + "\ntimeout = \"10s\"",
	})
	if err != nil {
		t.Fatal(err)
	}
	begin := func() (nodeattestorv1.NodeAttestor_AttestClient, []byte) {
		t.Helper()
		stream, err := client.Attest(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := stream.Send(&nodeattestorv1.AttestRequest{
			Request: &nodeattestorv1.AttestRequest_Payload{Payload: []byte(payload)},
		}); err != nil {
			t.Fatal(err)
		}
		resp, err := stream.Recv()
		if err != nil || len(resp.GetChallenge()) == 0 {
			t.Fatalf("expected a challenge for the running target, error: %v", err)
		}
		return stream, resp.GetChallenge()
	}

	first, _ := begin()
	second, challenge := begin()
	response := &nodeattestorv1.AttestRequest{
		Request: &nodeattestorv1.AttestRequest_ChallengeResponse{ChallengeResponse: challenge},
	}
	for _, tc := range []struct {
		stream nodeattestorv1.NodeAttestor_AttestClient
		want   codes.Code
	}{
		{first, codes.Unauthenticated},   // Challenge from another session.
		{second, codes.DeadlineExceeded}, // Correct response but no record in the log.
	} {
		if err := tc.stream.Send(response); err != nil {
			t.Fatal(err)
		}
		if _, err := tc.stream.Recv(); status.Code(err) != tc.want || ctx.Err() != nil {
			t.Fatalf("Attest returned %v, want %v", err, tc.want)
		}
	}
}
