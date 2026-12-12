# Go services: broker, gateway, loadgen, certgen, tokengen and probe.
# One image, the compose file picks the command.

FROM golang:1.27.5-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg
RUN go build -ldflags="-s -w" -o /out/bin/ ./cmd/... \
 && mkdir -p /out/certs /out/tokens /out/data/broker

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/bin/ /usr/local/bin/
# Empty, writable mount points. A new named volume takes this ownership.
COPY --from=build --chown=65532:65532 /out/certs /certs
COPY --from=build --chown=65532:65532 /out/tokens /tokens
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
WORKDIR /
ENTRYPOINT []
CMD ["broker", "-help"]
