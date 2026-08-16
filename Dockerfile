# syntax=docker/dockerfile:1
# Build stage: compiles a static binary for the target platform.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder
ARG TARGETOS=linux
ARG TARGETARCH=amd64
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build \
    -trimpath -ldflags="-s -w" -o /out/patrol ./cmd/server

# Runtime stage: only the executable and config survive.
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -S patrol && adduser -S -G patrol patrol
WORKDIR /app
COPY --from=builder /out/patrol /app/patrol
COPY config.json /app/config.json
USER patrol
EXPOSE 58538
ENTRYPOINT ["/app/patrol"]
