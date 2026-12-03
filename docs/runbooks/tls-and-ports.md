# TLS reverse proxy and published device ports (TC-30-004)

## Principle

* **Web (UI, `/api/v1`, `/ws/v1/tracking`, upstream `/api`, `/api/socket`)**
  is plain HTTP inside the deployment and terminated with TLS by a reverse
  proxy (Caddy or nginx). TrackCore can also serve TLS itself
  (`server.tlsCertFile`/`tlsKeyFile`) for small installs.
* **Device ports** are raw TCP/UDP protocol listeners. They are published
  directly by the `trackcore` container (not through the HTTP proxy) and
  only for protocols enabled in `config.yaml`. Device-side TLS, where a
  protocol supports it, uses `protocols.<id>.tls: true` with
  `gateway.tlsCertFile`/`tlsKeyFile`.
* **PostgreSQL** is never published: the `db` service sits only on the
  `backend` network (`internal: true`).

## Caddy (automatic HTTPS)

```sh
# .env
TRACKCORE_DOMAIN=track.example.com
ACME_EMAIL=ops@example.com
TRACKCORE_HTTP_BIND=127.0.0.1      # keep 8082 off the public interface
docker compose -f compose.yaml -f deploy/caddy/compose.caddy.yaml up -d
```

`deploy/caddy/Caddyfile` proxies everything to `trackcore:8082`, keeps
WebSocket streams open (`flush_interval -1`, no read/write timeouts),
sends HSTS, hides `/metrics` and trusts `X-Forwarded-*` only from private
ranges. `config.yaml`: `server.publicUrl: https://track.example.com`,
`server.trustedProxies: ["172.16.0.0/12"]` (the compose edge network),
`security.secureCookies: true`.

## nginx

`deploy/nginx/trackcore.conf`: HTTP→HTTPS redirect, TLS 1.2/1.3, HSTS,
`map $http_upgrade $connection_upgrade` with `Upgrade`/`Connection` headers
on `/ws/` and `/api/socket` (1 h read timeout, buffering off), request
buffering off for large downloads, `/metrics` blocked. Set
`server.trustedProxies: ["127.0.0.1/32"]` when nginx runs on the host.

`deploy/nginx/stream.conf` is an optional TCP/UDP pass-through for device
ports when the proxy host must own them (stream module); note that the
gateway then sees the proxy address as peer.

Both configurations are validated in CI-like checks with `caddy validate`
and `nginx -t`.

## Device ports

Defaults (upstream-compatible):

| Protocol | Port | Transport | Notes |
|---|---|---|---|
| gt06 | 5023 | TCP | Concox/GT06 family |
| teltonika | 5027 | TCP + UDP | Codec 8/8E/16 |
| osmand | 5055 | TCP (HTTP) | OsmAnd/Traccar Client |

The full upstream port list is in `parity/upstream/ports.csv`.

The setup wizard (`-protocols name:port,...`) writes the ports that
`compose.yaml` does not publish to `compose.override.yaml`, which Docker
Compose loads automatically. It never replaces an override file you wrote
yourself. To enable a protocol later:

1. `config.yaml`: `protocols.<id>: {enabled: true, port: <p>, transports: [tcp|udp]}`
   — the loader rejects port collisions with the web port or other
   protocols.
2. `compose.yaml` → `trackcore.ports`: add `"<p>:<p>/tcp"` and/or
   `"<p>:<p>/udp"` exactly as the protocol needs.
3. Firewall: allow the same port/transport.
4. `docker compose up -d` (listener changes need a restart; Admin →
   Protocols shows the effective mapping).

Changing a port in the UI (`PUT /api/v1/admin/protocols/{id}`) updates the
listener but **not** the container port mapping: update `compose.yaml` too.

## Checks

```sh
curl -sI https://track.example.com | grep -i strict-transport
websocat wss://track.example.com/ws/v1/tracking   # 401 without session = upgrade reached the app
nc -vz track.example.com 5023                     # device port reachable
nc -vz track.example.com 5432                     # must FAIL
```
