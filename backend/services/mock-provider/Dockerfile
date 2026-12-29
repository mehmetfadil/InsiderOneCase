# Build context: backend/
FROM golang:1.27.5-alpine3.25 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY internal ./internal
COPY services/mock-provider ./services/mock-provider
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/mock-provider ./services/mock-provider

# The nonroot tag has no version, so the digest pins it.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /out/mock-provider /mock-provider
EXPOSE 8080
HEALTHCHECK --interval=5s --timeout=5s --retries=3 --start-period=30s --start-interval=1s \
	CMD ["/mock-provider", "healthcheck", "/health/live"]
ENTRYPOINT ["/mock-provider"]
