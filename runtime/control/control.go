// Package control provides runtime-local control-hook mechanics: role and
// control-target state, expectations/invariance metadata, interventions, and
// versioned history/rollback. It contains no controller, policy, ROE, or
// planning algorithms; those remain external.
package control

import (
	"cmp"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/LatentLink/quay/engine"
)

const (
	maxTrackedItems  = 256
	maxHistoryPerKey = 256
	maxAuditEvents   = 1024
)

// Kind identifies a runtime-local control-message convention carried over
// Linkport's generic LocalControlPort/ControlMessage queue.
type Kind string

const (
	KindExpectation    Kind = "runtime.expectation"
	KindInvariance     Kind = "runtime.invariance"
	KindRoleUpdate     Kind = "runtime.role.update"
	KindControlTarget  Kind = "runtime.control_target.set"
	KindIntervention   Kind = "runtime.intervention"
	KindFallback       Kind = "runtime.fallback"
	KindAbort          Kind = "runtime.abort"
	KindMissionContext Kind = "runtime.mission_context"
)

// Outcome reports whether a control request applied, was refused, or is
// unsupported by the current runtime/profile.
type Outcome string

const (
	OutcomeApplied     Outcome = "applied"
	OutcomeRecorded    Outcome = "recorded"
	OutcomeRefused     Outcome = "refused"
	OutcomeUnsupported Outcome = "unsupported"
)

// Message is a runtime-local control request mapped from an external
// controller/human hook.
type Message struct {
	ID         string
	Kind       Kind
	Payload    map[string]any
	Provenance engine.Provenance
}

// Validate checks basic control-message structure.
func (m Message) Validate() error {
	if m.ID == "" {
		return invalid("control: message id must not be empty")
	}
	if m.Kind == "" {
		return invalid("control: kind must not be empty")
	}
	return nil
}

// Result reports the deterministic outcome of applying a control message.
type Result struct {
	Outcome Outcome
	Hook    string
	Reason  string
	Version uint64
}

// RoleVersion is one immutable role definition revision.
type RoleVersion struct {
	Name       string
	Definition string
	Version    uint64
	Provenance engine.Provenance
	UpdatedAt  time.Time
}

// TargetVersion is one immutable control-target revision.
type TargetVersion struct {
	Name       string
	Value      string
	Hook       string
	Version    uint64
	Provenance engine.Provenance
	UpdatedAt  time.Time
}

// Expectation records a controller-supplied expectation/invariant property.
type Expectation struct {
	ID          string
	Property    string
	Description string
	Payload     map[string]any
	Version     uint64
	Provenance  engine.Provenance
	UpdatedAt   time.Time
}

// Invariance records a controller-supplied invariance property.
type Invariance struct {
	ID         string
	Property   string
	Value      any
	Version    uint64
	Provenance engine.Provenance
	UpdatedAt  time.Time
}

// MissionContext records high-level human mission/role context; runtime does
// not interpret it as policy/ROE.
type MissionContext struct {
	Intent     string
	Role       string
	Notes      string
	Version    uint64
	Provenance engine.Provenance
	UpdatedAt  time.Time
}

// Event is one auditable control-state change.
type Event struct {
	Sequence   uint64
	Kind       Kind
	Outcome    Outcome
	Hook       string
	Reason     string
	Provenance engine.Provenance
	Timestamp  time.Time
}

// Snapshot captures control state for session export/rollback.
type Snapshot struct {
	Role          RoleVersion
	RoleHistory   []RoleVersion
	Targets       map[string]TargetVersion
	TargetHistory map[string][]TargetVersion
	Expectations  map[string]Expectation
	Invariances   map[string]Invariance
	Mission       MissionContext
	Events        []Event
	Sequence      uint64
}

// State is a per-session control-hook state machine.
type State struct {
	mu            sync.Mutex
	now           func() time.Time
	role          RoleVersion
	roleHistory   []RoleVersion
	targets       map[string]TargetVersion
	targetHistory map[string][]TargetVersion
	expectations  map[string]Expectation
	invariances   map[string]Invariance
	mission       MissionContext
	events        []Event
	sequence      uint64
}

// NewState constructs an empty control state with an explicit clock.
func NewState(now func() time.Time) *State {
	if now == nil {
		now = time.Now
	}
	return &State{
		now:           func() time.Time { return now().UTC() },
		targets:       make(map[string]TargetVersion),
		targetHistory: make(map[string][]TargetVersion),
		expectations:  make(map[string]Expectation),
		invariances:   make(map[string]Invariance),
	}
}

func invalid(message string) error { return &ValidationError{Message: message} }

// ValidationError reports malformed control input.
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

// Apply validates and applies one control message. It never falls back
// silently: unsupported kinds/capabilities and malformed payloads are explicit
// refused/unsupported results with an audit event.
func (s *State) Apply(message Message, capabilities map[string]bool) (Result, Event, error) {
	if err := message.Validate(); err != nil {
		return Result{}, Event{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	result := Result{}
	event := Event{
		Kind:       message.Kind,
		Provenance: message.Provenance,
		Timestamp:  now,
	}
	switch message.Kind {
	case KindExpectation:
		id, _ := payloadString(message.Payload, "id")
		property, _ := payloadString(message.Payload, "property")
		description, _ := payloadString(message.Payload, "description")
		if id == "" || property == "" || description == "" {
			result = refuse("expectation requires id, property, and description")
			break
		}
		if _, ok := s.expectations[id]; !ok && len(s.expectations) >= maxTrackedItems {
			result = refuse("expectation limit reached")
			break
		}
		version := uint64(1)
		if existing, ok := s.expectations[id]; ok {
			version = existing.Version + 1
		}
		s.expectations[id] = Expectation{
			ID: id, Property: property, Description: description, Payload: cloneMap(message.Payload),
			Version: version, Provenance: message.Provenance, UpdatedAt: now,
		}
		result = Result{Outcome: OutcomeRecorded, Hook: "expectation", Version: version}
	case KindInvariance:
		id, _ := payloadString(message.Payload, "id")
		property, _ := payloadString(message.Payload, "property")
		if id == "" || property == "" {
			result = refuse("invariance requires id and property")
			break
		}
		if _, ok := s.invariances[id]; !ok && len(s.invariances) >= maxTrackedItems {
			result = refuse("invariance limit reached")
			break
		}
		value := cloneAny(message.Payload["value"])
		version := uint64(1)
		if existing, ok := s.invariances[id]; ok {
			version = existing.Version + 1
		}
		s.invariances[id] = Invariance{
			ID: id, Property: property, Value: value, Version: version,
			Provenance: message.Provenance, UpdatedAt: now,
		}
		result = Result{Outcome: OutcomeRecorded, Hook: "invariance", Version: version}
	case KindRoleUpdate:
		name, _ := payloadString(message.Payload, "name")
		definition, _ := payloadString(message.Payload, "definition")
		if name == "" || definition == "" {
			result = refuse("role update requires name and definition")
			break
		}
		version := uint64(1)
		if s.role.Name != "" {
			version = s.role.Version + 1
			s.roleHistory = appendBounded(s.roleHistory, cloneRole(s.role), maxHistoryPerKey)
		}
		s.role = RoleVersion{Name: name, Definition: definition, Version: version, Provenance: message.Provenance, UpdatedAt: now}
		result = Result{Outcome: OutcomeRecorded, Hook: "role", Version: version}
	case KindControlTarget:
		name, _ := payloadString(message.Payload, "name")
		value, _ := payloadString(message.Payload, "value")
		hook, _ := payloadString(message.Payload, "hook")
		if name == "" || value == "" {
			result = refuse("control target requires name and value")
			break
		}
		if hook != "" && !capabilities[hook] {
			result = Result{Outcome: OutcomeUnsupported, Hook: hook, Reason: "control hook is unsupported by this runtime/profile"}
			break
		}
		if _, ok := s.targets[name]; !ok && len(s.targets) >= maxTrackedItems {
			result = refuse("control target limit reached")
			break
		}
		version := uint64(1)
		if existing, ok := s.targets[name]; ok {
			version = existing.Version + 1
			s.targetHistory[name] = appendBounded(s.targetHistory[name], cloneTarget(existing), maxHistoryPerKey)
		}
		s.targets[name] = TargetVersion{Name: name, Value: value, Hook: hook, Version: version, Provenance: message.Provenance, UpdatedAt: now}
		result = Result{Outcome: OutcomeRecorded, Hook: "control_target", Version: version}
	case KindIntervention:
		hook, _ := payloadString(message.Payload, "hook")
		if hook != "" && !capabilities[hook] {
			result = Result{Outcome: OutcomeUnsupported, Hook: hook, Reason: "intervention hook is unsupported by this runtime/profile"}
			break
		}
		reason, _ := payloadString(message.Payload, "reason")
		if reason == "" {
			result = refuse("intervention requires reason")
			break
		}
		// No actuation boundary is implemented here; recording an applied
		// outcome without an effect would misstate the audit result.
		result = Result{Outcome: OutcomeUnsupported, Hook: hook, Reason: "intervention has no supported actuation effect; nothing was applied"}
	case KindMissionContext:
		intent, _ := payloadString(message.Payload, "intent")
		role, _ := payloadString(message.Payload, "role")
		notes, _ := payloadString(message.Payload, "notes")
		if intent == "" && role == "" {
			result = refuse("mission_context requires intent or role")
			break
		}
		version := s.mission.Version + 1
		s.mission = MissionContext{Intent: intent, Role: role, Notes: notes, Version: version, Provenance: message.Provenance, UpdatedAt: now}
		result = Result{Outcome: OutcomeRecorded, Hook: "mission_context", Version: version}
	case KindFallback, KindAbort:
		result = Result{Outcome: OutcomeUnsupported, Hook: string(message.Kind), Reason: "fallback/abort effects are applied by session containment hooks, not control.State"}
	default:
		result = Result{Outcome: OutcomeUnsupported, Reason: "unsupported control message kind"}
	}
	event.Outcome = result.Outcome
	event.Hook = result.Hook
	event.Reason = result.Reason
	event = s.appendEventLocked(event)
	return result, event, nil
}

// RecordExternalAction appends an audit event for a control action whose effect
// is implemented by session containment (fallback/abort), preserving the
// control event timeline without claiming control.State performed the effect.
func (s *State) RecordExternalAction(kind Kind, hook, reason string, provenance engine.Provenance, outcome Outcome) Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	event := Event{
		Kind: kind, Outcome: outcome, Hook: hook, Reason: reason, Provenance: provenance, Timestamp: s.now(),
	}
	return s.appendEventLocked(event)
}

func (s *State) appendEventLocked(event Event) Event {
	s.sequence++
	event.Sequence = s.sequence
	s.events = appendBounded(s.events, event, maxAuditEvents)
	return event
}

func appendBounded[T any](values []T, value T, limit int) []T {
	values = append(values, value)
	if len(values) > limit {
		values = slices.Clone(values[len(values)-limit:])
	}
	return values
}

func refuse(reason string) Result {
	return Result{Outcome: OutcomeRefused, Reason: reason}
}

func payloadString(payload map[string]any, key string) (string, bool) {
	value, ok := payload[key]
	if !ok {
		return "", false
	}
	text, ok := value.(string)
	return text, ok
}

// Role returns the current role definition.
func (s *State) Role() RoleVersion {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneRole(s.role)
}

// RoleHistory returns prior role versions in order.
func (s *State) RoleHistory() []RoleVersion {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]RoleVersion, len(s.roleHistory))
	for i, role := range s.roleHistory {
		result[i] = cloneRole(role)
	}
	return result
}

// RollbackRole restores a prior role version as a new revision.
func (s *State) RollbackRole(version uint64, provenance engine.Provenance) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, role := range s.roleHistory {
		if role.Version != version {
			continue
		}
		if s.role.Name != "" {
			s.roleHistory = appendBounded(s.roleHistory, cloneRole(s.role), maxHistoryPerKey)
		}
		restored := cloneRole(role)
		restored.Version = s.role.Version + 1
		restored.Provenance = provenance
		restored.UpdatedAt = s.now()
		s.role = restored
		result := Result{Outcome: OutcomeRecorded, Hook: "role.rollback", Version: restored.Version}
		s.appendEventLocked(Event{
			Kind: Kind("runtime.role.rollback"), Outcome: result.Outcome, Hook: result.Hook,
			Reason: fmt.Sprintf("restored role version %d", version), Provenance: provenance, Timestamp: s.now(),
		})
		return result, nil
	}
	result := Result{Outcome: OutcomeRefused, Hook: "role.rollback", Reason: "role version not found"}
	s.appendEventLocked(Event{
		Kind: Kind("runtime.role.rollback"), Outcome: result.Outcome, Hook: result.Hook,
		Reason: result.Reason, Provenance: provenance, Timestamp: s.now(),
	})
	return result, nil
}

// Target returns one current target and whether it exists.
func (s *State) Target(name string) (TargetVersion, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	target, ok := s.targets[name]
	return cloneTarget(target), ok
}

// TargetHistory returns prior versions of a target.
func (s *State) TargetHistory(name string) []TargetVersion {
	s.mu.Lock()
	defer s.mu.Unlock()
	history := s.targetHistory[name]
	result := make([]TargetVersion, len(history))
	for i, target := range history {
		result[i] = cloneTarget(target)
	}
	return result
}

// RollbackTarget restores a prior target version as a new revision.
func (s *State) RollbackTarget(name string, version uint64, provenance engine.Provenance) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, target := range s.targetHistory[name] {
		if target.Version != version {
			continue
		}
		if current, ok := s.targets[name]; ok {
			s.targetHistory[name] = appendBounded(s.targetHistory[name], cloneTarget(current), maxHistoryPerKey)
		}
		restored := cloneTarget(target)
		restored.Version = s.targets[name].Version + 1
		restored.Provenance = provenance
		restored.UpdatedAt = s.now()
		s.targets[name] = restored
		result := Result{Outcome: OutcomeRecorded, Hook: "control_target.rollback", Version: restored.Version}
		s.appendEventLocked(Event{
			Kind: Kind("runtime.control_target.rollback"), Outcome: result.Outcome, Hook: result.Hook,
			Reason: fmt.Sprintf("restored target %q version %d", name, version), Provenance: provenance, Timestamp: s.now(),
		})
		return result, nil
	}
	result := Result{Outcome: OutcomeRefused, Hook: "control_target.rollback", Reason: "target version not found"}
	s.appendEventLocked(Event{
		Kind: Kind("runtime.control_target.rollback"), Outcome: result.Outcome, Hook: result.Hook,
		Reason: result.Reason, Provenance: provenance, Timestamp: s.now(),
	})
	return result, nil
}

// Expectation returns one stored expectation.
func (s *State) Expectation(id string) (Expectation, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.expectations[id]
	if !ok {
		return Expectation{}, false
	}
	value.Payload = cloneMap(value.Payload)
	return value, true
}

// Invariance returns one stored invariance.
func (s *State) Invariance(id string) (Invariance, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.invariances[id]
	if !ok {
		return Invariance{}, false
	}
	value.Value = cloneAny(value.Value)
	return value, true
}

// Mission returns the current human mission context.
func (s *State) Mission() MissionContext {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mission
}

// Events returns control audit events in order.
func (s *State) Events() []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.events)
}

// Snapshot captures control state for rollback.
func (s *State) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	targets := make(map[string]TargetVersion, len(s.targets))
	for name, target := range s.targets {
		targets[name] = cloneTarget(target)
	}
	targetHistory := make(map[string][]TargetVersion, len(s.targetHistory))
	for name, history := range s.targetHistory {
		cloned := make([]TargetVersion, len(history))
		for i, target := range history {
			cloned[i] = cloneTarget(target)
		}
		targetHistory[name] = cloned
	}
	expectations := make(map[string]Expectation, len(s.expectations))
	for id, expectation := range s.expectations {
		expectation.Payload = cloneMap(expectation.Payload)
		expectations[id] = expectation
	}
	invariances := make(map[string]Invariance, len(s.invariances))
	for id, invariance := range s.invariances {
		invariance.Value = cloneAny(invariance.Value)
		invariances[id] = invariance
	}
	roleHistory := make([]RoleVersion, len(s.roleHistory))
	for i, role := range s.roleHistory {
		roleHistory[i] = cloneRole(role)
	}
	return Snapshot{
		Role: cloneRole(s.role), RoleHistory: roleHistory,
		Targets: targets, TargetHistory: targetHistory,
		Expectations: expectations, Invariances: invariances,
		Mission: s.mission, Events: slices.Clone(s.events), Sequence: s.sequence,
	}
}

// Restore replaces control state from a snapshot. It validates snapshot
// bounds and keeps the audit sequence monotonic so restored state cannot
// reissue an already-used event sequence.
func (s *State) Restore(snapshot Snapshot) error {
	var maxEventSeq uint64
	for _, event := range snapshot.Events {
		if event.Sequence > maxEventSeq {
			maxEventSeq = event.Sequence
		}
	}
	if snapshot.Sequence < maxEventSeq {
		return fmt.Errorf("control: snapshot sequence %d precedes event sequence %d", snapshot.Sequence, maxEventSeq)
	}
	if len(snapshot.Targets) > maxTrackedItems || len(snapshot.Expectations) > maxTrackedItems ||
		len(snapshot.Invariances) > maxTrackedItems || len(snapshot.RoleHistory) > maxHistoryPerKey ||
		len(snapshot.Events) > maxAuditEvents {
		return fmt.Errorf("control: snapshot exceeds collection bounds")
	}
	targetHistoryEntries := 0
	for _, history := range snapshot.TargetHistory {
		if len(history) > maxHistoryPerKey {
			return fmt.Errorf("control: snapshot target history exceeds bounds")
		}
		targetHistoryEntries += len(history)
		if targetHistoryEntries > maxTrackedItems*maxHistoryPerKey {
			return fmt.Errorf("control: snapshot target history exceeds bounds")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sequence < snapshot.Sequence {
		s.sequence = snapshot.Sequence
	}
	s.role = cloneRole(snapshot.Role)
	s.roleHistory = make([]RoleVersion, len(snapshot.RoleHistory))
	for i, role := range snapshot.RoleHistory {
		s.roleHistory[i] = cloneRole(role)
	}
	s.targets = make(map[string]TargetVersion, len(snapshot.Targets))
	for name, target := range snapshot.Targets {
		s.targets[name] = cloneTarget(target)
	}
	s.targetHistory = make(map[string][]TargetVersion, len(snapshot.TargetHistory))
	for name, history := range snapshot.TargetHistory {
		cloned := make([]TargetVersion, len(history))
		for i, target := range history {
			cloned[i] = cloneTarget(target)
		}
		s.targetHistory[name] = cloned
	}
	s.expectations = make(map[string]Expectation, len(snapshot.Expectations))
	for id, expectation := range snapshot.Expectations {
		expectation.Payload = cloneMap(expectation.Payload)
		s.expectations[id] = expectation
	}
	s.invariances = make(map[string]Invariance, len(snapshot.Invariances))
	for id, invariance := range snapshot.Invariances {
		invariance.Value = cloneAny(invariance.Value)
		s.invariances[id] = invariance
	}
	s.mission = snapshot.Mission
	merged := make(map[uint64]Event, len(snapshot.Events)+len(s.events))
	for _, event := range snapshot.Events {
		merged[event.Sequence] = event
	}
	for _, event := range s.events {
		merged[event.Sequence] = event
	}
	events := make([]Event, 0, len(merged))
	for _, event := range merged {
		events = append(events, event)
	}
	slices.SortFunc(events, func(a, b Event) int { return cmp.Compare(a.Sequence, b.Sequence) })
	if len(events) > maxAuditEvents {
		events = events[len(events)-maxAuditEvents:]
	}
	s.events = events
	return nil
}

// SupportedHooks reports the runtime-local control hooks available for a
// model descriptor. Steering is additionally capability-gated on open/deep
// profiles that declare it.
func SupportedHooks(descriptor engine.ModelDescriptor) []string {
	// Only hooks with an implemented runtime-local effect/record are declared:
	// intervention has no actuation boundary yet and is intentionally omitted so
	// manifests do not advertise it as applied.
	hooks := []string{
		"expectation", "invariance", "role", "control_target",
		"fallback", "abort", "mission_context",
	}
	if descriptor.Profile.AllowsDeepHooks() {
		for _, capability := range descriptor.Capabilities {
			if capability.Kind == engine.CapabilitySteering && capability.HookKind == engine.DeepHookSteering &&
				capability.Declared == engine.AvailabilityAvailable {
				hooks = append(hooks, "steering")
				break
			}
		}
	}
	return hooks
}

func cloneRole(role RoleVersion) RoleVersion { return role }

func cloneTarget(target TargetVersion) TargetVersion { return target }

func cloneMap(values map[string]any) map[string]any {
	if values == nil {
		return nil
	}
	result := make(map[string]any, len(values))
	for key, value := range values {
		result[key] = cloneAny(value)
	}
	return result
}

func cloneAny(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneMap(typed)
	case []any:
		cloned := make([]any, len(typed))
		for i, entry := range typed {
			cloned[i] = cloneAny(entry)
		}
		return cloned
	case []byte:
		return slices.Clone(typed)
	case map[string]string:
		cloned := make(map[string]string, len(typed))
		for key, entry := range typed {
			cloned[key] = entry
		}
		return cloned
	case []string:
		return slices.Clone(typed)
	default:
		return value
	}
}
