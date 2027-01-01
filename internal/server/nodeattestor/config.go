package nodeattestor

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/spiffe/go-spiffe/v2/spiffeid"
	"github.com/spiffe/spire-plugin-sdk/pluginsdk/support/pluginconfig"
	configv1 "github.com/spiffe/spire-plugin-sdk/proto/spire/service/common/config/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/yiffyi/spire-sensecore-plugin/internal/sensecore"
)

// Config holds the server plugin's settings from plugin_data.
type Config struct {
	Subscription  string `hcl:"subscription" yaml:"subscription"`
	ResourceGroup string `hcl:"resource_group" yaml:"resource_group"`
	Zone          string `hcl:"zone" yaml:"zone"`
	Timeout       string `hcl:"timeout" yaml:"timeout"`
}

type serverConfig struct {
	domain  spiffeid.TrustDomain
	scope   sensecore.Scope
	timeout time.Duration
	client  *sensecore.Client
}

func (p *Plugin) Configure(_ context.Context, req *configv1.ConfigureRequest) (*configv1.ConfigureResponse, error) {
	cfg, err := loadConfig(req, req.GetCoreConfiguration().GetTrustDomain())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	p.config.Store(cfg)
	return &configv1.ConfigureResponse{}, nil
}

func (p *Plugin) Validate(_ context.Context, req *configv1.ValidateRequest) (*configv1.ValidateResponse, error) {
	if _, err := loadConfig(req, req.GetCoreConfiguration().GetTrustDomain()); err != nil {
		return &configv1.ValidateResponse{Notes: []string{err.Error()}}, nil
	}
	return &configv1.ValidateResponse{Valid: true}, nil
}

func loadConfig(req pluginconfig.Request, trustDomain string) (*serverConfig, error) {
	domain, err := spiffeid.TrustDomainFromString(trustDomain)
	if err != nil || domain.Name() != trustDomain || len(trustDomain) > 255 {
		return nil, errors.New("invalid SPIRE trust domain")
	}
	cfg := Config{Timeout: "60s"}
	if err := pluginconfig.Decode(req, &cfg); err != nil {
		return nil, errors.New("invalid SenseCore server configuration")
	}
	timeout, err := time.ParseDuration(cfg.Timeout)
	if err != nil || timeout <= 0 {
		return nil, errors.New("timeout must be a positive duration")
	}
	scope := sensecore.Scope{Subscription: cfg.Subscription, ResourceGroup: cfg.ResourceGroup, Zone: cfg.Zone}
	client, err := sensecore.NewClient(scope, os.Getenv("SENSECORE_AK"), os.Getenv("SENSECORE_SK"))
	if err != nil {
		return nil, err
	}
	return &serverConfig{domain: domain, scope: scope, timeout: timeout, client: client}, nil
}
