# poweradmin-operator

A Kubernetes operator for managing DNS zones and records via
[Poweradmin](https://www.poweradmin.org/). Built on top of
[poweradmin-go](https://github.com/Contentways/poweradmin-go).

## Features

- **`DNSZone`** — create, update, and delete DNS zones in Poweradmin
- **`DNSRecord`** — manage individual DNS records (A, AAAA, CNAME, MX, TXT, ...)
- **Per-namespace credentials** — each namespace uses its own Poweradmin account via a Kubernetes Secret
- **Finalizer-based cleanup** — zones and records are deleted from Poweradmin before the Kubernetes resource is removed

## Installation

### Prerequisites

- Kubernetes 1.28+
- Helm 3.x
- A running Poweradmin 4.3.0+ instance with API v2

### Install via Helm

```sh
helm install poweradmin-operator oci://registry-1.docker.io/contentwaysorg/poweradmin-operator-chart \
  --namespace poweradmin-operator \
  --create-namespace
```

### Create credentials per namespace

The operator reads Poweradmin credentials from a Secret named
`poweradmin-credentials` (configurable) in the same namespace as the CR.

```sh
kubectl create secret generic poweradmin-credentials \
  --from-literal=POWERADMIN_URL=https://dns.example.com \
  --from-literal=POWERADMIN_API_KEY=your-api-key \
  --namespace default
```

## Quickstart

### Create a DNS zone

```yaml
apiVersion: dns.contentways.org/v1alpha1
kind: DNSZone
metadata:
  name: example-org
  namespace: default
spec:
  name: example.org
  type: NATIVE
  nameservers:
    - ns1.example.org
    - ns2.example.org
```

```sh
kubectl apply -f dnszone.yaml
kubectl get dnszones
```

```
NAME          ZONE         TYPE     ID    READY
example-org   example.org  NATIVE   42    True
```

### Create a DNS record

```yaml
apiVersion: dns.contentways.org/v1alpha1
kind: DNSRecord
metadata:
  name: www-example-org
  namespace: default
spec:
  zoneName: example.org
  name: www
  type: A
  content: 1.2.3.4
  ttl: 3600
```

```sh
kubectl apply -f dnsrecord.yaml
kubectl get dnsrecords
```

```
NAME              ZONE         NAME   TYPE   CONTENT   TTL    READY
www-example-org   example.org  www    A      1.2.3.4   3600   True
```

## API Reference

### DNSZone

| Field                | Type     | Required | Description                                                   |
| -------------------- | -------- | -------- | ------------------------------------------------------------- |
| `spec.name`          | string   | ✓        | DNS zone name (e.g. `example.org`)                            |
| `spec.type`          | string   |          | Zone type: `NATIVE`, `MASTER`, `SLAVE` (default: `NATIVE`)    |
| `spec.nameservers`   | []string | ✓        | Nameservers for the zone (e.g. `["ns1.example.org"]`)         |
| `spec.masters`       | string   |          | Master server IPs for SLAVE zones                             |

| Status field               | Description                              |
| -------------------------- | ---------------------------------------- |
| `status.zoneId`            | Numeric ID assigned by Poweradmin        |
| `status.conditions[Ready]` | `True` when the zone is in sync          |

### DNSRecord

| Field              | Type    | Required | Description                                                                          |
| ------------------ | ------- | -------- | ------------------------------------------------------------------------------------ |
| `spec.zoneName`    | string  | ✓        | Name of the parent DNS zone                                                          |
| `spec.name`        | string  | ✓        | Record name (e.g. `www`)                                                             |
| `spec.type`        | string  | ✓        | Record type: `A`, `AAAA`, `CNAME`, `MX`, `TXT`, `NS`, `SRV`, `CAA`, `PTR`, `SOA`   |
| `spec.content`     | string  | ✓        | Record value                                                                         |
| `spec.ttl`         | integer |          | TTL in seconds (default: `3600`)                                                     |
| `spec.priority`    | integer |          | Priority for MX/SRV records (default: `0`)                                           |
| `spec.disabled`    | boolean |          | Disable the record (default: `false`)                                                |

| Status field               | Description                              |
| -------------------------- | ---------------------------------------- |
| `status.recordId`          | Numeric ID assigned by Poweradmin        |
| `status.zoneId`            | Numeric ID of the parent zone            |
| `status.conditions[Ready]` | `True` when the record is in sync        |

## Helm Values

| Value                              | Default                                       | Description                          |
| ---------------------------------- | --------------------------------------------- | ------------------------------------ |
| `controllerManager.manager.image.repository` | `contentwaysorg/poweradmin-operator` | Container image |
| `controllerManager.manager.image.tag` | Chart appVersion | Image tag |
| `controllerManager.replicas` | `1` | Number of operator replicas |
| `poweradmin.credentialsSecretName` | `poweradmin-credentials` | Secret name for both the manager and its RBAC rule |
| `poweradmin.allowHTTP` | `false` | Allow plaintext HTTP for local development |

### Upgrading existing installations

- Set `POWERADMIN_URL` to the final HTTPS endpoint before upgrading. A deployment
  path is supported. URLs with user information, queries or fragments are rejected.
  The operator does not follow redirects. For local testing only, use
  `--set poweradmin.allowHTTP=true` or the manager flag `--allow-http`.
  HTTP sends the API key in plaintext.
- Upgrade RBAC together with the manager. Helm honors an existing
  `--credentials-secret-name` argument in `controllerManager.manager.args`.
  Remove that override before switching to `poweradmin.credentialsSecretName`.
  For Kustomize, change the manager flag and the Secret rule's `resourceNames`
  together in your overlay.
- The default release name remains `poweradmin-operator`. Long resource names
  are shortened with a hash before the suffix. Check `helm template` for renamed
  resources if you use custom names. If you previously deployed the development
  chart with `padmin-operator`, keep that `nameOverride` to preserve selectors.

## Multi-tenancy

Each namespace manages its own Poweradmin credentials — a DNSZone or DNSRecord
in namespace `team-a` will use the Secret `poweradmin-credentials` from
`team-a`. The operator reads that Secret directly on every reconciliation.
Rotation takes effect on the next reconciliation (normally within five minutes
for healthy resources). Changes to Secrets alone do not trigger reconciliation.

The ClusterRole permits only `get` on the configured Secret name across namespaces.
Use this name exclusively for operator credentials. Restrict who can modify these
Secrets and use network policies to limit the operator's outbound connections.

```
namespace: team-a          namespace: team-b
  Secret → account-a         Secret → account-b
  DNSZone → zone-a.example   DNSZone → zone-b.example
```

## Development

```sh
# Run tests
make test

# Run locally against a kind cluster
kind create cluster --name poweradmin-operator
make install
# Create the namespace Secret as described above before applying examples.
make run
```

Pre-commit hooks are configured in
[`.pre-commit-config.yaml`](.pre-commit-config.yaml):

```sh
pip install pre-commit
pre-commit install
```

## Related

- [poweradmin-go](https://github.com/Contentways/poweradmin-go) — Go SDK used by this operator
- [Poweradmin](https://www.poweradmin.org/) — web-based DNS administration frontend for PowerDNS

## License

[Apache 2.0](LICENSE) © 2026 Patrick Omland
