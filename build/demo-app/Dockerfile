FROM golang:1.27.5-alpine AS builder
WORKDIR /src
COPY go.mod ./
COPY cmd/demo-app/ ./cmd/demo-app/
COPY internal/demo/ ./internal/demo/
COPY internal/load/ ./internal/load/
RUN mkdir -p /out/tmp && chmod 1777 /out/tmp && \
    CGO_ENABLED=0 GOTOOLCHAIN=local GOPROXY=off go build -trimpath -ldflags="-s -w" -o /out/demo-app ./cmd/demo-app

FROM scratch
COPY --from=builder /out/ /
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/demo-app"]
CMD ["-listen=:8080"]
