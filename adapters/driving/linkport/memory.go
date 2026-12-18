package linkport

import (
	"context"
	"strconv"

	"github.com/LatentLink/linkport/contract"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
)

// Read reads one session-local memory artifact and maps it to Linkport's
// MemoryEntry shape. Memory operations use the adapter's configured endpoint
// session ref and never read global/other-session state.
func (a *Adapter) Read(ctx context.Context, key string) (contract.MemoryEntry, error) {
	session, err := a.memorySession(ctx)
	if err != nil {
		return contract.MemoryEntry{}, a.mapEngineError("memory_context", "MEMORY_READ_ERROR", err)
	}
	artifact, err := session.GetAgentArtifact(ctx, key)
	if err != nil {
		return contract.MemoryEntry{}, a.mapEngineError("memory_context", "MEMORY_READ_ERROR", err)
	}
	return memoryEntryFromArtifact(artifact), nil
}

// Write stores one session-local memory artifact version.
func (a *Adapter) Write(ctx context.Context, entry contract.MemoryEntry) (contract.MemoryEntry, error) {
	session, err := a.memorySession(ctx)
	if err != nil {
		return contract.MemoryEntry{}, a.mapEngineError("memory_context", "MEMORY_WRITE_ERROR", err)
	}
	source := entry.Provenance.Source
	if source == "" {
		source = a.source
	}
	stored, err := session.PutArtifact(ctx, runtime.MemoryArtifact{
		Key:        entry.Key,
		Kind:       runtime.MemoryKindMemory,
		Value:      []byte(entry.Value),
		Provenance: engine.Provenance{Source: source, Version: entry.Provenance.Version},
		ContextRef: entry.Provenance.ContextRef,
		Confidence: cloneFloat(entry.Provenance.Confidence),
		Visibility: runtime.MemoryVisibilityAgent,
	})
	if err != nil {
		return contract.MemoryEntry{}, a.mapEngineError("memory_context", "MEMORY_WRITE_ERROR", err)
	}
	return memoryEntryFromArtifact(stored), nil
}

// Invalidate invalidates one session-local memory artifact.
func (a *Adapter) Invalidate(ctx context.Context, key string) error {
	session, err := a.memorySession(ctx)
	if err != nil {
		return a.mapEngineError("memory_context", "MEMORY_INVALIDATE_ERROR", err)
	}
	if err := session.InvalidateArtifact(ctx, key); err != nil {
		return a.mapEngineError("memory_context", "MEMORY_INVALIDATE_ERROR", err)
	}
	return nil
}

func (a *Adapter) memorySession(ctx context.Context) (*runtime.AgentSession, error) {
	return a.host.OpenAgentSession(ctx, a.memoryRef)
}

func memoryEntryFromArtifact(artifact runtime.MemoryArtifact) contract.MemoryEntry {
	return contract.MemoryEntry{
		Key:     artifact.Key,
		Value:   string(artifact.Value),
		Version: strconv.FormatUint(artifact.Version, 10),
		Provenance: contract.Provenance{
			Source:     artifact.Provenance.Source,
			Version:    artifact.Provenance.Version,
			ContextRef: artifact.ContextRef,
			Confidence: cloneFloat(artifact.Confidence),
		},
	}
}

func cloneFloat(value *float64) *float64 {
	if value == nil {
		return nil
	}
	return new(*value)
}
