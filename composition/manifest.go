package composition

import (
	"context"
	"fmt"
	"slices"

	"github.com/LatentLink/linkport/contract"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
)

func buildManifest(ctx context.Context, host *runtime.Host, handle engine.ModelHandle, descriptor engine.ModelDescriptor, config Config) (contract.CapabilityManifest, error) {
	expectedProfile, err := linkportAccessProfile(descriptor.Profile)
	if err != nil {
		return contract.CapabilityManifest{}, err
	}
	if config.Manifest != nil {
		manifest := cloneManifest(*config.Manifest)
		if err := contract.ValidateManifest(manifest); err != nil {
			return contract.CapabilityManifest{}, fmt.Errorf("composition: invalid supplied manifest: %w", err)
		}
		if err := validateAccessProfileClaim(manifest.AccessProfile, expectedProfile); err != nil {
			return contract.CapabilityManifest{}, err
		}
		if err := validateDeepCapabilityNames(manifest, descriptor); err != nil {
			return contract.CapabilityManifest{}, err
		}
		if err := validateMemoryContextOps(manifest.MemoryContextOps); err != nil {
			return contract.CapabilityManifest{}, err
		}
		supportedHooks, err := host.ControlHooks(ctx, handle)
		if err != nil {
			return contract.CapabilityManifest{}, err
		}
		if err := validateDeclaredControlHooks(manifest.ControlHooks, supportedHooks); err != nil {
			return contract.CapabilityManifest{}, err
		}
		return manifest, nil
	}

	accessProfile := config.Identity.AccessProfile
	if accessProfile == "" {
		accessProfile = expectedProfile
	}
	if err := validateAccessProfileClaim(accessProfile, expectedProfile); err != nil {
		return contract.CapabilityManifest{}, err
	}
	capabilities, err := deriveCapabilities(ctx, host, handle, descriptor, accessProfile)
	if err != nil {
		return contract.CapabilityManifest{}, err
	}
	manifestVersion := config.Identity.ManifestVersion
	if manifestVersion == "" {
		manifestVersion = "1.0.0"
	}
	adaptorID := config.Identity.AdaptorID
	if adaptorID == "" {
		adaptorID = "quay-" + string(descriptor.ID)
	}
	agentID := config.Identity.AgentID
	if agentID == "" {
		agentID = string(descriptor.ID)
	}
	agentClass := config.Identity.AgentClass
	if agentClass == "" {
		agentClass = descriptor.EngineBuild
		if agentClass == "" {
			agentClass = string(descriptor.Profile)
		}
	}
	version := config.Identity.Version
	if version == "" {
		version = descriptor.Version
	}
	modalities := make([]string, len(descriptor.Modalities))
	for i, modality := range descriptor.Modalities {
		modalities[i] = string(modality)
	}
	supportedModes := config.Identity.SupportedModes
	if supportedModes == nil {
		supportedModes = defaultSupportedModes(descriptor.Profile)
	}
	limitations := config.Identity.Limitations
	if limitations == nil {
		limitations = []string{
			"Quay runtime adapter exposes synchronous agent interaction only; no policy, coordination, or effect execution",
		}
		if descriptor.Profile == engine.ProfileAnalytic {
			limitations = append(limitations, "Analytic/non-neural engine has no tokenization or deep-hook surface")
		}
	}
	tools := cloneTools(config.Identity.Tools)
	simulationIO := contract.CapabilityManifestSimulationIO{
		Sensors:   nonNilStrings(config.Identity.SimulationIO.Sensors),
		Actuators: nonNilStrings(config.Identity.SimulationIO.Actuators),
		Tools:     nonNilStrings(config.Identity.SimulationIO.Tools),
	}
	memoryOps := config.Identity.MemoryContextOps
	if memoryOps == nil {
		memoryOps = []string{"read", "write", "invalidate"}
	} else {
		if err := validateMemoryContextOps(memoryOps); err != nil {
			return contract.CapabilityManifest{}, err
		}
		memoryOps = slices.Clone(memoryOps)
	}
	supportedHooks, err := host.ControlHooks(ctx, handle)
	if err != nil {
		return contract.CapabilityManifest{}, err
	}
	controlHooks := config.Identity.ControlHooks
	if controlHooks == nil {
		controlHooks = supportedHooks
	} else {
		if err := validateDeclaredControlHooks(controlHooks, supportedHooks); err != nil {
			return contract.CapabilityManifest{}, err
		}
		controlHooks = slices.Clone(controlHooks)
	}
	manifest := contract.CapabilityManifest{
		AdaptorID:        adaptorID,
		AgentID:          agentID,
		AgentClass:       agentClass,
		Version:          version,
		Modalities:       modalities,
		AccessProfile:    accessProfile,
		Capabilities:     capabilities,
		Tools:            tools,
		SimulationIO:     simulationIO,
		MemoryContextOps: nonNilStrings(memoryOps),
		ControlHooks:     nonNilStrings(controlHooks),
		SupportedModes:   nonNilStrings(supportedModes),
		Limitations:      nonNilStrings(limitations),
		SchemaVersion:    contract.DefaultSchemaVersion,
		ContractVersion:  contract.DefaultContractVersion,
		ManifestVersion:  manifestVersion,
	}
	if err := contract.ValidateManifest(manifest); err != nil {
		return contract.CapabilityManifest{}, fmt.Errorf("composition: derived manifest is invalid: %w", err)
	}
	return manifest, nil
}

func deriveCapabilities(ctx context.Context, host *runtime.Host, handle engine.ModelHandle, descriptor engine.ModelDescriptor, accessProfile string) ([]contract.CapabilityManifestCapability, error) {
	capabilities := make([]contract.CapabilityManifestCapability, 0, len(descriptor.Capabilities))
	for _, capability := range descriptor.Capabilities {
		if accessProfile != contract.AccessProfileOpenDeep && capability.Kind.IsDeep() {
			// Closed/shallow and simulated manifests must not expose deep model
			// capability names in the Linkport manifest.
			continue
		}
		result, err := host.Probe(ctx, engine.ProbeRequest{ModelHandle: handle, Name: capability.Name})
		if err != nil {
			return nil, fmt.Errorf("composition: probe capability %q: %w", capability.Name, err)
		}
		capabilities = append(capabilities, contract.CapabilityManifestCapability{
			Name:      capability.Name,
			HookKind:  linkportHookKind(capability.Kind),
			Available: result.Effective == engine.AvailabilityAvailable,
		})
	}
	return capabilities, nil
}

func buildProfileDeclaration(manifest contract.CapabilityManifest, descriptor engine.ModelDescriptor, config Config) (contract.ProfileDeclaration, error) {
	if config.Profile != nil {
		declaration := cloneProfileDeclaration(*config.Profile)
		if err := contract.ValidateProfileDeclaration(declaration); err != nil {
			return contract.ProfileDeclaration{}, fmt.Errorf("composition: invalid supplied profile declaration: %w", err)
		}
		if declaration.Kind != manifest.AccessProfile {
			return contract.ProfileDeclaration{}, fmt.Errorf("composition: profile declaration kind %q does not match manifest access_profile %q", declaration.Kind, manifest.AccessProfile)
		}
		if declaration.ManifestVersion != nil && *declaration.ManifestVersion != manifest.ManifestVersion {
			return contract.ProfileDeclaration{}, fmt.Errorf("composition: profile declaration manifest_version %q does not match manifest manifest_version %q", *declaration.ManifestVersion, manifest.ManifestVersion)
		}
		return declaration, nil
	}

	manifestAvailable := make(map[string]bool, len(manifest.Capabilities))
	for _, capability := range manifest.Capabilities {
		manifestAvailable[capability.Name] = capability.Available
	}
	deepAvailable := make([]string, 0)
	deepUnavailable := []string{"logits", "activations", "kv_cache", "steering_hooks"}
	for _, capability := range descriptor.Capabilities {
		if !capability.Kind.IsDeep() {
			continue
		}
		feature := linkportFeatureName(capability.Kind)
		if manifestAvailable[capability.Name] {
			deepAvailable = append(deepAvailable, feature)
			deepUnavailable = removeString(deepUnavailable, feature)
		} else {
			deepUnavailable = append(deepUnavailable, feature)
		}
	}
	deepAvailable = dedupeStrings(deepAvailable)
	deepUnavailable = dedupeStrings(deepUnavailable)

	declaration := contract.ProfileDeclaration{
		ProfileID:        manifest.AdaptorID + "-profile-" + manifest.AccessProfile,
		Kind:             manifest.AccessProfile,
		RequiredAccess:   []string{"agent_api"},
		OptionalFeatures: []string{},
		Unsupported:      []string{},
		SchemaVersion:    contract.DefaultSchemaVersion,
		ContractVersion:  contract.DefaultContractVersion,
		ManifestVersion:  new(manifest.ManifestVersion),
	}
	switch manifest.AccessProfile {
	case contract.AccessProfileOpenDeep:
		declaration.OptionalFeatures = nonNilStrings(deepAvailable)
		declaration.Unsupported = nonNilStrings(append(deepUnavailable, "training"))
	case contract.AccessProfileClosedShallow:
		declaration.Unsupported = nonNilStrings(append(deepUnavailable, "training"))
	case contract.AccessProfileMockSimulated:
		declaration.RequiredAccess = []string{"mock_agent_api"}
		declaration.Unsupported = nonNilStrings(append(deepUnavailable, "live_model_access"))
	default:
		return contract.ProfileDeclaration{}, fmt.Errorf("composition: unsupported access profile %q", manifest.AccessProfile)
	}
	if err := contract.ValidateProfileDeclaration(declaration); err != nil {
		return contract.ProfileDeclaration{}, fmt.Errorf("composition: derived profile declaration is invalid: %w", err)
	}
	return declaration, nil
}

func linkportAccessProfile(profile engine.AccessProfile) (string, error) {
	switch profile {
	case engine.ProfileOpenDeep:
		return contract.AccessProfileOpenDeep, nil
	case engine.ProfileClosedShallow:
		return contract.AccessProfileClosedShallow, nil
	case engine.ProfileMockSimulated:
		return contract.AccessProfileMockSimulated, nil
	case engine.ProfileAnalytic:
		return contract.AccessProfileClosedShallow, nil
	default:
		return "", fmt.Errorf("composition: unsupported engine access profile %q", profile)
	}
}

func linkportHookKind(kind engine.CapabilityKind) string {
	switch kind {
	case engine.CapabilityGeneration, engine.CapabilityStreaming, engine.CapabilityAnalytic:
		return "interaction"
	case engine.CapabilityTools:
		return "tool"
	default:
		return "other"
	}
}

func linkportFeatureName(kind engine.CapabilityKind) string {
	switch kind {
	case engine.CapabilityKVState:
		return "kv_cache"
	case engine.CapabilitySteering:
		return "steering_hooks"
	default:
		return string(kind)
	}
}

func defaultSupportedModes(profile engine.AccessProfile) []string {
	if profile == engine.ProfileMockSimulated {
		return []string{contract.ModeSimulation, contract.ModeRehearsal, contract.ModeShadow}
	}
	return []string{
		contract.ModeSimulation,
		contract.ModeRehearsal,
		contract.ModeShadow,
		contract.ModeLive,
	}
}

func removeString(values []string, target string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value != target {
			result = append(result, value)
		}
	}
	return result
}

func validateAccessProfileClaim(requested, engineProfile string) error {
	requestedRank, err := accessProfileRank(requested)
	if err != nil {
		return err
	}
	engineRank, err := accessProfileRank(engineProfile)
	if err != nil {
		return err
	}
	if requestedRank > engineRank {
		return fmt.Errorf("composition: access profile %q over-claims engine profile %q", requested, engineProfile)
	}
	return nil
}

func accessProfileRank(profile string) (int, error) {
	switch profile {
	case contract.AccessProfileOpenDeep:
		return 3, nil
	case contract.AccessProfileClosedShallow:
		return 2, nil
	case contract.AccessProfileMockSimulated:
		return 1, nil
	default:
		return 0, fmt.Errorf("composition: unsupported linkport access profile %q", profile)
	}
}

func validateDeepCapabilityNames(manifest contract.CapabilityManifest, descriptor engine.ModelDescriptor) error {
	if manifest.AccessProfile == contract.AccessProfileOpenDeep {
		return nil
	}
	deepNames := make(map[string]struct{})
	for _, capability := range descriptor.Capabilities {
		if capability.Kind.IsDeep() {
			deepNames[capability.Name] = struct{}{}
		}
	}
	for _, capability := range manifest.Capabilities {
		if _, ok := deepNames[capability.Name]; ok {
			return fmt.Errorf("composition: manifest access_profile %q must not declare deep capability %q", manifest.AccessProfile, capability.Name)
		}
	}
	return nil
}

func validateMemoryContextOps(ops []string) error {
	for _, op := range ops {
		switch op {
		case "read", "write", "invalidate":
		default:
			return fmt.Errorf("composition: memory_context_ops entry %q is not backed by Linkport MemoryStore", op)
		}
	}
	return nil
}

func dedupeStrings(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return slices.Clone(values)
}

func cloneManifest(manifest contract.CapabilityManifest) contract.CapabilityManifest {
	manifest.Capabilities = slices.Clone(manifest.Capabilities)
	manifest.ControlHooks = nonNilStrings(manifest.ControlHooks)
	manifest.Limitations = nonNilStrings(manifest.Limitations)
	manifest.MemoryContextOps = nonNilStrings(manifest.MemoryContextOps)
	manifest.Modalities = nonNilStrings(manifest.Modalities)
	manifest.SupportedModes = nonNilStrings(manifest.SupportedModes)
	manifest.SimulationIO.Sensors = nonNilStrings(manifest.SimulationIO.Sensors)
	manifest.SimulationIO.Actuators = nonNilStrings(manifest.SimulationIO.Actuators)
	manifest.SimulationIO.Tools = nonNilStrings(manifest.SimulationIO.Tools)
	manifest.Tools = cloneTools(manifest.Tools)
	return manifest
}

func cloneTools(tools []contract.CapabilityManifestTool) []contract.CapabilityManifestTool {
	if tools == nil {
		return []contract.CapabilityManifestTool{}
	}
	cloned := make([]contract.CapabilityManifestTool, len(tools))
	for i, tool := range tools {
		cloned[i] = tool
		if tool.Kind != nil {
			cloned[i].Kind = new(*tool.Kind)
		}
		if tool.Description != nil {
			cloned[i].Description = new(*tool.Description)
		}
	}
	return cloned
}

func cloneProfileDeclaration(declaration contract.ProfileDeclaration) contract.ProfileDeclaration {
	declaration.RequiredAccess = nonNilStrings(declaration.RequiredAccess)
	declaration.OptionalFeatures = nonNilStrings(declaration.OptionalFeatures)
	declaration.Unsupported = nonNilStrings(declaration.Unsupported)
	if declaration.ManifestVersion != nil {
		declaration.ManifestVersion = new(*declaration.ManifestVersion)
	}
	return declaration
}

func validateDeclaredControlHooks(declared, supported []string) error {
	allowed := make(map[string]bool, len(supported))
	for _, hook := range supported {
		allowed[hook] = true
	}
	for _, hook := range declared {
		if !allowed[hook] {
			return fmt.Errorf("composition: control hook %q is not effectively supported by the runtime/model descriptor", hook)
		}
	}
	return nil
}
