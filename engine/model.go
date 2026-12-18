package engine

import (
	"fmt"
	"math"
	"time"
)

// ContractVersion is the engine adapter contract version implemented by this
// package. Adapters must report a compatible version through Engine.Info.
const ContractVersion = "v1"

// ContractVersionCompatible reports whether an adapter contract version can be
// used by this runtime contract implementation.
func ContractVersionCompatible(version string) bool {
	return version == ContractVersion
}

// ModelID identifies a model in the local runtime registry.
type ModelID string

// ModelHandle is the adapter-owned opaque handle returned by Engine.Load.
type ModelHandle string

// RequestID correlates a generation or cancellation request.
type RequestID string

// SessionID identifies an isolated conversation/agent session.
type SessionID string

// TurnID identifies one interaction turn within a session.
type TurnID string

// ContextRef references assembled or stored context owned by the runtime.
type ContextRef string

// KVHandle is an adapter-owned opaque handle for session-local KV state.
type KVHandle string

// AccessProfile declares the capability/access class of a model provider.
type AccessProfile string

const (
	ProfileOpenDeep      AccessProfile = "open_deep"
	ProfileClosedShallow AccessProfile = "closed_shallow"
	ProfileMockSimulated AccessProfile = "mock_simulated"
	ProfileAnalytic      AccessProfile = "analytic"
)

// Valid reports whether p is a known access profile.
func (p AccessProfile) Valid() bool {
	switch p {
	case ProfileOpenDeep, ProfileClosedShallow, ProfileMockSimulated, ProfileAnalytic:
		return true
	default:
		return false
	}
}

// AllowsDeepHooks reports whether the profile may expose deep internal hooks.
func (p AccessProfile) AllowsDeepHooks() bool {
	return p == ProfileOpenDeep
}

// Modality identifies an input/output modality.
type Modality string

const (
	ModalityText       Modality = "text"
	ModalityImage      Modality = "image"
	ModalityAudio      Modality = "audio"
	ModalityVideo      Modality = "video"
	ModalityAction     Modality = "action"
	ModalityStructured Modality = "structured"
)

// Valid reports whether m is a known modality.
func (m Modality) Valid() bool {
	switch m {
	case ModalityText, ModalityImage, ModalityAudio, ModalityVideo, ModalityAction, ModalityStructured:
		return true
	default:
		return false
	}
}

// Availability is a declared or probed capability state.
type Availability string

const (
	AvailabilityAvailable   Availability = "available"
	AvailabilityUnavailable Availability = "unavailable"
	AvailabilityDegraded    Availability = "degraded"
	AvailabilityUnknown     Availability = "unknown"
)

// Valid reports whether a is a known availability value.
func (a Availability) Valid() bool {
	switch a {
	case AvailabilityAvailable, AvailabilityUnavailable, AvailabilityDegraded, AvailabilityUnknown:
		return true
	default:
		return false
	}
}

// CapabilityKind identifies a model/engine capability.
type CapabilityKind string

const (
	CapabilityGeneration       CapabilityKind = "generation"
	CapabilityStreaming        CapabilityKind = "streaming"
	CapabilityTokenization     CapabilityKind = "tokenization"
	CapabilityChatTemplate     CapabilityKind = "chat_template"
	CapabilityTools            CapabilityKind = "tools"
	CapabilityStructuredOutput CapabilityKind = "structured_output"
	CapabilityMultimodal       CapabilityKind = "multimodal"
	CapabilityEmbeddings       CapabilityKind = "embeddings"
	CapabilityLogits           CapabilityKind = "logits"
	CapabilityActivations      CapabilityKind = "activations"
	CapabilityKVState          CapabilityKind = "kv_state"
	CapabilitySteering         CapabilityKind = "steering"
	CapabilityHealth           CapabilityKind = "health"
	CapabilityResources        CapabilityKind = "resources"
	CapabilityPromptCache      CapabilityKind = "prompt_cache"
	CapabilityAnalytic         CapabilityKind = "analytic"
)

// Valid reports whether k is a known capability kind.
func (k CapabilityKind) Valid() bool {
	switch k {
	case CapabilityGeneration, CapabilityStreaming, CapabilityTokenization, CapabilityChatTemplate,
		CapabilityTools, CapabilityStructuredOutput, CapabilityMultimodal, CapabilityEmbeddings,
		CapabilityLogits, CapabilityActivations, CapabilityKVState, CapabilitySteering,
		CapabilityHealth, CapabilityResources, CapabilityPromptCache, CapabilityAnalytic:
		return true
	default:
		return false
	}
}

// IsDeep reports whether k represents a deep internal hook capability.
func (k CapabilityKind) IsDeep() bool {
	switch k {
	case CapabilityLogits, CapabilityActivations, CapabilityKVState, CapabilitySteering:
		return true
	default:
		return false
	}
}

// DeepHookKind identifies an optional open/deep hook.
type DeepHookKind string

const (
	DeepHookLogits      DeepHookKind = "logits"
	DeepHookActivations DeepHookKind = "activations"
	DeepHookKVState     DeepHookKind = "kv_state"
	DeepHookSteering    DeepHookKind = "steering"
	DeepHookEmbeddings  DeepHookKind = "embeddings"
	DeepHookMultimodal  DeepHookKind = "multimodal"
)

// Valid reports whether k is a known deep-hook kind.
func (k DeepHookKind) Valid() bool {
	switch k {
	case DeepHookLogits, DeepHookActivations, DeepHookKVState, DeepHookSteering,
		DeepHookEmbeddings, DeepHookMultimodal:
		return true
	default:
		return false
	}
}

// CapabilityKind returns the capability kind corresponding to a deep hook.
func (k DeepHookKind) CapabilityKind() CapabilityKind {
	switch k {
	case DeepHookLogits:
		return CapabilityLogits
	case DeepHookActivations:
		return CapabilityActivations
	case DeepHookKVState:
		return CapabilityKVState
	case DeepHookSteering:
		return CapabilitySteering
	case DeepHookEmbeddings:
		return CapabilityEmbeddings
	case DeepHookMultimodal:
		return CapabilityMultimodal
	default:
		return ""
	}
}

// Capability is a declared model/engine capability.
type Capability struct {
	Name     string
	Kind     CapabilityKind
	HookKind DeepHookKind
	Declared Availability
	Reason   string
}

// Validate checks a capability declaration.
func (c Capability) Validate() error {
	if c.Name == "" {
		return invalid("capability.validate", "name", "must not be empty")
	}
	if !c.Kind.Valid() {
		return invalid("capability.validate", "kind", fmt.Sprintf("unknown capability kind %q", c.Kind))
	}
	if !c.Declared.Valid() || c.Declared == AvailabilityUnknown {
		return invalid("capability.validate", "declared", fmt.Sprintf("invalid declared availability %q", c.Declared))
	}
	if c.Kind.IsDeep() {
		if !c.HookKind.Valid() || c.HookKind.CapabilityKind() != c.Kind {
			return invalid("capability.validate", "hook_kind", "deep capability requires matching valid hook kind")
		}
	} else if c.HookKind != "" && (!c.HookKind.Valid() || c.HookKind.CapabilityKind() != c.Kind) {
		return invalid("capability.validate", "hook_kind", "capability hook kind must match capability kind")
	}
	if (c.Declared == AvailabilityUnavailable || c.Declared == AvailabilityDegraded) && c.Reason == "" {
		return invalid("capability.validate", "reason", "must be set when capability is unavailable or degraded")
	}
	return nil
}

// CacheScope declares how engine-side cache state is scoped.
type CacheScope string

const (
	CacheScopeDisabled           CacheScope = "disabled"
	CacheScopeSession            CacheScope = "session"
	CacheScopeSessionIndependent CacheScope = "session_independent"
)

// Valid reports whether s is a known cache scope.
func (s CacheScope) Valid() bool {
	switch s {
	case CacheScopeDisabled, CacheScopeSession, CacheScopeSessionIndependent:
		return true
	default:
		return false
	}
}

// CacheDeclaration declares scope and disposal properties for engine caches.
// Every cache must be session-scoped, disabled, or a pure function of
// session-independent inputs.
type CacheDeclaration struct {
	PromptPrefix        CacheScope
	KVCache             CacheScope
	OnDiskKVCheckpoints CacheScope
	GrammarSchema       CacheScope
	Disposable          bool
	Quarantinable       bool
	Notes               string
}

// Validate checks cache scope declarations.
func (c CacheDeclaration) Validate() error {
	scopes := []struct {
		name  string
		scope CacheScope
	}{
		{"prompt_prefix", c.PromptPrefix},
		{"kv_cache", c.KVCache},
		{"on_disk_kv_checkpoints", c.OnDiskKVCheckpoints},
		{"grammar_schema", c.GrammarSchema},
	}
	enabled := false
	for _, field := range scopes {
		if !field.scope.Valid() {
			return invalid("cache_declaration.validate", field.name, fmt.Sprintf("invalid cache scope %q", field.scope))
		}
		if field.scope != CacheScopeDisabled {
			enabled = true
		}
	}
	if enabled && (!c.Disposable || !c.Quarantinable) {
		return invalid("cache_declaration.validate", "disposable/quarantinable", "enabled caches must be disposable and quarantinable")
	}
	return nil
}

// TokenizerInfo describes the model tokenizer used by an engine adapter.
type TokenizerInfo struct {
	Name      string
	Version   string
	VocabSize int
}

// Validate checks tokenizer metadata.
func (t TokenizerInfo) Validate() error {
	if t.VocabSize < 0 {
		return invalid("tokenizer.validate", "vocab_size", "must be non-negative")
	}
	return nil
}

// ChatTemplateInfo describes the model chat template.
type ChatTemplateInfo struct {
	Name    string
	Version string
	Format  string
}

// LicenseInfo records model license metadata.
type LicenseInfo struct {
	SPDX string
	Name string
	URL  string
}

// Provenance records model/artifact origin metadata.
type Provenance struct {
	Source  string
	Version string
	Digest  string
	Notes   string
}

// ArtifactVariant describes a selectable model artifact/platform variant.
type ArtifactVariant struct {
	ID           string
	Kind         string
	Platform     string
	Format       string
	Quantization string
	Digest       string
	Location     string
	SizeBytes    int64
	Deprecated   bool
}

// Validate checks artifact variant metadata.
func (a ArtifactVariant) Validate() error {
	if a.ID == "" {
		return invalid("artifact_variant.validate", "id", "must not be empty")
	}
	if a.Kind == "" {
		return invalid("artifact_variant.validate", "kind", "must not be empty")
	}
	if a.Platform == "" {
		return invalid("artifact_variant.validate", "platform", "must not be empty")
	}
	if a.Format == "" {
		return invalid("artifact_variant.validate", "format", "must not be empty")
	}
	if a.Digest == "" {
		return invalid("artifact_variant.validate", "digest", "must not be empty")
	}
	if a.SizeBytes < 0 {
		return invalid("artifact_variant.validate", "size_bytes", "must be non-negative")
	}
	return nil
}

// DeprecationInfo records deprecation and replacement metadata.
type DeprecationInfo struct {
	Deprecated  bool
	Message     string
	Replacement string
	Sunset      time.Time
}

// Validate checks deprecation metadata.
func (d DeprecationInfo) Validate() error {
	if d.Deprecated && d.Message == "" {
		return invalid("deprecation_info.validate", "message", "must be set when deprecated")
	}
	return nil
}

// DeterminismInfo records determinism, precision, and non-determinism metadata.
type DeterminismInfo struct {
	Reproducible         bool
	SeedSupported        bool
	Precision            string
	NonDeterminismNotice string
	Assumptions          []string
}

// ModelDescriptor describes a model registered with the runtime.
type ModelDescriptor struct {
	ID               ModelID
	Version          string
	Hash             string
	Format           string
	Quantization     string
	Tokenizer        TokenizerInfo
	ChatTemplate     ChatTemplateInfo
	EngineBuild      string
	Profile          AccessProfile
	ContextWindow    int
	MaxInputTokens   int
	Modalities       []Modality
	Capabilities     []Capability
	Caches           CacheDeclaration
	ResourceEnvelope []ResourceBudget
	License          LicenseInfo
	Provenance       Provenance
	Artifacts        []ArtifactVariant
	Deprecation      DeprecationInfo
	Determinism      DeterminismInfo
}

// Validate checks the model descriptor and its invariants.
func (d ModelDescriptor) Validate() error {
	if d.ID == "" {
		return invalid("model_descriptor.validate", "id", "must not be empty")
	}
	if d.Version == "" {
		return invalid("model_descriptor.validate", "version", "must not be empty")
	}
	if d.Hash == "" {
		return invalid("model_descriptor.validate", "hash", "must not be empty")
	}
	if d.Format == "" {
		return invalid("model_descriptor.validate", "format", "must not be empty")
	}
	if !d.Profile.Valid() {
		return invalid("model_descriptor.validate", "profile", fmt.Sprintf("unknown profile %q", d.Profile))
	}
	if d.ContextWindow < 0 {
		return invalid("model_descriptor.validate", "context_window", "must be non-negative")
	}
	if d.MaxInputTokens < 0 {
		return invalid("model_descriptor.validate", "max_input_tokens", "must be non-negative")
	}
	if d.ContextWindow > 0 && d.MaxInputTokens > d.ContextWindow {
		return invalid("model_descriptor.validate", "max_input_tokens", "must not exceed context_window when context_window is set")
	}
	if err := d.Tokenizer.Validate(); err != nil {
		return err
	}
	if len(d.Modalities) == 0 {
		return invalid("model_descriptor.validate", "modalities", "must not be empty")
	}
	seenModalities := make(map[Modality]struct{}, len(d.Modalities))
	for _, modality := range d.Modalities {
		if !modality.Valid() {
			return invalid("model_descriptor.validate", "modalities", fmt.Sprintf("unknown modality %q", modality))
		}
		if _, ok := seenModalities[modality]; ok {
			return invalid("model_descriptor.validate", "modalities", fmt.Sprintf("duplicate modality %q", modality))
		}
		seenModalities[modality] = struct{}{}
	}
	if len(d.Capabilities) == 0 {
		return invalid("model_descriptor.validate", "capabilities", "must not be empty")
	}
	seenCapabilities := make(map[string]struct{}, len(d.Capabilities))
	for _, capability := range d.Capabilities {
		if err := capability.Validate(); err != nil {
			return err
		}
		if _, ok := seenCapabilities[capability.Name]; ok {
			return invalid("model_descriptor.validate", "capabilities", fmt.Sprintf("duplicate capability %q", capability.Name))
		}
		seenCapabilities[capability.Name] = struct{}{}
		if !d.Profile.AllowsDeepHooks() && (capability.Kind.IsDeep() || capability.HookKind != "") && capability.Declared != AvailabilityUnavailable {
			return invalid("model_descriptor.validate", "capabilities", fmt.Sprintf("profile %q must not declare deep capability %q as %q", d.Profile, capability.Name, capability.Declared))
		}
	}
	if err := d.Caches.Validate(); err != nil {
		return err
	}
	if err := validateResourceBudgets("model_descriptor.validate", d.ResourceEnvelope); err != nil {
		return err
	}
	if err := d.Deprecation.Validate(); err != nil {
		return err
	}
	seenArtifacts := make(map[string]struct{}, len(d.Artifacts))
	for _, artifact := range d.Artifacts {
		if err := artifact.Validate(); err != nil {
			return err
		}
		if _, ok := seenArtifacts[artifact.ID]; ok {
			return invalid("model_descriptor.validate", "artifacts", fmt.Sprintf("duplicate artifact id %q", artifact.ID))
		}
		seenArtifacts[artifact.ID] = struct{}{}
	}
	return nil
}

// ResourceKind identifies a local resource dimension.
type ResourceKind string

const (
	ResourceCPU       ResourceKind = "cpu"
	ResourceGPU       ResourceKind = "gpu"
	ResourceVRAM      ResourceKind = "vram"
	ResourceMemory    ResourceKind = "memory"
	ResourceStorage   ResourceKind = "storage"
	ResourceBandwidth ResourceKind = "bandwidth"
	ResourceEnergy    ResourceKind = "energy"
	ResourceThermal   ResourceKind = "thermal"
	ResourceBattery   ResourceKind = "battery"
)

// Valid reports whether k is a known resource kind.
func (k ResourceKind) Valid() bool {
	switch k {
	case ResourceCPU, ResourceGPU, ResourceVRAM, ResourceMemory, ResourceStorage,
		ResourceBandwidth, ResourceEnergy, ResourceThermal, ResourceBattery:
		return true
	default:
		return false
	}
}

// ResourceBudget declares a resource limit with explicit unit.
type ResourceBudget struct {
	Kind     ResourceKind
	Unit     string
	Limit    float64
	Priority int
}

// Validate checks a resource budget.
func (b ResourceBudget) Validate() error {
	if !b.Kind.Valid() {
		return invalid("resource_budget.validate", "kind", fmt.Sprintf("unknown resource kind %q", b.Kind))
	}
	if b.Unit == "" {
		return invalid("resource_budget.validate", "unit", "must not be empty")
	}
	if !finiteNonNegative(b.Limit) {
		return invalid("resource_budget.validate", "limit", "must be finite and non-negative")
	}
	return nil
}

// ResourceUsage reports observed resource use with explicit unit. Unknown marks
// a resource whose current usage is not known to the engine/adapter; unknown
// usage must never be interpreted as zero and must carry Used == 0 to avoid
// ambiguous values.
type ResourceUsage struct {
	Kind    ResourceKind
	Unit    string
	Used    float64
	Device  string
	Unknown bool
}

// Validate checks a resource usage report.
func (u ResourceUsage) Validate() error {
	if !u.Kind.Valid() {
		return invalid("resource_usage.validate", "kind", fmt.Sprintf("unknown resource kind %q", u.Kind))
	}
	if u.Unit == "" {
		return invalid("resource_usage.validate", "unit", "must not be empty")
	}
	if !finiteNonNegative(u.Used) {
		return invalid("resource_usage.validate", "used", "must be finite and non-negative")
	}
	if u.Unknown && u.Used != 0 {
		return invalid("resource_usage.validate", "used", "unknown usage must not report a value")
	}
	return nil
}

// DeviceInfo describes a compute device visible to an engine adapter.
type DeviceInfo struct {
	ID         string
	Name       string
	Kind       string
	Attributes map[string]string
}

// ResourceReport is a point-in-time engine resource report.
type ResourceReport struct {
	Usage      []ResourceUsage
	Devices    []DeviceInfo
	Degraded   bool
	Reason     string
	ObservedAt time.Time
}

// Validate checks a resource report.
func (r ResourceReport) Validate() error {
	if r.ObservedAt.IsZero() {
		return invalid("resource_report.validate", "observed_at", "must be set")
	}
	for _, usage := range r.Usage {
		if err := usage.Validate(); err != nil {
			return err
		}
	}
	for _, device := range r.Devices {
		if device.ID == "" {
			return invalid("resource_report.validate", "devices.id", "must not be empty")
		}
	}
	if r.Degraded && r.Reason == "" {
		return invalid("resource_report.validate", "reason", "must be set when degraded")
	}
	return nil
}

// HealthStatus is an engine health state.
type HealthStatus string

const (
	HealthReady    HealthStatus = "ready"
	HealthDegraded HealthStatus = "degraded"
	HealthNotReady HealthStatus = "not_ready"
	HealthStopped  HealthStatus = "stopped"
)

// Valid reports whether s is a known health status.
func (s HealthStatus) Valid() bool {
	switch s {
	case HealthReady, HealthDegraded, HealthNotReady, HealthStopped:
		return true
	default:
		return false
	}
}

// HealthReport is an engine health/readiness report.
type HealthReport struct {
	Status    HealthStatus
	Reason    string
	CheckedAt time.Time
	Details   map[string]string
}

// Validate checks a health report.
func (r HealthReport) Validate() error {
	if !r.Status.Valid() {
		return invalid("health_report.validate", "status", fmt.Sprintf("unknown health status %q", r.Status))
	}
	if r.CheckedAt.IsZero() {
		return invalid("health_report.validate", "checked_at", "must be set")
	}
	if r.Status != HealthReady && r.Reason == "" {
		return invalid("health_report.validate", "reason", "must be set when not ready")
	}
	return nil
}

// Info identifies the engine adapter and contract version.
type Info struct {
	Name            string
	Version         string
	Build           string
	ContractVersion string
}

// Validate checks engine metadata and contract compatibility.
func (i Info) Validate() error {
	if i.Name == "" {
		return invalid("engine_info.validate", "name", "must not be empty")
	}
	if i.Version == "" {
		return invalid("engine_info.validate", "version", "must not be empty")
	}
	if i.ContractVersion == "" {
		return invalid("engine_info.validate", "contract_version", "must not be empty")
	}
	if !ContractVersionCompatible(i.ContractVersion) {
		return invalid("engine_info.validate", "contract_version", fmt.Sprintf("unsupported contract version %q (want %q)", i.ContractVersion, ContractVersion))
	}
	return nil
}

func validateResourceBudgets(op string, budgets []ResourceBudget) error {
	for _, budget := range budgets {
		if err := budget.Validate(); err != nil {
			return NewError(ErrInvalidRequest, CodeInvalidRequest, op, err.Error(), WithCause(err))
		}
	}
	return nil
}

func finiteNonNegative(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0
}
