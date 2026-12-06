#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
HELM_BIN="${HELM_BIN:-helm}"
TRAEFIK_CHART_VERSION="${TRAEFIK_CHART_VERSION:-43.1.0}"
CERT_MANAGER_CHART_VERSION="${CERT_MANAGER_CHART_VERSION:-v1.19.2}"
RELEASE_NAME="${RELEASE_NAME:-santa}"
NAMESPACE="${NAMESPACE:-santa}"

: "${ACME_EMAIL:?Set ACME_EMAIL to the address used for ACME notifications}"
: "${SANTA_HOST:?Set SANTA_HOST to the public DNS name pointing to the cluster}"
: "${IMAGE_REPOSITORY:?Set IMAGE_REPOSITORY to the pushed Santa Go image repository}"
: "${IMAGE_TAG:?Set IMAGE_TAG to the pushed Santa Go image tag or digest}"

command -v "$HELM_BIN" >/dev/null 2>&1 || { echo "helm is required" >&2; exit 2; }
command -v kubectl >/dev/null 2>&1 || { echo "kubectl is required" >&2; exit 2; }

"$HELM_BIN" repo add traefik https://traefik.github.io/charts --force-update
"$HELM_BIN" repo update

# Traefik is the cluster-wide Ingress controller. Its Service is a LoadBalancer.
"$HELM_BIN" upgrade --install traefik traefik/traefik \
  --namespace traefik \
  --create-namespace \
  --version "$TRAEFIK_CHART_VERSION" \
  --set ingressClass.enabled=true \
  --set ingressClass.isDefaultClass=true \
  --set providers.kubernetesIngress.enabled=true \
  --wait --timeout 10m

# cert-manager is cluster-wide and owns the cert-manager.io CRDs.
"$HELM_BIN" upgrade --install cert-manager \
  oci://quay.io/jetstack/charts/cert-manager \
  --namespace cert-manager \
  --create-namespace \
  --version "$CERT_MANAGER_CHART_VERSION" \
  --set crds.enabled=true \
  --wait --timeout 10m

"$HELM_BIN" upgrade --install "$RELEASE_NAME" "$ROOT_DIR/deploy/helm/santa" \
  --namespace "$NAMESPACE" \
  --create-namespace \
  --set-string image.repository="$IMAGE_REPOSITORY" \
  --set-string image.tag="$IMAGE_TAG" \
  --set-string "ingress.hosts[0].host=$SANTA_HOST" \
  --set-string "ingress.tls[0].hosts[0]=$SANTA_HOST" \
  --set-string "certManager.acme.email=$ACME_EMAIL" \
  --set certManager.enabled=true \
  --set certManager.createIssuer=true \
  --atomic --wait --timeout 10m

kubectl -n "$NAMESPACE" get ingress,certificate,svc,deploy,pods
kubectl -n "$NAMESPACE" rollout status deployment/"$RELEASE_NAME" --timeout=5m
