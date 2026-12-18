// Package representation defines metadata for optional proxy, representation,
// and other-agent local-modeling artifacts. It records provenance, confidence,
// validation, and limitations; it never asserts cross-model transfer or
// stability guarantees.
package representation

import (
	"fmt"
	"strings"

	"github.com/LatentLink/quay/engine"
)

// Kind identifies a representation/proxy artifact class.
type Kind string

const (
	KindProxyFeedback   Kind = "proxy_feedback"
	KindRepresentation  Kind = "representation"
	KindOtherAgentModel Kind = "other_agent_model"
)

// Valid reports whether k is a known representation kind.
func (k Kind) Valid() bool {
	switch k {
	case KindProxyFeedback, KindRepresentation, KindOtherAgentModel:
		return true
	default:
		return false
	}
}

// Metadata carries explicit source, validation, and limitation metadata for a
// proxy/representation artifact. Callers must not infer cross-model transfer or
// stability from its presence.
type Metadata struct {
	Kind        Kind
	SourceModel engine.ModelID
	Subject     string
	Validation  string
	Limitations []string
}

// Validate checks representation metadata. Source model and validation evidence
// are required; confidence is validated by the owning artifact store.
func (m Metadata) Validate() error {
	if !m.Kind.Valid() {
		return fmt.Errorf("representation: unknown kind %q", m.Kind)
	}
	if strings.TrimSpace(string(m.SourceModel)) == "" {
		return fmt.Errorf("representation: source model is required")
	}
	if strings.TrimSpace(m.Validation) == "" {
		return fmt.Errorf("representation: validation metadata is required")
	}
	for i, limitation := range m.Limitations {
		if strings.TrimSpace(limitation) == "" {
			return fmt.Errorf("representation: limitations[%d] must not be empty", i)
		}
	}
	return nil
}
