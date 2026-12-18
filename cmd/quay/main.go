// Command quay is an optional thin host-local composition-root executable over
// the embedded Quay runtime. It wires explicit composition only; it is not a
// daemon, network listener, or central planner, and contains no business logic.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/LatentLink/linkport/contract"

	"github.com/LatentLink/quay/adapters/driven/engine/llamacpp"
	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/composition"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
)

type summary struct {
	Status    string `json:"status"`
	Engine    string `json:"engine"`
	AdaptorID string `json:"adaptor_id"`
	AgentID   string `json:"agent_id"`
	ModelID   string `json:"model_id"`
	Output    string `json:"output,omitempty"`
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("quay", flag.ContinueOnError)
	flags.SetOutput(stderr)
	engineKind := flags.String("engine", "mock", "engine adapter: mock|llamacpp-http")
	profile := flags.String("profile", string(engine.ProfileOpenDeep), "mock access profile: open_deep|closed_shallow|mock_simulated|analytic")
	adaptorID := flags.String("adaptor-id", "quay-cli", "Linkport adaptor id / runtime session scope")
	agentID := flags.String("agent-id", "quay-agent", "Linkport agent id")
	modelID := flags.String("model-id", "quay-mock", "model id")
	modelVersion := flags.String("model-version", "1.0.0", "model version")
	modelHash := flags.String("model-hash", "sha256:quay-cli", "model hash")
	baseURL := flags.String("base-url", "", "loopback llama.cpp HTTP base URL (llamacpp-http)")
	contextWindow := flags.Int("context-window", 4096, "context window tokens")
	prompt := flags.String("prompt", "", "optional single interaction prompt")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "quay: unexpected positional arguments")
		return 2
	}
	if strings.TrimSpace(*adaptorID) == "" || strings.TrimSpace(*agentID) == "" {
		fmt.Fprintln(stderr, "quay: -adaptor-id and -agent-id must not be empty")
		return 2
	}
	if *contextWindow < 0 {
		fmt.Fprintln(stderr, "quay: -context-window must be non-negative")
		return 2
	}

	runtimeConfig := runtime.DefaultConfig()
	runtimeConfig.Environment = "cli"
	runtimeConfig.RuntimeVersion = "quay-cli"
	runtimeConfig.ContextWindowPerSlot = *contextWindow

	var adapter engine.Engine
	var descriptor engine.ModelDescriptor
	switch strings.ToLower(strings.TrimSpace(*engineKind)) {
	case "mock":
		access := engine.AccessProfile(strings.TrimSpace(*profile))
		if !access.Valid() {
			fmt.Fprintf(stderr, "quay: invalid -profile %q\n", *profile)
			return 2
		}
		engineAdapter := mock.New(mock.WithProfile(access), mock.WithEnvironment("cmd-quay"))
		adapter = engineAdapter
		descriptor = engineAdapter.Descriptor()
		if strings.TrimSpace(*modelID) != "quay-mock" && strings.TrimSpace(*modelID) != "" {
			descriptor.ID = engine.ModelID(strings.TrimSpace(*modelID))
		}
	case "llamacpp-http":
		if strings.TrimSpace(*baseURL) == "" {
			fmt.Fprintln(stderr, "quay: -base-url is required for llamacpp-http")
			return 2
		}
		if strings.TrimSpace(*modelID) == "" || strings.TrimSpace(*modelVersion) == "" || strings.TrimSpace(*modelHash) == "" {
			fmt.Fprintln(stderr, "quay: -model-id, -model-version, and -model-hash are required for llamacpp-http")
			return 2
		}
		protocol, err := llamacpp.NewHTTPProtocol(llamacpp.HTTPConfig{
			BaseURL: strings.TrimSpace(*baseURL), Model: strings.TrimSpace(*modelID),
			Version: strings.TrimSpace(*modelVersion),
		})
		if err != nil {
			fmt.Fprintf(stderr, "quay: %v\n", err)
			return 1
		}
		engineAdapter, err := llamacpp.New(llamacpp.Config{
			ModelID: engine.ModelID(strings.TrimSpace(*modelID)), Version: strings.TrimSpace(*modelVersion),
			Hash: strings.TrimSpace(*modelHash), ModelPath: strings.TrimSpace(*modelID),
			ContextWindow: *contextWindow, MaxInputTokens: *contextWindow,
			Protocol: protocol, Environment: "cmd-quay",
		})
		if err != nil {
			fmt.Fprintf(stderr, "quay: %v\n", err)
			return 1
		}
		adapter = engineAdapter
		descriptor = engineAdapter.Descriptor()
	default:
		fmt.Fprintf(stderr, "quay: unsupported -engine %q\n", *engineKind)
		return 2
	}

	bundle, err := composition.New(ctx, composition.Config{
		Runtime: runtimeConfig,
		Model:   composition.Model{Adapter: adapter, Descriptor: descriptor},
		Identity: composition.Identity{
			AdaptorID: strings.TrimSpace(*adaptorID),
			AgentID:   strings.TrimSpace(*agentID),
		},
		Environment: "cli",
	})
	if err != nil {
		fmt.Fprintf(stderr, "quay: %v\n", err)
		return 1
	}
	defer func() {
		if shutdownErr := bundle.Shutdown(context.WithoutCancel(ctx)); shutdownErr != nil {
			fmt.Fprintf(stderr, "quay: shutdown: %v\n", shutdownErr)
		}
	}()

	result := summary{
		Status: "ready", Engine: strings.ToLower(strings.TrimSpace(*engineKind)),
		AdaptorID: bundle.Manifest.AdaptorID, AgentID: bundle.Manifest.AgentID,
		ModelID: string(descriptor.ID),
	}
	if strings.TrimSpace(*prompt) != "" {
		interaction, err := bundle.Endpoint.Interact(ctx, contract.InteractionRequest{Input: *prompt})
		if err != nil {
			fmt.Fprintf(stderr, "quay: interaction: %v\n", err)
			return 1
		}
		result.Status = "completed"
		result.Output = interaction.Output
	}
	encoder := json.NewEncoder(stdout)
	if err := encoder.Encode(result); err != nil {
		if !errors.Is(err, io.ErrClosedPipe) {
			fmt.Fprintf(stderr, "quay: encode summary: %v\n", err)
		}
		return 1
	}
	return 0
}
