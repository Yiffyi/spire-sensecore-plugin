// Package sensecore verifies running containers and their logs against SenseCore.
package sensecore

import (
	"errors"
	"regexp"
	"strings"

	"github.com/yiffyi/spire-sensecore-plugin/internal/protocol"
)

type Scope struct {
	Subscription, ResourceGroup, Zone string
}

func ValidName(s string) bool { return protocol.ValidName(s) }

var zoneName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*z$`)

func (s Scope) Validate() error {
	if !ValidName(s.Subscription) || !ValidName(s.ResourceGroup) || !zoneName.MatchString(s.Zone) {
		return errors.New("invalid SenseCore subscription, resource group or zone")
	}
	return nil
}

func (s Scope) Path() string {
	return "/subscriptions/" + s.Subscription + "/resourceGroups/" + s.ResourceGroup + "/zones/" + s.Zone
}

func (s Scope) Region() string { return strings.TrimSuffix(s.Zone, "z") }

// Target captures the platform identity and running state at one point in time.
// All fields participate in the comparison before and after the log challenge.
type Target struct {
	Hint                                        protocol.Hint
	CreatorID, TaskUID, InstanceUID             string
	Revision, InstanceStarted, ContainerStarted string
	InstanceRestarts, ContainerRestarts         int64
}
