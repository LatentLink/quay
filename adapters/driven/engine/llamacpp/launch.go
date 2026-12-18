package llamacpp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// LaunchConfig configures the optional subprocess launch boundary for an
// upstream llama-server binary. No -ngl/-t flags are passed unless explicitly
// configured; no full host environment is inherited.
type LaunchConfig struct {
	BinaryPath    string
	ModelPath     string
	Host          string
	Port          int
	EnvAllowlist  []string
	GPULayers     *int
	Threads       *int
	ContextSize   *int
	BatchSize     *int
	ParallelSlots *int
}

func (c LaunchConfig) validatedHost() (string, error) {
	if strings.TrimSpace(c.BinaryPath) == "" {
		return "", fmt.Errorf("llamacpp: binary path is required")
	}
	if strings.TrimSpace(c.ModelPath) == "" {
		return "", fmt.Errorf("llamacpp: model path is required")
	}
	if c.Port <= 0 || c.Port > 65535 {
		return "", fmt.Errorf("llamacpp: port must be within 1..65535")
	}
	host := c.Host
	if host == "" {
		host = "127.0.0.1"
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return "", fmt.Errorf("llamacpp: launch host %q must be a literal loopback IP", host)
	}
	if c.GPULayers != nil && *c.GPULayers < 0 {
		return "", fmt.Errorf("llamacpp: gpu_layers must be non-negative when set")
	}
	if c.Threads != nil && *c.Threads <= 0 {
		return "", fmt.Errorf("llamacpp: threads must be positive when set")
	}
	if c.ContextSize != nil && *c.ContextSize <= 0 {
		return "", fmt.Errorf("llamacpp: context_size must be positive when set")
	}
	if c.BatchSize != nil && *c.BatchSize <= 0 {
		return "", fmt.Errorf("llamacpp: batch_size must be positive when set")
	}
	if c.ParallelSlots != nil && *c.ParallelSlots <= 0 {
		return "", fmt.Errorf("llamacpp: parallel_slots must be positive when set")
	}
	return host, nil
}

// BuildArgs constructs deterministic upstream llama-server arguments. Optional
// GPU/thread/context/batch/parallel flags appear only when explicitly set; no
// silent context or option defaults are injected beyond offline/no-webui and
// loopback binding.
func BuildArgs(cfg LaunchConfig) ([]string, error) {
	host, err := cfg.validatedHost()
	if err != nil {
		return nil, err
	}
	args := []string{
		"--model", cfg.ModelPath,
		"--host", host,
		"--port", strconv.Itoa(cfg.Port),
		"--offline",
		"--no-webui",
	}
	if cfg.GPULayers != nil {
		args = append(args, "-ngl", strconv.Itoa(*cfg.GPULayers))
	}
	if cfg.Threads != nil {
		args = append(args, "-t", strconv.Itoa(*cfg.Threads))
	}
	if cfg.ContextSize != nil {
		args = append(args, "--ctx-size", strconv.Itoa(*cfg.ContextSize))
	}
	if cfg.BatchSize != nil {
		args = append(args, "--batch-size", strconv.Itoa(*cfg.BatchSize))
	}
	if cfg.ParallelSlots != nil {
		args = append(args, "--parallel", strconv.Itoa(*cfg.ParallelSlots))
	}
	return args, nil
}

// MinimalEnvironment filters environ to explicitly allowlisted keys, sorted by
// key, and never inherits the full host environment.
func MinimalEnvironment(allowlist []string, environ []string) []string {
	allowed := make(map[string]struct{}, len(allowlist))
	for _, key := range allowlist {
		if key == "" || strings.ContainsRune(key, '=') {
			continue
		}
		allowed[key] = struct{}{}
	}
	values := make(map[string]string, len(allowed))
	for _, entry := range environ {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if _, ok := allowed[key]; ok {
			values[key] = value
		}
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	result := make([]string, 0, len(keys))
	for _, key := range keys {
		result = append(result, key+"="+values[key])
	}
	return result
}

// Command constructs the upstream server command with allowlisted environment
// and discarded stdout/stderr (no unattributed subprocess logs copied into
// structured errors).
func Command(ctx context.Context, cfg LaunchConfig) (*exec.Cmd, error) {
	args, err := BuildArgs(cfg)
	if err != nil {
		return nil, err
	}
	//nolint:gosec // binary path and validated args are explicit operator configuration, not untrusted input.
	cmd := exec.CommandContext(ctx, cfg.BinaryPath, args...)
	cmd.Env = MinimalEnvironment(cfg.EnvAllowlist, os.Environ())
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	cmd.Stdin = nil
	return cmd, nil
}

// Process is a launched upstream llama-server subprocess bound to ctx.
type Process struct {
	cmd      *exec.Cmd
	BaseURL  string
	stopOnce sync.Once
	stopErr  error
}

// StartProcess launches the configured upstream server. Callers own waiting
// for readiness via HTTPProtocol health and must call Stop.
func StartProcess(ctx context.Context, cfg LaunchConfig) (*Process, error) {
	host, err := cfg.validatedHost()
	if err != nil {
		return nil, err
	}
	args, err := BuildArgs(cfg)
	if err != nil {
		return nil, err
	}
	//nolint:gosec // binary path and validated args are explicit operator configuration, not untrusted input.
	cmd := exec.CommandContext(ctx, cfg.BinaryPath, args...)
	cmd.Env = MinimalEnvironment(cfg.EnvAllowlist, os.Environ())
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	cmd.Stdin = nil
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("llamacpp: start upstream server: %w", err)
	}
	return &Process{cmd: cmd, BaseURL: "http://" + net.JoinHostPort(host, strconv.Itoa(cfg.Port))}, nil
}

// Stop requests graceful termination and reaps the process. It is idempotent;
// if ctx expires before exit the process is killed.
func (p *Process) Stop(ctx context.Context) error {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return nil
	}
	p.stopOnce.Do(func() {
		if ctx == nil {
			ctx = context.Background()
		}
		_ = p.cmd.Process.Signal(os.Interrupt)
		done := make(chan error, 1)
		go func() {
			done <- p.cmd.Wait()
		}()
		select {
		case err := <-done:
			var exitErr *exec.ExitError
			if err != nil && !errors.As(err, &exitErr) {
				p.stopErr = err
			}
		case <-ctx.Done():
			_ = p.cmd.Process.Kill()
			var exitErr *exec.ExitError
			if err := <-done; err != nil && !errors.As(err, &exitErr) {
				p.stopErr = errors.Join(ctx.Err(), err)
			} else {
				p.stopErr = ctx.Err()
			}
		}
	})
	return p.stopErr
}
