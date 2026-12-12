GO       ?= go
FUZZTIME ?= 15s
GOFILES   = $(shell git ls-files '*.go')

.PHONY: all fmt lint test fuzz-smoke vuln secrets build ci py-lint py-test py-audit py-eval web-lint web-test web-build web-audit

all: lint test

fmt:
	gofmt -w $(GOFILES)

lint:
	@unformatted="$(shell gofmt -l $(GOFILES))"; if [ -n "$$unformatted" ]; then echo "gofmt needed: $$unformatted"; exit 1; fi
	$(GO) vet ./...
	golangci-lint run ./...

test:
	$(GO) test -race -count=1 ./...

fuzz-smoke:
	$(GO) test ./internal/protocol -run '^$$' -fuzz '^FuzzDecode$$' -fuzztime $(FUZZTIME)
	$(GO) test ./internal/protocol -run '^$$' -fuzz '^FuzzReader$$' -fuzztime $(FUZZTIME)
	$(GO) test ./internal/gateway -run '^$$' -fuzz '^FuzzReportInput$$' -fuzztime $(FUZZTIME)
	$(GO) test ./internal/gateway -run '^$$' -fuzz '^FuzzAlert$$' -fuzztime $(FUZZTIME)

vuln:
	govulncheck ./...

secrets:
	gitleaks git --no-banner --redact .

build:
	mkdir -p bin
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/ ./cmd/...

py-lint:
	cd services/ai && uv run ruff check . && uv run ruff format --check .

py-test:
	cd services/ai && uv run pytest -q

py-audit:
	mkdir -p bin
	cd services/ai && uv export --frozen --no-emit-project --all-groups --format requirements-txt > ../../bin/py-requirements.txt
	cd services/ai && uv run pip-audit --strict --disable-pip --no-deps -r ../../bin/py-requirements.txt

py-eval:
	cd services/ai && uv run python -m airmesh_ai.evaluate --split test --seeds 1 2 3

web-lint:
	cd dashboard && npm run lint && npm run typecheck

web-test:
	cd dashboard && npm test

web-build:
	cd dashboard && npm run build

web-audit:
	cd dashboard && npm audit --audit-level=low

ci: lint test fuzz-smoke vuln secrets py-lint py-test py-audit web-lint web-test web-audit
