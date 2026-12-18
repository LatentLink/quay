package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/LatentLink/quay/engine"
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
	result, err := entry.adapter.Generate(ctx, request)
	if err != nil {
		return engine.GenerationResult{}, engine.MapError("generate", err)
	}
	if err := result.Validate(); err != nil {
		return engine.GenerationResult{}, malformed("generate", "invalid generation result", err)
	}
	if result.RequestID != request.RequestID || result.ModelHandle != request.ModelHandle {
		return engine.GenerationResult{}, malformed("generate", "generation result identity does not match request", nil)
	}
	if result.SessionID != request.Session.SessionID || result.TurnID != request.Session.TurnID {
		return engine.GenerationResult{}, malformed("generate", "generation result session/turn does not match request", nil)
	}
	if result.Stats.Applied.ModelID != entry.descriptor.ID || result.Stats.Applied.ModelVersion != entry.descriptor.Version {
		return engine.GenerationResult{}, malformed("generate", "generation result model version does not match registered model", nil)
	}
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
	stream, err := engine.GenerateStream(ctx, entry.adapter, request)
	if err != nil {
		return nil, err
	}
	return newValidatingStream(stream, request), nil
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
	defer s.mu.Unlock()
	if s.closed || s.terminalSeen {
		return engine.StreamFrame{}, io.EOF
	}
	frame, err := s.inner.Next()
	if err != nil {
		if errors.Is(err, io.EOF) {
			if !s.terminalSeen {
				s.closed = true
				_ = s.inner.Close()
				return engine.StreamFrame{}, malformed("stream", "stream ended without a terminal frame", nil)
			}
			return engine.StreamFrame{}, io.EOF
		}
		return engine.StreamFrame{}, engine.MapError("stream", err)
	}
	if err := frame.Validate(); err != nil {
		s.closed = true
		_ = s.inner.Close()
		return engine.StreamFrame{}, malformed("stream", "invalid stream frame", err)
	}
	if frame.RequestID != s.request.RequestID {
		s.closed = true
		_ = s.inner.Close()
		return engine.StreamFrame{}, malformed("stream", "stream frame request identity does not match request", nil)
	}
	if frame.Sequence <= s.lastSequence {
		s.closed = true
		_ = s.inner.Close()
		return engine.StreamFrame{}, malformed("stream", "stream frame sequence is not strictly increasing", nil)
	}
	s.lastSequence = frame.Sequence
	if frame.Kind == engine.StreamFrameTerminal {
		s.terminalSeen = true
	}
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
