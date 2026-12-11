# Santa Helm chart

This chart deploys the Go Santa service from `go/Dockerfile`. That Dockerfile builds the C++ assignment core through CMake, consumes the `third_party/yasl` Git submodule, and packages `libsanta_native.so`.

The repository includes `deploy/install.sh`, an end-to-end cluster installation script. It installs the cluster-wide Traefik Ingress controller and cert-manager, then installs this chart with a `ClusterIssuer`, Ingress, and automatic Let’s Encrypt TLS certificate.

PostgreSQL has two modes:

- Built-in mode (default): `postgres.enabled=true` provisions a single-node PostgreSQL 17 StatefulSet, client and headless Services, a generated Kubernetes Secret, and a PVC. The password is generated on first install and retained on upgrades through the existing Secret.
- External mode: `postgres.enabled=false` provisions no PostgreSQL resources. The operator must create a Secret containing the PostgreSQL URL under `database.urlKey` and set `database.existingSecret`.

The application Ingress defaults to the Traefik class. `deploy/install.sh` creates a LoadBalancer service for Traefik and installs cert-manager CRDs/controllers before creating the `ClusterIssuer`. DNS for `SANTA_HOST` must point to the external address assigned to Traefik.

Built-in PostgreSQL is not HA and does not provide backups or disaster recovery.
The default image uses the PVC mounted at `/var/lib/postgresql/data`. When upgrading an existing release, keep the PostgreSQL major version that initialized its PVC. Major-version changes require a database migration.

`nodeSelector` applies to the application, migration Job, and built-in PostgreSQL. With a node-local storage class, keep the node that hosts the PostgreSQL PVC eligible when changing the selector.

Local checks:

```bash
helm lint deploy/helm/santa
bash scripts/validate-helm.sh
bash -n deploy/install.sh
```

Build and push the image from the repository root:

```bash
git submodule update --init third_party/yasl
IMAGE=registry.example.com/team/santa-go:${GIT_COMMIT}
docker build -f go/Dockerfile -t "$IMAGE" .
docker push "$IMAGE"
bash scripts/validate-go-image.sh "$IMAGE"
```

Install everything into a target cluster:

```bash
export ACME_EMAIL=operator@example.com
export SANTA_HOST=santa.example.com
export IMAGE_TAG="$GIT_COMMIT"

bash deploy/install.sh
```

The script installs:

- Traefik chart `43.1.0` as the Ingress controller;
- cert-manager chart `v1.19.2` with CRDs enabled;
- Santa with the built-in PostgreSQL, `ClusterIssuer/letsencrypt-prod`, Ingress, and Certificate.

The default image repository is `ghcr.io/lemito/santa`, matching the GitHub
repository name. Override
`IMAGE_REPOSITORY` when using another registry.

Inspect the result:

```bash
kubectl -n traefik get svc
kubectl -n cert-manager get pods
kubectl -n santa get statefulset,svc,pvc,clusterissuer,certificate,job,deploy,pods
kubectl -n santa describe certificate santa-tls
kubectl -n santa get secret santa-tls
```

For external PostgreSQL, add `--set postgres.enabled=false --set database.existingSecret=external-db` to the final Santa Helm command in `deploy/install.sh` and do not put a database password in the command line, README, or values file.

For an existing Ingress controller or issuer, set `ingress.className`, set `certManager.createIssuer=false`, and point `certManager.issuerRef` to the pre-created issuer.

## Release with gift graph migration 0003

1. Take a PostgreSQL backup and restore it to a separate instance. Run the new
   Santa image with `--migrate` against the restored instance. Compare existing
   rows before and after, then rerun the migration to check it is repeatable.
2. Run the new image once with `--migrate` against production before upgrading
   the app. Use a standalone Job with the same database Secret and environment
   as the chart's migration Job. Wait for successful completion and verify that
   `0003_game_gift_graphs.sql` is recorded in `SantaGoSchemaMigrations`. The
   chart's post-upgrade hook runs after the deployment changes.
3. Before switching versions, pause POST requests to both
   `/actions/{id}/close` and `/api/games/{id}/close` at the ingress and drain
   any in-flight close requests. If the gateway cannot pause both routes,
   take the old application replicas out of service and wait for them to
   terminate before switching. Keep PostgreSQL running.
4. Upgrade the application and confirm the rollout has replaced every old
   replica. Check `/health/ready`, restore close traffic, and close a test game
   to verify its visibility setting. Check the HTTP status and application
   logs for `game_close_failed` and `gift_graph_read_failed` during the smoke test.
5. If rolling back, pause close requests during the switch and restore the
   previous application version. Keep `GameGiftGraphs` and its migration
   ledger entry so saved snapshots are available when the new version returns.
   Keep close traffic paused until a version that saves snapshots is in service.
