# Cloud-Native Go API & Kubernetes Observability Platform

[![Continuous Integration](https://github.com/kauatwn/go-k8s-observability-platform/actions/workflows/ci.yml/badge.svg)](https://github.com/kauatwn/go-k8s-observability-platform/actions/workflows/ci.yml)
[![Kind Kubernetes Deployment (Dev)](https://github.com/kauatwn/go-k8s-observability-platform/actions/workflows/cd.yml/badge.svg)](https://github.com/kauatwn/go-k8s-observability-platform/actions/workflows/cd.yml)
[![Go Version](https://img.shields.io/badge/Go-1.27-00ADD8?style=flat&logo=go)](https://go.dev/)
[![Kubernetes](https://img.shields.io/badge/Kubernetes-Kind-326CE5?style=flat&logo=kubernetes)](https://kubernetes.io/)
[![Kustomize](https://img.shields.io/badge/Kube-Kustomize-326CE5?style=flat&logo=kubernetes)](https://kustomize.io/)
[![Gateway API](https://img.shields.io/badge/Gateway_API-Envoy_Gateway-AC6199?style=flat&logo=envoyproxy)](https://gateway-api.sigs.k8s.io/)
[![OpenTelemetry](https://img.shields.io/badge/Observability-OpenTelemetry-7B61FF?style=flat&logo=opentelemetry)](https://opentelemetry.io/)
[![Prometheus](https://img.shields.io/badge/Metrics-Prometheus-E6522C?style=flat&logo=prometheus)](https://prometheus.io/)
[![Grafana Tempo](https://img.shields.io/badge/Tracing-Grafana_Tempo-F46800?style=flat&logo=grafana)](https://grafana.com/oss/tempo/)
[![Grafana](https://img.shields.io/badge/Dashboard-Grafana-F46800?style=flat&logo=grafana)](https://grafana.com/)

Plataforma *cloud-native* de observabilidade distribuída e roteamento moderno em **Kubernetes** (**Kind** multi-node), integrando uma API REST em **Go** instrumentada com **OpenTelemetry**, pipeline de telemetria desacoplado (**OTel Collector**, **Prometheus** e **Grafana Tempo**), **Kubernetes Gateway API** (**Envoy Gateway**) e entrega declarativa com **Kustomize**.

## Visão Geral

Este repositório funciona como um laboratório prático de engenharia *cloud-native*, observabilidade *full-stack* (Logs, Métricas e Traces) e operação declarativa em Kubernetes.

Em vez de acoplar a aplicação diretamente às ferramentas de monitoramento ou depender de `kubectl port-forward` para expor serviços locais, o ambiente roteia o tráfego externo via **Envoy Gateway** e centraliza toda a telemetria no **OpenTelemetry Collector**. Dessa forma, é possível correlacionar requisições de ponta a ponta (`trace_id` e `span_id`) desde um pico de latência no **Prometheus** (*Exemplars*) até o *trace* distribuído no **Grafana Tempo** e os logs estruturados da aplicação.

## Arquitetura

Arquitetura do cluster multi-node e fluxo de tráfego e telemetria ilustrados abaixo:

![Arquitetura da Solução](docs/architecture.svg)

## Decisões Técnicas

### 1. Instrumentação e Correlação de Telemetria (OpenTelemetry)

A aplicação utiliza o SDK do **OpenTelemetry** para emitir métricas, *traces* e contexto de logs em um formato padronizado (OTLP), mantendo o código agnóstico aos backends de armazenamento:

- **Correlação entre os três pilares:** o endpoint `/process` cria o *span* interno `validate-payload` e chama `/downstream` como *spans* irmãos sob o *span* raiz `GET /process`, propagando o cabeçalho `traceparent` (o atributo `db.system=postgresql` no *span* de consulta é simulado). Um *wrapper* de `log/slog` (`TraceContextHandler`) injeta `trace_id` e `span_id` automaticamente nos logs JSON emitidos com contexto, enquanto o middleware associa o `trace_id` às amostras do histograma HTTP (*Exemplars*).
- **Método RED no Prometheus:** coleta de taxa de requisições (`http_requests_total`), erros HTTP (`4xx`/`5xx`) e distribuição de latência (`http_request_duration_seconds`) com suporte a salto direto do gráfico para o *trace* correspondente no Tempo.
- **Desacoplamento via OTel Collector:** toda a telemetria converge para o Collector (`ClusterIP`), que processa em lote (*batch processor*) e distribui métricas para o Prometheus e *traces* para o Grafana Tempo.

### 2. Gateway API e Orquestração Declarativa (Kustomize)

- **Substituição de `port-forward` pelo Envoy Gateway:** o cluster Kind mapeia a porta `8080` do host para o `NodePort 30080` do proxy Envoy, permitindo roteamento real por cabeçalho `Host` (`api.localhost` e `grafana.localhost`) através de recursos nativos da **Kubernetes Gateway API** (`GatewayClass`, `Gateway` e `HTTPRoute`).
- **Base + Overlays (`Kustomize`):** `k8s/base/` define a API, a stack de observabilidade e os recursos do Gateway uma única vez. O overlay `dev` aponta para a tag local `:dev` carregada via `kind load`, enquanto o overlay `prod` aplica um *patch* escalando a API para 3 réplicas e recebe a tag imutável do commit (`${{ github.sha }}`) durante o pipeline de CD.
- **Isolamento de Workloads (`nodeSelector`):** o manifesto `k8s/kind/cluster.yaml` provisiona 1 `control-plane` e 3 nós `workers` dedicados para separar a aplicação dos componentes de observabilidade.

### 3. Hardening de Runtime, Contêineres e CI/CD

As medidas de resiliência e segurança aplicadas na aplicação, nos contêineres e na esteira são resumidas abaixo:

| Camada | Configuração Aplicada |
| --- | --- |
| **Servidor HTTP (Go)** | *Timeouts* explícitos (`ReadHeaderTimeout: 2s`, `ReadTimeout: 5s`, `WriteTimeout: 10s`, `IdleTimeout: 120s`), rotas restritas a `GET` (incl. `"/{$}"`), *allowlist* do label `method` nas métricas, recuperação de *panic* (`500`), validação `2xx` no cliente downstream (`502`) e *graceful shutdown* (`SIGINT`/`SIGTERM`, saída imediata no 2º sinal e *flush* paralelo do OTel em `defer`) |
| **Imagem OCI** | Build multi-stage estático (`CGO_ENABLED=0`, `-trimpath -ldflags="-s -w"`) sobre `gcr.io/distroless/static-debian13:nonroot` (sem shell ou `root`) |
| **Pod SecurityContext** | Execução como `UID/GID 65532` (`runAsNonRoot: true`), `allowPrivilegeEscalation: false`, `capabilities.drop: ["ALL"]`, `readOnlyRootFilesystem: true` e `/tmp` em memória (`emptyDir`) |
| **Probes Nativas** | `/healthz` (*liveness*) e `/ready` (*readiness* controlado via `atomic.Bool` durante o aquecimento inicial) |
| **Esteira CI/CD** | Actions fixadas por Commit SHA, verificação SHA256 de binários, `govulncheck`, validação de manifestos com `kubeconform` e *smoke tests* E2E em cluster Kind |

## Estrutura do Repositório

```text
.
├── .github/
│   └── workflows/
│       ├── ci.yml                  # Lint, govulncheck, kubeconform, build e push no GHCR
│       └── cd.yml                  # Provisionamento de cluster Kind e smoke tests E2E
├── cmd/
│   └── api/
│       └── main.go                 # Entrypoint, inicialização do OTel SDK e graceful shutdown
├── internal/
│   ├── api/                        # Handlers (/process, /downstream, /healthz, /ready), middleware e testes
│   └── telemetry/                  # OTel SDK (shutdown paralelo), métricas RED e TraceContextHandler (slog)
├── k8s/
│   ├── base/
│   │   ├── app/                    # Deployment e Service ClusterIP da API Go
│   │   ├── gateway/                # GatewayClass, Gateway, HTTPRoutes e EnvoyProxy
│   │   └── monitoring/
│   │       ├── otel-collector/     # Deployment, Service e pipeline OTLP do OTel Collector
│   │       ├── tempo/              # Deployment, Service e configuração do Grafana Tempo
│   │       ├── prometheus/         # Deployment, Service e scrape com Exemplars habilitados
│   │       └── grafana/            # Deployment, Service e datasources pré-provisionados
│   ├── kind/
│   │   └── cluster.yaml            # Cluster Kind multi-node (1 CP + 3 Workers + mapeamento :8080)
│   └── overlays/
│       ├── dev/                    # Overlay local (tag :dev para kind load)
│       └── prod/                   # Overlay produtivo (patch de 3 réplicas + tag SHA no CD)
├── Dockerfile                      # Multi-stage build seguro (Distroless nonroot)
├── Makefile                        # Automação do ciclo local (up, reload, smoke-test, clean)
├── go.mod
├── go.sum
└── README.md
```

## Como Executar e Validar

### Pré-requisitos

- [Docker Engine](https://docs.docker.com/get-docker/) (ou OrbStack) em execução
- [Kind](https://kind.sigs.k8s.io/) & [kubectl](https://kubernetes.io/docs/tasks/tools/)
- `make` e `curl` *(e [Go 1.27+](https://go.dev/dl/) para executar testes unitários localmente)*

### 1. Subir e Validar o Ambiente Local (`Makefile`)

O `Makefile` automatiza a criação do cluster multi-node, a instalação do Envoy Gateway, o build/load da imagem local e o deploy da stack:

```bash
# 1. Criar o cluster Kind, instalar o Envoy Gateway, compilar a API e aplicar o overlay dev
make up

# 2. Executar os smoke tests através do Envoy Gateway e gerar um trace distribuído
make smoke-test
```

Comandos auxiliares para o ciclo de desenvolvimento:

```bash
make help        # Exibe todos os alvos disponíveis
make reload      # Recompila apenas a API Go, carrega no Kind e reinicia o deployment/api
make status      # Lista o estado dos nós, pods, Gateway e HTTPRoutes
make test        # Valida formatação (gofmt), go vet e testes unitários com -race
make clean       # Remove o cluster Kind local
```

| Serviço | URL Local | Finalidade |
| --- | --- | --- |
| **API (Fluxo Distribuído)** | `http://api.localhost:8080/process` | Executa chamada encadeada (`/process` → `/downstream`) gerando *spans* e logs correlacionados |
| **API (Saúde e Prontidão)** | `http://api.localhost:8080/healthz` | Verifica atividade do servidor (`/ready` indica prontidão da aplicação) |
| **Grafana** | `http://grafana.localhost:8080` | Interface visual com Prometheus e Tempo pré-configurados (`admin` / `admin`) |

### 2. Explorar Métricas, Traces e Exemplars no Grafana

1. Gere tráfego na API executando `make smoke-test` (ou enviando requisições para `http://api.localhost:8080/process`).
2. Acesse `http://grafana.localhost:8080` (`admin` / `admin`) e abra o menu **Explore**.
3. Utilize as verificações abaixo para validar a correlação de ponta a ponta:

| Pilar / Datasource | O que validar |
| --- | --- |
| **Traces (`Tempo`)** | Buscar traces recentes do serviço `go-k8s-observability-platform` e inspecionar o *waterfall* com o *span* raiz (`GET /process`) agrupando `validate-payload` e `/downstream` como *spans* irmãos |
| **Métricas + Exemplars (`Prometheus`)** | Consultar `histogram_quantile(0.95, sum(rate(http_request_duration_seconds_bucket{path!~"/healthz\|/ready"}[1m])) by (le, path))` com **Exemplars** ativado e clicar em um ponto para abrir o *trace* diretamente no Tempo |
| **Logs (`kubectl logs`)** | Conferir no `stdout` dos pods da API os registros JSON emitidos pelo `slog` contendo os campos `trace_id` e `span_id` idênticos aos exibidos no Tempo |

## Evidências de Execução

Capturas obtidas durante a execução local da stack no cluster Kind, validando o isolamento dos Pods nos nós *workers*, o roteamento via Envoy Gateway, a coleta de métricas RED e o rastreamento distribuído:

### Distribuição dos Pods nos Workers (`nodeSelector`) e Gateway API

![Pods distribuídos no cluster Kind e status do Gateway](docs/kubectl-pods.png)

### Trace Distribuído no Grafana Tempo (`/process` → `/downstream`)

![Trace distribuído no Grafana Tempo](docs/grafana-tempo-trace.png)

### Métricas RED no Grafana (Prometheus Datasource)

![Métricas RED no Grafana](docs/grafana-prometheus.png)
