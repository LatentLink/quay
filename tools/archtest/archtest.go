// Package archtest checks Quay's module import graph against the ports and
// adapters dependency rules in AGENTS.md and ADR-0001.
package archtest

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// ModulePrefix is the Go module import path prefix for Quay packages.
const ModulePrefix = "github.com/LatentLink/quay"

// LinkportPrefix is the Go module import path prefix for Linkport packages.
const LinkportPrefix = "github.com/LatentLink/linkport"

// Package is the subset of `go list -json` metadata used by the architecture
// checker.
type Package struct {
	ImportPath   string   `json:"ImportPath"`
	Imports      []string `json:"Imports"`
	TestImports  []string `json:"TestImports"`
	XTestImports []string `json:"XTestImports"`
}

// Violation describes one forbidden module dependency.
type Violation struct {
	Package string
	Context string
	Import  string
	Rule    string
}

func (v Violation) Error() string {
	return fmt.Sprintf("%s (%s): forbidden import %q (%s)", v.Package, v.Context, v.Import, v.Rule)
}

type policy struct {
	rule   string
	allows func(importPath string) bool
}

// Check validates all module packages and returns deterministic violations.
func Check(packages []Package) []Violation {
	var violations []Violation
	seen := make(map[string]struct{})
	add := func(pkg Package, context string, imports []string, p policy) {
		for _, imp := range imports {
			if p.allows(imp) {
				continue
			}
			key := pkg.ImportPath + "\x00" + context + "\x00" + imp
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			violations = append(violations, Violation{
				Package: pkg.ImportPath,
				Context: context,
				Import:  imp,
				Rule:    p.rule,
			})
		}
	}

	sortedPackages := slices.Clone(packages)
	slices.SortFunc(sortedPackages, func(a, b Package) int {
		return cmp.Compare(a.ImportPath, b.ImportPath)
	})
	for _, pkg := range sortedPackages {
		if !isModulePackage(pkg.ImportPath) {
			continue
		}
		prod, testPolicy, ok := policiesFor(pkg.ImportPath)
		if !ok {
			violations = append(violations, Violation{
				Package: pkg.ImportPath,
				Context: "package",
				Import:  pkg.ImportPath,
				Rule:    "no architecture classification for module package",
			})
			continue
		}
		add(pkg, "production", pkg.Imports, prod)
		testImports := slices.Concat(pkg.TestImports, pkg.XTestImports)
		add(pkg, "test", testImports, testPolicy)
	}
	slices.SortFunc(violations, func(a, b Violation) int {
		if c := cmp.Compare(a.Package, b.Package); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Context, b.Context); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Import, b.Import); c != 0 {
			return c
		}
		return cmp.Compare(a.Rule, b.Rule)
	})
	return violations
}

func policiesFor(importPath string) (production, test policy, ok bool) {
	const (
		engineRoot           = ModulePrefix + "/engine"
		runtimeRoot          = ModulePrefix + "/runtime"
		adaptersRoot         = ModulePrefix + "/adapters"
		adaptersDrivingRoot  = adaptersRoot + "/driving"
		adaptersDrivenRoot   = adaptersRoot + "/driven"
		engineAdaptersRoot   = adaptersDrivenRoot + "/engine"
		linkportAdapterRoot  = adaptersDrivingRoot + "/linkport"
		mockAdapterRoot      = engineAdaptersRoot + "/mock"
		llamacppAdapterRoot  = engineAdaptersRoot + "/llamacpp"
		closedAdapterRoot    = engineAdaptersRoot + "/closedprovider"
		conformanceRoot      = ModulePrefix + "/conformance"
		harnessPortsRoot     = conformanceRoot + "/harnessports"
		testkitRoot          = ModulePrefix + "/testkit"
		compositionRoot      = ModulePrefix + "/composition"
		cmdRoot              = ModulePrefix + "/cmd"
		toolsRoot            = ModulePrefix + "/tools"
		linkportContractRoot = LinkportPrefix + "/contract"
		linkportPortsRoot    = LinkportPrefix + "/ports"
		linkportEndpointRoot = LinkportPrefix + "/endpoint"
		linkportTestkitRoot  = LinkportPrefix + "/testkit"
	)

	switch {
	case importPath == ModulePrefix:
		prod := policy{
			rule:   "module root documentation package imports stdlib only",
			allows: strictAllow(),
		}
		return prod, prod, true

	case hasPrefix(importPath, toolsRoot):
		prod := policy{
			rule:   "tools import stdlib and tools packages only",
			allows: strictAllow(toolsRoot),
		}
		return prod, prod, true

	case hasPrefix(importPath, engineRoot):
		prod := policy{
			rule:   "engine imports stdlib and engine packages only",
			allows: strictAllow(engineRoot),
		}
		testPolicy := policy{
			rule:   "engine tests may import stdlib, engine, and testkit",
			allows: strictAllow(engineRoot, testkitRoot),
		}
		return prod, testPolicy, true

	case hasPrefix(importPath, runtimeRoot):
		prod := policy{
			rule:   "runtime imports stdlib, engine, and runtime packages only",
			allows: strictAllow(engineRoot, runtimeRoot),
		}
		testPolicy := policy{
			rule:   "runtime tests may import stdlib, engine, runtime, testkit, and the reference mock adapter",
			allows: strictAllow(engineRoot, runtimeRoot, testkitRoot, mockAdapterRoot),
		}
		return prod, testPolicy, true

	case importPath == adaptersRoot, importPath == adaptersDrivingRoot, importPath == adaptersDrivenRoot, importPath == engineAdaptersRoot:
		prod := policy{
			rule:   "adapters grouping packages are documentation only",
			allows: strictAllow(),
		}
		return prod, prod, true

	case hasPrefix(importPath, linkportAdapterRoot):
		prod := policy{
			rule: "Linkport driving adapter imports stdlib, Linkport contract/ports, engine, and the runtime facade only; never third-party/vendor libraries, runtime subpackages, driven adapters, conformance, testkit, composition, cmd, or Linkport endpoint/conformance/adapters/testkit",
			allows: func(imp string) bool {
				if isStdlib(imp) {
					return true
				}
				if isModulePackage(imp) {
					return hasPrefix(imp, engineRoot) || imp == runtimeRoot || hasPrefix(imp, linkportAdapterRoot)
				}
				if isLinkportPackage(imp) {
					return hasPrefix(imp, linkportContractRoot) || hasPrefix(imp, linkportPortsRoot)
				}
				return false
			},
		}
		testPolicy := policy{
			rule: "Linkport driving adapter tests may additionally import Quay testkit, the reference mock adapter, and Linkport testkit",
			allows: func(imp string) bool {
				if isStdlib(imp) {
					return true
				}
				if isModulePackage(imp) {
					return hasPrefix(imp, engineRoot) || imp == runtimeRoot || hasPrefix(imp, testkitRoot) ||
						hasPrefix(imp, linkportAdapterRoot) || hasPrefix(imp, mockAdapterRoot)
				}
				if isLinkportPackage(imp) {
					return hasPrefix(imp, linkportContractRoot) || hasPrefix(imp, linkportPortsRoot) || hasPrefix(imp, linkportTestkitRoot)
				}
				return false
			},
		}
		return prod, testPolicy, true

	case hasPrefix(importPath, adaptersDrivingRoot):
		prod := policy{
			rule: "driving adapters import engine, the runtime facade, and optional third-party transport libraries only; never Linkport packages, runtime subpackages, driven adapters, conformance, testkit, composition, or cmd",
			allows: func(imp string) bool {
				if isStdlib(imp) {
					return true
				}
				if isModulePackage(imp) {
					return hasPrefix(imp, engineRoot) || imp == runtimeRoot
				}
				return !isLinkportPackage(imp)
			},
		}
		testPolicy := policy{
			rule: "driving adapter tests may additionally import testkit",
			allows: func(imp string) bool {
				if isStdlib(imp) {
					return true
				}
				if isModulePackage(imp) {
					return hasPrefix(imp, engineRoot) || imp == runtimeRoot || hasPrefix(imp, testkitRoot) || hasPrefix(imp, adaptersDrivingRoot)
				}
				return !isLinkportPackage(imp)
			},
		}
		return prod, testPolicy, true

	case hasPrefix(importPath, adaptersDrivenRoot):
		prod := policy{
			rule: "driven adapters import stdlib, engine, and vendor/protocol libraries only; never runtime, Linkport, driving adapters, conformance, testkit, composition, or cmd",
			allows: func(imp string) bool {
				if isStdlib(imp) {
					return true
				}
				if isModulePackage(imp) {
					return hasPrefix(imp, engineRoot)
				}
				return !isLinkportPackage(imp)
			},
		}
		testPolicy := policy{
			rule: "driven adapter tests may additionally import testkit",
			allows: func(imp string) bool {
				if isStdlib(imp) {
					return true
				}
				if isModulePackage(imp) {
					return hasPrefix(imp, engineRoot) || hasPrefix(imp, testkitRoot) || hasPrefix(imp, adaptersDrivenRoot)
				}
				return !isLinkportPackage(imp)
			},
		}
		return prod, testPolicy, true

	case hasPrefix(importPath, harnessPortsRoot):
		prod := policy{
			rule:   "conformance/harnessports imports stdlib, engine, and harnessports packages only",
			allows: strictAllow(engineRoot, harnessPortsRoot),
		}
		testPolicy := policy{
			rule:   "conformance/harnessports tests may additionally import testkit",
			allows: strictAllow(engineRoot, harnessPortsRoot, testkitRoot),
		}
		return prod, testPolicy, true

	case hasPrefix(importPath, conformanceRoot):
		prod := policy{
			rule:   "conformance production imports stdlib, engine, and conformance packages only",
			allows: strictAllow(engineRoot, conformanceRoot),
		}
		testPolicy := policy{
			rule: "conformance tests may wire runtime facade, reference adapters, testkit, and Linkport public packages; never runtime subpackages or Linkport internals",
			allows: func(imp string) bool {
				if isStdlib(imp) {
					return true
				}
				if isModulePackage(imp) {
					if imp == runtimeRoot {
						return true
					}
					return hasPrefix(imp, engineRoot) ||
						hasPrefix(imp, conformanceRoot) ||
						hasPrefix(imp, mockAdapterRoot) ||
						hasPrefix(imp, llamacppAdapterRoot) ||
						hasPrefix(imp, closedAdapterRoot) ||
						hasPrefix(imp, linkportAdapterRoot) ||
						hasPrefix(imp, testkitRoot)
				}
				if isLinkportPackage(imp) {
					return hasPrefix(imp, linkportContractRoot) ||
						hasPrefix(imp, linkportPortsRoot) ||
						hasPrefix(imp, linkportEndpointRoot)
				}
				return false
			},
		}
		return prod, testPolicy, true

	case hasPrefix(importPath, testkitRoot):
		prod := policy{
			rule:   "testkit imports stdlib, engine, and conformance/harnessports only",
			allows: strictAllow(engineRoot, harnessPortsRoot, testkitRoot),
		}
		return prod, prod, true

	case hasPrefix(importPath, compositionRoot):
		prod := policy{
			rule: "composition imports stdlib, Quay public packages, and Linkport public contract/ports/endpoint only; no testkit, conformance, tools, cmd, or third-party libraries",
			allows: func(imp string) bool {
				if isStdlib(imp) {
					return true
				}
				if isModulePackage(imp) {
					if hasPrefix(imp, runtimeRoot) {
						return imp == runtimeRoot
					}
					return hasPrefix(imp, engineRoot) ||
						hasPrefix(imp, adaptersDrivingRoot) ||
						hasPrefix(imp, adaptersDrivenRoot) ||
						hasPrefix(imp, compositionRoot)
				}
				if isLinkportPackage(imp) {
					return hasPrefix(imp, linkportContractRoot) ||
						hasPrefix(imp, linkportPortsRoot) ||
						hasPrefix(imp, linkportEndpointRoot)
				}
				return false
			},
		}
		testPolicy := policy{
			rule: "composition tests may additionally import Quay testkit and Linkport testkit",
			allows: func(imp string) bool {
				if isStdlib(imp) {
					return true
				}
				if isModulePackage(imp) {
					if hasPrefix(imp, runtimeRoot) {
						return imp == runtimeRoot
					}
					return hasPrefix(imp, engineRoot) ||
						hasPrefix(imp, adaptersDrivingRoot) ||
						hasPrefix(imp, adaptersDrivenRoot) ||
						hasPrefix(imp, compositionRoot) ||
						hasPrefix(imp, testkitRoot)
				}
				if isLinkportPackage(imp) {
					return hasPrefix(imp, linkportContractRoot) ||
						hasPrefix(imp, linkportPortsRoot) ||
						hasPrefix(imp, linkportEndpointRoot) ||
						hasPrefix(imp, linkportTestkitRoot)
				}
				return false
			},
		}
		return prod, testPolicy, true

	case hasPrefix(importPath, cmdRoot):
		prod := policy{
			rule: "cmd composition roots import stdlib, public Quay composition/runtime-facade/engine/adapter/testkit packages, and Linkport public contract/ports/endpoint only; never runtime subpackages, conformance, tools, or third-party transport/vendor libraries",
			allows: func(imp string) bool {
				if isStdlib(imp) {
					return true
				}
				if isModulePackage(imp) {
					if imp == runtimeRoot {
						return true
					}
					return hasPrefix(imp, engineRoot) ||
						hasPrefix(imp, adaptersDrivingRoot) ||
						hasPrefix(imp, adaptersDrivenRoot) ||
						hasPrefix(imp, compositionRoot) ||
						hasPrefix(imp, testkitRoot)
				}
				if isLinkportPackage(imp) {
					return hasPrefix(imp, linkportContractRoot) ||
						hasPrefix(imp, linkportPortsRoot) ||
						hasPrefix(imp, linkportEndpointRoot)
				}
				return false
			},
		}
		return prod, prod, true
	}
	return policy{}, policy{}, false
}

func strictAllow(prefixes ...string) func(string) bool {
	return func(importPath string) bool {
		if isStdlib(importPath) {
			return true
		}
		for _, prefix := range prefixes {
			if hasPrefix(importPath, prefix) {
				return true
			}
		}
		return false
	}
}

func hasPrefix(importPath, prefix string) bool {
	return importPath == prefix || strings.HasPrefix(importPath, prefix+"/")
}

func isModulePackage(importPath string) bool {
	return hasPrefix(importPath, ModulePrefix)
}

func isLinkportPackage(importPath string) bool {
	return hasPrefix(importPath, LinkportPrefix)
}

func isStdlib(importPath string) bool {
	first, _, _ := strings.Cut(importPath, "/")
	switch first {
	case "internal", "vendor", "cmd":
		return false
	}
	return !strings.Contains(first, ".")
}
