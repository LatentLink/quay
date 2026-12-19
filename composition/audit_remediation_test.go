package composition_test

import (
	"strings"
	"testing"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/composition"
	"github.com/LatentLink/quay/engine"
)

type descriptorlessAdapter struct {
	engine.Engine
}

func TestCompositionFailsClosedWithoutAdapterDescriptor(t *testing.T) {
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow), mock.WithEnvironment("test-env"))
	config := configFor(engine.ProfileOpenDeep, func(config *composition.Config) {
		config.Model.Adapter = &descriptorlessAdapter{Engine: base}
		config.Model.Descriptor = base.Descriptor()
	})
	if _, err := composition.New(t.Context(), config); err == nil || !strings.Contains(err.Error(), "Descriptor()") {
		t.Fatalf("composition.New(descriptor-less adapter) = %v, want Descriptor() refusal", err)
	}
}
