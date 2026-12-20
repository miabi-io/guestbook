# Miabi Guestbook — example app

[![Running on Miabi](https://miabi.io/badges/running-on-miabi-dark.svg)](https://miabi.io?ref=badge)

A tiny, self-contained web app used as a **reference for deploying to
[Miabi](https://github.com/miabi-io/miabi)**. It is a classic guestbook:
visitors leave a name and a message, and the wall shows every signature.

It deliberately exercises everything a real Miabi deployment touches, in
miniature:

- **[Okapi](https://github.com/jkaninda/okapi) (Go)** REST API, driven by
  **`okapicli`** — a `server` subcommand with graceful-shutdown lifecycle hooks
  (the same CLI layout Miabi uses)
- **SPA served by `app.WebFS`** — the embedded UI is mounted straight from an
  `embed.FS`; Okapi serves real assets and falls back to `index.html` for
  client-side routes (home + an **All signatures** page), while registered API
  routes keep precedence
- **Live updates over SSE** — new/removed signatures stream to every open tab,
  with a real-time **connected-clients** ("N online") indicator
- **Emoji reactions** — visitors cheer a signature with ❤️ 🎉 👍 😄 (no
  account; the visitor identity keeps counts honest) and the tally streams
  live to every tab. Each reaction counts against a whitelist, so the
  endpoint can't be used to spam arbitrary emoji
- **Visitor identity cookie** (new in v3) — every browser gets a `gb_visitor`
  cookie whose UUID the backend checks **against the database** on each API
  request: unknown ids (first visit, pruned identity, or a wiped database) are
  discarded and regenerated. The identity remembers the name you signed with,
  drives the reaction de-dupe, and feeds a live **“N visiting”** counter
  (distinct from connected SSE clients)
- **Light & dark themes** — the wall follows the OS preference, visitors can
  toggle it, and a moderator can **force a theme for everyone** from the admin
  console (pushed live over SSE)
- **Per-replica request counter** — `/healthz`, `/api/info` and the admin
  replica table report how many requests *this* replica has answered since
  boot. Under load-balancing the counts diverge; a rolling update resets them
  one container at a time, which makes the rollout visible from the outside
- **Version badge + live server-time card** — the serving build's version is
  shown in the UI and `/api/info`, and a **live clock** (streamed over SSE with
  the server's `version` + `host`) makes a **canary rollout** obvious: the card
  is new in v2, and its time/host reveal exactly which build/replica served you
- **[GORM](https://gorm.io) with PostgreSQL _or_ SQLite** — `uint` PKs and soft
  deletes, the same conventions Miabi uses. Attach a Miabi managed Postgres, or
  fall back to a zero-config SQLite file (pure-Go driver, no CGO).
- **Structured logging** via [`jkaninda/logger`](https://github.com/jkaninda/logger)
- **Env-based config** — auto-detects the driver; reads `DATABASE_URL` / `DB_*`
- **`AutoMigrate` on startup** with retry (tolerates the DB coming up a beat later)
- **First-run seeder** — populates the wall when the table is empty (`SEED=false` to skip)
- **`/healthz` readiness probe** that returns `503` until the database is reachable
- **Scales horizontally** — attach a Redis and live updates + presence fan out
  across every replica via pub/sub; without it, the in-process broker makes the
  classic "works on one replica" bug easy to demonstrate
- **Admin console** at `/admin`, guarded by a single `ADMIN_TOKEN` secret:
  overview (stats, replicas with per-replica request counters, runtime),
  moderation (pin / hide / delete, signer IP, reaction tallies, CSV export),
  wall settings (pause signing, announcement banner, forced wall theme) — all
  pushed live
- **Chaos lab** (`DEBUG_ENDPOINTS=true`): crash, fail health checks, burn CPU,
  hold memory, burst logs, inject latency/5xx, a **rolling-update wave** that
  bounces replicas one at a time while the replica table shows each one reset,
  plus an in-browser traffic probe that shows load-balancing and canary splits
- **Scheduled-job friendly CLI** — `guestbook cleanup` (purge/expire/prune
  visitors) and `guestbook migrate` for Miabi cron jobs, plus
  **`guestbook reset`** to wipe the wall (entries, reactions, identities;
  `--reseed`, `--hard`) as a one-off job

**Presenting it?** [`DEMO.md`](DEMO.md) is a step-by-step training runbook.
- **Single static binary** — the whole UI is embedded with `go:embed`, so the
  image is one Alpine layer plus the binary, with **no Node build step**

## Why this UI approach

For an example that should deploy in seconds, the frontend is a **single
embedded `index.html`** — modern CSS (glassmorphism cards, gradient mesh, dark
theme) plus a little vanilla JS calling the JSON API. No CDN, no bundler, no
`node_modules`. It looks polished, loads instantly, works offline/air-gapped,
and keeps the container tiny.



## API

| Method   | Path                 | Description                        |
|----------|----------------------|------------------------------------|
| `GET`    | `/healthz`           | Liveness/readiness (checks the DB), reports `version`, `release`, `host`, `redis`, `requests` |
| `GET`    | `/api/info`          | App name, serving `version`, `host`, online count, active `visitors`, `broker` mode, `replicas` (with per-replica request counts and Miabi placement), `requests`, reaction whitelist, `placement` and `miabi` (the [variables Miabi sets](#variables-miabi-sets)) |
| `GET`    | `/api/time`          | Current server time + `version` + `host`, and on Miabi `release`, `node`, `slot` (v2 — canary probe) |
| `GET`    | `/api/settings`      | Public wall settings: `signing_paused`, `banner`, `theme`, `photos` |
| `GET`    | `/api/me`            | The caller's visitor identity: id, remembered name, signature count, first seen |
| `GET`    | `/api/entries`       | Visible entries (pinned first) with reaction tallies + total; paginated via `?limit=&offset=` |
| `POST`   | `/api/entries`       | Create `{ "name", "message" }` as JSON, or as `multipart/form-data` with an optional `photo` file (JPEG, PNG, GIF or WebP, up to `MAX_UPLOAD_MB`). Broadcast live; `503` while paused, `403` for a photo while the admin has photos turned off |
| `GET`    | `/uploads/{name}`    | An entry's photo; `404` when the file is gone (a lost or restored volume) |
| `POST`   | `/api/entries/{id}/reactions?emoji=` | Add this browser's reaction (`heart`·`tada`·`thumbsup`·`smile`); idempotent, broadcasts the new tally |
| `DELETE` | `/api/entries/{id}/reactions?emoji=` | Remove this browser's reaction |
| `GET`    | `/api/stream`        | **SSE** stream: `welcome`, `created`, `updated`, `deleted`, `reaction`, `settings`, `presence`, `tick` events |
| `GET`    | `/` · `/all` · `/admin` | The web UI (home · all signatures · admin console) |

### Admin API

Authenticated with the session cookie from `POST /api/admin/login {"token"}`
or an `Authorization: Bearer <ADMIN_TOKEN>` header. Disabled (`404`) when
`ADMIN_TOKEN` is unset.

| Method   | Path                          | Description |
|----------|-------------------------------|-------------|
| `GET`    | `/api/admin/overview`         | Stats (14-day histogram, reaction + visitor totals), replicas (with per-replica request counts), runtime of the answering replica |
| `GET`    | `/api/admin/visitors`         | Recent visitor identities (name remembered, signature count, last seen; `?limit=`) |
| `GET`    | `/api/admin/entries`          | All entries with reaction tallies; `?status=visible\|hidden\|pinned&q=&limit=&offset=` |
| `PATCH`  | `/api/admin/entries/{id}`     | `{ "pinned"?: bool, "hidden"?: bool }` |
| `DELETE` | `/api/admin/entries/{id}`     | Soft-delete an entry |
| `GET`·`PUT` | `/api/admin/settings`      | `{ "signing_paused": bool, "banner": string, "theme": "system\|light\|dark" }` |
| `GET`    | `/api/admin/export.csv`       | Every entry as CSV |

### Debug API (chaos)

Requires admin auth **and** `DEBUG_ENDPOINTS=true`. Each call affects only the
replica that receives it and echoes its `host`.

| Method | Path | Effect |
|--------|------|--------|
| `POST` | `/api/debug/crash` | Exit with status 1 |
| `POST` | `/api/debug/health` | `{ "healthy": false }` makes `/healthz` return 503 |
| `GET`  | `/api/debug/slow?ms=2000` | Sleep before answering (max 30 s) |
| `GET`  | `/api/debug/error?status=500` | Answer with a 4xx/5xx |
| `POST` | `/api/debug/cpu?seconds=30` | Saturate all cores (max 120 s) |
| `POST` | `/api/debug/memory?mb=256&seconds=30` | Hold resident memory (max 2048 MiB) |
| `POST` | `/api/debug/logs?count=20&level=error` | Write a burst of log lines |

### Live updates (SSE)

`/api/stream` is a Server-Sent Events endpoint. On connect the client gets a
`welcome` event (serving version + host + online count); thereafter the server
pushes `created` / `updated` / `deleted` events as the wall changes, `reaction`
events as tallies move, `settings` events when a moderator pauses signing,
changes the banner or forces a theme, `presence` events when the
connected-client count changes, and a `tick` event once a second carrying the
live server time (with `version` + `host`). The UI uses these to update the
wall in real time, show a live **“N online”** indicator, stream emoji-reaction
tallies, and drive the **server-time card** — all without polling.

With `REDIS_URL` set, `created`/`updated`/`deleted`/`reaction`/`settings`
events go through a Redis pub/sub channel so every replica delivers them, and
each replica advertises its client count **and request count** under a
short-TTL key so presence is cluster-wide. `tick` events stay per-replica on
purpose: the clock shows who served you.

### Visitor identity

Every API request passes through middleware that resolves the caller's
**visitor identity**: if the `gb_visitor` cookie is missing, malformed, or its
id is **not found in the `visitors` table**, the backend mints a new UUID,
persists it and rewrites the cookie. Known ids are kept and stamped
(`last_seen`). The identity:

- remembers the **name** you signed with (pre-filled next time, used for
  unsigned posts),
- keys **reaction** de-duplication (replacing the old standalone reaction
  cookie),
- feeds the **“N visiting”** counter on the wall, in `/api/info`, the admin
  overview and the `tick`/`presence` SSE events (identities seen in the last
  5 minutes — read from the database, so it is cluster-wide with no Redis).

Because validity lives in the database, a `guestbook reset` (or pruning by the
`cleanup` job) invalidates every outstanding cookie: browsers silently get a
fresh identity on their next request.

## Configuration

| Variable       | Default          | Purpose                                   |
|----------------|------------------|-------------------------------------------|
| `PORT`         | `MIABI_PORT`, else `8080` | HTTP listen port                 |
| `APP_NAME`     | `Miabi Guestbook`| Display name in the UI / health payload   |
| `APP_VERSION`  | build version    | Overrides the version shown in the UI / `/api/info`. Defaults to the value baked at build time (`-ldflags "-X main.version=…"`, or the `VERSION` build-arg); an image built without one (`dev`) shows `MIABI_VERSION` instead. |
| `SEED`         | `true`           | Seed sample entries on first run (empty table only) |
| `DB_DRIVER`    | _(auto)_         | `postgres` or `sqlite`. Unset → auto: Postgres when configured, else SQLite. |
| `DB_PATH`      | `data/guestbook.db` (`/data/guestbook.db` in the image) | SQLite file path (or `:memory:`). Its parent dir is created on startup. The container stores it on the `/data` volume. |
| `DATABASE_URL` | —                | Full Postgres DSN (URL or key=value). Preferred — set for you when you attach a Miabi **managed database**. Takes precedence over `DB_*`. |
| `DB_HOST`      | `localhost`      | Database host (used when `DATABASE_URL` is empty) |
| `DB_PORT`      | `5432`           | Database port                             |
| `DB_USER`      | `postgres`       | Database user                             |
| `DB_PASSWORD`  | `postgres`       | Database password                         |
| `DB_NAME`      | `guestbook`      | Database name                             |
| `DB_SSL_MODE`  | `disable`        | Postgres `sslmode`                        |
| `REDIS_URL`    | —                | Redis URL (`redis://:pass@host:6379`). Enables cross-replica live updates. Falls back to `REDIS_DATABASE_URL`, which is what Miabi injects when you attach a managed Redis with the `REDIS` prefix. |
| `ADMIN_TOKEN`  | —                | Enables `/admin`. Store it as a **secret**. |
| `TRUSTED_PROXIES` | —             | Comma-separated CIDRs whose `X-Forwarded-For` is trusted when recording a signer's IP (e.g. `10.0.0.0/8`). Unset: the header is taken as-is — fine behind the Miabi gateway, spoofable if the app is exposed directly. |
| `DEBUG_ENDPOINTS` | `false`       | `true` enables the `/api/debug/*` chaos endpoints (still admin-only). |
| `METRICS_ENABLED` | `true`        | `false` turns off the Prometheus metrics server. |
| `METRICS_PORT` | `9090`           | Port of the metrics server, separate from `PORT` so `/metrics` is never public by accident. |
| `AUTO_MIGRATE` | `true`           | `false` leaves the schema to `guestbook migrate`, e.g. a Miabi pre-release Job. |
| `MIGRATION_FAIL` | `false`        | `true` makes every migration fail, to show a pre-release Job stopping a deploy. |
| `UPLOADS_DIR`  | `data/uploads` (`/data/uploads` in the image) | Where entry photos are stored. In the image it is under `/data`, so a volume at `/data` keeps them. |
| `MAX_UPLOAD_MB` | `5`             | Largest photo accepted. Whether photos are allowed at all is a switch in the admin console's **Settings**, on by default. |
| `BLOCKED_WORDS` | `spam,scam,casino` | Worker only: whole words, case-insensitive, that get a new entry hidden. |
| `GUESTBOOK_URL` | —               | Worker only: the wall's URL, for the review links in its logs. |

> **On Miabi:** attach a managed database to the app and Miabi injects these
> variables automatically — `DATABASE_URL` for the full DSN, plus the discrete
> `DB_*` parts. You don't set them by hand.

### Variables Miabi sets

Since Miabi 1.10.32 every deploy also sets a group of `MIABI_*` variables
([reference](https://miabi.io/docs/applications/environment-variables#variables-miabi-sets)).
The guestbook reads them once at startup and uses them without any configuration:

| Variable | What the guestbook does with it |
|----------|---------------------------------|
| `MIABI_PORT` | Listens on it when `PORT` is unset, so changing the app's primary port in Miabi just works. |
| `MIABI_VERSION` | Shown as the version when the image was built without one, e.g. by a pipeline with a version policy. |
| `MIABI_MEMORY_LIMIT_MB` | Sets Go's soft memory limit (`GOMEMLIMIT`) to 90% of it, so the garbage collector works harder before the container hits its limit. An explicit `GOMEMLIMIT` wins. |
| `MIABI_RELEASE`, `MIABI_NODE` (or `MIABI_NODE_ID`), `MIABI_REPLICA` | Shown on the live clock card and in the admin replica table, so a rolling update or canary shows which release, node and replica slot answered. `release` is also a label on `guestbook_build_info`. |
| `MIABI_APP_NAME`, `MIABI_WORKSPACE_NAME`, `MIABI_STACK`, `MIABI_COMMIT`, `MIABI_BRANCH`, `MIABI_LOCATION`, `MIABI_CPU_LIMIT`, `MIABI_PUBLIC_URL`, `MIABI_INTERNAL_URL`, … | Listed in the admin **This replica** panel. |

`/api/info` returns them under `miabi` (plus a `placement` summary), and `/healthz` and
`/api/time` carry the release. Only a fixed list of names is read, never every
`MIABI_*` variable, because you may name your own secrets with that prefix. Outside
Miabi none of this appears.

## Metrics

A second HTTP server on `METRICS_PORT` (default `9090`) serves Prometheus metrics at `/metrics`.
It is on by default; set `METRICS_ENABLED=false` to turn it off. It runs on its own port, so it
stays private unless you expose that port: on Miabi, declare `9090` as a port without external
access and scrape it from inside the workspace network.

| Metric | Type | |
|---|---|---|
| `guestbook_http_requests_total{method,route,status}` | counter | Requests answered, by route pattern (`/api/entries/{id}`), never the raw path |
| `guestbook_http_request_duration_seconds{method,route}` | histogram | Response time; the long-lived SSE stream is left out |
| `guestbook_http_requests_in_flight` | gauge | Requests in progress, open SSE streams included |
| `guestbook_entries_created_total`, `guestbook_entries_deleted_total` | counter | Signatures written, and deleted by a moderator, through this replica |
| `guestbook_reactions_total{emoji,action}` | counter | Reactions added or removed through this replica |
| `guestbook_entries` | gauge | Signatures visible on the wall |
| `guestbook_sse_clients` | gauge | Browsers on this replica's live stream |
| `guestbook_visitors_active` | gauge | Browsers seen in the last few minutes, all replicas |
| `guestbook_database_up`, `guestbook_healthy` | gauge | Database ping, and whether the chaos lab forced `/healthz` to fail |
| `guestbook_build_info{version,host,db,broker}` | gauge | Always 1: which build and replica is answering, handy under a canary |

The Go runtime and process metrics (`go_*`, `process_*`) come with it. Every replica serves its
own numbers, so sum across replicas in your queries. Locally, `docker compose --profile
monitoring up` adds a Prometheus at http://localhost:9091 that scrapes the app. On Miabi,
[`deploy/prometheus.yaml`](deploy/prometheus.yaml) deploys one next to the app; see act 9 of
[`DEMO.md`](DEMO.md).

## Run locally

With Docker Compose (Postgres, Redis, the app and the moderation worker):

```bash
docker compose up --build
# open http://localhost:8080
```

Or run the binary directly. With nothing configured it uses a zero-config
SQLite file, so this just works:

```bash
go run .                 # runs the default "server" command
go run . server -p 9000  # okapicli flags: choose the port
go run . --help          # list commands and flags
go run . migrate         # apply migrations and exit
go run . healthcheck     # probe a running server's /healthz, as the image's HEALTHCHECK does
go run . cleanup --purge-after 168h --max-age 720h --prune-visitors 720h --dry-run
go run . reset --dry-run # preview a full wipe; add --reseed to refill the wall
```

To point it at your own Postgres, set `DATABASE_URL` (or the `DB_*` vars) first:

```bash
cp .env.example .env            # edit DATABASE_URL
export $(grep -v '^#' .env | xargs)
go run .
```

## Commands

The binary has one command per job. `server` is the default.

| Command | What it does |
|---|---|
| `server` | The web app. |
| `migrate` | Applies migrations and exits: a pre-release Job. `MIGRATION_FAIL=true` makes it fail. |
| `cleanup` | Purges deleted entries, old visitors and unused photos: a CronJob. |
| `reset` | Wipes the wall, photos included: a one-off Job. |
| `worker` | The moderation worker: hides new entries that contain a `BLOCKED_WORDS` word. Needs `REDIS_URL`. |
| `stats` | Prints the counters, and the release, node, database and Redis status. |
| `entries` | Lists the latest entries: `-n 20`, `-s hidden`, `-q text`. |
| `hide` / `unhide` | Takes entries off the wall or puts them back: `guestbook hide 42 43`. With Redis, open walls update at once. |
| `healthcheck` | The image's health check: probes `/healthz`, or the worker's heartbeat file in a worker. |

`stats`, `entries`, `hide` and `unhide` are made for a shell in the running container, such as the
Miabi console's **Shell**: `guestbook stats`.

## Build the image

```bash
docker build --build-arg VERSION=1.0.0 -t miabi-guestbook:1.0.0 .
docker run -p 8080:8080 -p 9090:9090 -e DATABASE_URL=postgres://... miabi/guestbook:1.0.0
```

The version can also be overridden at runtime with `-e APP_VERSION=…`.

The image runs as root by default, so the Miabi console's **Shell** works in it. It also has a
non-root `guestbook` user (uid `10001`) that can write `/data`; to run as that user:

```bash
docker run --user guestbook -p 8080:8080 miabi/guestbook:1.0.0
```

## Canary deployment demo

The version badge makes this app a ready-made **canary** example. Build two
otherwise-identical images and let Miabi split traffic between them — the badge
(and `/api/info`) tells you which build served each request:

```bash
docker build --build-arg VERSION=1.0.0 -t miabi-guestbook:1.0.0 .
docker build --build-arg VERSION=2.0.0 -t miabi/guestbook:2.0.0 .
```

1. Deploy `1.0.0` as the app; attach a **shared** managed Postgres.
2. Roll out `2.0.0` as a **canary** with a small weight (e.g. 10%).
3. Refresh the page a few times: ~1 in 10 loads shows the `v2.0.0` badge (a
   different colour) **and the new live server-time card**, the rest `v1.0.0`
   without it. Because both versions share the same database, signatures created
   on either build appear on both — and stream live to every open tab via SSE.
4. Watch routing from the shell — each request may hit a different build/replica:
   ```bash
   watch -n1 'curl -s https://your-domain/api/time'
   # {"time":"…","version":"2.0.0","host":"…"}  ← version/host flips under canary
   ```
5. Shift the weight up and promote `2.0.0` when you're happy.

> **v3 → v4** works the same way with the published images: 4.0 has solid, rounder cards instead
> of v3's frosted glass, and a *New in 4.0* line under the title, so a canary page load shows its
> major version.

> The server-time card is the **v2 change**: v1 (built before this feature) has
> no clock, so its presence — and the version/host it shows — is an at-a-glance
> signal of which build a viewer landed on.

> No build args? Set `APP_VERSION=1.0.0` / `APP_VERSION=2.0.0` in each app's
> environment instead — same effect.

## Deploy on Miabi

[`deploy/guestbook.yaml`](deploy/guestbook.yaml) declares the whole setup: a managed Postgres, a
managed Redis, a generated `ADMIN_TOKEN`, the app with its public port and private metrics port,
a `guestbook-data` volume at `/data`, the `guestbook-moderator` worker, a `guestbook-migrate` job that runs
before each release, and an hourly `cleanup` job. The app and the worker are members of the
`guestbook` **Stack**, which gives both of them `DATABASE_URL` and `REDIS_URL`; the jobs inherit them
too.

```bash
miabi apply -f deploy/guestbook.yaml --dry-run   # read the plan
miabi apply -f deploy/guestbook.yaml
```

Read the admin token from the workspace's **Secrets** (`guestbook-admin-token`). Add
[`deploy/prometheus.yaml`](deploy/prometheus.yaml) to scrape the metrics. Or set it up by hand:

1. **Create a database** — provision a PostgreSQL database in your workspace.
2. **Create an application** — deploy this repo (Git build) or the image above.
3. **Attach the database** — Miabi injects the connection as `DATABASE_URL`.
4. **Set the health check** to `GET /healthz` and the port to `8080`. Running it as a replicated
   service in a Swarm cluster? Use the image's own check (`healthcheck: { type: image }`), which runs
   `/app/guestbook healthcheck`.
   Add `9090` as a second port, without external access, to scrape `/metrics`.
5. **Connect a domain** — Miabi issues automatic SSL and routes traffic.
6. **Optional:** add `ADMIN_TOKEN` as a secret, scale replicas, and attach a
   managed Redis with the `REDIS` prefix. See [`DEMO.md`](DEMO.md).

To run it as the non-root `guestbook` user, set `security.runAsUser: "10001"` in the manifest
(already there, commented out, in [`deploy/guestbook.yaml`](deploy/guestbook.yaml)). Use the
numeric uid: a workspace under the restricted security profile refuses a user name.

**Migrations before each release** (Miabi 1.10.32+). `guestbook-migrate` is a `kind: Job` with
`runPolicy: beforeRelease`: every deploy runs `guestbook migrate` in the new image before the new
release starts. If it fails, the deploy fails and the running release keeps serving, instead of new
code starting against a schema it can't use. The deployment's **Pre-release** runs show its output.
By hand, set the app's **Settings → Pre-release command** to `migrate`, with a timeout.

The server also migrates on boot, so local runs and Compose need no extra step; with the job in
place, that boot-time migration finds nothing left to do.

**Photos** live in `/data/uploads`, on the `guestbook-data` volume, which would also hold the SQLite
file on a setup without Postgres. A volume is one node's disk, so keep
one replica, or put the volume on a shared storage class before you scale out.

**The moderation worker** is the same image with `command: ["worker"]`, and no ports. It hears about new
entries over Redis and hides those with a `BLOCKED_WORDS` word. Its `GUESTBOOK_URL` is
`{{ .applications.guestbook.public_url }}`, which Miabi resolves to the app's URL, so its logs link to the
admin console. Its health check reads a heartbeat file, since it has no HTTP port.

**Push to deploy.** [`.miabi/pipeline.yaml`](.miabi/pipeline.yaml) tests, builds and deploys every push to
`main`, versioned on the `4.x.x` series (`v4.0.1`, `v4.0.2`, ...). Create the app from this repository
and Miabi offers to adopt the file. The build needs no version argument: an image built without one
shows `MIABI_VERSION`.

## Upgrading to 4.0

- **The image is Alpine and runs as root**, so the Miabi console's **Shell** works in it. To stay
  non-root, set `security.runAsUser: "10001"`. A `/data` volume written by 3.x belongs to the old
  distroless user (uid 65532): Miabi chowns attached volumes to `runAsUser` on deploy, and with plain
  Docker run `chown -R 10001:10001` on it once.
- **`PORT` is no longer set in the image**, so Miabi's `MIABI_PORT` applies. The default is still `8080`.
- **New columns** (`photo` on entries) are added by the migration, on boot or by the pre-release Job.
