// Package nodeattestor implements the SPIRE server side of SenseCore node attestation.
package nodeattestor

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync/atomic"

	"github.com/spiffe/go-spiffe/v2/spiffeid"
	nodeattestorv1 "github.com/spiffe/spire-plugin-sdk/proto/spire/plugin/server/nodeattestor/v1"
	configv1 "github.com/spiffe/spire-plugin-sdk/proto/spire/service/common/config/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/yiffyi/spire-sensecore-plugin/internal/protocol"
	"github.com/yiffyi/spire-sensecore-plugin/internal/sensecore"
)

type Plugin struct {
	nodeattestorv1.UnimplementedNodeAttestorServer
	configv1.UnimplementedConfigServer

	config atomic.Pointer[serverConfig]
}

func (p *Plugin) Attest(stream nodeattestorv1.NodeAttestor_AttestServer) error {
	cfg := p.config.Load()
	if cfg == nil {
		return status.Error(codes.FailedPrecondition, "plugin not configured")
	}
	ctx, cancel := context.WithTimeout(stream.Context(), cfg.timeout)
	defer cancel()

	req, err := receive(ctx, stream)
	if err != nil {
		return err
	}
	hint, err := protocol.ParseHint(req.GetPayload())
	if err != nil {
		return status.Error(codes.InvalidArgument, "invalid SenseCore attestation payload")
	}

	target, err := cfg.client.Resolve(ctx, hint)
	if err != nil {
		return verificationError(ctx, "resolve container", err)
	}
	// Keep the challenge and the verified target local to this stream.
	challenge := protocol.NewChallenge()
	record, err := protocol.Record(challenge)
	if err != nil {
		return status.Error(codes.Internal, "cannot construct challenge record")
	}
	if err := stream.Send(&nodeattestorv1.AttestResponse{
		Response: &nodeattestorv1.AttestResponse_Challenge{Challenge: challenge},
	}); err != nil {
		return err
	}
	req, err = receive(ctx, stream)
	if err != nil {
		return err
	}
	if !bytes.Equal(req.GetChallengeResponse(), challenge) {
		return status.Error(codes.Unauthenticated, "incorrect challenge response")
	}

	if err := cfg.client.WaitRecord(ctx, target, record); err != nil {
		return verificationError(ctx, "verify container log record", err)
	}
	// Resolve the original hint again so implicit container selection must
	// remain unambiguous. Compare all known ownership and runtime evidence.
	current, err := cfg.client.Resolve(ctx, hint)
	if err != nil {
		return verificationError(ctx, "recheck container", err)
	}
	if target != current {
		return status.Error(codes.Aborted, "container changed during attestation")
	}
	attrs, err := cfg.attributes(target)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return status.FromContextError(err).Err()
	}
	return stream.Send(&nodeattestorv1.AttestResponse{
		Response: &nodeattestorv1.AttestResponse_AgentAttributes{AgentAttributes: attrs},
	})
}

// Recv uses the RPC context, which may outlive our attestation deadline.
// Returning from Attest closes the stream and releases a blocked Recv.
func receive(ctx context.Context, stream nodeattestorv1.NodeAttestor_AttestServer) (*nodeattestorv1.AttestRequest, error) {
	type result struct {
		req *nodeattestorv1.AttestRequest
		err error
	}
	done := make(chan result, 1)
	go func() {
		req, err := stream.Recv()
		done <- result{req, err}
	}()
	select {
	case <-ctx.Done():
		return nil, status.FromContextError(ctx.Err()).Err()
	case r := <-done:
		if r.err == io.EOF {
			return nil, status.Error(codes.InvalidArgument, "incomplete attestation exchange")
		}
		return r.req, r.err
	}
}

func (cfg *serverConfig) attributes(t sensecore.Target) (*nodeattestorv1.AgentAttributes, error) {
	s, h := cfg.scope, t.Hint
	id, err := spiffeid.FromSegments(cfg.domain, "spire", "agent", "sensecore",
		s.Subscription, s.ResourceGroup, t.Zone, h.Platform, h.Workspace, t.TaskUID, t.InstanceUID, h.Container)
	// SPIFFE ID specification §2.3 recommends a 2048 byte maximum.
	if err != nil || len(id.String()) > 2048 {
		return nil, status.Error(codes.FailedPrecondition, "invalid SenseCore identity")
	}
	return &nodeattestorv1.AgentAttributes{
		SpiffeId:    id.String(),
		CanReattest: true,
		SelectorValues: []string{
			"subscription:" + s.Subscription,
			"resource_group:" + s.ResourceGroup,
			"zone:" + t.Zone,
			"platform:" + h.Platform,
			"workspace:" + h.Workspace,
			"creator_id:" + t.CreatorID,
			"creator_name:" + t.CreatorName,
			"task_uid:" + t.TaskUID,
			"task_name:" + h.Task,
			"task_create_time:" + t.TaskCreated,
			"task_update_time:" + t.TaskUpdated,
			"instance_uid:" + t.InstanceUID,
			"container:" + h.Container,
			"image_path:" + t.ImagePath,
			"quota_type:" + t.QuotaType,
			"resource_spec:" + t.ResourceSpec,
			"command_sha256:" + t.CommandSHA256,
			"env_sha256:" + t.EnvSHA256,
		},
	}, nil
}

func verificationError(ctx context.Context, operation string, err error) error {
	switch {
	case ctx.Err() != nil:
		return status.Errorf(status.FromContextError(ctx.Err()).Code(), "%s: %v", operation, ctx.Err())
	case errors.Is(err, sensecore.ErrDenied):
		return status.Errorf(codes.PermissionDenied, "%s: SenseCore access denied", operation)
	case errors.Is(err, sensecore.ErrNotFound):
		return status.Errorf(codes.NotFound, "%s: resource not found", operation)
	case errors.Is(err, sensecore.ErrUnavailable):
		return status.Errorf(codes.Unavailable, "%s: SenseCore unavailable", operation)
	default:
		return status.Errorf(codes.FailedPrecondition, "%s: unable to verify target", operation)
	}
}
