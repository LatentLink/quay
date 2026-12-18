package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestRunMockValidateAndPrompt(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), []string{"-engine", "mock", "-adaptor-id", "agent-a", "-agent-id", "agent-a"}, &stdout, &stderr); code != 0 {
		t.Fatalf("run(validate) = %d stderr=%q", code, stderr.String())
	}
	var decoded summary
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("decode summary: %v (%q)", err, stdout.String())
	}
	if decoded.Status != "ready" || decoded.AdaptorID != "agent-a" || decoded.Engine != "mock" {
		t.Fatalf("summary = %+v", decoded)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run(t.Context(), []string{"-engine", "mock", "-prompt", "hello"}, &stdout, &stderr); code != 0 {
		t.Fatalf("run(prompt) = %d stderr=%q", code, stderr.String())
	}
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("decode summary(prompt): %v", err)
	}
	if decoded.Status != "completed" || !strings.Contains(decoded.Output, "hello") {
		t.Fatalf("prompt summary = %+v", decoded)
	}
}

func TestRunRejectsInvalidConfiguration(t *testing.T) {
	cases := [][]string{
		{"-engine", "unknown"},
		{"-engine", "llamacpp-http"},
		{"-engine", "llamacpp-http", "-base-url", "http://192.0.2.10:8080"},
		{"-engine", "mock", "-profile", "bad-profile"},
		{"-engine", "mock", "-context-window", "-1"},
		{"-engine", "mock", "-adaptor-id", ""},
		{"-engine", "mock", "extra"},
	}
	for _, args := range cases {
		var stdout, stderr bytes.Buffer
		if code := run(context.Background(), args, &stdout, &stderr); code == 0 {
			t.Fatalf("run(%v) succeeded, want non-zero", args)
		}
		if stderr.Len() == 0 {
			t.Fatalf("run(%v) produced no diagnostic", args)
		}
	}
}

func TestRunMockModelIdentityFlags(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(t.Context(), []string{
		"-engine", "mock", "-model-id", "custom-model", "-model-version", "9.9.9", "-model-hash", "sha256:custom",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run(identity) = %d stderr=%q", code, stderr.String())
	}
	var decoded summary
	if err := json.Unmarshal(stdout.Bytes(), &decoded); err != nil {
		t.Fatalf("decode summary: %v", err)
	}
	if decoded.ModelID != "custom-model" {
		t.Fatalf("model id = %q, want custom-model", decoded.ModelID)
	}
}
