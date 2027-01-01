package nodeattestor_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/spiffe/spire-plugin-sdk/pluginsdk"
	"github.com/spiffe/spire-plugin-sdk/plugintest"
	nodeattestorv1 "github.com/spiffe/spire-plugin-sdk/proto/spire/plugin/server/nodeattestor/v1"
	configv1 "github.com/spiffe/spire-plugin-sdk/proto/spire/service/common/config/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/yiffyi/spire-sensecore-plugin/internal/server/nodeattestor"
)

const scope = `
subscription = "subscription"
resource_group = "group"
zone = "cn-sh-01z"
`

func startPlugin(t *testing.T) (*nodeattestorv1.NodeAttestorPluginClient, *configv1.ConfigServiceClient) {
	t.Helper()
	plugin := new(nodeattestor.Plugin)
	client := new(nodeattestorv1.NodeAttestorPluginClient)
	config := new(configv1.ConfigServiceClient)
	plugintest.ServeInBackground(t, plugintest.Config{
		PluginServer:   nodeattestorv1.NodeAttestorPluginServer(plugin),
		PluginClient:   client,
		ServiceServers: []pluginsdk.ServiceServer{configv1.ConfigServiceServer(plugin)},
		ServiceClients: []pluginsdk.ServiceClient{config},
	})
	return client, config
}

func TestAttest(t *testing.T) {
	t.Setenv("SENSECORE_AK", "test-access")
	t.Setenv("SENSECORE_SK", "test-secret")
	client, config := startPlugin(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	core := &configv1.CoreConfiguration{TrustDomain: "example.org"}
	configure := func(data string) error {
		_, err := config.Configure(ctx, &configv1.ConfigureRequest{
			CoreConfiguration: core,
			ConfigFormat:      configv1.ConfigFormat_CONFIG_FORMAT_HCL,
			Configuration:     data,
		})
		return err
	}
	attest := func(request *nodeattestorv1.AttestRequest, expected codes.Code) {
		t.Helper()
		stream, err := client.Attest(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if request != nil {
			if err := stream.Send(request); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := stream.Recv(); status.Code(err) != expected || ctx.Err() != nil {
			t.Fatalf("Attest returned %v, want %v before RPC deadline", err, expected)
		}
	}

	attest(nil, codes.FailedPrecondition)
	if err := configure(scope); err != nil {
		t.Fatal(err)
	}
	attest(&nodeattestorv1.AttestRequest{
		Request: &nodeattestorv1.AttestRequest_ChallengeResponse{ChallengeResponse: []byte("replay")},
	}, codes.InvalidArgument)

	if err := configure(scope + `timeout = "100ms"`); err != nil {
		t.Fatal(err)
	}
	// A failed reconfiguration must leave the current deadline in effect.
	if err := configure(scope + `timeout = "0s"`); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("invalid timeout returned %v", err)
	}
	attest(nil, codes.DeadlineExceeded)
}

func TestValidate(t *testing.T) {
	t.Setenv("SENSECORE_AK", "test-access")
	p := new(nodeattestor.Plugin)
	for _, tc := range []struct {
		name, domain, config, secret string
		valid                        bool
	}{
		{"default timeout", "example.org", scope, "test-secret", true},
		{"invalid trust domain", "spiffe://example.org/path", scope, "test-secret", false},
		{"missing scope", "example.org", "{}", "test-secret", false},
		{"missing credential", "example.org", scope, "", false},
		{"invalid duration", "example.org", scope + `timeout = "test-secret"`, "test-secret", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("SENSECORE_SK", tc.secret)
			resp, err := p.Validate(t.Context(), &configv1.ValidateRequest{
				CoreConfiguration: &configv1.CoreConfiguration{TrustDomain: tc.domain},
				ConfigFormat:      configv1.ConfigFormat_CONFIG_FORMAT_HCL,
				Configuration:     tc.config,
			})
			if err != nil || resp.Valid != tc.valid {
				t.Fatalf("unexpected validation result %v, error %v", resp, err)
			}
			if strings.Contains(resp.String(), "test-secret") || strings.Contains(resp.String(), "test-access") {
				t.Fatal("validation exposed input")
			}
		})
	}
}
