package linkport

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/LatentLink/linkport/contract"

	"github.com/LatentLink/quay/engine"
)

// ResourceBudgets maps the runtime's resource report and the model resource
// envelope into Linkport resource budgets. Usage is aggregated host-wide by
// (kind, unit) across devices because Linkport budgets are not device-scoped;
// negative usage is rejected by runtime/engine and Linkport validation rather
// than clamped. Usage keys without a declared envelope budget are omitted
// because Linkport requires a concrete budget value for every report. A declared
// envelope whose current usage is missing or explicitly unknown fails closed
// with a structured degraded provider error instead of reporting Usage: 0.
func (a *Adapter) ResourceBudgets(ctx context.Context) ([]contract.ResourceBudget, error) {
	report, err := a.host.Resources(ctx, a.currentHandle())
	if err != nil {
		return nil, a.mapEngineError("resource", "RESOURCE_BUDGET_ERROR", err)
	}
	type resourceKey struct {
		kind engine.ResourceKind
		unit string
	}
	observedAt := a.now().Format(time.RFC3339)
	if !report.ObservedAt.IsZero() {
		observedAt = report.ObservedAt.UTC().Format(time.RFC3339)
	}
	type observation struct {
		used    float64
		unknown bool
		seen    bool
	}
	usageByKey := make(map[resourceKey]observation, len(report.Usage))
	for _, usage := range report.Usage {
		key := resourceKey{kind: usage.Kind, unit: usage.Unit}
		observed := usageByKey[key]
		observed.seen = true
		if usage.Unknown {
			observed.unknown = true
		} else if !observed.unknown {
			observed.used += usage.Used
		}
		usageByKey[key] = observed
	}
	budgets := make([]contract.ResourceBudget, 0, len(a.descriptor.ResourceEnvelope))
	for i, budget := range a.descriptor.ResourceEnvelope {
		key := resourceKey{kind: budget.Kind, unit: budget.Unit}
		observed, ok := usageByKey[key]
		if !ok || !observed.seen || observed.unknown {
			return nil, a.newError(contract.ErrorCategoryDegraded, "RESOURCE_USAGE_UNKNOWN",
				fmt.Sprintf("resource usage for declared envelope %s/%s is unknown; refusing to fabricate zero usage", budget.Kind, budget.Unit),
				"resource", false, nil)
		}
		entry := contract.ResourceBudget{
			SchemaVersion:   contract.DefaultSchemaVersion,
			ContractVersion: contract.DefaultContractVersion,
			ResourceID:      fmt.Sprintf("quay:%s:%s:%s:%d", a.model, budget.Kind, budget.Unit, i),
			Kind:            linkportResourceKind(budget.Kind),
			Unit:            new(budget.Unit),
			Priority:        new(strconv.Itoa(budget.Priority)),
			Budget:          budget.Limit,
			Usage:           observed.used,
			UpdatedAt:       observedAt,
		}
		if err := contract.ValidateResourceBudget(entry); err != nil {
			return nil, a.newError(contract.ErrorCategoryBackendError, "INVALID_RESOURCE_BUDGET", err.Error(), "resource", false, err)
		}
		budgets = append(budgets, entry)
	}
	return budgets, nil
}

// LinkState returns the delegated link state or an explicit local connected
// default when no external link provider is injected. Callback errors
// propagate as structured Linkport errors instead of silently reporting
// connected.
func (a *Adapter) LinkState(ctx context.Context) (contract.LinkState, error) {
	var state contract.LinkState
	if a.linkState != nil {
		value, err := a.linkState(ctx)
		if err != nil {
			return contract.LinkState{}, a.mapCallbackError("link", "LINK_STATE_ERROR", err)
		}
		state = cloneLinkState(value)
	} else {
		state = contract.LinkState{
			LinkState:    contract.LinkStateConnected,
			StoreForward: false,
		}
	}
	if state.SchemaVersion == "" {
		state.SchemaVersion = contract.DefaultSchemaVersion
	}
	if state.ContractVersion == "" {
		state.ContractVersion = contract.DefaultContractVersion
	}
	if state.UpdatedAt == nil {
		state.UpdatedAt = new(a.now().Format(time.RFC3339))
	}
	if err := contract.ValidateLinkState(state); err != nil {
		return contract.LinkState{}, a.newError(contract.ErrorCategoryBackendError, "INVALID_LINK_STATE", err.Error(), "link", false, err)
	}
	return state, nil
}

// Timebase returns the delegated explicit timebase or the local endpoint-utc
// default when no external time provider is injected. Callback errors propagate
// as structured Linkport errors.
func (a *Adapter) Timebase(ctx context.Context) (contract.Timebase, error) {
	var timebase contract.Timebase
	if a.timebase != nil {
		value, err := a.timebase(ctx)
		if err != nil {
			return contract.Timebase{}, a.mapCallbackError("timebase", "TIMEBASE_ERROR", err)
		}
		timebase = cloneTimebase(value)
	} else {
		timebase = contract.Timebase{
			TimebaseID: contract.DefaultTimebaseID,
			Monotonic:  false,
		}
	}
	if timebase.SchemaVersion == "" {
		timebase.SchemaVersion = contract.DefaultSchemaVersion
	}
	if timebase.ContractVersion == "" {
		timebase.ContractVersion = contract.DefaultContractVersion
	}
	if timebase.Timestamp == "" {
		timebase.Timestamp = a.now().Format(time.RFC3339)
	}
	if err := contract.ValidateTimebase(timebase); err != nil {
		return contract.Timebase{}, a.newError(contract.ErrorCategoryBackendError, "INVALID_TIMEBASE", err.Error(), "timebase", false, err)
	}
	return timebase, nil
}

func linkportResourceKind(kind engine.ResourceKind) string {
	switch kind {
	case engine.ResourceCPU, engine.ResourceGPU, engine.ResourceVRAM, engine.ResourceMemory:
		return contract.ResourceKindCompute
	case engine.ResourceStorage:
		return contract.ResourceKindStorage
	case engine.ResourceBandwidth:
		return contract.ResourceKindBandwidth
	case engine.ResourceEnergy, engine.ResourceBattery:
		return contract.ResourceKindEnergy
	case engine.ResourceThermal:
		return contract.ResourceKindThermal
	default:
		return contract.ResourceKindOther
	}
}

func cloneLinkState(state contract.LinkState) contract.LinkState {
	if state.ContactWindowRef != nil {
		state.ContactWindowRef = new(*state.ContactWindowRef)
	}
	if state.OfflineCapable != nil {
		state.OfflineCapable = new(*state.OfflineCapable)
	}
	if state.UpdatedAt != nil {
		state.UpdatedAt = new(*state.UpdatedAt)
	}
	return state
}

func cloneTimebase(timebase contract.Timebase) contract.Timebase {
	if timebase.Freshness != nil {
		timebase.Freshness = new(*timebase.Freshness)
	}
	if timebase.ValidityWindow != nil {
		timebase.ValidityWindow = new(*timebase.ValidityWindow)
	}
	return timebase
}
