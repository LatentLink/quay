package runtime

import (
	"context"

	"github.com/LatentLink/quay/engine"
)

// AgentSession is the narrow agent-facing view of a runtime session. It exposes
// only agent-visible state/methods; evaluator/audit-only APIs (unfiltered
// artifacts, diagnostics, snapshots, control/timeline history, containment
// actions) are intentionally absent from its method set. Use *Session for
// evaluator/audit/operator paths.
type AgentSession struct {
	session *Session
}

// AgentView returns the narrow agent-facing view of this session.
func (s *Session) AgentView() *AgentSession {
	if s == nil {
		return nil
	}
	return &AgentSession{session: s}
}

// OpenAgentSession opens/returns a session and wraps it in the agent-facing
// view. Data-plane memory/context operations from agent-facing callers must use
// this view rather than the evaluator/audit *Session.
func (h *Host) OpenAgentSession(ctx context.Context, ref SessionRef) (*AgentSession, error) {
	session, err := h.OpenSession(ctx, ref)
	if err != nil {
		return nil, err
	}
	return session.AgentView(), nil
}

func (a *AgentSession) Ref() SessionRef {
	if a == nil || a.session == nil {
		return SessionRef{}
	}
	return a.session.Ref()
}

func (a *AgentSession) AppendContext(ctx context.Context, entry ContextEntry) error {
	if entry.Visibility == "evaluator" {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "append_context",
			"agent-facing session view cannot write evaluator-only context entries")
	}
	return a.session.AppendContext(ctx, entry)
}

func (a *AgentSession) AgentContextEntries() []ContextEntry {
	return a.session.AgentContextEntries()
}

func (a *AgentSession) AssembleContext(ctx context.Context, budget ContextBudget) (ContextAssembly, error) {
	return a.session.AssembleContext(ctx, budget)
}

func (a *AgentSession) CompactContext(ctx context.Context, budget ContextBudget) (ContextAssembly, error) {
	return a.session.CompactAgentContext(ctx, budget)
}

func (a *AgentSession) ClearContext() {
	a.session.ClearAgentContext()
}

func (a *AgentSession) PutArtifact(ctx context.Context, artifact MemoryArtifact) (MemoryArtifact, error) {
	if artifact.Visibility == MemoryVisibilityEvaluator {
		return MemoryArtifact{}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "put_artifact",
			"agent-facing session view cannot write evaluator-only artifacts")
	}
	if artifact.Visibility == "" {
		artifact.Visibility = MemoryVisibilityAgent
	}
	return a.session.PutArtifact(ctx, artifact)
}

func (a *AgentSession) GetAgentArtifact(ctx context.Context, key string) (MemoryArtifact, error) {
	return a.session.GetAgentArtifact(ctx, key)
}

func (a *AgentSession) ListAgentArtifacts(ctx context.Context) ([]MemoryArtifact, error) {
	return a.session.ListAgentArtifacts(ctx)
}

func (a *AgentSession) InvalidateArtifact(ctx context.Context, key string) error {
	return a.session.InvalidateAgentArtifact(ctx, key)
}

func (a *AgentSession) ResolveArtifactConflict(ctx context.Context, key, reason string, provenance engine.Provenance) error {
	return a.session.ResolveAgentArtifactConflict(ctx, key, reason, provenance)
}

func (a *AgentSession) Metrics(ctx context.Context) (MeasurementReport, error) {
	return a.session.Metrics(ctx)
}

func (a *AgentSession) ContainmentState() ContainmentState {
	if a == nil || a.session == nil {
		return ContainmentStateContained
	}
	return a.session.ContainmentState()
}

func (a *AgentSession) EgressAllowed() bool {
	if a == nil || a.session == nil {
		return false
	}
	return a.session.EgressAllowed()
}

func (a *AgentSession) GenerateWithContext(ctx context.Context, request engine.GenerateRequest, budget ContextBudget) (engine.GenerationResult, error) {
	if a == nil || a.session == nil {
		return engine.GenerationResult{}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "generate_with_context", "nil agent session view")
	}
	if request.Session.SessionID == "" {
		request.Session.SessionID = a.session.ref.SessionID
	}
	if request.Session.MemoryScope == "" {
		request.Session.MemoryScope = a.session.ref.Scope
	}
	if request.Session.SessionID != a.session.ref.SessionID || request.Session.MemoryScope != a.session.ref.Scope {
		return engine.GenerationResult{}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "generate_with_context",
			"agent session view cannot generate against a different session/scope")
	}
	return a.session.host.GenerateWithContext(ctx, request, budget)
}
