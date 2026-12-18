package linkport

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/LatentLink/linkport/contract"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
)

// Emit maps an endpoint event into the host's single fan-in telemetry hub and
// optionally forwards the original event to an external exporter. Endpoint
// events are never mirrored back as runtime events, avoiding duplicate paths.
func (a *Adapter) Emit(ctx context.Context, event contract.EventEnvelope) error {
	if err := engine.ContextError(ctx, "event_sink"); err != nil {
		return a.mapEngineError("event_sink", "EVENT_SINK_ERROR", err)
	}
	timestamp := time.Time{}
	if event.Timestamp != "" {
		parsed, err := time.Parse(time.RFC3339, event.Timestamp)
		if err != nil {
			return a.newError(contract.ErrorCategoryMalformedInput, "INVALID_EVENT",
				"endpoint event timestamp is not RFC3339", "event_sink", false, err)
		}
		timestamp = parsed
	}
	mapped := runtime.TelemetryEvent{
		EventID:       event.EventID,
		EventType:     event.EventType,
		Severity:      event.Severity,
		Source:        runtime.TelemetrySourceEndpoint,
		AdaptorID:     event.AdaptorID,
		AgentID:       event.AgentID,
		SessionID:     engine.SessionID(derefString(event.SessionID)),
		CorrelationID: derefString(event.CorrelationID),
		OperationID:   derefString(event.OperationID),
		ServiceID:     derefString(event.ServiceID),
		Timebase:      derefString(event.Timebase),
		Timestamp:     timestamp,
		Visibility:    event.Visibility,
		Mode:          event.Mode,
		ContextRef:    a.host.RedactString(derefString(event.Provenance.ContextRef)),
		Confidence:    cloneFloat(event.Provenance.Confidence),
		Provenance: engine.Provenance{
			Source:  a.host.RedactString(event.Provenance.Source),
			Version: a.host.RedactString(derefString(event.Provenance.Version)),
		},
		Payload: event.Payload,
	}
	if _, err := a.host.Telemetry().Record(mapped); err != nil {
		return a.newError(contract.ErrorCategoryMalformedInput, "INVALID_EVENT",
			err.Error(), "event_sink", false, err)
	}
	if a.eventExporter != nil {
		forwarded := event
		forwarded.EventID = a.host.RedactString(event.EventID)
		forwarded.EventType = a.host.RedactString(event.EventType)
		forwarded.Severity = a.host.RedactString(event.Severity)
		forwarded.Mode = a.host.RedactString(event.Mode)
		forwarded.AdaptorID = a.host.RedactString(event.AdaptorID)
		forwarded.AgentID = a.host.RedactString(event.AgentID)
		forwarded.SessionID = redactStringPointer(a.host, event.SessionID)
		forwarded.CorrelationID = redactStringPointer(a.host, event.CorrelationID)
		forwarded.OperationID = redactStringPointer(a.host, event.OperationID)
		forwarded.ServiceID = redactStringPointer(a.host, event.ServiceID)
		forwarded.Timebase = redactStringPointer(a.host, event.Timebase)
		forwarded.Payload = a.host.RedactMap(event.Payload)
		forwarded.Provenance.Source = a.host.RedactString(event.Provenance.Source)
		forwarded.Provenance.Version = redactStringPointer(a.host, event.Provenance.Version)
		forwarded.Provenance.ContextRef = redactStringPointer(a.host, event.Provenance.ContextRef)
		if err := a.eventExporter.Emit(ctx, forwarded); err != nil {
			return a.mapCallbackError("event_sink", "EVENT_EXPORT_ERROR", err)
		}
	}
	return nil
}

// ApplyControl maps a Linkport LocalControlPort ControlMessage onto a runtime
// session control request. The endpoint's LocalControlPort remains the
// northbound queue; an external controller/component supplies the drained
// message and target session.
func (a *Adapter) ApplyControl(ctx context.Context, session runtime.SessionRef, message contract.ControlMessage) (runtime.ControlResult, error) {
	ref, err := a.validateSessionRef(session)
	if err != nil {
		return runtime.ControlResult{}, err
	}
	target, err := a.host.OpenSession(ctx, ref)
	if err != nil {
		return runtime.ControlResult{}, a.mapEngineError("control", "CONTROL_ERROR", err)
	}
	result, err := target.ApplyControlForModel(ctx, runtime.ControlMessage{
		ID:         message.MessageID,
		Kind:       mapControlKind(message.Kind),
		Payload:    message.Payload,
		Provenance: engine.Provenance{Source: message.Provenance.Source, Version: message.Provenance.Version},
	}, a.model)
	if err != nil {
		return result, a.mapEngineError("control", "CONTROL_ERROR", err)
	}
	return result, nil
}

// ApplyContainment maps a Linkport ContainmentRequest onto reversible runtime
// containment (cancel active work, reject new work, block egress) without
// destroying local data; Linkport's request has no quarantine flag, so the
// default is reversible containment. Destructive quarantine/wipe remains an
// explicit runtime/operator action.
func (a *Adapter) ApplyContainment(ctx context.Context, session runtime.SessionRef, request contract.ContainmentRequest) error {
	provenance := engine.Provenance{Source: request.Provenance.Source, Version: request.Provenance.Version}
	sessionID := strings.TrimSpace(string(session.SessionID))
	ref, err := a.validateSessionRef(session)
	if err != nil {
		return err
	}
	if requestedScope := strings.TrimSpace(request.Scope); requestedScope != "" && requestedScope != a.sessionScope {
		return a.newError(contract.ErrorCategoryMalformedInput, "CONTAINMENT_SCOPE_MISMATCH",
			fmt.Sprintf("containment scope %q does not match adapter scope %q", requestedScope, a.sessionScope),
			"containment", false, nil)
	}
	if sessionID == "" {
		if err := a.host.ContainScope(ctx, a.sessionScope, request.Reason, provenance); err != nil {
			return a.mapEngineError("containment", "CONTAINMENT_ERROR", err)
		}
		return nil
	}
	target, err := a.host.OpenSession(ctx, ref)
	if err != nil {
		return a.mapEngineError("containment", "CONTAINMENT_ERROR", err)
	}
	if err := target.Contain(ctx, request.Reason, provenance); err != nil {
		return a.mapEngineError("containment", "CONTAINMENT_ERROR", err)
	}
	return nil
}

// ContainContainment is the optional southbound Linkport ContainmentProvider
// hook: it maps endpoint containment to reversible runtime containment using
// the adapter's configured agent scope (empty request.Scope) or a matching
// explicit scope. It refuses cross-agent scopes.
func (a *Adapter) ContainContainment(ctx context.Context, request contract.ContainmentRequest) error {
	return a.ApplyContainment(ctx, runtime.SessionRef{}, request)
}

// ReleaseContainment is the optional southbound ContainmentProvider release
// hook: it releases reversible scope containment while preserving runtime
// state. Fail-closed trust/data quarantine guards still apply.
func (a *Adapter) ReleaseContainment(ctx context.Context, request contract.ContainmentRequest) error {
	scope := strings.TrimSpace(request.Scope)
	if scope == "" {
		scope = a.sessionScope
	}
	if scope != a.sessionScope {
		return a.newError(contract.ErrorCategoryMalformedInput, "CONTAINMENT_SCOPE_MISMATCH",
			fmt.Sprintf("containment release scope %q does not match adapter scope %q", scope, a.sessionScope),
			"containment", false, nil)
	}
	provenance := engine.Provenance{Source: request.Provenance.Source, Version: request.Provenance.Version}
	if err := a.host.ReleaseScope(ctx, scope, request.Reason, provenance); err != nil {
		return a.mapEngineError("containment", "CONTAINMENT_RELEASE_ERROR", err)
	}
	return nil
}

// ApplyFallback maps a Linkport FallbackRequest onto runtime fallback mode.
func (a *Adapter) ApplyFallback(ctx context.Context, session runtime.SessionRef, request contract.FallbackRequest) error {
	ref, err := a.validateSessionRef(session)
	if err != nil {
		return err
	}
	target, err := a.host.OpenSession(ctx, ref)
	if err != nil {
		return a.mapEngineError("containment", "CONTAINMENT_ERROR", err)
	}
	if err := target.Fallback(ctx, request.Reason, engine.Provenance{Source: request.Provenance.Source, Version: request.Provenance.Version}); err != nil {
		return a.mapEngineError("containment", "CONTAINMENT_ERROR", err)
	}
	return nil
}

// ApplyFailureSignal records an externally supplied failure signal in the
// runtime session timeline without inferring containment policy.
func (a *Adapter) ApplyFailureSignal(ctx context.Context, session runtime.SessionRef, signal contract.FailureSignal) error {
	ref, err := a.validateSessionRef(session)
	if err != nil {
		return err
	}
	target, err := a.host.OpenSession(ctx, ref)
	if err != nil {
		return a.mapEngineError("containment", "CONTAINMENT_ERROR", err)
	}
	if err := target.RecordFailureSignal(ctx, runtime.FailureSignal{
		SignalID:   signal.SignalID,
		SignalType: signal.SignalType,
		Message:    signal.Message,
		Details:    signal.Details,
		Provenance: engine.Provenance{Source: signal.Provenance.Source, Version: signal.Provenance.Version},
	}); err != nil {
		return a.mapEngineError("containment", "CONTAINMENT_ERROR", err)
	}
	return nil
}

// validateSessionRef resolves defaults and rejects cross-agent scopes: one
// binding owns exactly one configured agent scope.
func (a *Adapter) validateSessionRef(session runtime.SessionRef) (runtime.SessionRef, error) {
	scope := strings.TrimSpace(session.Scope)
	if scope != "" && scope != a.sessionScope {
		return runtime.SessionRef{}, a.newError(contract.ErrorCategoryMalformedInput, "SESSION_SCOPE_MISMATCH",
			fmt.Sprintf("session scope %q does not match adapter scope %q", scope, a.sessionScope),
			"session", false, nil)
	}
	sessionID := strings.TrimSpace(string(session.SessionID))
	if sessionID == "" {
		sessionID = string(a.memoryRef.SessionID)
	}
	return runtime.SessionRef{SessionID: engine.SessionID(sessionID), Scope: a.sessionScope}, nil
}

func mapControlKind(kind string) runtime.ControlKind {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "expectation":
		return runtime.ControlKindExpectation
	case "invariance":
		return runtime.ControlKindInvariance
	case "role", "role_update", "role.update":
		return runtime.ControlKindRoleUpdate
	case "control_target", "control_target_set", "control_target.set":
		return runtime.ControlKindControlTarget
	case "intervention":
		return runtime.ControlKindIntervention
	case "fallback":
		return runtime.ControlKindFallback
	case "abort":
		return runtime.ControlKindAbort
	case "mission_context", "mission_context_set", "mission_context.set":
		return runtime.ControlKindMissionContext
	default:
		return runtime.ControlKind(strings.ToLower(strings.TrimSpace(kind)))
	}
}

func redactStringPointer(host *runtime.Host, value *string) *string {
	if value == nil {
		return nil
	}
	return new(host.RedactString(*value))
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
