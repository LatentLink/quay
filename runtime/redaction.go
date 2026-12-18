package runtime

import (
	"context"
	"errors"
	"slices"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/control"
	"github.com/LatentLink/quay/runtime/security"
)

// RegisterSecret registers a secret value in the dedicated boundary for
// context/prompt/output/telemetry/log redaction.
func (h *Host) RegisterSecret(name, value string) error {
	return h.secrets.Store(name, value)
}

// SecretNames returns configured secret names only (never values).
func (h *Host) SecretNames() []string { return h.secrets.Names() }

// RedactString redacts registered secret values from text.
func (h *Host) RedactString(value string) string { return h.redactor.RedactString(value) }

// RedactMap returns a deep-copied map with sensitive keys and registered secret
// values redacted.
func (h *Host) RedactMap(values map[string]any) map[string]any {
	return h.redactor.RedactMap(values)
}

func (h *Host) redactContextEntry(entry ContextEntry) ContextEntry {
	entry = cloneContextEntry(entry)
	entry.Key = h.redactString(entry.Key)
	entry.SourcePeer = h.redactString(entry.SourcePeer)
	entry.Provenance.Source = h.redactString(entry.Provenance.Source)
	entry.Provenance.Version = h.redactString(entry.Provenance.Version)
	entry.Provenance.Digest = h.redactString(entry.Provenance.Digest)
	entry.Provenance.Notes = h.redactString(entry.Provenance.Notes)
	for i := range entry.Parts {
		entry.Parts[i] = h.redactInputPart(entry.Parts[i])
	}
	return entry
}

func (h *Host) redactInputPart(part engine.InputPart) engine.InputPart {
	part.Text = h.redactString(part.Text)
	part.Name = h.redactString(part.Name)
	part.MIMEType = h.redactString(part.MIMEType)
	if part.Modality == engine.ModalityText && part.Data != nil {
		part.Data = []byte(h.redactString(string(part.Data)))
	}
	return part
}

func (h *Host) redactInput(input engine.Input) engine.Input {
	parts := make([]engine.InputPart, len(input.Parts))
	for i, part := range input.Parts {
		parts[i] = h.redactInputPart(part)
	}
	input.Parts = parts
	return input
}

func (h *Host) redactMessage(message engine.Message) engine.Message {
	message.Role = h.redactString(message.Role)
	parts := make([]engine.InputPart, len(message.Parts))
	for i, part := range message.Parts {
		parts[i] = h.redactInputPart(part)
	}
	message.Parts = parts
	message.Provenance = h.redactProvenance(message.Provenance)
	return message
}

func (h *Host) redactGenerateRequest(request engine.GenerateRequest) (engine.GenerateRequest, []string) {
	clamps := make([]string, 0, 3)
	messages := make([]engine.Message, len(request.Context))
	for i, message := range request.Context {
		redacted := h.redactMessage(message)
		if !messageEqual(message, redacted) {
			clamps = appendUnique(clamps, "context")
		}
		messages[i] = redacted
	}
	request.Context = messages
	redactedInput := h.redactInput(request.Input)
	if !inputEqual(request.Input, redactedInput) {
		clamps = appendUnique(clamps, "input")
	}
	request.Input = redactedInput
	redactedProvenance := h.redactProvenance(request.Provenance)
	if request.Provenance != redactedProvenance {
		clamps = appendUnique(clamps, "provenance")
	}
	request.Provenance = redactedProvenance
	if messagesHaveOpaqueNonText(request.Context) || inputHasOpaqueNonText(request.Input) {
		clamps = appendUnique(clamps, "non_text_data_not_redacted")
	}
	return request, clamps
}

func inputHasOpaqueNonText(input engine.Input) bool {
	for _, part := range input.Parts {
		if part.Modality != engine.ModalityText && len(part.Data) > 0 {
			return true
		}
	}
	return false
}

func messagesHaveOpaqueNonText(messages []engine.Message) bool {
	for _, message := range messages {
		for _, part := range message.Parts {
			if part.Modality != engine.ModalityText && len(part.Data) > 0 {
				return true
			}
		}
	}
	return false
}

func (h *Host) redactTokenizeInput(input engine.Input) (engine.Input, []string) {
	redacted := h.redactInput(input)
	clamps := make([]string, 0, 2)
	if !inputEqual(input, redacted) {
		clamps = append(clamps, "input")
	}
	if inputHasOpaqueNonText(input) {
		clamps = appendUnique(clamps, "non_text_data_not_redacted")
	}
	if len(clamps) == 0 {
		return redacted, nil
	}
	return redacted, clamps
}

func (h *Host) redactTemplateMessages(messages []engine.Message) ([]engine.Message, []string) {
	redacted := make([]engine.Message, len(messages))
	changed := false
	for i, message := range messages {
		redacted[i] = h.redactMessage(message)
		if !messageEqual(message, redacted[i]) {
			changed = true
		}
	}
	clamps := make([]string, 0, 2)
	if changed {
		clamps = append(clamps, "context")
	}
	if messagesHaveOpaqueNonText(messages) {
		clamps = appendUnique(clamps, "non_text_data_not_redacted")
	}
	if len(clamps) == 0 {
		return redacted, nil
	}
	return redacted, clamps
}

func redactionDegradation(clamps []string) engine.DegradationRecord {
	policy := "secret_redaction"
	reason := "secret redaction mutated input/context before engine execution"
	textMutation := false
	for _, clamp := range clamps {
		if clamp != "non_text_data_not_redacted" {
			textMutation = true
			break
		}
	}
	if !textMutation {
		policy = "non_text_redaction_boundary"
		reason = "non-text input bytes are opaque and not string-redacted; avoid placing secrets in binary inputs"
	}
	return engine.DegradationRecord{
		Policy: policy, Clamps: slices.Clone(clamps), Reason: reason,
	}
}

func (h *Host) emitRedactionDegradation(session *Session, path string, requestID engine.RequestID, provenance engine.Provenance, clamps []string) {
	if len(clamps) == 0 {
		return
	}
	degradation := redactionDegradation(clamps)
	payload := map[string]any{
		"path": path, "policy": degradation.Policy,
		"clamps": slices.Clone(clamps), "reason": degradation.Reason,
	}
	event := TelemetryEvent{
		EventType: "redaction_degradation", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
		RequestID: requestID, Provenance: provenance, Payload: payload,
	}
	if session != nil {
		session.emitSessionTelemetry(event)
		return
	}
	h.emit(event)
}

func appendUnique(values []string, value string) []string {
	if slices.Contains(values, value) {
		return values
	}
	return append(values, value)
}

func inputEqual(a, b engine.Input) bool {
	if len(a.Parts) != len(b.Parts) {
		return false
	}
	for i := range a.Parts {
		if !inputPartEqual(a.Parts[i], b.Parts[i]) {
			return false
		}
	}
	return true
}

func inputPartEqual(a, b engine.InputPart) bool {
	return a.Modality == b.Modality && a.Text == b.Text && a.Name == b.Name &&
		a.MIMEType == b.MIMEType && string(a.Data) == string(b.Data)
}

func messageEqual(a, b engine.Message) bool {
	if a.Role != b.Role || a.Provenance != b.Provenance || len(a.Parts) != len(b.Parts) {
		return false
	}
	for i := range a.Parts {
		if !inputPartEqual(a.Parts[i], b.Parts[i]) {
			return false
		}
	}
	return true
}

func cloneContextEntry(entry ContextEntry) ContextEntry {
	entry.Parts = slices.Clone(entry.Parts)
	for i := range entry.Parts {
		entry.Parts[i].Data = slices.Clone(entry.Parts[i].Data)
	}
	if entry.Confidence != nil {
		entry.Confidence = new(*entry.Confidence)
	}
	return entry
}

func (h *Host) redactContextAssembly(assembly ContextAssembly) ContextAssembly {
	for i := range assembly.Messages {
		assembly.Messages[i].Provenance = redactProvenance(h.redactor, assembly.Messages[i].Provenance)
		for j := range assembly.Messages[i].Parts {
			assembly.Messages[i].Parts[j] = h.redactInputPart(assembly.Messages[i].Parts[j])
		}
	}
	for i := range assembly.KeptEntries {
		assembly.KeptEntries[i] = h.redactContextEntry(assembly.KeptEntries[i])
	}
	for i := range assembly.Degradation {
		assembly.Degradation[i].Reason = h.redactString(assembly.Degradation[i].Reason)
	}
	return assembly
}

// RedactError redacts registered secrets from an arbitrary error text while
// preserving context cancellation identity and structured engine errors.
func (h *Host) RedactError(err error) error {
	if err == nil {
		return nil
	}
	if engineErr, ok := engine.AsError(err); ok {
		return h.redactEngineError(engineErr)
	}
	text := err.Error()
	redacted := h.redactString(text)
	if redacted == text {
		return err
	}
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return errors.New(redacted)
	}
}

func (h *Host) mapError(op string, err error) *engine.Error {
	return h.redactEngineError(engine.MapError(op, err))
}

func (h *Host) redactEngineError(err *engine.Error) *engine.Error {
	if err == nil {
		return nil
	}
	copyErr := *err
	copyErr.Message = h.redactString(copyErr.Message)
	if copyErr.Details != nil {
		details := make(map[string]string, len(copyErr.Details))
		for key, value := range copyErr.Details {
			details[key] = h.redactString(value)
		}
		copyErr.Details = details
	}
	if copyErr.Cause != nil {
		causeText := copyErr.Cause.Error()
		redacted := h.redactString(causeText)
		if redacted != causeText {
			switch {
			case errors.Is(copyErr.Cause, context.Canceled):
				copyErr.Cause = context.Canceled
			case errors.Is(copyErr.Cause, context.DeadlineExceeded):
				copyErr.Cause = context.DeadlineExceeded
			default:
				copyErr.Cause = errors.New(redacted)
			}
		}
	}
	return &copyErr
}

func (h *Host) redactMemoryArtifact(artifact MemoryArtifact) MemoryArtifact {
	artifact.Key = h.redactString(artifact.Key)
	artifact.Value = []byte(h.redactString(string(artifact.Value)))
	artifact.Provenance = h.redactProvenance(artifact.Provenance)
	artifact.SourcePeer = h.redactString(artifact.SourcePeer)
	artifact.ContextRef = h.redactString(artifact.ContextRef)
	artifact.Validation = h.redactString(artifact.Validation)
	artifact.Limitations = slices.Clone(artifact.Limitations)
	for i := range artifact.Limitations {
		artifact.Limitations[i] = h.redactString(artifact.Limitations[i])
	}
	if artifact.Representation != nil {
		meta := *artifact.Representation
		meta.Subject = h.redactString(meta.Subject)
		meta.Validation = h.redactString(meta.Validation)
		meta.Limitations = slices.Clone(meta.Limitations)
		for i := range meta.Limitations {
			meta.Limitations[i] = h.redactString(meta.Limitations[i])
		}
		artifact.Representation = &meta
	}
	return artifact
}

func (h *Host) redactRole(role ControlRole) ControlRole {
	role.Name = h.redactString(role.Name)
	role.Definition = h.redactString(role.Definition)
	role.Provenance = h.redactProvenance(role.Provenance)
	return role
}

func (h *Host) redactControlEvent(event ControlEvent) ControlEvent {
	event.Reason = h.redactString(event.Reason)
	event.Provenance = h.redactProvenance(event.Provenance)
	return event
}

func (h *Host) redactContainmentEvent(event ContainmentEvent) ContainmentEvent {
	event.Reason = h.redactString(event.Reason)
	event.Details = h.RedactMap(event.Details)
	event.Provenance = h.redactProvenance(event.Provenance)
	return event
}

func (h *Host) redactControlTarget(target ControlTarget) ControlTarget {
	target.Name = h.redactString(target.Name)
	target.Value = h.redactString(target.Value)
	target.Hook = h.redactString(target.Hook)
	target.Provenance = h.redactProvenance(target.Provenance)
	return target
}

func (h *Host) redactControlExpectation(exp ControlExpectation) ControlExpectation {
	exp.Property = h.redactString(exp.Property)
	exp.Description = h.redactString(exp.Description)
	exp.Payload = h.RedactMap(exp.Payload)
	exp.Provenance = h.redactProvenance(exp.Provenance)
	return exp
}

func (h *Host) redactControlInvariance(inv ControlInvariance) ControlInvariance {
	inv.Property = h.redactString(inv.Property)
	inv.Value = h.redactRedactedValue(inv.Value)
	inv.Provenance = h.redactProvenance(inv.Provenance)
	return inv
}

func (h *Host) redactControlMission(mission ControlMission) ControlMission {
	mission.Intent = h.redactString(mission.Intent)
	mission.Role = h.redactString(mission.Role)
	mission.Notes = h.redactString(mission.Notes)
	mission.Provenance = h.redactProvenance(mission.Provenance)
	return mission
}

func (h *Host) redactControlSnapshot(snapshot ControlSnapshot) ControlSnapshot {
	snapshot.Role = h.redactRole(snapshot.Role)
	snapshot.RoleHistory = slices.Clone(snapshot.RoleHistory)
	for i := range snapshot.RoleHistory {
		snapshot.RoleHistory[i] = h.redactRole(snapshot.RoleHistory[i])
	}
	targets := make(map[string]ControlTarget, len(snapshot.Targets))
	for name, target := range snapshot.Targets {
		targets[name] = h.redactControlTarget(target)
	}
	snapshot.Targets = targets
	targetHistory := make(map[string][]ControlTarget, len(snapshot.TargetHistory))
	for name, history := range snapshot.TargetHistory {
		cloned := make([]ControlTarget, len(history))
		for i, target := range history {
			cloned[i] = h.redactControlTarget(target)
		}
		targetHistory[name] = cloned
	}
	snapshot.TargetHistory = targetHistory
	expectations := make(map[string]ControlExpectation, len(snapshot.Expectations))
	for id, exp := range snapshot.Expectations {
		expectations[id] = h.redactControlExpectation(exp)
	}
	snapshot.Expectations = expectations
	invariances := make(map[string]ControlInvariance, len(snapshot.Invariances))
	for id, inv := range snapshot.Invariances {
		invariances[id] = h.redactControlInvariance(inv)
	}
	snapshot.Invariances = invariances
	snapshot.Mission = h.redactControlMission(snapshot.Mission)
	snapshot.Events = slices.Clone(snapshot.Events)
	for i := range snapshot.Events {
		snapshot.Events[i] = h.redactControlEvent(snapshot.Events[i])
	}
	return snapshot
}

func (h *Host) redactSessionSnapshot(snapshot SessionSnapshot) SessionSnapshot {
	for i := range snapshot.Context {
		snapshot.Context[i] = h.redactContextEntry(snapshot.Context[i])
	}
	for i := range snapshot.Memory.Artifacts {
		snapshot.Memory.Artifacts[i] = h.redactMemoryArtifact(snapshot.Memory.Artifacts[i])
	}
	snapshot.Control = h.redactControlSnapshot(snapshot.Control)
	for i := range snapshot.Containment.Events {
		snapshot.Containment.Events[i] = h.redactContainmentEvent(snapshot.Containment.Events[i])
	}
	snapshot.Containment.IncidentID = h.redactString(snapshot.Containment.IncidentID)
	return snapshot
}

// ControlHooks returns the runtime-local control hooks supported for a model
// descriptor. It is the single source of truth for manifests/metadata.
func ControlHooks(descriptor engine.ModelDescriptor) []string {
	return control.SupportedHooks(descriptor)
}

func (h *Host) redactString(value string) string {
	if h.redactor == nil {
		return value
	}
	return h.redactor.RedactString(value)
}

func redactProvenance(redactor *security.Redactor, provenance engine.Provenance) engine.Provenance {
	if redactor == nil {
		return provenance
	}
	provenance.Source = redactor.RedactString(provenance.Source)
	provenance.Version = redactor.RedactString(provenance.Version)
	provenance.Digest = redactor.RedactString(provenance.Digest)
	provenance.Notes = redactor.RedactString(provenance.Notes)
	return provenance
}

func (h *Host) redactProvenance(provenance engine.Provenance) engine.Provenance {
	return redactProvenance(h.redactor, provenance)
}

// redactRedactedValue is a small helper used for invariance payload values.
func (h *Host) redactRedactedValue(value any) any {
	if h.redactor == nil {
		return value
	}
	return h.redactor.RedactValue(value)
}
