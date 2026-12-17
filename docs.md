# Exa Documentation

This document covers self-hosted deployment (Docker and native binary), configuration, security operations, and the full HTTP API reference for Exa.

## 1. Architecture Overview

Exa is compiled into a single Go binary containing an embedded Preact SPA (`web/dist`) and an embedded pure-Go SQLite engine (`modernc.org/sqlite`) running in WAL mode.

Core runtime components:
- **Probe scheduler**: executes periodic checks (`http`, `tcp`, `ping`, `dns`) with configurable intervals, timeouts, fast in-cycle retries (`5s` cadence), and degraded latency thresholds.
- **Push receiver**: accepts inbound heartbeats from cron jobs and workers via token URLs (`push` monitors) and marks monitors down when the configured grace window expires.
- **Status & incident engine**: computes 90-day daily uptime rollups, overall status banners, incident timelines, and scheduled maintenance windows.
- **Notification dispatcher**: sends state change, incident, and maintenance alerts across `webhook` (HMAC-SHA256), `discord`, `slack`, `telegram`, `email` (SMTP), and `ntfy`, plus optional public email/HTTPS webhook subscribers.
- **Real-time & integration outputs**: Server-Sent Events (`/api/v1/stream`), Prometheus `/metrics`, SVG badges, RSS 2.0 / Atom 1.0 feeds, full-history `.json.gz`/`.json` backups, and S3-compatible remote backups (`AWS4-HMAC-SHA256`).

---

## 2. Configuration Reference

Settings can be supplied via environment variables or CLI flags (CLI flags override defaults; environment variables populate the CLI flag defaults).

| Environment Variable | CLI Flag | Default | Description |
|---|---|---|---|
| `PORT` | `-port` | `8080` | HTTP listen port |
| `HOST` | `-host` | `0.0.0.0` | HTTP listen interface |
| `DATA_DIR` | `-data-dir` | `./data` (`/data` in Docker) | Directory storing `exa.db` (`0700` dir, `0600` file) |
| `BASE_URL` | `-base-url` | Auto-detected from request | Public base URL written into RSS/Atom feeds, push URLs, and subscription confirm/unsubscribe links (required for public email subscriptions); persisted to `base_url` setting on startup when set |
| `COOKIE_SECURE` | none | `true` if `BASE_URL` starts with `https://`, else `false` | Forces `Secure` attribute on the `exa_session` cookie |
| `TRUST_PROXY` | none | `false` | Reads client IP from the rightmost `X-Forwarded-For` entry and scheme from `X-Forwarded-Proto`; enable only behind a reverse proxy |
| `CORS_ALLOWED_ORIGINS` | `-cors-allowed-origins` | empty (CORS off) | Browser origins allowed to read the public read-only endpoints (see "Cross-origin (CORS) access" in the API reference). Comma-separated exact origins (`https://portfolio.example,https://www.portfolio.example`; scheme and host must match, `www` counts as a different origin) or `*` for any site |
| none | `-version` | `false` | Prints version and exits |

### Instance Settings (`settings` table)

Managed via the Admin Settings UI or `GET/PUT /api/v1/settings`:

| Key | Default | Description |
|---|---|---|
| `retention_days` | `90` | Heartbeat retention horizon in days |
| `metrics_token` | empty | Bearer token required by `/metrics`; `/metrics` returns `401` when empty |
| `base_url` | empty | Persisted public base URL override |
| `allow_subscriptions` | `"false"` | Enables public status page subscriptions when `"true"` |
| `s3_enabled` | `"false"` | Enables scheduled remote backups to S3-compatible storage when `"true"` |
| `s3_endpoint` | empty | S3 HTTP or HTTPS endpoint URL (e.g. `https://s3.amazonaws.com`, `http://127.0.0.1:9000`) |
| `s3_region` | `"us-east-1"` | S3 signing region for `AWS4-HMAC-SHA256` requests |
| `s3_bucket` | empty | Target S3 bucket name |
| `s3_prefix` | `"exa-backups/"` | Object key prefix for remote backup files |
| `s3_access_key_id` | empty | S3 access key ID |
| `s3_secret_access_key` | empty | S3 secret access key (masked as `"********"` in `GET`/`PUT /api/v1/settings`; sending `""` or `"********"` preserves the saved secret) |
| `s3_force_path_style` | `"true"` | Uses path-style URLs (`endpoint/bucket/key`) when `"true"`, or virtual-hosted URLs when `"false"` |
| `s3_schedule` | `"off"` | Scheduled remote backup frequency: `off`, `hourly`, `daily`, or `weekly` |
| `s3_retention_count` | `"14"` | Maximum remote backup objects to retain (`0` keeps all objects; oldest beyond limit are pruned) |
| `s3_last_backup_at` | empty | Read-only UTC RFC3339 timestamp of the last successful S3 backup (server-managed) |
| `s3_last_backup_key` | empty | Read-only object key of the last successful S3 backup (server-managed) |
| `s3_last_error` | empty | Read-only error message from the last failed S3 backup attempt (server-managed) |
| `setup_completed` | `"false"` | Read-only system flag set during `/api/v1/setup` (ignored by `PUT /api/v1/settings`) |

---

## 3. Deployment Guide

### 3.1 Docker Compose (Recommended)

```sh
git clone https://github.com/urfavteddybear/exa.git
cd exa
docker compose up -d
```

[docker-compose.yml](docker-compose.yml) pulls the prebuilt multi-arch image `ghcr.io/urfavteddybear/exa:latest` (`linux/amd64`, `linux/arm64`), which [.github/workflows/docker.yml](.github/workflows/docker.yml) publishes on every push to `main`. A `v1.2.3` git tag also publishes `1.2.3` and `1.2`; pin one of those in `image:` for reproducible deploys. Nothing is built on your machine.

Update to the newest image:

```sh
docker compose pull
docker compose up -d
```

To run a locally modified build instead, tag it with the same name before starting: `docker build -t ghcr.io/urfavteddybear/exa:latest . && docker compose up -d`.

The compose file is hardened:
- Publishes `8080:8080` on all host interfaces. Behind a TLS reverse proxy on the same host, change it to `"127.0.0.1:8080:8080"` so Exa is reachable only through the proxy.
- Read-only root filesystem (`read_only: true`) with writable `/tmp` (`tmpfs`) and `/data`
- Drops all Linux capabilities except `CHOWN`, `SETUID` and `SETGID`, and sets `no-new-privileges:true`
- Enables `net.ipv4.ping_group_range: "0 65535"` so ICMP `ping` monitors work using unprivileged datagram sockets without `CAP_NET_RAW`, alongside `iputils-ping` in the runtime image

#### Data directory and permissions

`./data` is bind-mounted to `/data`. You don't need to create or chown it: Docker creates it on first start, and the container entrypoint ([docker-entrypoint.sh](docker-entrypoint.sh)) hands `/data` to the unprivileged `exa` user, then runs Exa as `exa` via `su-exec`. The three added capabilities are used only for that step; the Exa process itself has no root privileges.

If you run the container with an explicit non-root `user:`, the entrypoint skips the ownership step, and the host directory must already be writable by that UID.

On hosts with SELinux enforcing (Fedora, RHEL, Rocky Linux), append `:Z` to the volume mount (`./data:/data:Z`).

#### Production Environment Overrides

Edit `docker-compose.yml` for your public domain and proxy setup:

```yaml
    environment:
      PORT: "8080"
      DATA_DIR: /data
      TRUST_PROXY: "true"
      BASE_URL: "https://status.example.com"
      COOKIE_SECURE: "true"
```

Note on `ping` monitors:
- With bridge networking (default in `docker-compose.yml`), `net.ipv4.ping_group_range: "0 65535"` allows unprivileged `udp4`/`udp6` ICMP sockets inside the container.
- Docker inside an unprivileged LXC container (e.g. Proxmox) runs in a user namespace that usually maps only 65536 IDs. The kernel rejects a `ping_group_range` that names unmapped GIDs (`failed to write sysctl net.ipv4.ping_group_range ... invalid argument`), which is why the range stops at 65535. If your LXC maps fewer IDs, lower the upper bound to fit, or remove the `sysctls` block and use `cap_add: [NET_RAW]`.
- If you switch to `network_mode: host` or deploy on a runtime that blocks container `sysctls`, remove the `sysctls` block and grant `cap_add: [NET_RAW]` instead.

---

### 3.2 Native Binary + systemd (Linux)

Prerequisites: Node.js 22+ and Go 1.26+.

1. Build the embedded frontend bundle and static Go binary:

```sh
cd web
npm ci
npm run build
cd ..
CGO_ENABLED=0 go build -ldflags="-s -w" -o exa ./cmd/exa
```

2. Install the binary and create a dedicated service user:

```sh
sudo install -m 0755 exa /usr/local/bin/exa
sudo useradd --system --home /var/lib/exa --shell /usr/sbin/nologin exa
sudo install -d -o exa -g exa -m 0700 /var/lib/exa
```

3. Create `/etc/systemd/system/exa.service`:

```ini
[Unit]
Description=Exa Uptime Monitor
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=exa
Group=exa
Environment=PORT=8080
Environment=HOST=127.0.0.1
Environment=DATA_DIR=/var/lib/exa
Environment=BASE_URL=https://status.example.com
Environment=COOKIE_SECURE=true
Environment=TRUST_PROXY=true
ExecStart=/usr/local/bin/exa
Restart=on-failure
RestartSec=3
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=/var/lib/exa
AmbientCapabilities=CAP_NET_RAW

[Install]
WantedBy=multi-user.target
```

4. Enable and start the service:

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now exa
sudo systemctl status exa
```

---

### 3.3 Reverse Proxy (HTTPS + SSE)

Exa serves HTTP and streams live updates via Server-Sent Events (`/api/v1/stream`). Always terminate TLS at your reverse proxy, disable response buffering for SSE, and overwrite forwarding headers when `TRUST_PROXY=true`.

#### Caddy

```caddyfile
status.example.com {
    reverse_proxy 127.0.0.1:8080 {
        flush_interval -1
        header_up X-Forwarded-For {remote_host}
        header_up X-Forwarded-Proto {scheme}
    }
}
```

#### Nginx

```nginx
server {
    listen 443 ssl http2;
    server_name status.example.com;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 3600s;
    }
}
```

---

## 4. Security & Operations

- **Login log**: every checked login writes a `login successful` or `login failed` line to stdout (`docker compose logs exa`) with the submitted login, client IP, user agent, and failure reason; passwords are never logged. Attempts blocked by the rate limit are not logged. Behind a proxy, set `TRUST_PROXY=true` or the IP shown is the proxy's.
- **Authentication & Sessions**: browser logins issue a random session token returned in the `exa_session` cookie (`HttpOnly`, `SameSite=Lax`, 7-day TTL) while storing only its SHA-256 hash in SQLite. API automation uses bearer tokens (`Authorization: Bearer exa_<hex>`).
- **Roles**: `admin` has full access; `viewer` can read overview, monitors (with `push_token` redacted), groups, incidents, maintenances, and status pages, and cannot view or modify notification channels, subscribers, users, API keys, settings, or backups.
- **Password Policy**: initial setup, user creation, and password updates require at least `10` characters. Changing password revokes all existing sessions for that user and reissues the current session.
- **CSRF Protection**: state-changing (`POST`, `PUT`, `PATCH`, `DELETE`) requests authenticated via `exa_session` cookie validate `Sec-Fetch-Site` (`same-origin` / `none`) and `Origin` against the request `Host`.
- **Rate & Connection Limits**:
  - `POST /api/v1/auth/login`: 10 attempts per 5 minutes per IP
  - `POST /api/v1/setup`: 5 attempts per 10 minutes per IP
  - `POST /api/v1/status/{slug}/subscribe`: 5 attempts per 10 minutes per IP; capped at 500 active subscribers per status page
  - `GET` / `POST /api/v1/push/{token}`: 120 requests per minute per IP
  - `GET /api/v1/stream`: capped at 500 concurrent SSE connections globally and 10 per IP
- **Subscriber Webhook SSRF Guard**: when `allow_subscriptions=true`, public webhook subscribers require `https://`, non-private routable IP addresses at subscribe and delivery time, and reject HTTP `3xx` redirects.
- **Response Security Headers**: Exa attaches `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin`, `Permissions-Policy: camera=(), microphone=(), geolocation=()`, and a self-contained `Content-Security-Policy` (`default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'`).
- **Alerting & Fast Retry Semantics**:
  - **Fast in-cycle retries**: active monitors (`http`, `tcp`, `ping`, `dns`) re-check failed probes on a fast `5s` cadence (`min(5s, interval_sec)`) while `1 <= consecutiveDown <= retries`. With `retries=0`, the first failure transitions and alerts immediately; with `retries=2`, an outage confirms and alerts within ~10s instead of waiting multiple full check intervals.
  - **Admin channel alerts**: sent on monitor transitions (unless suppressed by active maintenance with `auto_suppress_alerts`) to linked or default channels (`webhook`, `discord`, `slack`, `telegram`, `email`, `ntfy`) using `[DOWN] <name> is DOWN`, `[DEGRADED] <name> is DEGRADED`, and `[UP] <name> is back UP` with monitor target, previous status, and probe error details.
  - **Public status page subscriber alerts**: when `allow_subscriptions=true`, verified email and HTTPS webhook subscribers on a public status page receive `component_status_change` notifications only for monitors attached to that page when status changes to `degraded`, `major_outage`, or recovers to `operational`. Payloads use the status page component `display_name` (or monitor name) and omit internal monitor targets and raw probe errors.
- **Backups & S3 Remote Backups**: full-history Backup v2 (`version: 2`, `.json.gz` or plain `.json`) exports `settings`, `component_groups`, `monitors`, `heartbeats`, `daily_rollups`, `status_pages`, `status_page_monitors`, `notification_channels`, `monitor_notifications`, `incidents`, `maintenances`, and `subscribers`, while excluding `users`, `sessions`, and `api_keys` (existing user accounts and active sessions remain intact on restore). Store exports securely because they contain `push_token` values, notification channel secrets, and `s3_secret_access_key`. Backup imports accept up to `256 MiB` raw upload and `512 MiB` decoded JSON. Scheduled S3 backups (`s3_enabled=true`, `s3_schedule`: `hourly|daily|weekly`) upload gzipped backups via `AWS4-HMAC-SHA256`, enforce a 10-minute attempt cooldown, and prune oldest objects beyond `s3_retention_count`.

---

## 5. HTTP API Reference

All JSON API errors use the format:

```json
{
  "error": "human-readable message"
}
```

Authenticated endpoints accept either:
- Session cookie (`Cookie: exa_session=...`)
- Bearer API key (`Authorization: Bearer exa_...`)

### Cross-origin (CORS) access

To fetch status data from browser JavaScript on another site (for example a portfolio page), set `CORS_ALLOWED_ORIGINS`. It applies only to these public, read-only endpoints:

- `GET /api/v1/health`
- `GET /api/v1/status`, `/api/v1/status/{slug}`, `/api/v1/status/{slug}/incidents`
- `GET /api/v1/status/feed.rss|feed.atom`, `/api/v1/status/{slug}/feed.rss|feed.atom`
- `GET /api/v1/badge/{slug}/...`
- `GET /api/v1/stream` (Server-Sent Events)

With an allowlist, Exa echoes the matching `Origin` in `Access-Control-Allow-Origin` and sends `Vary: Origin`; other origins get no CORS header and the browser blocks the read. With `*`, every origin is allowed. `Access-Control-Allow-Credentials` is never sent, so cross-origin requests can't use a session cookie: private status pages stay hidden, and admin, login and write endpoints are never readable cross-origin.

```js
const res = await fetch("https://status.example.com/api/v1/status/default");
const { overall_status, overall_label } = await res.json();
```

Badges loaded with `<img>` and requests made from your own server don't need CORS at all.

### 5.1 Health, Push, Stream, Metrics, Badges & Feeds

| Method | Path | Auth | Description |
|---|---|---|---|
| `GET` | `/api/v1/health` | Public | Returns `{"status":"ok","version":"...","uptime_sec":123}` |
| `GET`, `POST` | `/api/v1/push/{token}` | Token in path | Records a heartbeat for a `push` monitor. Query params or POST JSON fields: `status` (`up`, `degraded`, `down`; default `up`), `latency_ms` or `ping` (int >= 0), `msg` or `message` (string). Returns `{"ok":true,"monitor_id":"...","current_status":"..."}` |
| `GET` | `/api/v1/stream` | Optional | Server-Sent Events stream (`heartbeat`, `status_change`, `incident_update`, `maintenance_update`). Unauthenticated callers pass `?slug=<page_slug>` (defaults to the default public page) and receive only sanitized events for monitors/incidents belonging to that public page; authenticated callers receive full events |
| `GET` | `/metrics` | Bearer `metrics_token` | Prometheus text exposition (`exa_uptime_seconds`, `exa_monitor_up`, `exa_monitor_latency_ms`, `exa_monitor_tls_days_left`). Returns `401` if `metrics_token` is unset or mismatched |
| `GET` | `/api/v1/badge/{slug}/status`, `/api/v1/badge/{slug}/status.svg` | Public if on a public page, else Auth | Shield SVG badge for monitor `current_status` |
| `GET` | `/api/v1/badge/{slug}/uptime`, `/api/v1/badge/{slug}/uptime.svg` | Public if on a public page, else Auth | Shield SVG badge for 90-day uptime percentage |
| `GET` | `/api/v1/status/feed.rss`, `/api/v1/status/{slug}/feed.rss` | Public if page is public, else Auth | RSS 2.0 incident feed |
| `GET` | `/api/v1/status/feed.atom`, `/api/v1/status/{slug}/feed.atom` | Public if page is public, else Auth | Atom 1.0 incident feed |

### 5.2 Public Status & Subscriptions

| Method | Path | Auth | Description |
|---|---|---|---|
| `GET` | `/api/v1/status` | Public (if default page is public) | Full payload for the default status page (`page`, `overall_status`, `overall_label`, `groups` with 90-day `days`, `ungrouped_monitors`, `active_incidents`, `active_maintenances`, `upcoming_maintenances`, `past_incidents`, `other_pages`, `subscriptions_enabled`) |
| `GET` | `/api/v1/status/{slug}` | Public if `is_public=true` | Same payload for the specified status page slug (or `default`) |
| `GET` | `/api/v1/status/{slug}/incidents` | Public if `is_public=true` | Paginated incident list. Query params: `page` (default `1`), `limit` (`1..100`, default `20`). Returns `{incidents, total, page, limit}` |
| `POST` | `/api/v1/status/{slug}/subscribe` | Public (if `allow_subscriptions=true`) | Body: `{"type":"email"|"webhook","endpoint":"..."}`. Returns `403` when public subscriptions are disabled, `201` on success |
| `GET` | `/api/v1/unsubscribe/{token}` | Public token | Deactivates a subscriber matching `{token}` |

### 5.3 Setup & Authentication

| Method | Path | Auth | Description |
|---|---|---|---|
| `GET` | `/api/v1/setup/status` | Public | Returns `{"setup_completed":true|false}` |
| `POST` | `/api/v1/setup` | Public (once) | Creates initial `admin` user + default status page and sets `exa_session` cookie. Body: `{"username","email","password","site_title"}` (`password` >= 10 chars). Returns `409` if already completed |
| `POST` | `/api/v1/auth/login` | Public | Body: `{"username","password"}`; `username` also accepts the account email (case-insensitive, rejected if several accounts share it). Sets `exa_session` cookie and returns `{"user":...}` |
| `POST` | `/api/v1/auth/logout` | Public | Revokes current session token and clears `exa_session` cookie |
| `GET` | `/api/v1/auth/me` | Viewer+ | Returns current user or API key principal |
| `PUT` | `/api/v1/auth/password` | Session user (Viewer+) | Body: `{"current_password","new_password"}` (`new_password` >= 10 chars). Revokes old sessions and issues a new cookie |

### 5.4 Overview, Monitors & Component Groups

| Method | Path | Role | Description |
|---|---|---|---|
| `GET` | `/api/v1/overview` | Viewer+ | Admin dashboard snapshot (`total_monitors`, `operational_monitors`, `degraded_monitors`, `down_monitors`, `paused_monitors`, `maintenance_monitors`, `uptime_30d`, `downtime_30d_sec`, `median_response_24h_ms`, `median_response_prev_24h_ms`, `open_incidents_count`, `availability_24h_pct`, `availability_24h`, `response_series_24h`, `active_alerts`, `monitors`, `activity`, `tls_certificates`) |
| `GET` | `/api/v1/monitors` | Viewer+ | Lists all monitors (`push_token` omitted for `viewer`) |
| `POST` | `/api/v1/monitors` | Admin | Creates a monitor and starts scheduling if `active` is true |
| `GET` | `/api/v1/monitors/{id}` | Viewer+ | Monitor detail with `heartbeats`, `daily_rollups`, `recent_checks_60`, `uptime_24h`/`30d`/`90d`, `avg_latency_24h`, `status_since`, `incidents`. Query param: `range=1h|24h|7d|30d` (default `24h`) |
| `PUT` | `/api/v1/monitors/{id}` | Admin | Updates monitor configuration and channel/status-page links |
| `DELETE` | `/api/v1/monitors/{id}` | Admin | Deletes monitor and stops scheduler loop |
| `POST` | `/api/v1/monitors/{id}/pause` | Admin | Sets `active=false` and pauses checks |
| `POST` | `/api/v1/monitors/{id}/resume` | Admin | Sets `active=true` and resumes checks |
| `POST` | `/api/v1/monitors/{id}/test` | Admin | Runs a synchronous probe immediately and returns `ProbeResult` without waiting for the next tick |
| `GET` | `/api/v1/groups` | Viewer+ | Lists component groups |
| `POST` | `/api/v1/groups` | Admin | Creates a component group (`name`, `description`, `sort_order`, `collapsed_default`) |
| `PUT` | `/api/v1/groups/{id}` | Admin | Updates a component group |
| `DELETE` | `/api/v1/groups/{id}` | Admin | Deletes a component group |

#### Monitor Upsert Payload & `config` Schemas

`POST /api/v1/monitors` and `PUT /api/v1/monitors/{id}` accept:
- `name` (string), `slug` (string), `type` (`http` | `tcp` | `ping` | `dns` | `push`), `target` (string)
- `group_id` (`string|null`), `interval_sec` (int), `timeout_sec` (int), `retries` (int), `degraded_ms` (int), `active` (bool), `sort_order` (int)
- `config` (JSON object) or `config_json` (JSON string)
- `notification_channel_ids` (`string[]`), `attach_default_page` (`bool`), `status_page_ids` (`string[]`)

Type-specific `config` fields:
- **`http`**: `method` (default `GET`), `expected_status` (default `200-299`), `keyword`, `keyword_invert` (bool), `json_path`, `json_expected`, `headers` (`map[string]string`), `body` (string), `follow_redirects` (bool, default `true`), `ignore_tls` (bool), `tls_expiry_warn_days` (int, default `14`)
- **`tcp`**: `send_data` (string), `expect_data` (string)
- **`ping`**: `packet_count` (int, default `2`)
- **`dns`**: `record_type` (`A`, `AAAA`, `CNAME`, `MX`, `TXT`, `NS`; default `A`), `resolver` (`host:port`), `expected_value` (string)
- **`push`**: `grace_sec` (int, default `60`)

### 5.5 Incidents, Maintenances & Status Pages

| Method | Path | Role | Description |
|---|---|---|---|
| `GET` | `/api/v1/incidents` | Viewer+ | Lists up to 200 incidents; optional `?status_page_id=<id>` |
| `POST` | `/api/v1/incidents` | Admin | Body: `{"status_page_id","title","impact":"none|minor|major|critical","status":"investigating|identified|monitoring|resolved","message","monitor_ids":[]}` |
| `POST` | `/api/v1/incidents/{id}/updates` | Admin | Appends timeline update: `{"status","message"}` |
| `DELETE` | `/api/v1/incidents/{id}` | Admin | Deletes incident |
| `GET` | `/api/v1/maintenances` | Viewer+ | Lists maintenances; optional `?status_page_id=<id>` |
| `POST` | `/api/v1/maintenances` | Admin | Body: `{"status_page_id","title","description","scheduled_start","scheduled_end","auto_suppress_alerts":true,"monitor_ids":[]}` |
| `PUT` | `/api/v1/maintenances/{id}` | Admin | Updates maintenance window |
| `DELETE` | `/api/v1/maintenances/{id}` | Admin | Deletes maintenance window |
| `GET` | `/api/v1/status-pages` | Viewer+ | Lists configured status pages |
| `POST` | `/api/v1/status-pages` | Admin | Body: `{"slug","title","description","custom_css","is_default":false,"is_public":true,"show_latency":true}` |
| `PUT` | `/api/v1/status-pages/{id}` | Admin | Updates status page metadata |
| `DELETE` | `/api/v1/status-pages/{id}` | Admin | Deletes non-default status page (`400` if `is_default=true`) |
| `PUT` | `/api/v1/status-pages/{id}/monitors` | Admin | Replaces attached monitors (`{"monitors":[{"monitor_id","group_id","display_name","sort_order"}]}`) |

### 5.6 Notifications & Subscribers (Admin Only)

| Method | Path | Role | Description |
|---|---|---|---|
| `GET` | `/api/v1/notifications` | Admin | Lists notification channels (secret fields masked as `"********"`) |
| `POST` | `/api/v1/notifications` | Admin | Body: `{"name","type","config":{...},"is_default":false,"enabled":true}` |
| `PUT` | `/api/v1/notifications/{id}` | Admin | Updates channel; sending `"********"` or omitting a secret preserves the existing stored secret |
| `DELETE` | `/api/v1/notifications/{id}` | Admin | Deletes notification channel |
| `POST` | `/api/v1/notifications/{id}/test` | Admin | Dispatches a test alert using the stored channel config |
| `GET` | `/api/v1/subscribers` | Admin | Lists subscribers; optional `?status_page_id=<id>` |
| `DELETE` | `/api/v1/subscribers/{id}` | Admin | Removes a subscriber |

Notification `config` schemas by `type`:
- **`webhook`**: `{"url":"https://...","secret":"hmac-key","headers":{"X-Custom":"val"}}` (`secret` and sensitive header values are masked)
- **`discord`**: `{"webhook_url":"https://discord.com/api/webhooks/...","username":"Exa"}`
- **`slack`**: `{"webhook_url":"https://hooks.slack.com/services/...","channel":"#alerts"}`
- **`telegram`**: `{"bot_token":"123456:ABC...","chat_id":"-100..."}` (`bot_token` is masked)
- **`email`**: `{"smtp_host":"smtp.example.com","smtp_port":587,"username":"...","password":"...","from":"alerts@example.com","to":["ops@example.com"],"use_tls":true}` (`password` is masked)
- **`ntfy`**: `{"server_url":"https://ntfy.sh","topic":"exa-alerts","token":"tk_...","priority":"high"}` (`token` is masked)

### 5.7 API Keys, Users, Settings & Backups (Admin Only)

| Method | Path | Role | Description |
|---|---|---|---|
| `GET` | `/api/v1/api-keys` | Admin | Lists API key metadata (hashes never returned) |
| `POST` | `/api/v1/api-keys` | Admin | Body: `{"name","role":"admin|viewer"}`. Returns created metadata plus raw `token` once |
| `DELETE` | `/api/v1/api-keys/{id}` | Admin | Revokes API key |
| `GET` | `/api/v1/users` | Admin | Lists users |
| `POST` | `/api/v1/users` | Admin | Body: `{"username","email","password","role":"admin|viewer"}` (`password` >= 10 chars) |
| `DELETE` | `/api/v1/users/{id}` | Admin | Deletes user (cannot delete self) |
| `GET` | `/api/v1/settings` | Admin | Returns key-value settings map (`s3_secret_access_key` masked as `"********"`) |
| `PUT` | `/api/v1/settings` | Admin | Body: `{"key":"value",...}` (ignores `setup_completed` and server-managed `s3_last_*` keys; sending `""` or `"********"` for `s3_secret_access_key` preserves existing secret; validates `s3_schedule` and `s3_retention_count`) |
| `GET` | `/api/v1/backup/export` | Admin | Downloads full-history Backup v2 as `exa-backup.json` (plain JSON) or `exa-backup-YYYYMMDD-HHMMSSZ.json.gz` (`?format=gzip` or `?format=gz`) |
| `POST` | `/api/v1/backup/import` | Admin | Restores plain `.json` or `.json.gz` backup (`256 MiB` max raw / `512 MiB` max decoded; v0/v1/v2), reloads active monitors, and returns `{"ok":true,"monitors":N,"heartbeats":N,"daily_rollups":N}` |
| `POST` | `/api/v1/backup/s3/test` | Admin | Tests S3 connectivity (`ListObjectsV2`) using saved settings or optional override fields (`s3_endpoint`, `s3_region`, `s3_bucket`, `s3_prefix`, `s3_access_key_id`, `s3_secret_access_key`, `s3_force_path_style`; `"********"` or omitted keeps saved secret). Returns `{"ok":true}` |
| `POST` | `/api/v1/backup/s3/run` | Admin | Uploads an immediate gzipped Backup v2 archive to S3 and prunes oldest objects beyond `s3_retention_count`. Returns `{"key","size","uploaded_at","pruned","monitors","heartbeats","daily_rollups"}` |
| `GET` | `/api/v1/backup/s3/list` | Admin | Lists `.json.gz` and `.json` backup objects under `s3_prefix`, sorted newest first (`[{"key","size","last_modified"}]`) |
| `POST` | `/api/v1/backup/s3/restore` | Admin | Body: `{"key":"..."}`. Downloads and imports the specified S3 backup object, reloads active monitors, and returns `{"ok":true,"monitors":N,"heartbeats":N,"daily_rollups":N}` |
| `DELETE` | `/api/v1/backup/s3/object` | Admin | Deletes an S3 backup object specified by `?key=...` query param or JSON body `{"key":"..."}`. Returns `{"ok":true}` |

---

## 6. Common `curl` Examples

Create an HTTP monitor using an API key:

```sh
curl -fsS -X POST "https://status.example.com/api/v1/monitors" \
  -H "Authorization: Bearer exa_YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Public API",
    "slug": "public-api",
    "type": "http",
    "target": "https://api.example.com/health",
    "interval_sec": 60,
    "timeout_sec": 10,
    "retries": 2,
    "degraded_ms": 800,
    "attach_default_page": true,
    "config": {
      "method": "GET",
      "expected_status": "200-299",
      "tls_expiry_warn_days": 14
    }
  }'
```

Send a passive push heartbeat:

```sh
curl -fsS "https://status.example.com/api/v1/push/YOUR_PUSH_TOKEN?status=up&latency_ms=42&msg=backup_ok"
```

Scrape Prometheus metrics:

```sh
curl -fsS -H "Authorization: Bearer YOUR_METRICS_TOKEN" \
  "https://status.example.com/metrics"
```

Export a compressed full-history backup (or omit `?format=gzip` for plain JSON):

```sh
curl -fsS -H "Authorization: Bearer exa_YOUR_API_KEY" \
  -o exa-backup.json.gz \
  "https://status.example.com/api/v1/backup/export?format=gzip"
```

Trigger an immediate S3 remote backup:

```sh
curl -fsS -X POST -H "Authorization: Bearer exa_YOUR_API_KEY" \
  "https://status.example.com/api/v1/backup/s3/run"
```
