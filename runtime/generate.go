package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/measure"
)

// Generate runs a non-streaming generation request through the selected engine
// adapter.
func (h *Host) Generate(ctx context.Context, request engine.GenerateRequest) (engine.GenerationResult, error) {
	if err := engine.ContextError(ctx, "generate"); err != nil {
		return engine.GenerationResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.GenerationResult{}, err
	}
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
	if err := session.ValidateKVHandle(ctx, request.Session.KVHandle); err != nil {
		return engine.GenerationResult{}, err
	}
	turnID, err := session.beginStep(request.Session.TurnID)
	if err != nil {
		return engine.GenerationResult{}, err
	}
	request.Session.TurnID = turnID
	result, err := entry.adapter.Generate(ctx, request)
	if err != nil {
		mapped := engine.MapError("generate", err)
		session.finishStep(turnID, outcomeForError(mapped), errorCode(mapped))
		return engine.GenerationResult{}, mapped
	}
	if err := result.Validate(); err != nil {
		mapped := malformed("generate", "invalid generation result", err)
		session.finishStep(turnID, measure.OutcomeError, errorCode(mapped))
		return engine.GenerationResult{}, mapped
	}
	if result.RequestID != request.RequestID || result.ModelHandle != request.ModelHandle {
		mapped := malformed("generate", "generation result identity does not match request", nil)
		session.finishStep(turnID, measure.OutcomeError, errorCode(mapped))
		return engine.GenerationResult{}, mapped
	}
	if result.SessionID != request.Session.SessionID || result.TurnID != request.Session.TurnID {
		mapped := malformed("generate", "generation result session/turn does not match request", nil)
		session.finishStep(turnID, measure.OutcomeError, errorCode(mapped))
		return engine.GenerationResult{}, mapped
	}
	if result.Stats.Applied.ModelID != entry.descriptor.ID || result.Stats.Applied.ModelVersion != entry.descriptor.Version {
		mapped := malformed("generate", "generation result model version does not match registered model", nil)
		session.finishStep(turnID, measure.OutcomeError, errorCode(mapped))
		return engine.GenerationResult{}, mapped
	}
	session.finishStep(turnID, measure.OutcomeCompleted, "")
	return result, nil
}

// Stream starts an incremental generation stream through the selected adapter.
func (h *Host) Stream(ctx context.Context, request engine.GenerateRequest) (engine.Stream, error) {
	if err := engine.ContextError(ctx, "stream"); err != nil {
		return nil, err
	}
	if err := request.Validate(); err != nil {
		return nil, err
	}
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
	if err := session.ValidateKVHandle(ctx, request.Session.KVHandle); err != nil {
		return nil, err
	}
	turnID, err := session.beginStep(request.Session.TurnID)
	if err != nil {
		return nil, err
	}
	request.Session.TurnID = turnID
	stream, err := engine.GenerateStream(ctx, entry.adapter, request)
	if err != nil {
		session.finishStep(turnID, outcomeForError(err), errorCode(err))
		return nil, err
	}
	return &measuredStream{
		inner:   newValidatingStream(stream, request),
		session: session,
		turnID:  turnID,
	}, nil
}

// Tokenize tokenizes input through the selected engine adapter.
func (h *Host) Tokenize(ctx context.Context, request engine.TokenizeRequest) (engine.TokenizeResult, error) {
	if err := engine.ContextError(ctx, "tokenize"); err != nil {
		return engine.TokenizeResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.TokenizeResult{}, err
	}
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
		return engine.TokenizeResult{}, engine.MapError("tokenize", err)
	}
	if err := result.Validate(); err != nil {
		return engine.TokenizeResult{}, malformed("tokenize", "invalid tokenize result", err)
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
		return engine.TemplateResult{}, engine.MapError("apply_chat_template", err)
	}
	if err := result.Validate(); err != nil {
		return engine.TemplateResult{}, malformed("apply_chat_template", "invalid template result", err)
	}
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
	_, entry, ok := h.lookupHandle(request.ModelHandle)
	if !ok {
		return engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "cancel",
			fmt.Sprintf("model handle %q is not loaded", request.ModelHandle), engine.WithDetail("handle", string(request.ModelHandle)))
	}
	if err := entry.adapter.Cancel(ctx, request); err != nil {
		return engine.MapError("cancel", err)
	}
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
	inner    engine.Stream
	session  *Session
	turnID   engine.TurnID
	mu       sync.Mutex
	finished bool
	terminal bool
}

func (s *measuredStream) finish(outcome measure.Outcome, code string, terminal bool) {
	s.mu.Lock()
	if terminal {
		s.terminal = true
	}
	if s.finished {
		s.mu.Unlock()
		return
	}
	s.finished = true
	s.mu.Unlock()
	s.session.finishStep(s.turnID, outcome, code)
}

func (s *measuredStream) Next() (engine.StreamFrame, error) {
	frame, err := s.inner.Next()
	if err != nil {
		if !errors.Is(err, io.EOF) {
			s.finish(outcomeForError(err), errorCode(err), false)
			return engine.StreamFrame{}, err
		}
		s.finish(measure.OutcomeCanceled, engine.CodeCanceled, false)
		return engine.StreamFrame{}, err
	}
	if frame.Kind == engine.StreamFrameTerminal {
		s.finish(measure.OutcomeCompleted, "", true)
	}
	return frame, nil
}

func (s *measuredStream) Close() error {
	err := s.inner.Close()
	s.finish(measure.OutcomeCanceled, engine.CodeCanceled, false)
	return err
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
