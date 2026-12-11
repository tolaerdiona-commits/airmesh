# Progress

## Milestone 1: repo setup (v0.1.0)

- Done: module layout, Makefile (`lint`, `test`, `fuzz-smoke`, `vuln`,
  `secrets`), golangci-lint config, `.gitignore`, `.env.example`, gitleaks
  pre-commit hook (`scripts/install-hooks.sh`, or `.pre-commit-config.yaml`),
  CI workflow with Go and secret-scan jobs.
- Known issues: none.

## Milestone 2: protocol spec and codec (v0.2.0)

- Done: `docs/PROTOCOL.md` (frame layout, 13 frame types, flags, error codes,
  session rules, token format, worked example); `internal/protocol` codec with
  validation of every field, streaming `Reader` that checks the length prefix
  before allocating, `Writer`; table-driven tests for every rejection path;
  Go native fuzz targets `FuzzDecode` (round-trip property) and `FuzzReader`.
  Local fuzz runs: 30 s each, about 5.1 M and 4.1 M executions, no failures.
- Known issues: none.
