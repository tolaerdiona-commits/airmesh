# Decisions

One entry per real choice: what, why, alternatives.

## D1. Theme: air quality

- **What:** sensors stream PM2.5, PM10, NO2 and O3 readings; residents report
  smoke, dust and smells; alerts are pollution spikes and resident incidents.
- **Why:** readings are a natural high-rate stream for the broker, and resident
  reports give the AI service real text to classify and de-duplicate.

## D2. Go module layout

- **What:** one Go module, `cmd/` for binaries, `internal/` for broker and
  gateway code, `pkg/client` for the reusable client library.
- **Why:** one `go test ./...` covers every Go path; `pkg/` signals the only
  public API. **Alternative:** a module per service, which adds release
  overhead without benefit at this size.

## D3. Tooling

- **What:** golangci-lint v2 (standard set plus gosec, errorlint, revive),
  gofmt/goimports, gitleaks v8.28.0 in a pre-commit hook and CI, govulncheck.
- **Why:** gosec covers common network and crypto mistakes; gitleaks scans
  staged changes and full history.
- **CI actions are pinned to commit SHAs**, with the tag in a comment, so a
  moved tag cannot change what runs.

## D4. Frame format

- **What:** 4-byte length prefix, then a fixed 13-byte header (version, type,
  flags, id, topic length), topic, payload. Big-endian.
- **Why:** the length prefix lets the reader reject oversize frames before
  allocating; a fixed header keeps decoding branch-free until the topic.
  **Alternatives:** varint lengths (smaller, but harder to bound and fuzz),
  JSON lines (no binary payloads, ambiguous framing), protobuf (adds a
  dependency and code generation for a header this small).
- Topic names are restricted to lowercase ASCII so they can be used as file
  names for the topic log without escaping.
