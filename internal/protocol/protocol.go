// Package protocol defines the messages exchanged by the SenseCore attestors.
package protocol

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
)

// Hint is only a locator. The server obtains authoritative attributes from SenseCore.
type Hint struct {
	Platform  string `json:"platform"`
	Workspace string `json:"workspace"`
	Task      string `json:"task"`
	Instance  string `json:"instance"`
	Container string `json:"container,omitempty"`
}

// Names are used as single API path segments and as literal log filters.
var name = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,252}$`)

func ValidName(value string) bool { return name.MatchString(value) }

func (h Hint) Validate() error {
	if h.Platform != "acp" && h.Platform != "cci" {
		return errors.New("platform must be acp or cci")
	}
	if !ValidName(h.Workspace) || !ValidName(h.Task) || !ValidName(h.Instance) ||
		(h.Container != "" && !ValidName(h.Container)) {
		return errors.New("invalid workspace, task, instance or container name")
	}
	return nil
}

func ParseHint(payload []byte) (Hint, error) {
	var h Hint
	if len(payload) > 4096 || json.Unmarshal(payload, &h) != nil {
		return Hint{}, errors.New("invalid SenseCore attestation payload")
	}
	return h, h.Validate()
}

const challengeSize = 32

func NewChallenge() []byte {
	b := make([]byte, challengeSize)
	rand.Read(b)
	return b
}

// Record encodes the challenge as one line, excluding the newline delimiters.
func Record(challenge []byte) (string, error) {
	if len(challenge) != challengeSize {
		return "", errors.New("invalid SenseCore challenge length")
	}
	return "spire-sensecore-v1 " + base64.RawURLEncoding.EncodeToString(challenge), nil
}
