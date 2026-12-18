#!/usr/bin/env python3
"""Smoke-test depguard architecture rules against temporary fixtures."""

from __future__ import annotations

import fcntl
import os
import shutil
import signal
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
LINT = ROOT / ".bin" / "golangci-lint"

FIXTURES: dict[str, str] = {
    "engine/zz_depguard_fixture_tmp.go": "package engine\n\nconst zzDepguardSmokeMarker = 1\n",
    "engine/sub/zz_depguard_fixture_tmp.go": "package sub\n\nconst zzDepguardSmokeMarker = 1\n",
    "runtime/zz_depguard_fixture_tmp.go": "package runtime\n\nconst zzDepguardSmokeMarker = 1\n",
    "runtime/session/zz_depguard_fixture_tmp.go": "package session\n\nconst zzDepguardSmokeMarker = 1\n",
    "testkit/zz_depguard_fixture_tmp.go": "package testkit\n\nconst zzDepguardSmokeMarker = 1\n",
    "vendorfixture/zz_depguard_fixture_tmp.go": "package vendorfixture\n\nconst zzDepguardSmokeMarker = 1\n",
    "adapters/zz_depguard_fixture_tmp.go": "package adapters\n\nconst zzDepguardSmokeMarker = 1\n",
    "adapters/driving/zz_depguard_fixture_tmp.go": "package driving\n\nconst zzDepguardSmokeMarker = 1\n",
    "adapters/driven/zz_depguard_fixture_tmp.go": "package driven\n\nconst zzDepguardSmokeMarker = 1\n",
    "adapters/driven/engine/zz_depguard_fixture_tmp.go": "package engine\n\nconst zzDepguardSmokeMarker = 1\n",
    "adapters/driven/engine/mock/zz_depguard_fixture_tmp.go": "package mock\n\nconst zzDepguardSmokeMarker = 1\n",
    "adapters/driven/engine/llamacpp/zz_depguard_fixture_tmp.go": "package llamacpp\n\nconst zzDepguardSmokeMarker = 1\n",
    "adapters/driving/linkport/zz_depguard_fixture_tmp.go": "package linkport\n\nconst zzDepguardSmokeMarker = 1\n",
    "adapters/driving/linkport/sub/zz_depguard_fixture_tmp.go": "package sub\n\nconst zzDepguardSmokeMarker = 1\n",
    "conformance/zz_depguard_fixture_tmp.go": "package conformance\n\nconst zzDepguardSmokeMarker = 1\n",
    "conformance/sub/zz_depguard_fixture_tmp.go": "package sub\n\nconst zzDepguardSmokeMarker = 1\n",
    "conformance/harnessports/zz_depguard_fixture_tmp.go": "package harnessports\n\nconst zzDepguardSmokeMarker = 1\n",
    "conformance/harnessports/sub/zz_depguard_fixture_tmp.go": "package sub\n\nconst zzDepguardSmokeMarker = 1\n",
    "composition/zz_depguard_fixture_tmp.go": "package composition\n\nconst zzDepguardSmokeMarker = 1\n",
    "composition/sub/zz_depguard_fixture_tmp.go": "package sub\n\nconst zzDepguardSmokeMarker = 1\n",
    "testkit/sub/zz_depguard_fixture_tmp.go": "package sub\n\nconst zzDepguardSmokeMarker = 1\n",
    "cmd/quay/zz_depguard_fixture_tmp.go": "package main\n\nconst zzDepguardSmokeMarker = 1\n",
    "cmd/quay/sub/zz_depguard_fixture_tmp.go": "package main\n\nconst zzDepguardSmokeMarker = 1\n",
}

LINKPORT_STUB_GO_MOD = """module github.com/LatentLink/linkport

go {go_version}
"""

LINKPORT_STUB_FILES: dict[str, str] = {
    "contract/contract.go": "package contract\n\nconst zzDepguardSmokeMarker = 1\n",
    "ports/ports.go": "package ports\n\nconst zzDepguardSmokeMarker = 1\n",
    "endpoint/endpoint.go": "package endpoint\n\nconst zzDepguardSmokeMarker = 1\n",
}

STUB_ROOT = ROOT / "zz_depguard_linkport_stub"
GOWORK = ROOT / "zz_depguard_smoke.work"
CREATED_DIRS: set[Path] = set()


def ensure_dir(path: Path) -> None:
    missing: list[Path] = []
    current = path
    while current != ROOT and not current.exists():
        missing.append(current)
        current = current.parent
    path.mkdir(parents=True, exist_ok=True)
    CREATED_DIRS.update(missing)
    if path != ROOT:
        CREATED_DIRS.add(path)


def go_version() -> str:
    for line in (ROOT / "go.mod").read_text(encoding="utf-8").splitlines():
        fields = line.split()
        if len(fields) == 2 and fields[0] == "go":
            return fields[1]
    raise RuntimeError("go.mod has no go directive")


def lint_env() -> dict[str, str]:
    env = os.environ.copy()
    env["GOWORK"] = str(GOWORK)
    return env


def run_lint(pkg: str) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        [str(LINT), "run", "--enable-only=depguard", f"./{pkg}"],
        cwd=ROOT,
        env=lint_env(),
        text=True,
        capture_output=True,
    )


def check_case(
    relpath: str,
    content: str,
    expect_fail: bool,
    needle: str,
) -> bool:
    path = ROOT / relpath
    ensure_dir(path.parent)
    try:
        path.write_text(content, encoding="utf-8")
        pkg = Path(relpath).parent.as_posix()
        proc = run_lint(pkg)
        output = proc.stdout + proc.stderr
        if expect_fail:
            ok = (
                proc.returncode != 0
                and needle in output
                and "is not allowed from list" in output
            )
        else:
            ok = proc.returncode == 0
        if not ok:
            print(f"FAILED smoke case: {relpath} expect_fail={expect_fail}")
            print(output)
        else:
            print(f"ok: {relpath} (expect_fail={expect_fail})")
        return ok
    finally:
        path.unlink(missing_ok=True)


def setup_workspace() -> None:
    version = go_version()
    STUB_ROOT.mkdir(parents=True, exist_ok=True)
    (STUB_ROOT / "go.mod").write_text(
        LINKPORT_STUB_GO_MOD.format(go_version=version), encoding="utf-8"
    )
    for relpath, content in LINKPORT_STUB_FILES.items():
        path = STUB_ROOT / relpath
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content, encoding="utf-8")
    GOWORK.write_text(
        f"go {version}\n\nuse (\n\t.\n\t./zz_depguard_linkport_stub\n)\n",
        encoding="utf-8",
    )


def cleanup_workspace() -> None:
    GOWORK.unlink(missing_ok=True)
    shutil.rmtree(STUB_ROOT, ignore_errors=True)


def remove_stale_artifacts() -> None:
    for path in sorted(ROOT.rglob("zz_depguard_*"), key=lambda p: len(p.parts), reverse=True):
        if any(part in {".git", ".bin", ".obsidian"} for part in path.parts):
            continue
        if path.is_dir():
            shutil.rmtree(path, ignore_errors=True)
        else:
            path.unlink(missing_ok=True)


def cleanup_fixture_dirs() -> None:
    for relpath in FIXTURES:
        (ROOT / relpath).unlink(missing_ok=True)
    for path in sorted(CREATED_DIRS, key=lambda p: len(p.parts), reverse=True):
        try:
            path.rmdir()
        except OSError:
            pass


def main() -> int:
    if not LINT.exists():
        print(f"missing {LINT}; run `task tools` first", file=sys.stderr)
        return 1

    def handle_sigterm(signum: int, _frame: object) -> None:
        raise SystemExit(128 + signum)

    signal.signal(signal.SIGTERM, handle_sigterm)
    lock_path = ROOT / ".bin" / ".depguard-smoke.lock"
    with lock_path.open("w", encoding="utf-8") as lock_file:
        fcntl.flock(lock_file, fcntl.LOCK_EX)
        remove_stale_artifacts()
        try:
            setup_workspace()
            for relpath, content in FIXTURES.items():
                path = ROOT / relpath
                ensure_dir(path.parent)
                path.write_text(content, encoding="utf-8")

            cases = [
                (
                    "engine/zz_depguard_smoke_allow_tmp.go",
                    'package engine\n\nimport "github.com/LatentLink/quay/engine/sub"\n\nvar _ = sub.zzDepguardSmokeMarker\n',
                    False,
                    "",
                ),
                (
                    "engine/zz_depguard_smoke_tmp.go",
                    'package engine\n\nimport _ "github.com/LatentLink/quay/vendorfixture"\n',
                    True,
                    "depguard",
                ),
                (
                    "engine/zz_depguard_smoke_tmp.go",
                    'package engine\n\nimport _ "github.com/LatentLink/quay/adapters/driven/engine/llamacpp"\n',
                    True,
                    "depguard",
                ),
                (
                    "runtime/zz_depguard_smoke_tmp.go",
                    'package runtime\n\nimport _ "github.com/LatentLink/quay/adapters/driven/engine/mock"\n',
                    True,
                    "depguard",
                ),
                (
                    "runtime/zz_depguard_smoke_linkport_tmp.go",
                    'package runtime\n\nimport _ "github.com/LatentLink/linkport/ports"\n',
                    True,
                    "depguard",
                ),
                (
                    "runtime/zz_depguard_smoke_tmp_test.go",
                    'package runtime_test\n\nimport (\n\t"testing"\n\n\tmock "github.com/LatentLink/quay/adapters/driven/engine/mock"\n\t"github.com/LatentLink/quay/testkit"\n)\n\nfunc TestSmoke(*testing.T) { _ = mock.zzDepguardSmokeMarker; _ = testkit.zzDepguardSmokeMarker }\n',
                    False,
                    "",
                ),
                (
                    "engine/sub/zz_depguard_smoke_tmp.go",
                    'package sub\n\nimport _ "github.com/LatentLink/quay/runtime"\n',
                    True,
                    "depguard",
                ),
                (
                    "runtime/session/zz_depguard_smoke_tmp.go",
                    'package session\n\nimport _ "github.com/LatentLink/linkport/ports"\n',
                    True,
                    "depguard",
                ),
                (
                    "adapters/driven/engine/llamacpp/zz_depguard_smoke_tmp.go",
                    'package llamacpp\n\nimport vendorfixture "github.com/LatentLink/quay/vendorfixture"\n\nvar _ = vendorfixture.zzDepguardSmokeMarker\n',
                    False,
                    "",
                ),
                (
                    "adapters/driven/engine/llamacpp/zz_depguard_smoke_runtime_tmp.go",
                    'package llamacpp\n\nimport _ "github.com/LatentLink/quay/runtime"\n',
                    True,
                    "depguard",
                ),
                (
                    "adapters/driven/engine/llamacpp/zz_depguard_smoke_sibling_tmp.go",
                    'package llamacpp\n\nimport _ "github.com/LatentLink/quay/adapters/driven/engine/mock"\n',
                    True,
                    "depguard",
                ),
                (
                    "adapters/driven/engine/llamacpp/zz_depguard_smoke_tmp_test.go",
                    'package llamacpp_test\n\nimport (\n\t"testing"\n\n\tllamacpp "github.com/LatentLink/quay/adapters/driven/engine/llamacpp"\n\t"github.com/LatentLink/quay/testkit"\n)\n\nfunc TestSmoke(*testing.T) { _ = llamacpp.zzDepguardSmokeMarker; _ = testkit.zzDepguardSmokeMarker }\n',
                    False,
                    "",
                ),
                (
                    "adapters/driven/engine/llamacpp/zz_depguard_smoke_sibling_tmp_test.go",
                    'package llamacpp_test\n\nimport (\n\t"testing"\n\n\tmock "github.com/LatentLink/quay/adapters/driven/engine/mock"\n)\n\nfunc TestSmoke(*testing.T) { _ = mock.zzDepguardSmokeMarker }\n',
                    False,
                    "",
                ),
                (
                    "adapters/driving/linkport/zz_depguard_smoke_linkport_tmp.go",
                    'package linkport\n\nimport (\n\t"github.com/LatentLink/linkport/contract"\n\t"github.com/LatentLink/linkport/ports"\n)\n\nvar _ = contract.zzDepguardSmokeMarker\nvar _ = ports.zzDepguardSmokeMarker\n',
                    False,
                    "",
                ),
                (
                    "adapters/driving/linkport/zz_depguard_smoke_vendor_tmp.go",
                    'package linkport\n\nimport _ "github.com/LatentLink/quay/vendorfixture"\n',
                    True,
                    "depguard",
                ),
                (
                    "adapters/driving/linkport/zz_depguard_smoke_sub_tmp.go",
                    'package linkport\n\nimport _ "github.com/LatentLink/quay/runtime/session"\n',
                    True,
                    "depguard",
                ),
                (
                    "adapters/driving/linkport/sub/zz_depguard_smoke_tmp.go",
                    'package sub\n\nimport _ "github.com/LatentLink/quay/runtime/session"\n',
                    True,
                    "depguard",
                ),
                (
                    "adapters/driving/linkport/zz_depguard_smoke_tmp_test.go",
                    'package linkport_test\n\nimport (\n\t"testing"\n\n\t"github.com/LatentLink/linkport/contract"\n\t"github.com/LatentLink/quay/adapters/driving/linkport"\n\t"github.com/LatentLink/quay/testkit"\n)\n\nfunc TestSmoke(*testing.T) { _ = contract.zzDepguardSmokeMarker; _ = linkport.zzDepguardSmokeMarker; _ = testkit.zzDepguardSmokeMarker }\n',
                    False,
                    "",
                ),
                (
                    "adapters/driving/localipc/zz_depguard_smoke_tmp.go",
                    'package localipc\n\nimport "github.com/LatentLink/quay/engine"\n\nvar _ = engine.zzDepguardSmokeMarker\n',
                    False,
                    "",
                ),
                (
                    "adapters/driving/localipc/zz_depguard_smoke_runtime_tmp.go",
                    'package localipc\n\nimport "github.com/LatentLink/quay/runtime"\n\nvar _ = runtime.zzDepguardSmokeMarker\n',
                    False,
                    "",
                ),
                (
                    "adapters/driving/localipc/zz_depguard_smoke_driving_tmp.go",
                    'package localipc\n\nimport _ "github.com/LatentLink/quay/adapters/driving/linkport"\n',
                    True,
                    "depguard",
                ),
                (
                    "adapters/driving/localipc/zz_depguard_smoke_tools_tmp.go",
                    'package localipc\n\nimport _ "github.com/LatentLink/quay/tools/archtest"\n',
                    True,
                    "depguard",
                ),
                (
                    "adapters/driving/localipc/zz_depguard_smoke_root_tmp.go",
                    'package localipc\n\nimport _ "github.com/LatentLink/quay"\n',
                    True,
                    "depguard",
                ),
                (
                    "adapters/driving/localipc/zz_depguard_smoke_tmp_test.go",
                    'package localipc_test\n\nimport (\n\t"testing"\n\n\t_ "github.com/LatentLink/quay/adapters/driving/linkport"\n)\n\nfunc TestSmoke(*testing.T) {}\n',
                    False,
                    "",
                ),
                (
                    "adapters/driving/localipc/zz_depguard_smoke_linkport_tmp.go",
                    'package localipc\n\nimport _ "github.com/LatentLink/linkport/ports"\n',
                    True,
                    "depguard",
                ),
                (
                    "adapters/driving/localipc/zz_depguard_smoke_sub_tmp.go",
                    'package localipc\n\nimport _ "github.com/LatentLink/quay/runtime/session"\n',
                    True,
                    "depguard",
                ),
                (
                    "conformance/harnessports/zz_depguard_smoke_tmp.go",
                    'package harnessports\n\nimport "github.com/LatentLink/quay/engine"\n\nvar _ = engine.zzDepguardSmokeMarker\n',
                    False,
                    "",
                ),
                (
                    "conformance/harnessports/zz_depguard_smoke_runtime_tmp.go",
                    'package harnessports\n\nimport _ "github.com/LatentLink/quay/runtime"\n',
                    True,
                    "depguard",
                ),
                (
                    "conformance/harnessports/sub/zz_depguard_smoke_tmp.go",
                    'package sub\n\nimport _ "github.com/LatentLink/quay/runtime"\n',
                    True,
                    "depguard",
                ),
                (
                    "conformance/harnessports/zz_depguard_smoke_tmp_test.go",
                    'package harnessports_test\n\nimport (\n\t"testing"\n\n\t"github.com/LatentLink/quay/testkit"\n)\n\nfunc TestSmoke(*testing.T) { _ = testkit.zzDepguardSmokeMarker }\n',
                    False,
                    "",
                ),
                (
                    "adapters/driven/engine/mock/zz_depguard_smoke_tmp.go",
                    'package mock\n\nimport "github.com/LatentLink/quay/engine"\n\nvar _ = engine.ContractVersion\n',
                    False,
                    "",
                ),
                (
                    "adapters/driven/engine/mock/zz_depguard_smoke_tmp_test.go",
                    'package mock_test\n\nimport (\n\t"testing"\n\n\t"github.com/LatentLink/quay/adapters/driven/engine/mock"\n)\n\nfunc TestSmoke(*testing.T) { _ = mock.New }\n',
                    False,
                    "",
                ),
                (
                    "adapters/zz_depguard_smoke_tmp.go",
                    'package adapters\n\nimport _ "github.com/LatentLink/quay/engine"\n',
                    True,
                    "depguard",
                ),
                (
                    "adapters/driving/zz_depguard_smoke_tmp.go",
                    'package driving\n\nimport _ "github.com/LatentLink/quay/engine"\n',
                    True,
                    "depguard",
                ),
                (
                    "adapters/driven/zz_depguard_smoke_tmp.go",
                    'package driven\n\nimport _ "github.com/LatentLink/quay/engine"\n',
                    True,
                    "depguard",
                ),
                (
                    "adapters/driven/engine/zz_depguard_smoke_tmp.go",
                    'package engine\n\nimport _ "github.com/LatentLink/quay/engine"\n',
                    True,
                    "depguard",
                ),
                (
                    "conformance/zz_depguard_smoke_adapter_tmp.go",
                    'package conformance\n\nimport _ "github.com/LatentLink/quay/adapters/driven/engine/mock"\n',
                    True,
                    "depguard",
                ),
                (
                    "conformance/zz_depguard_smoke_linkport_tmp.go",
                    'package conformance\n\nimport _ "github.com/LatentLink/linkport/contract"\n',
                    True,
                    "depguard",
                ),
                (
                    "conformance/zz_depguard_smoke_testkit_tmp.go",
                    'package conformance\n\nimport _ "github.com/LatentLink/quay/testkit"\n',
                    True,
                    "depguard",
                ),
                (
                    "conformance/sub/zz_depguard_smoke_tmp.go",
                    'package sub\n\nimport _ "github.com/LatentLink/quay/runtime"\n',
                    True,
                    "depguard",
                ),
                (
                    "composition/sub/zz_depguard_smoke_tmp.go",
                    'package sub\n\nimport _ "github.com/LatentLink/quay/testkit"\n',
                    True,
                    "depguard",
                ),
                (
                    "testkit/sub/zz_depguard_smoke_tmp.go",
                    'package sub\n\nimport _ "github.com/LatentLink/quay/runtime"\n',
                    True,
                    "depguard",
                ),
                (
                    "cmd/quay/sub/zz_depguard_smoke_tmp.go",
                    'package main\n\nimport _ "github.com/LatentLink/quay/conformance"\n\nfunc main() {}\n',
                    True,
                    "depguard",
                ),
                (
                    "testkit/zz_depguard_smoke_tmp.go",
                    'package testkit\n\nimport _ "github.com/LatentLink/quay/runtime"\n',
                    True,
                    "depguard",
                ),
                (
                    "testkit/zz_depguard_smoke_tmp_test.go",
                    'package testkit_test\n\nimport (\n\t"testing"\n\n\t"github.com/LatentLink/quay/testkit"\n)\n\nfunc TestSmoke(*testing.T) { _ = testkit.zzDepguardSmokeMarker }\n',
                    False,
                    "",
                ),
                (
                    "conformance/zz_depguard_smoke_tmp.go",
                    'package conformance\n\nimport _ "github.com/LatentLink/quay/runtime"\n',
                    True,
                    "depguard",
                ),
                (
                    "conformance/zz_depguard_smoke_tmp_test.go",
                    'package conformance_test\n\nimport (\n\t"testing"\n\n\t"github.com/LatentLink/linkport/contract"\n\tmock "github.com/LatentLink/quay/adapters/driven/engine/mock"\n\t"github.com/LatentLink/quay/adapters/driving/linkport"\n\t"github.com/LatentLink/quay/runtime"\n\t"github.com/LatentLink/quay/testkit"\n)\n\nfunc TestSmoke(*testing.T) { _ = contract.zzDepguardSmokeMarker; _ = mock.zzDepguardSmokeMarker; _ = linkport.zzDepguardSmokeMarker; _ = runtime.zzDepguardSmokeMarker; _ = testkit.zzDepguardSmokeMarker }\n',
                    False,
                    "",
                ),
                (
                    "composition/zz_depguard_smoke_tmp.go",
                    'package composition\n\nimport _ "github.com/LatentLink/quay/testkit"\n',
                    True,
                    "depguard",
                ),
                (
                    "composition/zz_depguard_smoke_sub_tmp.go",
                    'package composition\n\nimport _ "github.com/LatentLink/quay/runtime/session"\n',
                    True,
                    "depguard",
                ),
                (
                    "composition/zz_depguard_smoke_tmp_test.go",
                    'package composition_test\n\nimport (\n\t"testing"\n\n\t"github.com/LatentLink/quay/runtime"\n\t"github.com/LatentLink/quay/testkit"\n)\n\nfunc TestSmoke(*testing.T) { _ = runtime.zzDepguardSmokeMarker; _ = testkit.zzDepguardSmokeMarker }\n',
                    False,
                    "",
                ),
                (
                    "cmd/quay/zz_depguard_smoke_tmp.go",
                    'package main\n\nimport "github.com/LatentLink/quay/composition"\n\nvar _ = composition.zzDepguardSmokeMarker\n\nfunc main() {}\n',
                    False,
                    "",
                ),
                (
                    "cmd/quay/zz_depguard_smoke_conf_tmp.go",
                    'package main\n\nimport _ "github.com/LatentLink/quay/conformance"\n\nfunc main() {}\n',
                    True,
                    "depguard",
                ),
                (
                    "cmd/quay/zz_depguard_smoke_sub_tmp.go",
                    'package main\n\nimport _ "github.com/LatentLink/quay/runtime/session"\n\nfunc main() {}\n',
                    True,
                    "depguard",
                ),
            ]
            results = [check_case(*c) for c in cases]
            return 0 if all(results) else 1
        finally:
            cleanup_fixture_dirs()
            cleanup_workspace()
            remove_stale_artifacts()

if __name__ == "__main__":
    sys.exit(main())
