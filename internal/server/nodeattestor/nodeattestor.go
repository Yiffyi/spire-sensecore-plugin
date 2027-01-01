// Package nodeattestor implements the SPIRE server side of SenseCore node attestation.
package nodeattestor

import (
	"context"
	"sync/atomic"

	"github.com/spiffe/spire-plugin-sdk/pluginsdk/support/pluginconfig"
	nodeattestorv1 "github.com/spiffe/spire-plugin-sdk/proto/spire/plugin/server/nodeattestor/v1"
	configv1 "github.com/spiffe/spire-plugin-sdk/proto/spire/service/common/config/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Config holds the server plugin's settings from plugin_data.
type Config struct{}

type Plugin struct {
	nodeattestorv1.UnimplementedNodeAttestorServer
	configv1.UnimplementedConfigServer

	config atomic.Pointer[Config]
}

func (p *Plugin) Configure(_ context.Context, req *configv1.ConfigureRequest) (*configv1.ConfigureResponse, error) {
	cfg := new(Config)
	if err := pluginconfig.Decode(req, cfg); err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid SenseCore server configuration")
	}
	p.config.Store(cfg)
	return &configv1.ConfigureResponse{}, nil
}

func (p *Plugin) Attest(stream nodeattestorv1.NodeAttestor_AttestServer) error {
	if p.config.Load() == nil {
		return status.Error(codes.FailedPrecondition, "plugin not configured")
	}

	// TODO: Verify the running container and its challenge record before returning attributes.
	return status.Error(codes.Unimplemented, "SenseCore server node attestation is not implemented")
}
