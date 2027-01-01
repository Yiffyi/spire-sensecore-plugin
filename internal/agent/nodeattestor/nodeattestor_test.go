package nodeattestor_test

import (
	"context"
	"testing"
	"time"

	"github.com/spiffe/spire-plugin-sdk/pluginsdk"
	"github.com/spiffe/spire-plugin-sdk/plugintest"
	nodeattestorv1 "github.com/spiffe/spire-plugin-sdk/proto/spire/plugin/agent/nodeattestor/v1"
	configv1 "github.com/spiffe/spire-plugin-sdk/proto/spire/service/common/config/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/yiffyi/spire-sensecore-plugin/internal/agent/nodeattestor"
)

func TestAidAttestation(t *testing.T) {
	plugin := new(nodeattestor.Plugin)
	client := new(nodeattestorv1.NodeAttestorPluginClient)
	config := new(configv1.ConfigServiceClient)
	plugintest.ServeInBackground(t, plugintest.Config{
		PluginServer:   nodeattestorv1.NodeAttestorPluginServer(plugin),
		PluginClient:   client,
		ServiceServers: []pluginsdk.ServiceServer{configv1.ConfigServiceServer(plugin)},
		ServiceClients: []pluginsdk.ServiceClient{config},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err := config.Configure(ctx, &configv1.ConfigureRequest{
		CoreConfiguration: &configv1.CoreConfiguration{TrustDomain: "example.org"},
		ConfigFormat:      configv1.ConfigFormat_CONFIG_FORMAT_HCL,
		Configuration:     "{}",
	})
	if err != nil {
		t.Fatal(err)
	}

	stream, err := client.AidAttestation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stream.Recv(); status.Code(err) != codes.Unimplemented {
		t.Fatalf("AidAttestation returned %v, want Unimplemented", err)
	}
}
