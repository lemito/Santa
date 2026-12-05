# Santa Helm chart

This chart deploys the Go Santa service from `go/Dockerfile`. That Dockerfile builds the C++ assignment core through CMake, consumes the `third_party/yasl` Git submodule, and packages `libsanta_native.so` in the same runtime image. The .NET application and root `Dockerfile` are not part of this deployment.

The chart does not provision PostgreSQL, DNS, an Ingress controller, cert-manager, a registry, or a cluster-wide issuer. Create those prerequisites outside the chart.

Required operator inputs:

- immutable image repository and tag or digest;
- an existing Secret containing the PostgreSQL URL under `database.urlKey`;
- the Ingress class and public hostname;
- an existing cert-manager `Issuer` or `ClusterIssuer`;
- the actual Ingress-controller peer CIDRs for `config.trustedProxies`.

The application Deployment runs `/usr/local/bin/santa-go` directly. Database migrations run once per Helm install/upgrade through the pre-install/pre-upgrade Job using the same image and Secret.

Local checks:

```bash
helm lint deploy/helm/santa
bash scripts/validate-helm.sh
```

Build and validate the image from the repository root:

```bash
git submodule update --init third_party/yasl
IMAGE=registry.example.com/team/santa-go:${GIT_COMMIT}
docker build -f go/Dockerfile -t "$IMAGE" .
docker push "$IMAGE"
bash scripts/validate-go-image.sh "$IMAGE"
```

Render and install from the operator's target-cluster workstation only:

```bash
helm template santa deploy/helm/santa \
  --namespace santa \
  --values deploy/helm/santa/values.yaml \
  --set image.repository=registry.example.com/team/santa-go \
  --set image.tag="$GIT_COMMIT" \
  > /tmp/santa-target.yaml
kubectl apply --namespace santa --dry-run=server -f /tmp/santa-target.yaml

helm upgrade --install santa deploy/helm/santa \
  --namespace santa \
  --create-namespace \
  --values deploy/helm/santa/values.yaml \
  --set image.repository=registry.example.com/team/santa-go \
  --set image.tag="$GIT_COMMIT" \
  --atomic --wait --timeout 10m
```

Verify `Deployment`, `ClusterIP` Service, migration Job, Ingress, and
cert-manager Certificate with `kubectl -n santa get deploy,svc,ingress,certificate,job,pods`.
Remote installation and certificate issuance are intentionally not run by local
development commands.
