FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build

ARG TARGETOS
ARG TARGETARCH

WORKDIR /src

# Copia e baixa as dependências (aproveita o cache do Docker)
COPY go.mod go.sum ./
RUN go mod download

# Copia o código e compila o binário otimizado para a arquitetura alvo
COPY . .
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

# Imagem de execução Distroless (Ultra segura e leve)
FROM gcr.io/distroless/static-debian13:nonroot

LABEL org.opencontainers.image.title="Go K8s Observability Platform"
LABEL org.opencontainers.image.description="Cloud-native Go API on Kubernetes with OpenTelemetry instrumentation, Grafana Tempo, Prometheus, and Gateway API"
LABEL org.opencontainers.image.source="https://github.com/kauatwn/go-k8s-observability-platform"

# Copia o executável do stage de build
COPY --from=build /out/api /api

USER nonroot

EXPOSE 8080

ENTRYPOINT ["/api"]
