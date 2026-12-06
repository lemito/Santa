# Santa Helm chart

This chart deploys the Go Santa service from `go/Dockerfile`. That Dockerfile builds the C++ assignment core through CMake, consumes the `third_party/yasl` Git submodule, and packages `libsanta_native.so` in the same runtime image. The .NET application and root `Dockerfile` are not part of this deployment.

PostgreSQL has two modes:

- Built-in mode (default): `postgres.enabled=true` provisions a single-node PostgreSQL 19 StatefulSet, client and headless Services, a generated Kubernetes Secret, and a PVC. The password is generated on first install and retained on upgrades through the existing Secret.
- External mode: `postgres.enabled=false` provisions no PostgreSQL resources. The operator must create a Secret containing the PostgreSQL URL under `database.urlKey` and set `database.existingSecret`.

The chart does not provision DNS, an Ingress controller, cert-manager, a registry, or a cluster-wide issuer. Built-in PostgreSQL is not HA and does not provide backups or disaster recovery.

Required operator inputs:

- immutable Go image repository and tag or digest;
- the Ingress class and public hostname;
- an existing cert-manager `Issuer` or `ClusterIssuer`;
- the actual Ingress-controller peer CIDRs for `config.trustedProxies`;
- a StorageClass supporting `ReadWriteOnce` when using built-in PostgreSQL.

The application Deployment waits for PostgreSQL when built-in mode is enabled. Database migrations run once per Helm install/upgrade through a post-install/post-upgrade Job using the same image and Secret.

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
  --set ingress.hosts[0].host=santa.example.com \
  --set ingress.tls[0].hosts[0]=santa.example.com \
  --set certManager.issuerRef.name=letsencrypt-prod \
  > /tmp/santa-target.yaml
kubectl apply --namespace santa --dry-run=server -f /tmp/santa-target.yaml

helm upgrade --install santa deploy/helm/santa \
  --namespace santa \
  --create-namespace \
  --set image.repository=registry.example.com/team/santa-go \
  --set image.tag="$GIT_COMMIT" \
  --set ingress.hosts[0].host=santa.example.com \
  --set ingress.tls[0].hosts[0]=santa.example.com \
  --set certManager.issuerRef.name=letsencrypt-prod \
  --atomic --wait --timeout 10m
```

Verify the deployment:

```bash
kubectl -n santa get statefulset,svc,pvc,job,deploy,pods
kubectl -n santa rollout status statefulset/santa-postgres --timeout=5m
kubectl -n santa get jobs
```

For external PostgreSQL, add `--set postgres.enabled=false --set database.existingSecret=external-db` and do not put a password in the command line, README, or values file.

Remote installation and certificate issuance are intentionally not run by local development commands.
