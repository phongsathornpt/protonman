#!/usr/bin/env bash
set -euo pipefail

# Protonman Comprehensive Coverage Runner (Unit + E2E Subprocesses)
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${REPO_ROOT}"

COVER_DIR="$(mktemp -d "${TMPDIR:-/tmp}/proton_e2e_cov.XXXXXX")"
UNIT_OUT="$(mktemp "${TMPDIR:-/tmp}/proton_unit.XXXXXX.out")"
MERGED_OUT="${REPO_ROOT}/coverage.out"
trap 'rm -rf "${COVER_DIR}" "${UNIT_OUT}"' EXIT

echo "================================================="
echo "Running CLI Unit Tests with Coverage..."
echo "================================================="
(cd "${REPO_ROOT}/apps/cli" && go test -count=1 -coverprofile="${UNIT_OUT}" -covermode=set ./...)

echo "================================================="
echo "Running Comprehensive E2E Tests with Subprocess Coverage..."
echo "================================================="
(cd "${REPO_ROOT}/apps/cli" && PROTON_COVERDIR="${COVER_DIR}" PROTON_E2E_COVERAGE=1 go test -count=1 -v ./test/e2e/...)

echo "================================================="
echo "Subprocess Package Coverage Breakdown:"
echo "================================================="
go tool covdata percent -i="${COVER_DIR}"

echo "================================================="
echo "Generating E2E Coverage Profile..."
echo "================================================="
go tool covdata textfmt -i="${COVER_DIR}" -o="${MERGED_OUT}"

echo "Unit Statement Coverage Report:"
go tool cover -func="${UNIT_OUT}" | tail -n 1

echo "Subprocess E2E Statement Coverage Report:"
go tool cover -func="${MERGED_OUT}" | tail -n 1

echo "================================================="
echo "Coverage artifacts successfully generated!"
echo "Profile: ${MERGED_OUT}"
echo "================================================="
