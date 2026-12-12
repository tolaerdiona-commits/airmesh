GO       ?= go
FUZZTIME ?= 15s
GOFILES   = $(shell git ls-files '*.go')

.PHONY: all fmt lint test fuzz-smoke vuln secrets build ci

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

ci: lint test fuzz-smoke vuln secrets
