// Package security provides local secret-boundary, redaction, minimal
// subprocess-environment, and external trust-signal evidence mechanics. It
// does not implement policy, attestation, revocation-policy, or egress-route
// decisions; external components supply signals and policy remains outside.
package security

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/LatentLink/quay/engine"
)

const redactedValue = "[REDACTED]"

const maxTrustSignals = 1024

// DefaultMaxTrustClockSkew bounds how far in the future an external trust
// signal timestamp may be relative to the local clock. It is configurable local
// policy, not a DICE notional threshold.
const DefaultMaxTrustClockSkew = 5 * time.Minute

// Redactor replaces registered secret values and sensitive map keys.
type Redactor struct {
	mu       sync.Mutex
	secrets  []string
	replacer atomic.Pointer[strings.Replacer]
}

// NewRedactor constructs a redactor with optional secret values.
func NewRedactor(secrets ...string) *Redactor {
	r := &Redactor{}
	for _, secret := range secrets {
		r.AddSecret(secret)
	}
	return r
}

// AddSecret registers a non-empty secret value for redaction.
func (r *Redactor) AddSecret(value string) {
	if value == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if slices.Contains(r.secrets, value) {
		return
	}
	r.secrets = append(r.secrets, value)
	slices.SortStableFunc(r.secrets, func(a, b string) int {
		if len(a) > len(b) {
			return -1
		}
		if len(a) < len(b) {
			return 1
		}
		return 0
	})
	pairs := make([]string, 0, len(r.secrets)*2)
	for _, secret := range r.secrets {
		pairs = append(pairs, secret, redactedValue)
	}
	r.replacer.Store(strings.NewReplacer(pairs...))
}

// RedactString replaces registered secret values with [REDACTED].
func (r *Redactor) RedactString(value string) string {
	if value == "" {
		return ""
	}
	replacer := r.replacer.Load()
	if replacer == nil {
		return value
	}
	return replacer.Replace(value)
}

// RedactMap returns a deep-copied map with sensitive keys and registered
// secret values redacted.
func (r *Redactor) RedactMap(values map[string]any) map[string]any {
	if values == nil {
		return nil
	}
	result := make(map[string]any, len(values))
	for key, value := range values {
		if sensitiveKey(key) {
			result[key] = redactedValue
			continue
		}
		result[key] = r.RedactValue(value)
	}
	return result
}

// RedactValue recursively redacts strings, byte slices, maps, and slices.
func (r *Redactor) RedactValue(value any) any {
	switch typed := value.(type) {
	case string:
		return r.RedactString(typed)
	case []byte:
		return []byte(r.RedactString(string(typed)))
	case map[string]any:
		return r.RedactMap(typed)
	case map[string]string:
		result := make(map[string]string, len(typed))
		for key, entry := range typed {
			if sensitiveKey(key) {
				result[key] = redactedValue
				continue
			}
			result[key] = r.RedactString(entry)
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for i, entry := range typed {
			result[i] = r.RedactValue(entry)
		}
		return result
	case []string:
		result := make([]string, len(typed))
		for i, entry := range typed {
			result[i] = r.RedactString(entry)
		}
		return result
	default:
		return value
	}
}

var sensitiveKeyReplacer = strings.NewReplacer("-", "_", ".", "_", " ", "_")

var sensitiveKeyCandidates = []string{
	"secret", "password", "passwd", "passphrase", "api_key", "apikey",
	"authorization", "credential", "private_key", "access_key",
	"token", "refresh_token", "session_token", "bearer_token",
	"cookie", "set_cookie", "signature", "pat",
}

func sensitiveKey(key string) bool {
	normalized := sensitiveKeyReplacer.Replace(strings.ToLower(strings.TrimSpace(key)))
	for _, candidate := range sensitiveKeyCandidates {
		if normalized == candidate || strings.HasSuffix(normalized, "_"+candidate) || strings.HasPrefix(normalized, candidate+"_") {
			return true
		}
	}
	return false
}

// SecretBoundary owns provider credentials/API keys separately from context,
// prompts, telemetry, and logs. Secrets are supplied to a callback without
// exposing a direct getter.
type SecretBoundary struct {
	mu       sync.RWMutex
	values   map[string]string
	redactor *Redactor
}

// NewSecretBoundary constructs a secret boundary with its own redactor.
func NewSecretBoundary() *SecretBoundary {
	return &SecretBoundary{values: make(map[string]string), redactor: NewRedactor()}
}

// Store registers a named secret and adds its value to redaction.
func (s *SecretBoundary) Store(name, value string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("security: secret name must not be empty")
	}
	if value == "" {
		return errors.New("security: secret value must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[name] = value
	s.redactor.AddSecret(value)
	return nil
}

// WithSecret provides a secret value to fn without returning a direct getter.
func (s *SecretBoundary) WithSecret(name string, fn func(string) error) error {
	s.mu.RLock()
	value, ok := s.values[name]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("security: secret %q is not configured", name)
	}
	if fn == nil {
		return errors.New("security: secret callback is required")
	}
	return fn(value)
}

// Names returns configured secret names only (never values).
func (s *SecretBoundary) Names() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	names := make([]string, 0, len(s.values))
	for name := range s.values {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Redactor returns the boundary's redactor for telemetry/context/log use.
func (s *SecretBoundary) Redactor() *Redactor { return s.redactor }

// MinimalEnvironment filters environ to allowlisted variable names, returning
// sorted KEY=VALUE entries. Nothing is inherited unless explicitly allowlisted.
func MinimalEnvironment(allowlist []string, environ []string) []string {
	allowed := make(map[string]struct{}, len(allowlist))
	for _, key := range allowlist {
		if key == "" || strings.ContainsRune(key, '=') {
			continue
		}
		allowed[key] = struct{}{}
	}
	values := make(map[string]string, len(allowed))
	for _, entry := range environ {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if _, ok := allowed[key]; ok {
			values[key] = value
		}
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	result := make([]string, 0, len(keys))
	for _, key := range keys {
		result = append(result, key+"="+values[key])
	}
	return result
}

// TrustEvidence is runtime/model/artifact trust evidence surfaced to a trust
// provider. It is evidence only; trust decisions remain external.
type TrustEvidence struct {
	EvidenceID       string
	IdentityRef      string
	CredentialStatus string
	Quarantined      bool
	AttestationRef   *string
	RevocationRef    *string
	Provenance       engine.Provenance
	UpdatedAt        time.Time
	ExpiresAt        time.Time
}

// TrustSignal is an externally supplied revocation/quarantine/credential/
// identity/attestation update. The runtime records and surfaces it without
// deciding policy.
type TrustSignal struct {
	Kind       string
	Value      string
	Ref        string
	Reason     string
	Provenance engine.Provenance
	ObservedAt time.Time
	ExpiresAt  time.Time
}

const (
	TrustSignalQuarantine       = "quarantine"
	TrustSignalRevocation       = "revocation"
	TrustSignalCredentialStatus = "credential_status" //nolint:gosec // signal kind name, not a credential
	TrustSignalIdentity         = "identity"
	TrustSignalAttestation      = "attestation"
)

// TrustBoundary holds configured/external trust evidence state.
type TrustBoundary struct {
	mu           sync.RWMutex
	evidence     TrustEvidence
	applied      bool
	signals      []TrustSignal
	lastObserved map[string]time.Time
}

// NewTrustBoundary constructs a trust boundary with optional base evidence.
func NewTrustBoundary(base TrustEvidence) *TrustBoundary {
	return &TrustBoundary{evidence: cloneTrustEvidence(base), lastObserved: make(map[string]time.Time)}
}

// ApplyExternalSignal records an external trust signal using the local wall
// clock and DefaultMaxTrustClockSkew.
func (t *TrustBoundary) ApplyExternalSignal(signal TrustSignal) error {
	_, err := t.ApplyExternalSignalAt(signal, time.Now().UTC(), DefaultMaxTrustClockSkew)
	return err
}

// ApplyExternalSignalAt records an external trust signal and updates evidence
// atomically: a rejected signal leaves evidence unchanged. Future-dated signals
// beyond maxFutureSkew are refused and never stored; out-of-order (older
// ObservedAt) signals for the same axis are refused unless the stored
// observation itself is a future-wedged timestamp beyond the skew window, in
// which case an in-window signal re-anchors the axis (reanchored=true) so a
// prior clock-skew wedge cannot block recovery forever. Clear/revoke signals
// require an explicit reference or provenance source.
func (t *TrustBoundary) ApplyExternalSignalAt(signal TrustSignal, now time.Time, maxFutureSkew time.Duration) (bool, error) {
	if signal.Kind == "" {
		return false, errors.New("security: trust signal kind must not be empty")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()
	observed := signal.ObservedAt
	if observed.IsZero() {
		observed = now
	}
	observed = observed.UTC()
	if maxFutureSkew > 0 && observed.After(now.Add(maxFutureSkew)) {
		return false, fmt.Errorf("security: %s trust signal observed at %s is beyond allowed future skew %s", signal.Kind, observed.Format(time.RFC3339Nano), maxFutureSkew)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	orderKind := signal.Kind
	if orderKind == TrustSignalRevocation || orderKind == TrustSignalCredentialStatus {
		orderKind = TrustSignalCredentialStatus
	}
	reanchored := false
	if last, ok := t.lastObserved[orderKind]; ok && observed.Before(last) {
		if maxFutureSkew > 0 && last.After(now.Add(maxFutureSkew)) {
			reanchored = true
		} else {
			return false, fmt.Errorf("security: stale %s trust signal observed at %s before %s", signal.Kind, observed.Format(time.RFC3339Nano), last.Format(time.RFC3339Nano))
		}
	}
	requiresClearProvenance := (signal.Kind == TrustSignalQuarantine && signal.Value == "false") ||
		(signal.Kind == TrustSignalCredentialStatus && signal.Value != "" && signal.Value != "revoked")
	if requiresClearProvenance {
		if strings.TrimSpace(signal.Ref) == "" && strings.TrimSpace(signal.Provenance.Source) == "" {
			return false, fmt.Errorf("security: %s clear/update signal requires ref or provenance source", signal.Kind)
		}
		source := strings.ToLower(strings.TrimSpace(signal.Provenance.Source))
		if source != "" && (strings.HasPrefix(source, "agent") || strings.HasPrefix(source, "self") || strings.HasPrefix(source, "untrusted")) {
			return false, fmt.Errorf("security: %s clear/update signal requires a non-agent provenance source", signal.Kind)
		}
	}
	if !signal.ExpiresAt.IsZero() && signal.ExpiresAt.Before(observed) {
		return false, errors.New("security: trust signal expires_at must not precede observed_at")
	}
	next := cloneTrustEvidence(t.evidence)
	switch signal.Kind {
	case TrustSignalQuarantine:
		switch signal.Value {
		case "true":
			next.Quarantined = true
		case "false":
			next.Quarantined = false
		default:
			return false, fmt.Errorf("security: quarantine value %q must be true or false", signal.Value)
		}
	case TrustSignalRevocation:
		if strings.TrimSpace(signal.Ref) == "" {
			return false, errors.New("security: revocation signal requires ref")
		}
		next.CredentialStatus = "revoked"
		next.RevocationRef = new(signal.Ref)
	case TrustSignalCredentialStatus:
		if strings.TrimSpace(signal.Value) == "" {
			return false, errors.New("security: credential_status signal requires value")
		}
		if signal.Value == "revoked" {
			if strings.TrimSpace(signal.Ref) == "" {
				return false, errors.New("security: revoked credential_status requires ref")
			}
			next.RevocationRef = new(signal.Ref)
		} else {
			next.RevocationRef = nil
		}
		next.CredentialStatus = signal.Value
	case TrustSignalIdentity:
		if strings.TrimSpace(signal.Value) == "" {
			return false, errors.New("security: identity signal requires value")
		}
		next.IdentityRef = signal.Value
	case TrustSignalAttestation:
		if strings.TrimSpace(signal.Ref) == "" {
			return false, errors.New("security: attestation signal requires ref")
		}
		next.AttestationRef = new(signal.Ref)
	default:
		return false, fmt.Errorf("security: unknown trust signal kind %q", signal.Kind)
	}
	lastAxis, hadAxis := t.lastObserved[orderKind]
	axisNewest := !hadAxis || !observed.Before(lastAxis) || reanchored
	if !observed.Before(next.UpdatedAt) {
		next.UpdatedAt = observed
	}
	if axisNewest && (signal.Kind == TrustSignalQuarantine || signal.Kind == TrustSignalCredentialStatus || signal.Kind == TrustSignalRevocation) {
		if signal.ExpiresAt.IsZero() {
			next.ExpiresAt = time.Time{}
		} else {
			next.ExpiresAt = signal.ExpiresAt.UTC()
		}
	}
	t.evidence = next
	if t.lastObserved == nil {
		t.lastObserved = make(map[string]time.Time)
	}
	t.lastObserved[orderKind] = observed
	t.applied = true
	t.signals = append(t.signals, signal)
	if len(t.signals) > maxTrustSignals {
		t.signals = slices.Clone(t.signals[len(t.signals)-maxTrustSignals:])
	}
	return reanchored, nil
}

// Evidence returns the current trust evidence and whether any external signal
// has been applied.
func (t *TrustBoundary) Evidence() (TrustEvidence, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return cloneTrustEvidence(t.evidence), t.applied
}

// Signals returns applied external trust signals in order.
func (t *TrustBoundary) Signals() []TrustSignal {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return slices.Clone(t.signals)
}

func cloneTrustEvidence(evidence TrustEvidence) TrustEvidence {
	if evidence.AttestationRef != nil {
		evidence.AttestationRef = new(*evidence.AttestationRef)
	}
	if evidence.RevocationRef != nil {
		evidence.RevocationRef = new(*evidence.RevocationRef)
	}
	return evidence
}
