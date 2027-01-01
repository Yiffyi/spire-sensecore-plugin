// Package nodeattestor implements the SPIRE agent side of SenseCore node attestation.
package nodeattestor

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"os"
	"sync/atomic"

	"github.com/spiffe/spire-plugin-sdk/pluginsdk/support/pluginconfig"
	nodeattestorv1 "github.com/spiffe/spire-plugin-sdk/proto/spire/plugin/agent/nodeattestor/v1"
	configv1 "github.com/spiffe/spire-plugin-sdk/proto/spire/service/common/config/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/yiffyi/spire-sensecore-plugin/internal/protocol"
)

type Plugin struct {
	nodeattestorv1.UnimplementedNodeAttestorServer
	configv1.UnimplementedConfigServer

	hint    atomic.Pointer[protocol.Hint]
	procDir string
}

func (p *Plugin) Configure(ctx context.Context, req *configv1.ConfigureRequest) (*configv1.ConfigureResponse, error) {
	h, err := p.loadHint(ctx, req)
	if err != nil {
		return nil, err
	}
	p.hint.Store(h)
	return &configv1.ConfigureResponse{}, nil
}

func (p *Plugin) Validate(ctx context.Context, req *configv1.ValidateRequest) (*configv1.ValidateResponse, error) {
	if _, err := p.loadHint(ctx, req); err != nil {
		return &configv1.ValidateResponse{Notes: []string{status.Convert(err).Message()}}, nil
	}
	return &configv1.ValidateResponse{Valid: true}, nil
}

func (p *Plugin) loadHint(ctx context.Context, req pluginconfig.Request) (*protocol.Hint, error) {
	var h protocol.Hint
	if err := pluginconfig.Decode(req, &h); err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid SenseCore agent configuration")
	}
	if h.Workspace == "" || h.Platform == "" || h.Task == "" || h.Instance == "" {
		entry, err := entrypoint(ctx, cmp.Or(p.procDir, "/proc"))
		if err != nil {
			return nil, err
		}
		env, err := entry.environment()
		if err != nil {
			return nil, err
		}
		h.Workspace = cmp.Or(h.Workspace, env["WORKSPACE_NAME"])
		app := env["ECP_APP_NAME"]
		job := cmp.Or(env["SENSECORE_JOB_NAME"], env["ECP_JOB_NAME"])
		if h.Platform == "" {
			switch {
			case app != "":
				h.Platform = "cci"
			case job != "":
				h.Platform = "acp"
			}
		}
		switch h.Platform {
		case "cci":
			h.Task = cmp.Or(h.Task, app)
		case "acp":
			h.Task = cmp.Or(h.Task, job)
		}
		h.Instance = cmp.Or(h.Instance, env["POD_NAME"])
	}
	if h.Instance == "" {
		hostname, err := os.Hostname()
		if err != nil {
			return nil, status.Error(codes.FailedPrecondition, "cannot determine instance hostname")
		}
		h.Instance = hostname
	}
	if err := h.Validate(); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	return &h, nil
}

func (p *Plugin) AidAttestation(stream nodeattestorv1.NodeAttestor_AidAttestationServer) error {
	h := p.hint.Load()
	if h == nil {
		return status.Error(codes.FailedPrecondition, "plugin not configured")
	}
	payload, err := json.Marshal(h)
	if err != nil {
		return status.Error(codes.Internal, "cannot encode SenseCore locator")
	}
	if err := stream.Send(&nodeattestorv1.PayloadOrChallengeResponse{
		Data: &nodeattestorv1.PayloadOrChallengeResponse_Payload{Payload: payload},
	}); err != nil {
		return err
	}

	msg, err := stream.Recv()
	if err == io.EOF {
		return status.Error(codes.InvalidArgument, "missing SenseCore challenge")
	}
	if err != nil {
		return err
	}
	record, err := protocol.Record(msg.Challenge)
	if err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	if err := writeRecord(stream.Context(), cmp.Or(p.procDir, "/proc"), record); err != nil {
		return err
	}
	return stream.Send(&nodeattestorv1.PayloadOrChallengeResponse{
		Data: &nodeattestorv1.PayloadOrChallengeResponse_ChallengeResponse{ChallengeResponse: msg.Challenge},
	})
}
