#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

if ! command -v helm >/dev/null 2>&1; then
  echo "helm is required for Helm validation" >&2
  exit 2
fi

chart_dir=deploy/helm/santa
rendered="${TMPDIR:-/tmp}/santa-helm-rendered.yaml"
if [[ ! -f "$chart_dir/Chart.yaml" ]]; then
  echo "Helm chart not found: $chart_dir" >&2
  exit 1
fi
if [[ ! -f go/Dockerfile ]] || grep -q '^FROM mcr.microsoft.com/dotnet' go/Dockerfile; then
  echo "Go Helm deployment must use go/Dockerfile, not the .NET Dockerfile" >&2
  exit 1
fi

helm lint "$chart_dir"
helm template santa "$chart_dir" \
  --namespace santa \
  --set image.repository=registry.example.invalid/santa-go \
  --set image.tag=validation \
  --set database.existingSecret=santa-database \
  --set database.urlKey=database-url \
  --set ingress.hosts[0].host=santa.example.invalid \
  --set ingress.hosts[0].paths[0].path=/ \
  --set ingress.hosts[0].paths[0].pathType=Prefix \
  --set ingress.tls[0].hosts[0]=santa.example.invalid \
  --set certManager.issuerRef.name=letsencrypt-prod \
  > "$rendered"

grep -q '^kind: Deployment$' "$rendered"
grep -q '^kind: Service$' "$rendered"
grep -q '^kind: Ingress$' "$rendered"
grep -q '^kind: Certificate$' "$rendered"
grep -q '^kind: Job$' "$rendered"
grep -q '/usr/local/bin/santa-go' "$rendered"
grep -q 'libsanta_native.so' go/Dockerfile
if grep -Eq 'POSTGRES_PASSWORD|replace-with-a-random-password|DATABASE_URL:.*postgres://' "$rendered"; then
  echo 'secret-like material found in rendered chart' >&2
  exit 1
fi

if command -v kubeconform >/dev/null 2>&1; then
  kubeconform -strict -ignore-missing-schemas "$rendered"
fi

printf 'helm validation: PASS\n'
