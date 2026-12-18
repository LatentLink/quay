package linkport

import (
	"context"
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
