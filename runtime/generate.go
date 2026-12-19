package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	goruntime "runtime"
	"slices"
	"sync"
	"time"

	"github.com/LatentLink/quay/engine"
	ctxstore "github.com/LatentLink/quay/runtime/contextstore"
	"github.com/LatentLink/quay/runtime/measure"
)

// Generate runs a non-streaming generation request through the selected engine
// adapter.
func (h *Host) Generate(ctx context.Context, request engine.GenerateRequest) (engine.GenerationResult, error) {
	return h.generate(ctx, request, nil)
}

func (h *Host) generate(ctx context.Context, request engine.GenerateRequest, extraDegradation []engine.DegradationRecord) (result engine.GenerationResult, err error) {
	if err := engine.ContextError(ctx, "generate"); err != nil {
		return engine.GenerationResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.GenerationResult{}, err
	}
	request = h.applyPromptCacheMode(request)
	request, redactionClamps := h.redactGenerateRequest(request)
	_, entry, ok := h.lookupHandle(request.ModelHandle)
	if !ok {
		return engine.GenerationResult{}, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "generate",
			fmt.Sprintf("model handle %q is not loaded", request.ModelHandle), engine.WithDetail("handle", string(request.ModelHandle)))
	}
	if err := ensureReady(entry, "generate", request.ModelHandle); err != nil {
		return engine.GenerationResult{}, err
	}
	session, err := h.OpenSession(ctx, SessionRef{SessionID: request.Session.SessionID, Scope: request.Session.MemoryScope})
	if err != nil {
		return engine.GenerationResult{}, err
	}
	h.emitRedactionDegradation(session, "generate", request.RequestID, request.Provenance, redactionClamps)
	if err := session.ensureOperational(ctx, "generate"); err != nil {
		return engine.GenerationResult{}, err
	}
	if err := session.ValidateKVHandle(ctx, request.Session.KVHandle); err != nil {
		return engine.GenerationResult{}, err
	}
	if err := session.checkModelBinding("generate", entry.descriptor.ID); err != nil {
		return engine.GenerationResult{}, err
	}
	lease, err := h.acquireAdmission(ctx, "generate", request)
	if err != nil {
		return engine.GenerationResult{}, err
	}
	var failure *engine.Error
	failureHandle := request.ModelHandle
	failureRef := SessionRef{SessionID: request.Session.SessionID, Scope: request.Session.MemoryScope}
	failureModel := entry.descriptor.ID
	defer func() {
		if failure != nil {
			h.handleEngineFailure(context.WithoutCancel(ctx), failureModel, failureHandle, failureRef, failure)
		}
	}()
	defer lease.Release()
	accountStart := h.now()
	sessionID := request.Session.SessionID
	scope := request.Session.MemoryScope
	h.accountant.RecordStart(sessionID, scope)
	defer func() {
		outcome := measure.OutcomeCompleted
		code := ""
		usage := engine.Usage{}
		if err != nil {
			outcome = outcomeForError(err)
			code = errorCode(err)
		} else {
			usage = result.Stats.Usage
		}
		h.accountant.RecordFinish(sessionID, scope, outcome, code, usage, h.now().Sub(accountStart))
	}()
	execCtx := ctx
	if !request.Deadline.IsZero() {
		var cancel context.CancelFunc
		execCtx, cancel = context.WithDeadline(ctx, request.Deadline)
		defer cancel()
	}
	turnID, err := session.beginStep(request.Session.TurnID)
	if err != nil {
		return engine.GenerationResult{}, err
	}
	request.Session.TurnID = turnID
	session.bindModelIfUnset(entry.descriptor.ID)
	activeCtx, finishActive, err := session.beginActive(execCtx, entry.descriptor.ID, func(c context.Context) error {
		return entry.adapter.Cancel(c, engine.CancelRequest{
			RequestID: request.RequestID, ModelHandle: request.ModelHandle,
			SessionID: request.Session.SessionID, TurnID: turnID, Reason: "containment",
		})
	})
	if err != nil {
		session.finishStep(turnID, measure.OutcomeError, errorCode(err))
		session.emitGenerationOutcome("generation_error", err, request.RequestID, turnID, request.Provenance, nil)
		return engine.GenerationResult{}, err
	}
	defer finishActive()
	session.emitSessionTelemetry(TelemetryEvent{
		EventType: "generation_started", Severity: "info", Visibility: TelemetryVisibilityAgent,
		RequestID: request.RequestID, TurnID: turnID, Provenance: request.Provenance,
		Payload: map[string]any{
			"model_id": entry.descriptor.ID, "temperature": request.Config.Temperature,
			"top_p": request.Config.TopP, "top_k": request.Config.TopK, "max_tokens": request.Config.MaxTokens,
			"seed_present": request.Config.Seed != nil,
		},
	})
	result, err = entry.adapter.Generate(activeCtx, request)
	if err != nil {
		mapped := h.redactEngineError(engine.MapError("generate", err))
		session.finishStep(turnID, outcomeForError(mapped), errorCode(mapped))
		session.emitGenerationOutcome("generation_error", mapped, request.RequestID, turnID, request.Provenance, nil)
		failure = mapped
		return engine.GenerationResult{}, mapped
	}
	if err := result.Validate(); err != nil {
		mapped := h.redactEngineError(malformed("generate", "invalid generation result", err))
		session.finishStep(turnID, measure.OutcomeError, errorCode(mapped))
		session.emitGenerationOutcome("generation_error", mapped, request.RequestID, turnID, request.Provenance, nil)
		return engine.GenerationResult{}, mapped
	}
	if result.RequestID != request.RequestID || result.ModelHandle != request.ModelHandle {
		mapped := h.redactEngineError(malformed("generate", "generation result identity does not match request", nil))
		session.finishStep(turnID, measure.OutcomeError, errorCode(mapped))
		session.emitGenerationOutcome("generation_error", mapped, request.RequestID, turnID, request.Provenance, nil)
		return engine.GenerationResult{}, mapped
	}
	if result.SessionID != request.Session.SessionID || result.TurnID != request.Session.TurnID {
		mapped := h.redactEngineError(malformed("generate", "generation result session/turn does not match request", nil))
		session.finishStep(turnID, measure.OutcomeError, errorCode(mapped))
		session.emitGenerationOutcome("generation_error", mapped, request.RequestID, turnID, request.Provenance, nil)
		return engine.GenerationResult{}, mapped
	}
	if result.Stats.Applied.ModelID != entry.descriptor.ID || result.Stats.Applied.ModelVersion != entry.descriptor.Version {
		mapped := h.redactEngineError(malformed("generate", "generation result model version does not match registered model", nil))
		session.finishStep(turnID, measure.OutcomeError, errorCode(mapped))
		session.emitGenerationOutcome("generation_error", mapped, request.RequestID, turnID, request.Provenance, nil)
		return engine.GenerationResult{}, mapped
	}
	if len(extraDegradation) > 0 {
		result.Stats.Degradation = append(slices.Clone(result.Stats.Degradation), slices.Clone(extraDegradation)...)
		if err := result.Stats.Validate(); err != nil {
			mapped := h.redactEngineError(malformed("generate", "invalid generation stats after context degradation", err))
			session.finishStep(turnID, measure.OutcomeError, errorCode(mapped))
			session.emitGenerationOutcome("generation_error", mapped, request.RequestID, turnID, request.Provenance, nil)
			return engine.GenerationResult{}, mapped
		}
	}
	result.Output = h.redactString(result.Output)
	result.Provenance = h.redactProvenance(result.Provenance)
	for i := range result.Tokens {
		result.Tokens[i].Text = h.redactString(result.Tokens[i].Text)
	}
	if len(redactionClamps) > 0 {
		result.Stats.Degradation = append(result.Stats.Degradation, redactionDegradation(redactionClamps))
		if err := result.Stats.Validate(); err != nil {
			mapped := h.redactEngineError(malformed("generate", "invalid generation stats after redaction degradation", err))
			session.finishStep(turnID, measure.OutcomeError, errorCode(mapped))
			session.emitGenerationOutcome("generation_error", mapped, request.RequestID, turnID, request.Provenance, nil)
			return engine.GenerationResult{}, mapped
		}
	}
	session.finishStep(turnID, measure.OutcomeCompleted, "")
	session.emitGenerationOutcome("generation_completed", nil, request.RequestID, turnID, request.Provenance, &result)
	return result, nil
}

// GenerateWithContext is the shipped atomic context-assemble-and-generate
// path: it opens/uses the request session, assembles agent-visible context
// under the configured budget/policy with stale/tainted hygiene enabled by
// default (set KeepStale/KeepTainted to opt out), excludes evaluator-only
// entries, folds assembled messages and degradation metadata into the existing
// generate path, and returns the generation result with assembly degradation
// appended. It does not own a controller/agent loop or auto-write turns back
// into session history.
func (h *Host) GenerateWithContext(ctx context.Context, request engine.GenerateRequest, budget ContextBudget) (engine.GenerationResult, error) {
	if err := engine.ContextError(ctx, "generate_with_context"); err != nil {
		return engine.GenerationResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.GenerationResult{}, err
	}
	session, err := h.OpenSession(ctx, SessionRef{SessionID: request.Session.SessionID, Scope: request.Session.MemoryScope})
	if err != nil {
		return engine.GenerationResult{}, err
	}
	budget = h.contextBudget(budget)
	if !budget.KeepStale {
		budget.DropStale = true
	}
	if !budget.KeepTainted {
		budget.DropTainted = true
	}
	callerTokens := estimateMessagesTokens(request.Context) + ctxstore.EstimateTokens(request.Input.Parts)
	if budget.TokenLimit > 0 {
		if callerTokens >= budget.TokenLimit {
			return engine.GenerationResult{}, engine.NewError(engine.ErrCapacity, engine.CodeCapacity, "generate_with_context",
				"caller context/input consumes the configured context token budget",
				engine.WithDetail("caller_tokens", fmt.Sprintf("%d", callerTokens)),
				engine.WithDetail("token_limit", fmt.Sprintf("%d", budget.TokenLimit)))
		}
		budget.TokenLimit -= callerTokens
	}
	assembly, unresolvedRefs, err := session.AssembleContextWithRefs(ctx, budget, request.Session.ContextRefs)
	if err != nil {
		return engine.GenerationResult{}, err
	}
	unresolved := make([]string, 0, len(unresolvedRefs))
	for _, ref := range unresolvedRefs {
		unresolved = append(unresolved, session.host.redactString(string(ref)))
	}
	session.emitSessionTelemetry(TelemetryEvent{
		EventType: "context_assembled", Severity: "info", Visibility: TelemetryVisibilityAgent,
		RequestID: request.RequestID, Provenance: request.Provenance,
		Payload: map[string]any{
			"kept_tokens": assembly.KeptTokens, "discarded_tokens": assembly.DiscardedTokens,
			"filtered_tokens": assembly.FilteredTokens, "estimated": assembly.EstimatedTokenCounts,
			"degradation_count": len(assembly.Degradation), "message_count": len(assembly.Messages),
			"unresolved_refs": len(unresolved), "unresolved_context_refs": unresolved,
			"context_refs_checked": len(request.Session.ContextRefs),
		},
	})
	if len(assembly.Messages) > 0 {
		contextMessages := make([]engine.Message, 0, len(assembly.Messages)+len(request.Context))
		contextMessages = append(contextMessages, assembly.Messages...)
		contextMessages = append(contextMessages, request.Context...)
		request.Context = contextMessages
	}
	return h.generate(ctx, request, assembly.Degradation)
}

func estimateMessagesTokens(messages []engine.Message) int {
	total := 0
	for _, message := range messages {
		total += ctxstore.EstimateTokens(message.Parts)
	}
	return total
}

func (s *Session) emitGenerationOutcome(eventType string, err error, requestID engine.RequestID, turnID engine.TurnID, provenance engine.Provenance, result *engine.GenerationResult) {
	payload := map[string]any{}
	severity := "info"
	if err != nil {
		severity = "error"
		if code := errorCode(err); code != "" {
			payload["error_code"] = code
		}
		payload["outcome"] = string(outcomeForError(err))
	}
	if result != nil {
		payload["finish_reason"] = string(result.FinishReason)
		payload["input_tokens"] = result.Stats.Usage.InputTokens
		payload["output_tokens"] = result.Stats.Usage.OutputTokens
		payload["total_tokens"] = result.Stats.Usage.TotalTokens
		payload["usage_estimated"] = result.Stats.Usage.Estimated
		payload["cache_hit"] = result.Stats.Cache.PromptCacheHit
		payload["cache_reused_tokens"] = result.Stats.Cache.PromptCacheReusedTokens
		payload["degradation_count"] = len(result.Stats.Degradation)
		payload["context_window"] = result.Stats.Applied.ContextWindow
		payload["model_id"] = result.Stats.Applied.ModelID
		payload["model_version"] = result.Stats.Applied.ModelVersion
		payload["engine_version"] = result.Stats.Applied.EngineVersion
		payload["response_token_count"] = len(result.Tokens)
		unique := make(map[int]struct{}, len(result.Tokens))
		for _, token := range result.Tokens {
			unique[token.ID] = struct{}{}
		}
		payload["unique_response_token_count"] = len(unique)
		digest := sha256.Sum256([]byte(result.Output))
		payload["output_digest"] = hex.EncodeToString(digest[:])
	}
	metrics := s.metrics.Report(s.ref.SessionID)
	payload["step_count"] = metrics.StepCount
	payload["turn_count"] = metrics.TurnCount
	payload["interaction_depth"] = metrics.TurnCount
	if role := s.control.Role(); role.Name != "" {
		payload["role_name"] = role.Name
		payload["role_version"] = role.Version
	}
	s.emitSessionTelemetry(TelemetryEvent{
		EventType: eventType, Severity: severity, Visibility: TelemetryVisibilityAgent,
		RequestID: requestID, TurnID: turnID, Provenance: provenance, Payload: payload,
	})
}

// Stream starts an incremental generation stream through the selected adapter.
func (h *Host) Stream(ctx context.Context, request engine.GenerateRequest) (stream engine.Stream, err error) {
	if err := engine.ContextError(ctx, "stream"); err != nil {
		return nil, err
	}
	if err := request.Validate(); err != nil {
		return nil, err
	}
	request = h.applyPromptCacheMode(request)
	request, redactionClamps := h.redactGenerateRequest(request)
	_, entry, ok := h.lookupHandle(request.ModelHandle)
	if !ok {
		return nil, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "stream",
			fmt.Sprintf("model handle %q is not loaded", request.ModelHandle), engine.WithDetail("handle", string(request.ModelHandle)))
	}
	if err := ensureReady(entry, "stream", request.ModelHandle); err != nil {
		return nil, err
	}
	session, err := h.OpenSession(ctx, SessionRef{SessionID: request.Session.SessionID, Scope: request.Session.MemoryScope})
	if err != nil {
		return nil, err
	}
	h.emitRedactionDegradation(session, "stream", request.RequestID, request.Provenance, redactionClamps)
	if err := session.ensureOperational(ctx, "stream"); err != nil {
		return nil, err
	}
	if err := session.ValidateKVHandle(ctx, request.Session.KVHandle); err != nil {
		return nil, err
	}
	if err := session.checkModelBinding("stream", entry.descriptor.ID); err != nil {
		return nil, err
	}
	lease, err := h.acquireAdmission(ctx, "stream", request)
	if err != nil {
		return nil, err
	}
	var failure *engine.Error
	failureHandle := request.ModelHandle
	failureRef := SessionRef{SessionID: request.Session.SessionID, Scope: request.Session.MemoryScope}
	failureModel := entry.descriptor.ID
	defer func() {
		if failure != nil {
			h.handleEngineFailure(context.WithoutCancel(ctx), failureModel, failureHandle, failureRef, failure)
		}
	}()
	accountStart := h.now()
	sessionID := request.Session.SessionID
	scope := request.Session.MemoryScope
	h.accountant.RecordStart(sessionID, scope)
	execCtx := ctx
	var execCancel context.CancelFunc
	if !request.Deadline.IsZero() {
		execCtx, execCancel = context.WithDeadline(ctx, request.Deadline)
	}
	releaseResources := func() {
		if execCancel != nil {
			execCancel()
		}
		lease.Release()
	}
	defer func() {
		if err == nil {
			return
		}
		releaseResources()
		h.accountant.RecordFinish(sessionID, scope, outcomeForError(err), errorCode(err), engine.Usage{}, h.now().Sub(accountStart))
	}()
	turnID, err := session.beginStep(request.Session.TurnID)
	if err != nil {
		return nil, err
	}
	request.Session.TurnID = turnID
	session.bindModelIfUnset(entry.descriptor.ID)
	activeCtx, finishActive, err := session.beginActive(execCtx, entry.descriptor.ID, func(c context.Context) error {
		return entry.adapter.Cancel(c, engine.CancelRequest{
			RequestID: request.RequestID, ModelHandle: request.ModelHandle,
			SessionID: request.Session.SessionID, TurnID: turnID, Reason: "containment",
		})
	})
	if err != nil {
		session.finishStep(turnID, measure.OutcomeError, errorCode(err))
		session.emitGenerationOutcome("generation_stream_error", err, request.RequestID, turnID, request.Provenance, nil)
		return nil, err
	}
	session.emitSessionTelemetry(TelemetryEvent{
		EventType: "generation_stream_started", Severity: "info", Visibility: TelemetryVisibilityAgent,
		RequestID: request.RequestID, TurnID: turnID, Provenance: request.Provenance,
		Payload: map[string]any{"model_id": entry.descriptor.ID},
	})
	adapterStream, err := engine.GenerateStream(activeCtx, entry.adapter, request)
	if err != nil {
		err = h.mapError("stream", err)
		finishActive()
		session.finishStep(turnID, outcomeForError(err), errorCode(err))
		session.emitGenerationOutcome("generation_stream_error", err, request.RequestID, turnID, request.Provenance, nil)
		if structured, ok := engine.AsError(err); ok {
			failure = structured
		}
		return nil, err
	}
	core := &streamCore{
		done:         make(chan struct{}),
		inner:        newValidatingStream(adapterStream, request),
		session:      session,
		turnID:       turnID,
		redaction:    redactionClamps,
		requestID:    request.RequestID,
		finishActive: finishActive,
		host:         h,
		scope:        scope,
		startedAt:    accountStart,
		release:      releaseResources,
		ctx:          ctx,
		handle:       request.ModelHandle,
		modelID:      entry.descriptor.ID,
		ref:          SessionRef{SessionID: request.Session.SessionID, Scope: request.Session.MemoryScope},
	}
	measured := &measuredStream{core: core}
	goruntime.AddCleanup(measured, finalizeAbandonedStream, core)
	go func() {
		select {
		case <-execCtx.Done():
			core.finish(measure.OutcomeCanceled, execCtx.Err(), false, nil)
		case <-core.done:
		}
	}()
	return measured, nil
}

// Tokenize tokenizes input through the selected engine adapter.
func (h *Host) Tokenize(ctx context.Context, request engine.TokenizeRequest) (engine.TokenizeResult, error) {
	if err := engine.ContextError(ctx, "tokenize"); err != nil {
		return engine.TokenizeResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.TokenizeResult{}, err
	}
	redactedInput, redactionClamps := h.redactTokenizeInput(request.Input)
	request.Input = redactedInput
	h.emitRedactionDegradation(nil, "tokenize", "", engine.Provenance{}, redactionClamps)
	_, entry, ok := h.lookupHandle(request.ModelHandle)
	if !ok {
		return engine.TokenizeResult{}, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "tokenize",
			fmt.Sprintf("model handle %q is not loaded", request.ModelHandle), engine.WithDetail("handle", string(request.ModelHandle)))
	}
	if err := ensureReady(entry, "tokenize", request.ModelHandle); err != nil {
		return engine.TokenizeResult{}, err
	}
	result, err := entry.adapter.Tokenize(ctx, request)
	if err != nil {
		return engine.TokenizeResult{}, h.mapError("tokenize", err)
	}
	if err := result.Validate(); err != nil {
		return engine.TokenizeResult{}, malformed("tokenize", "invalid tokenize result", err)
	}
	for i := range result.Tokens {
		result.Tokens[i].Text = h.redactString(result.Tokens[i].Text)
	}
	return result, nil
}

// ApplyChatTemplate renders messages through the selected engine adapter.
func (h *Host) ApplyChatTemplate(ctx context.Context, request engine.TemplateRequest) (engine.TemplateResult, error) {
	if err := engine.ContextError(ctx, "apply_chat_template"); err != nil {
		return engine.TemplateResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.TemplateResult{}, err
	}
	var templateClamps []string
	request.Messages, templateClamps = h.redactTemplateMessages(request.Messages)
	h.emitRedactionDegradation(nil, "apply_chat_template", "", engine.Provenance{}, templateClamps)
	_, entry, ok := h.lookupHandle(request.ModelHandle)
	if !ok {
		return engine.TemplateResult{}, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "apply_chat_template",
			fmt.Sprintf("model handle %q is not loaded", request.ModelHandle), engine.WithDetail("handle", string(request.ModelHandle)))
	}
	if err := ensureReady(entry, "apply_chat_template", request.ModelHandle); err != nil {
		return engine.TemplateResult{}, err
	}
	result, err := entry.adapter.ApplyChatTemplate(ctx, request)
	if err != nil {
		return engine.TemplateResult{}, h.mapError("apply_chat_template", err)
	}
	if err := result.Validate(); err != nil {
		return engine.TemplateResult{}, malformed("apply_chat_template", "invalid template result", err)
	}
	result.Text = h.redactString(result.Text)
	return result, nil
}

// Cancel asks the engine adapter to cancel an in-flight request.
func (h *Host) Cancel(ctx context.Context, request engine.CancelRequest) error {
	if err := engine.ContextError(ctx, "cancel"); err != nil {
		return err
	}
	if err := request.Validate(); err != nil {
		return err
	}
	request.Reason = h.redactString(request.Reason)
	_, entry, ok := h.lookupHandle(request.ModelHandle)
	if !ok {
		return engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "cancel",
			fmt.Sprintf("model handle %q is not loaded", request.ModelHandle), engine.WithDetail("handle", string(request.ModelHandle)))
	}
	if err := entry.adapter.Cancel(ctx, request); err != nil {
		return h.mapError("cancel", err)
	}
	h.emit(TelemetryEvent{
		EventType: "generation_cancel_requested", Severity: "warning", Visibility: TelemetryVisibilityAgent,
		SessionID: request.SessionID, TurnID: request.TurnID, RequestID: request.RequestID,
		Payload: map[string]any{"reason": h.redactString(request.Reason)},
	})
	return nil
}

func (s *Session) beginStep(requestedTurnID engine.TurnID) (engine.TurnID, error) {
	turnID, _, err := s.metrics.Begin(s.ref.SessionID, requestedTurnID)
	if err != nil {
		return "", engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "session_measurement", err.Error(), engine.WithCause(err))
	}
	return turnID, nil
}

func (s *Session) finishStep(turnID engine.TurnID, outcome measure.Outcome, code string) {
	_ = s.metrics.Finish(s.ref.SessionID, turnID, outcome, code)
}

func outcomeForError(err error) measure.Outcome {
	if engine.HasCode(err, engine.CodeCanceled) || errors.Is(err, context.Canceled) {
		return measure.OutcomeCanceled
	}
	return measure.OutcomeError
}

func errorCode(err error) string {
	if structured, ok := engine.AsError(err); ok {
		return structured.Code
	}
	return ""
}

type measuredStream struct {
	core *streamCore
}

type streamCore struct {
	inner          engine.Stream
	session        *Session
	turnID         engine.TurnID
	redaction      []string
	requestID      engine.RequestID
	finishActive   func()
	host           *Host
	scope          string
	startedAt      time.Time
	release        func()
	ctx            context.Context
	handle         engine.ModelHandle
	modelID        engine.ModelID
	ref            SessionRef
	mu             sync.Mutex
	finished       bool
	done           chan struct{}
	innerCloseOnce sync.Once
}

func (s *streamCore) closeInner() error {
	var err error
	s.innerCloseOnce.Do(func() {
		if s.inner != nil {
			err = s.inner.Close()
		}
	})
	return err
}

func (s *streamCore) finish(outcome measure.Outcome, err error, terminal bool, stats *engine.GenerationStats) {
	s.mu.Lock()
	if s.finished {
		s.mu.Unlock()
		return
	}
	s.finished = true
	if s.done != nil {
		close(s.done)
	}
	s.mu.Unlock()
	code := ""
	if err != nil {
		code = errorCode(err)
	}
	s.session.finishStep(s.turnID, outcome, code)
	if s.finishActive != nil {
		s.finishActive()
	}
	if s.release != nil {
		s.release()
	}
	if s.host != nil && s.host.accountant != nil {
		usage := engine.Usage{}
		if outcome == measure.OutcomeCompleted && stats != nil {
			usage = stats.Usage
		}
		s.host.accountant.RecordFinish(s.session.ref.SessionID, s.scope, outcome, code, usage, s.host.now().Sub(s.startedAt))
	}
	if s.host != nil && err != nil {
		if structured, ok := engine.AsError(err); ok && (structured.Kind == engine.ErrOOM || structured.Kind == engine.ErrDeviceLost) {
			ctx := s.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			s.host.handleEngineFailure(context.WithoutCancel(ctx), s.modelID, s.handle, s.ref, structured)
		}
	}
	eventType := "generation_stream_completed"
	severity := "info"
	switch outcome {
	case measure.OutcomeCanceled:
		eventType = "generation_stream_canceled"
		severity = "warning"
	case measure.OutcomeError:
		eventType = "generation_stream_error"
		severity = "error"
	}
	payload := map[string]any{"outcome": string(outcome)}
	if code != "" {
		payload["error_code"] = code
	}
	if stats != nil {
		payload["input_tokens"] = stats.Usage.InputTokens
		payload["output_tokens"] = stats.Usage.OutputTokens
		payload["total_tokens"] = stats.Usage.TotalTokens
		payload["cache_hit"] = stats.Cache.PromptCacheHit
		payload["degradation_count"] = len(stats.Degradation)
		payload["context_window"] = stats.Applied.ContextWindow
		payload["model_id"] = stats.Applied.ModelID
	}
	metrics := s.session.metrics.Report(s.session.ref.SessionID)
	payload["step_count"] = metrics.StepCount
	payload["turn_count"] = metrics.TurnCount
	s.session.emitSessionTelemetry(TelemetryEvent{
		EventType: eventType, Severity: severity, Visibility: TelemetryVisibilityAgent,
		RequestID: s.requestID, TurnID: s.turnID, Payload: payload,
	})
	if !terminal {
		_ = s.closeInner()
	}
}

func (s *streamCore) Next() (engine.StreamFrame, error) {
	s.mu.Lock()
	finished := s.finished
	s.mu.Unlock()
	if finished {
		return engine.StreamFrame{}, io.EOF
	}
	frame, err := s.inner.Next()
	if err != nil {
		if structured, ok := engine.AsError(err); ok {
			err = s.session.host.redactEngineError(structured)
		}
		if !errors.Is(err, io.EOF) {
			s.finish(outcomeForError(err), err, false, nil)
			return engine.StreamFrame{}, err
		}
		s.finish(measure.OutcomeCanceled, nil, false, nil)
		return engine.StreamFrame{}, err
	}
	frame.TextDelta = s.session.host.redactString(frame.TextDelta)
	if frame.Token != nil {
		token := *frame.Token
		token.Text = s.session.host.redactString(token.Text)
		frame.Token = &token
	}
	if frame.Kind == engine.StreamFrameTerminal {
		if frame.Stats != nil && len(s.redaction) > 0 {
			stats := *frame.Stats
			stats.Degradation = append(slices.Clone(stats.Degradation), redactionDegradation(s.redaction))
			if err := stats.Validate(); err != nil {
				s.finish(measure.OutcomeError, malformed("stream", "invalid stream stats after redaction degradation", err), true, nil)
				return engine.StreamFrame{}, malformed("stream", "invalid stream stats after redaction degradation", err)
			}
			frame.Stats = &stats
		}
		s.finish(measure.OutcomeCompleted, nil, true, frame.Stats)
	}
	return frame, nil
}

func (s *streamCore) Close() error {
	err := s.closeInner()
	if structured, ok := engine.AsError(err); ok {
		err = s.session.host.redactEngineError(structured)
	}
	s.finish(measure.OutcomeCanceled, nil, false, nil)
	return err
}

func (s *measuredStream) Next() (engine.StreamFrame, error) { return s.core.Next() }

func (s *measuredStream) Close() error { return s.core.Close() }

func finalizeAbandonedStream(core *streamCore) {
	if core == nil {
		return
	}
	if core.session != nil {
		core.finish(measure.OutcomeCanceled, context.Canceled, false, nil)
	}
	_ = core.closeInner()
}

func (h *Host) applyPromptCacheMode(request engine.GenerateRequest) engine.GenerateRequest {
	if request.Cache.PromptCache.Normalized() != engine.PromptCacheDefault {
		return request
	}
	mode := h.effective.PromptCacheMode
	if mode != "" && mode != engine.PromptCacheDefault {
		request.Cache.PromptCache = mode
	}
	return request
}

func ensureReady(entry modelEntry, op string, handle engine.ModelHandle) error {
	if entry.status != ModelStatusReady && entry.status != ModelStatusDegraded {
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, op,
			"model is not ready", engine.WithDetail("handle", string(handle)))
	}
	return nil
}

type validatingStream struct {
	inner        engine.Stream
	request      engine.GenerateRequest
	mu           sync.Mutex
	closed       bool
	terminalSeen bool
	lastSequence int
}

func newValidatingStream(inner engine.Stream, request engine.GenerateRequest) engine.Stream {
	return &validatingStream{inner: inner, request: request, lastSequence: -1}
}

func (s *validatingStream) Next() (engine.StreamFrame, error) {
	s.mu.Lock()
	if s.closed || s.terminalSeen {
		s.mu.Unlock()
		return engine.StreamFrame{}, io.EOF
	}
	s.mu.Unlock()
	frame, err := s.inner.Next()
	if err != nil {
		if errors.Is(err, io.EOF) {
			s.mu.Lock()
			if s.closed || s.terminalSeen {
				s.mu.Unlock()
				return engine.StreamFrame{}, io.EOF
			}
			s.closed = true
			s.mu.Unlock()
			_ = s.inner.Close()
			return engine.StreamFrame{}, malformed("stream", "stream ended without a terminal frame", nil)
		}
		mapped := engine.MapError("stream", err)
		s.mu.Lock()
		closed := s.closed
		if !closed {
			s.closed = true
		}
		s.mu.Unlock()
		if !closed {
			_ = s.inner.Close()
		}
		if closed {
			return engine.StreamFrame{}, io.EOF
		}
		return engine.StreamFrame{}, mapped
	}
	if err := frame.Validate(); err != nil {
		s.mu.Lock()
		closed := s.closed
		s.closed = true
		s.mu.Unlock()
		if !closed {
			_ = s.inner.Close()
		}
		return engine.StreamFrame{}, malformed("stream", "invalid stream frame", err)
	}
	s.mu.Lock()
	if s.closed || s.terminalSeen {
		s.mu.Unlock()
		return engine.StreamFrame{}, io.EOF
	}
	if frame.RequestID != s.request.RequestID {
		s.closed = true
		s.mu.Unlock()
		_ = s.inner.Close()
		return engine.StreamFrame{}, malformed("stream", "stream frame request identity does not match request", nil)
	}
	if frame.Sequence <= s.lastSequence {
		s.closed = true
		s.mu.Unlock()
		_ = s.inner.Close()
		return engine.StreamFrame{}, malformed("stream", "stream frame sequence is not strictly increasing", nil)
	}
	s.lastSequence = frame.Sequence
	if frame.Kind == engine.StreamFrameTerminal {
		s.terminalSeen = true
	}
	s.mu.Unlock()
	return frame, nil
}

func (s *validatingStream) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	if err := s.inner.Close(); err != nil {
		return engine.MapError("stream.close", err)
	}
	return nil
}
