#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

if ! command -v helm >/dev/null 2>&1; then
  echo "helm is required for Helm validation" >&2
  exit 2
fi

chart_dir=deploy/helm/santa
rendered="${TMPDIR:-/tmp}/santa-helm-rendered.yaml"
external_rendered="${TMPDIR:-/tmp}/santa-helm-external-rendered.yaml"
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

for expected in \
  '^kind: Deployment$' \
  '^kind: Service$' \
  '^kind: Ingress$' \
  '^kind: Certificate$' \
  '^kind: Job$' \
  '^kind: StatefulSet$' \
  '^kind: Secret$' \
  '^kind: ClusterIssuer$' \
  'volumeClaimTemplates:' \
  'image: postgres:19.0-bookworm' \
  'post-install,post-upgrade' \
  'postgres-password:' \
  'database-url:' \
  'memory: 128Mi' \
  'memory: 256Mi' \
  'memory: 32Mi' \
  'memory: 96Mi' \
  'replicas: 1' \
  'max_connections=20'; do
  grep -q "$expected" "$rendered"
done

grep -q 'until pg_isready -d' "$rendered"
grep -q 'name: santa-postgres' "$rendered"
grep -q 'clusterIP: None' "$rendered"
grep -q 'ingressClassName: traefik' "$rendered"
grep -q 'libsanta_native.so' go/Dockerfile

if helm template santa "$chart_dir" \
  --namespace santa \
  --set image.repository=registry.example.invalid/santa-go \
  --set image.tag=validation \
  --set database.maxOpenConns=4 \
  --set database.maxIdleConns=5 \
  >/dev/null 2>&1; then
  echo 'invalid database connection-pool relationship was accepted' >&2
  exit 1
fi

# Only Deployment and Job documents must keep DATABASE_URL behind secretKeyRef.
if awk '
  /^kind: (Deployment|Job)$/ { in_app=1; next }
  /^kind:/ { in_app=0 }
  in_app && /DATABASE_URL:/ { seen=1 }
  in_app && seen && /value:[[:space:]]*postgres:\/\// { exit 1 }
  /^---$/ { in_app=0; seen=0 }
' "$rendered"; then :; else
  echo 'open database URL found in Deployment or Job' >&2
  exit 1
fi

helm template santa "$chart_dir" \
  --namespace santa \
  --set image.repository=registry.example.invalid/santa-go \
  --set image.tag=validation \
  --set postgres.enabled=false \
  --set database.existingSecret=external-db \
  > "$external_rendered"
if grep -q '^kind: StatefulSet$' "$external_rendered" || grep -q 'app.kubernetes.io/component: postgres' "$external_rendered"; then
  echo 'PostgreSQL resources rendered while postgres.enabled=false' >&2
  exit 1
fi
grep -q 'name: external-db' "$external_rendered"
if grep -q 'until pg_isready -d' "$external_rendered"; then
  echo 'PostgreSQL wait initContainer rendered in external mode' >&2
  exit 1
fi

python3 - <<'PY'
from pathlib import Path
import re
text = Path('deploy/helm/santa/values.yaml').read_text()
open_conns = int(re.search(r'^  maxOpenConns: (\d+)$', text, re.M).group(1))
idle_conns = int(re.search(r'^  maxIdleConns: (\d+)$', text, re.M).group(1))
if idle_conns > open_conns:
    raise SystemExit('database.maxIdleConns must not exceed database.maxOpenConns')
PY

if command -v kubeconform >/dev/null 2>&1; then
  kubeconform -strict -ignore-missing-schemas "$rendered"
fi

printf 'helm validation: PASS\n'
