# syntax=docker/dockerfile:1
FROM golang:1.25-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY pkg/signalproto ./pkg/signalproto
COPY cmd/ducke-signal ./cmd/ducke-signal
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/ducke-signal ./cmd/ducke-signal

FROM gcr.io/distroless/static:nonroot
COPY --from=builder /out/ducke-signal /ducke-signal
EXPOSE 8080/tcp 3478/udp
ENTRYPOINT ["/ducke-signal"]
