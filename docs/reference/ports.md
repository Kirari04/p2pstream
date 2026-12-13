# Ports Reference

p2pstream uses separate ports for public listeners and management.

Create or edit public endpoints under **Proxy → Public Listeners** in the management UI. The listener table combines name and bind address, protocol and route count, runtime state, and actions. Starting, stopping, enabling, or disabling an application listener does not change Docker or host firewall mappings.

## Exact Fields And Defaults

| Port | Default use |
| --- | --- |
| `80/tcp` | Public HTTP listener and ACME HTTP-01. |
| `443/tcp` | Public HTTPS listener and ACME TLS-ALPN-01. |
| `8081/tcp` | Management UI/API and agent tunnel connections. |

The quickstart sets `P2PSTREAM_MANAGEMENT_PUBLISH_ADDRESS=127.0.0.1`. Its initial mappings are shown below. Omitting that variable publishes management on all host interfaces.

```yaml
ports:
  - "80:80"
  - "443:443"
  - "127.0.0.1:8081:8081"
```

## Validation Rules

- Listener ports must be between `1` and `65535`.
- Docker only publishes mapped ports.
- `MANAGEMENT_PUBLIC_URL` should include the externally reachable management scheme, host, and port.

## Runtime Effects

If you add a listener on `8088`, add a Docker port mapping before clients can reach it:

```yaml
ports:
  - "8088:8088"
```

Set the management URL on the server and make sure the host publishes it on an interface the agents can reach. Agents receive this address as `MANAGEMENT_URL`.

```text
MANAGEMENT_PUBLIC_URL=https://proxy.example.com:8081
```

## Examples

Publish container port `443` on host port `8443`:

```dotenv
P2PSTREAM_HTTPS_PORT=8443
```

ACME TLS-ALPN-01 still requires external port `443` to reach this listener. Without additional forwarding, users reach the service at the following address.

```text
https://proxy.example.com:8443
```

## Related Tasks

- [Docker Compose details](../getting-started/docker-compose)
- [Listeners](../concepts/listeners)
- [ACME HTTP/TLS-ALPN](../guides/acme-http-tls-alpn)
