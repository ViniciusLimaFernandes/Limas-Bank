# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.25-bookworm AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go schema.sql ./
COPY web/ web/
ARG TARGETOS TARGETARCH
RUN mkdir /empty-data && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /limas .

FROM scratch
COPY --from=builder --chown=10001:10001 /empty-data/ /data/
COPY --from=builder /limas /limas
USER 10001:10001
ENV DATA_DIR=/data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --retries=3 CMD ["/limas","health"]
ENTRYPOINT ["/limas"]
