#!/usr/bin/env bash
# set +e: não interrompe o diagnóstico se algum comando falhar (ex.: pod não criado)
set +e
# -u: erro se usar variável não definida | pipefail: propaga erro dentro de pipes (|)
set -uo pipefail

dump_app_logs() {
  # local: impede que a variável vaze para fora da função
  local app="$1"

  echo "=== [${app}] Pod Logs ==="
  kubectl logs -l "app=${app}" --all-containers --tail=100 --prefix
}

dump_file_log() {
  local log_file="$1"

  # Guard clause: avisa e pula se o arquivo de log do port-forward não existir
  if [[ ! -f "${log_file}" ]]; then
    echo "=== [${log_file}] Log file not found, skipping ==="
    return 0
  fi

  echo "=== [${log_file}] ==="
  cat "${log_file}"
}

echo "=== Cluster Nodes ==="
kubectl get nodes -o wide

echo "=== All Pods ==="
kubectl get pods -A -o wide

echo "=== Gateway & HTTPRoutes Status ==="
kubectl get gateway,httproute -A -o wide

echo "=== Recent Cluster Events ==="
kubectl get events -A --sort-by='.lastTimestamp' | tail -n 30

echo "=== Describe Pods ==="
kubectl describe pods -A

for app in go-observability-api otel-collector tempo prometheus grafana; do
  dump_app_logs "${app}"
done

echo "=== Port-forward Logs ==="
for log_file in /tmp/prometheus-port-forward.log /tmp/tempo-port-forward.log; do
  dump_file_log "${log_file}"
done