#!/usr/bin/env bash
# -E: propaga o trap ERR para funções | -e: interrompe na primeira falha
# -u: erro se usar variável não definida | pipefail: propaga erro dentro de pipes (|)
set -Eeuo pipefail

cleanup() {
  # Encerra os túneis em background ao sair (mesmo se algum teste falhar)
  local pid
  for pid in "${PROM_PF_PID}" "${TEMPO_PF_PID}"; do
    # Guard clause: ignora se o port-forward nem chegou a iniciar
    if [[ -z "${pid}" ]]; then
      continue
    fi
    # || true aqui é intencional: sob set -e, o processo pode já ter encerrado antes do EXIT
    kill "${pid}" 2>/dev/null || true
    wait "${pid}" 2>/dev/null || true
  done
}

wait_for_endpoint() {
  local url="$1"
  local pid="$2"
  local service="$3"
  local i

  for i in $(seq 1 20); do
    # Guard clause: retorna assim que o endpoint responder
    # curl: -f (falha em 4xx/5xx) -s (silencioso) -S (mostra erros mesmo silencioso)
    if curl -fsS "${url}" >/dev/null 2>&1; then
      echo "${service} port-forward ready ✅"
      return 0
    fi

    # Guard clause: aborta cedo se o processo do port-forward morreu
    # kill -0: apenas checa se o PID está ativo, sem enviar sinal de parada
    if ! kill -0 "${pid}" 2>/dev/null; then
      echo "${service} port-forward process terminated unexpectedly."
      return 1
    fi

    sleep 1
  done

  echo "Timed out waiting for ${service} port-forward."
  return 1
}

check_http_endpoint() {
  local title="$1"
  local host="$2"
  local url="$3"
  local retries="${4:-10}"

  printf '\n--- %s ---\n' "${title}"
  # --retry-connrefused: tenta novamente enquanto o Gateway ainda está inicializando
  curl --retry "${retries}" \
    --retry-delay 2 \
    --retry-connrefused \
    --fail \
    -sS \
    -H "Host: ${host}" \
    "${url}"
}

wait_for_prometheus_metrics() {
  local url="$1"
  local query="$2"
  local query_res=""
  local i

  for i in $(seq 1 20); do
    # Guard clause: conclui assim que o Prometheus retornar ao menos 1 série
    # jq -e: falha se a expressão for falsa ou nula | <<<: passa a string direto ao jq
    if query_res="$(curl -fsS --get --data-urlencode "query=${query}" "${url}" 2>&1)" \
      && jq -e '.status == "success" and (.data.result | length > 0)' >/dev/null 2>&1 <<< "${query_res}"; then
      echo "RED metrics verified in Prometheus ✅"
      return 0
    fi
    sleep 2
  done

  echo "Timed out waiting for RED metrics in Prometheus. Last response: ${query_res}"
  return 1
}

wait_for_tempo_traces() {
  local url="$1"
  local trace_res=""
  local i

  for i in $(seq 1 20); do
    # Guard clause: conclui assim que o Tempo retornar ao menos 1 trace
    if trace_res="$(curl -fsS "${url}" 2>&1)" \
      && jq -e '(.traces // []) | length > 0' >/dev/null 2>&1 <<< "${trace_res}"; then
      echo "Distributed traces verified in Grafana Tempo ✅"
      return 0
    fi
    sleep 2
  done

  echo "Timed out waiting for traces in Tempo. Last response: ${trace_res}"
  return 1
}

# Inicializa as variáveis antes do trap para não disparar erro sob set -u
PROM_PF_PID=""
TEMPO_PF_PID=""
# trap ... EXIT: garante que cleanup rode sempre que o script terminar
trap cleanup EXIT

# Abre túneis locais para Prometheus e Tempo em background (&) e guarda os PIDs ($!)
kubectl port-forward --address 127.0.0.1 svc/prometheus 9090:9090 >/tmp/prometheus-port-forward.log 2>&1 &
PROM_PF_PID=$!

kubectl port-forward --address 127.0.0.1 svc/tempo 3200:3200 >/tmp/tempo-port-forward.log 2>&1 &
TEMPO_PF_PID=$!

wait_for_endpoint "http://127.0.0.1:9090/-/ready" "${PROM_PF_PID}" "Prometheus"
wait_for_endpoint "http://127.0.0.1:3200/ready" "${TEMPO_PF_PID}" "Tempo"

check_http_endpoint "1. Smoke Testing API via Gateway: /healthz" "api.localhost" "http://127.0.0.1:8080/healthz" 15
check_http_endpoint "2. Smoke Testing API via Gateway: /ready" "api.localhost" "http://127.0.0.1:8080/ready" 15
check_http_endpoint "3. Smoke Testing API via Gateway: / (Home)" "api.localhost" "http://127.0.0.1:8080/" 10
check_http_endpoint "4. Smoke Testing API via Gateway: /process (Distributed Trace)" "api.localhost" "http://127.0.0.1:8080/process" 10

printf '\n--- 5. Smoke Testing API via Gateway: 404 on unknown route ---\n'
# -o /dev/null descarta o corpo | -w "%{http_code}" imprime apenas o código HTTP
status_code="$(curl -sS -o /dev/null -w "%{http_code}" -H "Host: api.localhost" "http://127.0.0.1:8080/rota-inexistente")"
if [[ "${status_code}" != "404" ]]; then
  echo "Expected 404, got ${status_code}"
  exit 1
fi

check_http_endpoint "6. Smoke Testing Grafana via Gateway: /api/health" "grafana.localhost" "http://127.0.0.1:8080/api/health" 20

printf '\n--- 7. Verifying OTLP Metrics Pipeline (Go -> OTel Collector -> Prometheus) ---\n'
wait_for_prometheus_metrics "http://127.0.0.1:9090/api/v1/query" "http_requests_total"

printf '\n--- 8. Verifying Distributed Tracing Pipeline (Go -> OTel Collector -> Tempo) ---\n'
wait_for_tempo_traces "http://127.0.0.1:3200/api/search?limit=20"

printf '\nE2E Smoke Tests finished successfully! 🎉\n'