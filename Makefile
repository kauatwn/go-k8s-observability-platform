CLUSTER_NAME ?= observability-cluster
KUBECTL      := kubectl --context kind-$(CLUSTER_NAME)
KIND_CONFIG  ?= k8s/kind/cluster.yaml
IMAGE_NAME   ?= ghcr.io/kauatwn/go-k8s-observability-platform
IMAGE_TAG    ?= dev
FULL_IMAGE   := $(IMAGE_NAME):$(IMAGE_TAG)
ENVOY_URL    ?= https://github.com/envoyproxy/gateway/releases/download/v1.10.1/install.yaml
OVERLAY_DEV  ?= k8s/overlays/dev

.DEFAULT_GOAL := help

.PHONY: help check-deps up cluster-up envoy-install build load deploy reload smoke-test status fmt test clean

help: ## Exibe os comandos disponíveis
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-16s\033[0m %s\n", $$1, $$2}'

check-deps:
	@for cmd in docker kind kubectl curl; do \
		command -v $$cmd >/dev/null 2>&1 || { echo "Erro: '$$cmd' não está instalado ou não está no PATH."; exit 1; }; \
	done

up: cluster-up build load deploy ## Sobe o cluster completo, faz build/load da API e aplica o overlay dev
	@echo ""
	@echo "Ambiente pronto:"
	@echo "  API:     http://api.localhost:8080/process"
	@echo "  Grafana: http://grafana.localhost:8080"

cluster-up: check-deps ## Cria o cluster Kind multi-node (se ainda não existir) e instala o Envoy Gateway
	@if ! kind get clusters | grep -q "^$(CLUSTER_NAME)$$"; then \
		echo ">>> Criando cluster Kind '$(CLUSTER_NAME)'..."; \
		kind create cluster --name $(CLUSTER_NAME) --config $(KIND_CONFIG); \
	else \
		echo ">>> Cluster '$(CLUSTER_NAME)' já existe. Pulando criação."; \
	fi
	@$(MAKE) envoy-install

envoy-install: check-deps ## Instala os CRDs e o Control Plane do Envoy Gateway
	@echo ">>> Aplicando Envoy Gateway..."
	$(KUBECTL) apply --server-side -f $(ENVOY_URL)
	$(KUBECTL) wait --timeout=120s -n envoy-gateway-system deployment/envoy-gateway --for=condition=Available

build: check-deps ## Compila a imagem Docker local da API
	@echo ">>> Construindo imagem $(FULL_IMAGE)..."
	docker build -t $(FULL_IMAGE) .

load: check-deps ## Carrega a imagem local para dentro dos nós do Kind
	@echo ">>> Carregando $(FULL_IMAGE) no Kind..."
	kind load docker-image $(FULL_IMAGE) --name $(CLUSTER_NAME)

deploy: check-deps ## Aplica os manifestos de dev e aguarda pods e Gateway estabilizarem
	@echo ">>> Aplicando overlay $(OVERLAY_DEV)..."
	$(KUBECTL) apply -k $(OVERLAY_DEV)
	@echo ">>> Aguardando rollout dos deployments..."
	$(KUBECTL) rollout status deployment/api deployment/otel-collector deployment/tempo deployment/prometheus deployment/grafana --timeout=180s
	@echo ">>> Aguardando Gateway ficar Programmed..."
	$(KUBECTL) wait --timeout=120s -n gateway-system gateway/main-gateway --for=condition=Programmed

reload: build load ## Recompila a API, recarrega no Kind e reinicia apenas o deployment/api
	@echo ">>> Reiniciando deployment/api..."
	$(KUBECTL) rollout restart deployment/api
	$(KUBECTL) rollout status deployment/api --timeout=120s

smoke-test: check-deps ## Valida os endpoints da API e do Grafana através do Envoy Gateway
	@echo ">>> Testando healthz..."
	curl -fsS http://api.localhost:8080/healthz
	@echo ""
	@echo ">>> Gerando trace distribuído em /process..."
	curl -fsS http://api.localhost:8080/process
	@echo ""
	@echo ">>> Testando Grafana..."
	curl -fsS http://grafana.localhost:8080/api/health
	@echo ""
	@echo ">>> Smoke tests concluídos com sucesso!"

status: check-deps ## Exibe o estado dos nós, pods, Gateway e HTTPRoutes
	$(KUBECTL) get nodes -o wide
	@echo ""
	$(KUBECTL) get pods -A
	@echo ""
	$(KUBECTL) get gateway,httproute -A

fmt: ## Formata os arquivos Go com gofmt
	gofmt -w .

test: ## Verifica formatação, roda go vet e testes unitários Go com detector de race
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "Arquivos fora do padrão gofmt:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi
	go vet ./...
	go test -race -v ./...

clean: check-deps ## Remove o cluster Kind local
	@echo ">>> Removendo cluster Kind '$(CLUSTER_NAME)'..."
	kind delete cluster --name $(CLUSTER_NAME)