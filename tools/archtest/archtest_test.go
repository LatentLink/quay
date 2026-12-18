package archtest

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestModuleDependencies(t *testing.T) {
	root := moduleRoot(t)
	host := runtime.GOOS
	targets := []struct {
		name string
		goos string
	}{
		{name: "host", goos: host},
		{name: "linux", goos: "linux"},
		{name: "darwin", goos: "darwin"},
		{name: "windows", goos: "windows"},
	}
	seen := make(map[string]struct{})
	for _, target := range targets {
		if _, ok := seen[target.goos]; ok {
			continue
		}
		seen[target.goos] = struct{}{}
		t.Run(target.name, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), "go", "list", "-e", "-json", "./...")
			cmd.Dir = root
			if target.goos != host {
				cmd.Env = append(os.Environ(), "GOOS="+target.goos)
			}
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("go list -e -json ./... failed: %v\n%s", err, stderr.String())
			}

			decoder := jsontext.NewDecoder(&stdout)
			var packages []Package
			for {
				var pkg Package
				err := json.UnmarshalDecode(decoder, &pkg)
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					t.Fatalf("decoding go list output: %v", err)
				}
				packages = append(packages, pkg)
			}
			if len(packages) == 0 {
				t.Fatal("go list returned no packages")
			}

			violations := Check(packages)
			if len(violations) != 0 {
				var b strings.Builder
				for _, violation := range violations {
					b.WriteString(violation.Error())
					b.WriteByte('\n')
				}
				t.Fatalf("architecture dependency violations:\n%s", b.String())
			}
		})
	}
}

func TestModuleRootPathSafeForDepguardGlobs(t *testing.T) {
	root := filepath.ToSlash(moduleRoot(t))
	for _, segment := range strings.Split(root, "/") {
		switch segment {
		case "engine", "runtime", "adapters", "conformance", "testkit", "composition", "cmd", "tools":
			t.Fatalf("module root path %q contains reserved directory %q; depguard matches absolute paths and would mis-scope rules; rename the checkout directory", root, segment)
		}
	}
}

func TestCheckFailsOnForbiddenImports(t *testing.T) {
	tests := []struct {
		name        string
		pkg         Package
		wantImport  string
		wantContext string
	}{
		{
			name: "engine production imports runtime",
			pkg: Package{
				ImportPath: ModulePrefix + "/engine",
				Imports:    []string{ModulePrefix + "/runtime"},
			},
			wantImport:  ModulePrefix + "/runtime",
			wantContext: "production",
		},
		{
			name: "runtime production imports Linkport",
			pkg: Package{
				ImportPath: ModulePrefix + "/runtime",
				Imports:    []string{LinkportPrefix + "/ports"},
			},
			wantImport:  LinkportPrefix + "/ports",
			wantContext: "production",
		},
		{
			name: "runtime production imports reference mock adapter",
			pkg: Package{
				ImportPath: ModulePrefix + "/runtime",
				Imports:    []string{ModulePrefix + "/adapters/driven/engine/mock"},
			},
			wantImport:  ModulePrefix + "/adapters/driven/engine/mock",
			wantContext: "production",
		},
		{
			name: "runtime production imports testkit",
			pkg: Package{
				ImportPath: ModulePrefix + "/runtime",
				Imports:    []string{ModulePrefix + "/testkit"},
			},
			wantImport:  ModulePrefix + "/testkit",
			wantContext: "production",
		},
		{
			name: "driven adapter production imports runtime",
			pkg: Package{
				ImportPath: ModulePrefix + "/adapters/driven/engine/llamacpp",
				Imports:    []string{ModulePrefix + "/runtime"},
			},
			wantImport:  ModulePrefix + "/runtime",
			wantContext: "production",
		},
		{
			name: "driven adapter production imports Linkport",
			pkg: Package{
				ImportPath: ModulePrefix + "/adapters/driven/engine/closedprovider",
				Imports:    []string{LinkportPrefix + "/contract"},
			},
			wantImport:  LinkportPrefix + "/contract",
			wantContext: "production",
		},
		{
			name: "driving adapter production imports Linkport endpoint",
			pkg: Package{
				ImportPath: ModulePrefix + "/adapters/driving/linkport",
				Imports:    []string{LinkportPrefix + "/endpoint"},
			},
			wantImport:  LinkportPrefix + "/endpoint",
			wantContext: "production",
		},
		{
			name: "driving adapter production imports runtime subpackage",
			pkg: Package{
				ImportPath: ModulePrefix + "/adapters/driving/linkport",
				Imports:    []string{ModulePrefix + "/runtime/session"},
			},
			wantImport:  ModulePrefix + "/runtime/session",
			wantContext: "production",
		},
		{
			name: "driving adapter production imports driven adapter",
			pkg: Package{
				ImportPath: ModulePrefix + "/adapters/driving/linkport",
				Imports:    []string{ModulePrefix + "/adapters/driven/engine/mock"},
			},
			wantImport:  ModulePrefix + "/adapters/driven/engine/mock",
			wantContext: "production",
		},
		{
			name: "Linkport driving adapter production imports third-party library",
			pkg: Package{
				ImportPath: ModulePrefix + "/adapters/driving/linkport",
				Imports:    []string{"github.com/example/transport-lib"},
			},
			wantImport:  "github.com/example/transport-lib",
			wantContext: "production",
		},
		{
			name: "non-Linkport driving adapter imports Linkport",
			pkg: Package{
				ImportPath: ModulePrefix + "/adapters/driving/localipc",
				Imports:    []string{LinkportPrefix + "/ports"},
			},
			wantImport:  LinkportPrefix + "/ports",
			wantContext: "production",
		},
		{
			name: "conformance production imports runtime",
			pkg: Package{
				ImportPath: ModulePrefix + "/conformance/runner",
				Imports:    []string{ModulePrefix + "/runtime"},
			},
			wantImport:  ModulePrefix + "/runtime",
			wantContext: "production",
		},
		{
			name: "conformance test imports runtime subpackage",
			pkg: Package{
				ImportPath:   ModulePrefix + "/conformance",
				XTestImports: []string{ModulePrefix + "/runtime/session"},
			},
			wantImport:  ModulePrefix + "/runtime/session",
			wantContext: "test",
		},
		{
			name: "testkit production imports runtime",
			pkg: Package{
				ImportPath: ModulePrefix + "/testkit",
				Imports:    []string{ModulePrefix + "/runtime"},
			},
			wantImport:  ModulePrefix + "/runtime",
			wantContext: "production",
		},
		{
			name: "composition production imports testkit",
			pkg: Package{
				ImportPath: ModulePrefix + "/composition",
				Imports:    []string{ModulePrefix + "/testkit"},
			},
			wantImport:  ModulePrefix + "/testkit",
			wantContext: "production",
		},
		{
			name: "composition production imports third-party library",
			pkg: Package{
				ImportPath: ModulePrefix + "/composition",
				Imports:    []string{"github.com/santhosh-tekuri/jsonschema/v6"},
			},
			wantImport:  "github.com/santhosh-tekuri/jsonschema/v6",
			wantContext: "production",
		},
		{
			name: "cmd composition root imports third-party library",
			pkg: Package{
				ImportPath: ModulePrefix + "/cmd/quay",
				Imports:    []string{"github.com/santhosh-tekuri/jsonschema/v6"},
			},
			wantImport:  "github.com/santhosh-tekuri/jsonschema/v6",
			wantContext: "production",
		},
		{
			name: "cmd composition root imports runtime subpackage",
			pkg: Package{
				ImportPath: ModulePrefix + "/cmd/quay",
				Imports:    []string{ModulePrefix + "/runtime/session"},
			},
			wantImport:  ModulePrefix + "/runtime/session",
			wantContext: "production",
		},
		{
			name: "cmd composition root imports conformance",
			pkg: Package{
				ImportPath: ModulePrefix + "/cmd/quay",
				Imports:    []string{ModulePrefix + "/conformance"},
			},
			wantImport:  ModulePrefix + "/conformance",
			wantContext: "production",
		},
		{
			name: "tools import runtime",
			pkg: Package{
				ImportPath: ModulePrefix + "/tools/archtest",
				Imports:    []string{ModulePrefix + "/runtime"},
			},
			wantImport:  ModulePrefix + "/runtime",
			wantContext: "production",
		},
		{
			name: "engine tests import runtime",
			pkg: Package{
				ImportPath:  ModulePrefix + "/engine",
				TestImports: []string{ModulePrefix + "/runtime"},
			},
			wantImport:  ModulePrefix + "/runtime",
			wantContext: "test",
		},
		{
			name: "module root package imports engine",
			pkg: Package{
				ImportPath: ModulePrefix,
				Imports:    []string{ModulePrefix + "/engine"},
			},
			wantImport:  ModulePrefix + "/engine",
			wantContext: "production",
		},
		{
			name: "adapters grouping package imports engine",
			pkg: Package{
				ImportPath: ModulePrefix + "/adapters",
				Imports:    []string{ModulePrefix + "/engine"},
			},
			wantImport:  ModulePrefix + "/engine",
			wantContext: "production",
		},
		{
			name: "harnessports production imports runtime",
			pkg: Package{
				ImportPath: ModulePrefix + "/conformance/harnessports",
				Imports:    []string{ModulePrefix + "/runtime"},
			},
			wantImport:  ModulePrefix + "/runtime",
			wantContext: "production",
		},
		{
			name: "driving adapter production imports sibling driving adapter",
			pkg: Package{
				ImportPath: ModulePrefix + "/adapters/driving/localipc",
				Imports:    []string{ModulePrefix + "/adapters/driving/linkport"},
			},
			wantImport:  ModulePrefix + "/adapters/driving/linkport",
			wantContext: "production",
		},
		{
			name: "driven adapter production imports sibling driven adapter",
			pkg: Package{
				ImportPath: ModulePrefix + "/adapters/driven/engine/llamacpp",
				Imports:    []string{ModulePrefix + "/adapters/driven/engine/mock"},
			},
			wantImport:  ModulePrefix + "/adapters/driven/engine/mock",
			wantContext: "production",
		},
		{
			name: "cmd composition root imports tools",
			pkg: Package{
				ImportPath: ModulePrefix + "/cmd/quay",
				Imports:    []string{ModulePrefix + "/tools/archtest"},
			},
			wantImport:  ModulePrefix + "/tools/archtest",
			wantContext: "production",
		},
		{
			name: "unclassified module package",
			pkg: Package{
				ImportPath: ModulePrefix + "/mystery",
				Imports:    []string{},
			},
			wantImport:  ModulePrefix + "/mystery",
			wantContext: "package",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			violations := Check([]Package{tc.pkg})
			if len(violations) == 0 {
				t.Fatal("Check() returned no violations")
			}
			found := slices.ContainsFunc(violations, func(v Violation) bool {
				return v.Import == tc.wantImport && v.Context == tc.wantContext
			})
			if !found {
				t.Fatalf("violations = %+v, want import %q context %q", violations, tc.wantImport, tc.wantContext)
			}
		})
	}
}

func TestCheckAllowsSanctionedEdges(t *testing.T) {
	packages := []Package{
		{
			ImportPath: ModulePrefix + "/engine",
			Imports:    []string{"context", "errors"},
			TestImports: []string{
				ModulePrefix + "/testkit",
			},
		},
		{
			ImportPath: ModulePrefix + "/runtime",
			Imports: []string{
				"context",
				ModulePrefix + "/engine",
				ModulePrefix + "/runtime/session",
			},
			TestImports: []string{
				ModulePrefix + "/testkit",
				ModulePrefix + "/adapters/driven/engine/mock",
			},
		},
		{
			ImportPath: ModulePrefix + "/adapters/driving/linkport",
			Imports: []string{
				ModulePrefix + "/engine",
				ModulePrefix + "/runtime",
				LinkportPrefix + "/contract",
				LinkportPrefix + "/ports",
			},
			TestImports: []string{
				ModulePrefix + "/adapters/driving/linkport",
				ModulePrefix + "/testkit",
			},
		},
		{
			ImportPath: ModulePrefix + "/adapters/driving/localipc",
			Imports: []string{
				ModulePrefix + "/engine",
				ModulePrefix + "/runtime",
				"github.com/example/transport-lib",
			},
		},
		{
			ImportPath: ModulePrefix + "/adapters/driven/engine/llamacpp",
			Imports: []string{
				ModulePrefix + "/engine",
				"github.com/example/vendor-sdk",
			},
			TestImports: []string{
				ModulePrefix + "/adapters/driven/engine/llamacpp",
				ModulePrefix + "/testkit",
			},
		},
		{
			ImportPath: ModulePrefix + "/conformance",
			Imports: []string{
				ModulePrefix + "/engine",
				ModulePrefix + "/conformance/runner",
			},
			XTestImports: []string{
				ModulePrefix + "/runtime",
				ModulePrefix + "/adapters/driven/engine/mock",
				ModulePrefix + "/adapters/driven/engine/llamacpp",
				ModulePrefix + "/adapters/driven/engine/closedprovider",
				ModulePrefix + "/adapters/driving/linkport",
				ModulePrefix + "/testkit",
				LinkportPrefix + "/contract",
				LinkportPrefix + "/ports",
				LinkportPrefix + "/endpoint",
			},
		},
		{
			ImportPath: ModulePrefix + "/conformance/harnessports",
			Imports: []string{
				"context",
				ModulePrefix + "/engine",
			},
			TestImports: []string{
				ModulePrefix + "/testkit",
			},
		},
		{
			ImportPath: ModulePrefix + "/testkit",
			Imports: []string{
				ModulePrefix + "/engine",
				ModulePrefix + "/conformance/harnessports",
			},
		},
		{
			ImportPath: ModulePrefix + "/composition",
			Imports: []string{
				ModulePrefix + "/engine",
				ModulePrefix + "/runtime",
				ModulePrefix + "/adapters/driving/linkport",
				ModulePrefix + "/adapters/driven/engine/mock",
				LinkportPrefix + "/contract",
				LinkportPrefix + "/ports",
				LinkportPrefix + "/endpoint",
			},
			TestImports: []string{
				ModulePrefix + "/testkit",
			},
		},
		{
			ImportPath: ModulePrefix + "/cmd/quay",
			Imports: []string{
				ModulePrefix + "/composition",
				ModulePrefix + "/runtime",
				ModulePrefix + "/adapters/driven/engine/mock",
				ModulePrefix + "/testkit",
				LinkportPrefix + "/endpoint",
			},
		},
		{
			ImportPath: ModulePrefix + "/tools/archtest",
			Imports:    []string{"context", "slices"},
		},
	}
	if violations := Check(packages); len(violations) != 0 {
		t.Fatalf("sanctioned edges rejected: %+v", violations)
	}
}

func TestCheckOutputDeterministic(t *testing.T) {
	packages := []Package{
		{
			ImportPath: ModulePrefix + "/runtime",
			Imports:    []string{ModulePrefix + "/testkit", LinkportPrefix + "/ports"},
		},
		{
			ImportPath: ModulePrefix + "/engine",
			Imports:    []string{ModulePrefix + "/runtime"},
		},
		{
			ImportPath:   ModulePrefix + "/conformance",
			XTestImports: []string{ModulePrefix + "/runtime/session"},
		},
	}
	original := slices.Clone(packages)
	first := Check(packages)
	if !reflect.DeepEqual(packages, original) {
		t.Fatalf("Check() mutated input:\ngot=%+v\nwant=%+v", packages, original)
	}
	reversed := slices.Clone(packages)
	slices.Reverse(reversed)
	second := Check(reversed)
	if !slices.Equal(first, second) {
		t.Fatalf("Check() not order-independent:\nfirst=%+v\nsecond=%+v", first, second)
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolving module root: %v", err)
	}
	return root
}
