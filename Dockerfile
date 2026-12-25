# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
ARG TARGETOS TARGETARCH VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/ ./cmd/...

# For tests and demos only: docker build --target mock-api .
FROM gcr.io/distroless/static-debian13:nonroot AS mock-api
COPY --from=build /out/mock-api /mock-api
EXPOSE 9090
ENTRYPOINT ["/mock-api", "--listen=:9090"]

FROM gcr.io/distroless/static-debian13:nonroot AS server
# Proves to the MCP Registry that the image belongs to the name in server.json.
LABEL io.modelcontextprotocol.server.name="io.github.gslbme/gslbme-geodns-load-balancing-failover"
COPY --from=build /out/gslbme-mcp /gslbme-mcp
EXPOSE 8080
ENTRYPOINT ["/gslbme-mcp"]
