<p align="center">
  <img src="web/public/logo.png" alt="Muse2API" width="180">
</p>

<h1 align="center">Muse2API</h1>

<p align="center">
  <b>Turn Muse chat, image and video into an OpenAI-compatible API</b><br>
  Self-hosted · multi-account rotation · pure protocol (Noise + protobuf) · with a working web console
</p>

<p align="center">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.24-00ADD8?style=flat-square&logo=go&logoColor=white">
  <img alt="React" src="https://img.shields.io/badge/React-19-61DAFB?style=flat-square&logo=react&logoColor=111">
  <img alt="API" src="https://img.shields.io/badge/API-OpenAI_Compatible-412991?style=flat-square">
  <img alt="Deploy" src="https://img.shields.io/badge/Deploy-Docker%20%7C%20Binary-2496ED?style=flat-square">
</p>

<p align="center">
  <b>English</b> · <a href="README.zh-CN.md">中文</a>
</p>

---

> [!IMPORTANT]
> Up front: this is a self-hosted tool for your **own Muse account**. It is not official Muse, and it is not a shop for accounts or quota.
>
> You need a Muse account that is already logged in, and you import its cookies from your own browser. The project does not provide accounts and does not touch login, captchas or upstream rate limits. Upstream risk control and account bans are your own risk to carry.

## 👋 What this thing is

One sentence: this is not the official Muse API, it is a small gateway you host yourself. Backend in Go, console in React. Generation goes over the **pure protocol**: it talks directly to Muse's Noise-encrypted WebSocket + protobuf gateway, no browser and no dependence on page structure. Externally it exposes a `/v1` surface, so any OpenAI client, script or little tool of yours only needs a new base URL.

## 🧩 What it can do right now

| Capability | Current state |
|---|---|
| 💬 **Chat** | `/v1/chat/completions`, `/v1/responses`, plain responses and token-by-token SSE. Responses supports text. |
| 🎨 **Images** | Text-to-image and reference-image editing; both the synchronous endpoint and async tasks work. Up to 4 ordered reference images (uploaded inline over the protocol). |
| 🎬 **Video** | One clip per generation, roughly 10 seconds at 720p; the task records the actual duration and resolution. Supports multi-image reference via `images`, where the first image is the main start frame. |
| 🔁 **Account pool** | Accounts are rotated; each one has its own VM connection and session; per-account concurrency is capped and the queue is bounded; after import the session is checked and quota refreshed automatically, then cookies are kept alive on a timer. |
| 🧷 **Idempotency** | Image and video tasks honour `Idempotency-Key`, so client retries do not submit twice upstream. |
| 🖥️ **Web console** | Accounts, tasks, media, an API playground, model capabilities, settings and logs — written in React + TypeScript. |
| 🔐 **Login and credentials** | Admin username/password for the console, separate from the API key. Account cookies are stored encrypted with AES-256-GCM. |
| 👁️ **API key protection** | Masked by default; revealing the full value asks for the admin password again, auto-hides after 30 seconds, can be copied, and both reveal and refusal are written to the audit log. |
| 🧩 **Browser extension** | Chrome / Edge MV3 extension that exports the cookie header as text, JSON, or batch-import lines. |
| 📁 **Media files** | Written to disk, served only with a Bearer token or an admin session by default. |
| 📦 **Deployment** | Docker Compose, source + systemd, plus backup and restore scripts. |

## 🖥️ What the console looks like

![Console preview: login, light overview and dark task center](docs/screenshots/ui-preview.gif)

## 🚀 Getting it running

Two paths, pick one. Either way, start with an account that is already logged in to Muse.

### Requirements first

- **Docker**: Linux, Docker Engine 24+, Docker Compose v2.
- **Source**: Go 1.24+, Node 24+, ideally `make`; without it, type the build commands by hand. Node is only needed to build the frontend.
- No Chromium/Chrome required: generation uses the upstream Noise WebSocket, and the Docker image no longer installs a browser.

### Put the code in /opt first

```bash
sudo mkdir -p /opt/muse2api
sudo chown "$USER":"$USER" /opt/muse2api
git clone <repo-url> /opt/muse2api
cd /opt/muse2api
```

Everything below assumes the project lives in `/opt/muse2api`.

### Option 1: Docker Compose

```bash
cp .env.example .env

# Open .env and fill in at least these three:
# MUSE2API_KEY              bearer key for the OpenAI endpoints
# MUSE2API_ADMIN_PASSWORD   console admin password, at least 8 chars
# MUSE2API_CREDENTIAL_KEY   base64 of 32 random bytes
openssl rand -base64 32

# Create ./data and hand the directory to container user 10001
sudo make init-data
# Without make:
# sudo sh deploy/init-data.sh

docker compose up -d --build
docker compose ps
```

By default only host `127.0.0.1:18610` is bound. That is deliberate — do not push the console to the public internet on day one.

```bash
curl http://127.0.0.1:18610/healthz
```

The console is at `http://127.0.0.1:18610/admin`, user `MUSE2API_ADMIN_USERNAME` (default `admin`), password the `MUSE2API_ADMIN_PASSWORD` you just set.

If the host user is not 10001, set `MUSE2API_UID` and `MUSE2API_GID` in `.env` to the real values and run `sudo make init-data` again. On SELinux machines, add `:Z` to the bind mount if you hit permission errors.

<details>
<summary><b>Don't want secrets showing up in docker inspect? Use files</b></summary>

The repo already ships `deploy/docker-compose.secrets.yml`:

```bash
mkdir -p deploy/secrets
openssl rand -hex 32 > deploy/secrets/muse2api_key
printf '%s' 'a-long-random-admin-password' > deploy/secrets/muse2api_admin_password
openssl rand -base64 32 > deploy/secrets/muse2api_credential_key
chmod 700 deploy/secrets
chmod 0444 deploy/secrets/*

docker compose -f docker-compose.yml -f deploy/docker-compose.secrets.yml up -d --build
```

The program reads `MUSE2API_KEY_FILE`, `MUSE2API_ADMIN_PASSWORD_FILE`, `MUSE2API_CREDENTIAL_KEY_FILE` and `MUSE2API_PROXY_FILE`; files win over plain environment variables. Once you use secrets, keep them on every later compose command:

```bash
export COMPOSE_FILE=docker-compose.yml:deploy/docker-compose.secrets.yml
```

</details>

### Option 2: run from source

If you do not want Docker, build in place under `/opt/muse2api`:

```bash
cd /opt/muse2api
cp .env.example .env
# edit .env: set the key, the admin password and the credential key
make build

mkdir -p data
chmod 700 data
MUSE2API_HOME=/opt/muse2api ./bin/muse2api
```

Without `make`, the equivalent is:

```bash
cd web && npm ci && npm run build
cd ..
CGO_ENABLED=0 go build -trimpath -o bin/muse2api ./cmd/muse2api
```

Once it runs fine in the foreground, hand it to systemd. Create a dedicated user first (skip if it exists), then give it the data directory and `.env`:

```bash
sudo useradd --system --home-dir /opt/muse2api --shell /usr/sbin/nologin muse
sudo chmod 755 /opt/muse2api
sudo chown -R muse:muse /opt/muse2api/data
sudo chown muse:muse /opt/muse2api/.env
sudo chmod 600 /opt/muse2api/.env
sudo install -m 644 deploy/muse2api.service /etc/systemd/system/muse2api.service
sudo systemctl daemon-reload
sudo systemctl enable --now muse2api
sudo systemctl status muse2api
```

Logs: `journalctl -u muse2api -f`.

When running from source do not run the Docker `sudo make init-data` — it chowns `data/` to UID 10001, while a source deploy wants the data directory owned by the user running the service.

`/opt/muse2api/.env` is read by default. If the service user lacks execute permission on the project directory, fix the directory permission. You do not have to create the `muse` user: point `User`/`Group` in `deploy/muse2api.service` at an existing user and make that user own `data/` and `.env`.

### Going public

For public deployments put HTTPS in front. An Nginx template sits in `deploy/nginx-tls.example.conf`; behind the proxy set:

```dotenv
MUSE2API_TRUST_PROXY=1
MUSE2API_PUBLIC_BASE=https://api.example.com
```

The proxy must replace `X-Forwarded-For`, not append whatever the client sent. The Nginx template already disables `proxy_buffering` — leave it off or SSE gets buffered into one lump. Multi-reference-image requests are large; `client_max_body_size` in the template is already `64m`, keep it in sync if you change it.

## 🔑 Where do accounts come from

Open the console's "Account pool", click "Add account", and paste the cookie header or JSON from a browser that is logged in to Muse. Two cookies are required:

- `hatch_sess`
- `hatch_vml`

`hatch_native_auth_device` is an optional device identifier — import it along if you have it, but the account works without it.

After saving, click "Test" to confirm the session is alive. Only import your own accounts; when a cookie expires, log in to upstream again in your browser and update it.

After a successful import the console tests the session and refreshes quota automatically, and the list polls its status; batch imports are processed one by one in a queue, so you do not have to click "Test" and "Refresh quota" by hand.

If you would rather not copy cookies by hand, use the bundled browser extension: turn on developer mode in Chrome/Edge extensions, load the `browser-extension/` directory, log in to muse.ai, then click the extension icon to copy the cookie header or JSON. You can also grab the latest ZIP from [GitHub Releases](https://github.com/vip0014/muse2api/releases), unzip and load it. Details in [browser-extension/README.md](browser-extension/README.md).

## 🔌 Calling the API

First check the service is alive:

```bash
curl http://127.0.0.1:18610/v1/models \
  -H "Authorization: Bearer $MUSE2API_KEY"
```

Base URL is `http://127.0.0.1:18610/v1`, the header carries `Authorization: Bearer $MUSE2API_KEY`, and model names are `muse-spark`, `muse-image`, `muse-video`.

### Chat

```bash
curl http://127.0.0.1:18610/v1/chat/completions \
  -H "Authorization: Bearer $MUSE2API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"muse-spark","messages":[{"role":"user","content":"hello"}],"stream":false}'
```

### Images

Create a task first:

```bash
curl http://127.0.0.1:18610/v1/images/tasks \
  -H "Authorization: Bearer $MUSE2API_KEY" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: my-image-1" \
  -d '{"prompt":"a lighthouse by the sea","response_format":"url"}'
```

Then poll `GET /v1/images/tasks/{id}`. To wait synchronously use `POST /v1/images/generations`; reference-image editing uses `POST /v1/images/edits`.

Multi-image reference takes an ordered `images` array of up to 4 entries; `images` cannot be mixed with `image` / `reference_image`:

```bash
curl http://127.0.0.1:18610/v1/images/generations \
  -H "Authorization: Bearer $MUSE2API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model":"muse-image",
    "prompt":"compose a poster from the subject in the first image and the palette of the second",
    "images":[
      {"url":"https://example.com/subject.png"},
      {"url":"https://example.com/style.png"}
    ],
    "response_format":"url"
  }'
```

The multipart request to `/v1/images/edits` may repeat the `image` field.

Image requests also accept two optional fields:

- `extra`: extra constraints appended to the end of the upstream prompt — handy for hard requirements like "no text in the image". The image endpoints have no `resolution` field; if you send one it is silently ignored.
- `timeout`: timeout in seconds for this generation; `0` or omitted uses `MUSE2API_IMAGE_TIMEOUT` (default 240), maximum 600. It applies to the sync endpoint, async tasks and the multipart `/v1/images/edits`.

`size` and `aspect_ratio` are only ratio hints written into the prompt; they do not guarantee an exact output size, and `size` in the response is the requested value.

### Video

`POST /v1/videos` creates a task, `GET /v1/videos/{id}` polls it. `/v1/videos/generations` is a compatibility path that behaves identically.

Multi-image reference video uses the same `images` array: the first image is the main start frame, the rest are subject, scene and style references. Only images are accepted as references:

```bash
curl http://127.0.0.1:18610/v1/videos \
  -H "Authorization: Bearer $MUSE2API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "prompt":"let the subject from the first image move through the scene and palette of the second",
    "images":[
      {"url":"https://example.com/start.png"},
      {"url":"https://example.com/style.png"}
    ],
    "duration":6,
    "size":"16:9"
  }'
```

Video is single-clip only. The website's default is roughly 10 seconds at 720p with sound; `duration` does not control upstream, it is kept as request metadata:

- omitted or 1–10: website default, about 10 seconds
- greater than 10: 400 straight away
- `aspect_ratio` / `resolution` only go into the prompt and are not guaranteed; for 16:9 or 9:16 write it clearly in the prompt

For longer video, generate segments in the canvas or your own client and stitch them yourself.

`result.duration_ms`, `result.width` and `result.height` on a task result are parsed from the MP4 metadata; if parsing fails those fields are omitted and the video file is unaffected.

Media URLs require auth by default too. A browser that is logged in to the console can preview directly; external clients download with a Bearer token. Anonymous access returns only when you explicitly set `MUSE2API_PUBLIC_MEDIA=1`.

### Endpoint list

- `GET /v1/models`
- `POST /v1/chat/completions`
- `POST /v1/responses`
- `POST /v1/images/generations`
- `POST /v1/images/edits`
- `POST /v1/images/tasks`
- `GET /v1/images/tasks/{id}`
- `POST /v1/videos` or `POST /v1/videos/generations`
- `GET /v1/videos/{id}` or `GET /v1/videos/generations/{id}`
- `GET /v1/media/{name}`

### Admin endpoints, in addition

- `POST /admin/tasks/{id}/retry`: explicitly retry a failed/cancelled task; `unknown` tasks need `{"force":true}` because they may already have been billed.
- `GET /admin/metrics`: accounts, scheduler, queue, task counters, goroutine/heap snapshot.
- `POST /admin/settings/restore`: verify a SQLite backup and stage it; it is restored atomically after a service restart.

## ⚙️ Configuration

Only three are required:

| Variable | Description |
|---|---|
| `MUSE2API_KEY` | Bearer key for `/v1/*`. Can also be rotated from the console after start; the rotated value is written encrypted to `data/muse2api.db` |
| `MUSE2API_ADMIN_PASSWORD` | Console admin password, at least 8 chars |
| `MUSE2API_CREDENTIAL_KEY` | base64 of 32 random bytes, used to encrypt account cookies. Lose it and old accounts can no longer be decrypted |

The API key in the console's system settings is masked by default. Clicking "Show" asks for the admin password again and only returns the full key after verification; reveal and refusal both go to the audit log, the dialog auto-hides after 30 seconds, and there is a copy button next to it.

Common optional settings:

| Variable | Default | Description |
|---|---|---|
| `MUSE2API_ADMIN_USERNAME` | `admin` | Console admin username |
| `MUSE2API_BIND` | `127.0.0.1` | Compose bind address |
| `MUSE2API_UID` / `MUSE2API_GID` | `10001` | Container user, must match the owner of `data/` |
| `MUSE2API_MAX_UPLOAD_BYTES` | `41943040` | Request body limit; a 24 MiB original image becomes larger as base64, so raise this and Nginx's `client_max_body_size` together |
| `MUSE2API_CHAT_CONCURRENCY` | `0` | Chat class limit; `0` inherits `MUSE2API_CONCURRENCY` |
| `MUSE2API_IMAGE_CONCURRENCY` | `0` | Image class limit; `0` inherits the global limit |
| `MUSE2API_VIDEO_CONCURRENCY` | `1` | Video class limit; video is slow, so by default it takes one slot to avoid starving chat |
| `MUSE2API_PROXY` | empty | Proxy URL for upstream HTTP/WS bootstrap, media downloads and quota requests; also available as `_FILE` |
| `MUSE2API_REF_IMAGE_LOCAL_FILES` | `0` | Set to `1` to allow reference images to read server-local file paths |
| `MUSE2API_REF_IMAGE_PRIVATE_FETCH` | `0` | Set to `1` to allow reference images to fetch private/localhost URLs; by default only public addresses are allowed, with per-hop redirect checks |
| `MUSE2API_KEEPALIVE_INTERVAL_HOURS` | `6` | Account keepalive interval in hours; `0` disables it. Only calls `/api/session`, does not wake a VM and does not generate content |
| `MUSE2API_KEEPALIVE_DISABLED_ACCOUNTS` | `0` | Set to `1` to skip disabled accounts during keepalive |
| `MUSE2API_LOG_LEVEL` | `info` | Log level |

Everything else — timeouts, concurrency, queue, directories — lives in `.env.example`. A common setup for 10 accounts is `MUSE2API_CONCURRENCY=8`, `MUSE2API_VIDEO_CONCURRENCY=1`, keeping long video in one slot so chat and images are not starved. Note that the placeholder values in `.env.example` are rejected by the program — do not start with them as-is.

### Protocol implementation

The generation path matches Muse's own web client:

```text
HTTP bootstrap: /api/session → VM wake → /api/hatch/token → /api/hatch/noise-notary-token
WebSocket:      wss://hatch.metaaivm.com/v1/noise?vm_id=...&auth_token=...&app_id=hatch-web
Crypto:         Noise_XX_25519_AESGCM_SHA256 (X25519 + HKDF + AES-GCM, 4+8 byte big-endian nonce)
Frames:         NoiseTransportFrame → ServiceFrame → ApplicationRequest/ApplicationResponse
App layer:      /api/nodes/register → /client/register-capabilities
                POST /chat/subscribe (incremental) → POST /chat/stream → GET /chat/history
                media downloaded from /media/raw or /fs/raw
Quota:          POST /settings (Next-Action: fetchSubscriptionAction, React Flight response)
```

Verified against a real account: text-to-image, reference-image editing, multi-image reference, reference-image video, text-to-video and mixed concurrency all complete, with media written to disk correctly; chat streams the upstream `chat.subscribe` increments as SSE token by token; video duration and resolution are parsed from the MP4 metadata.

Quota refresh is pure HTTP too: Muse's settings page returns a subscription snapshot (plan, weekly usage, extra quota) through the Next.js server action `fetchSubscriptionAction`. The console sends a single POST — no VM wake, no browser. The action id changes between deployments; when it goes stale the gateway rescans the scripts loaded by the settings page, relocates it and caches it again.

### Account connections and keepalive

- Each account has its own protocol client and WebSocket connection; accounts never share a VM. Chat on the same account is still serial, as upstream requires.
- A connection is bound to a credential fingerprint (`hatch_sess` + device id): re-importing cookies invalidates the old connection immediately and the next task rebuilds it; `hatch_vml` rotating during bootstrap does not trigger a reconnect.
- After importing or updating credentials the session is checked once asynchronously; the background also runs a keepalive round every 6 hours (configurable) that only calls `/api/session` — no VM wake, no generation cost. A successful check writes back the upstream `Set-Cookie` into encrypted storage.
- Accounts marked expired are not retried automatically; export fresh cookies. Deleting or disabling an account frees its connection.

### Reference image safety

By default reference images only accept these sources:

- `data:` URLs
- bare base64
- public `http(s)` URLs

Server-local file paths and private/localhost addresses are rejected by default. If you really need them, turn them on explicitly:

```dotenv
MUSE2API_REF_IMAGE_LOCAL_FILES=1
MUSE2API_REF_IMAGE_PRIVATE_FETCH=1
```

Only enable these two switches in a trusted single-user deployment. Private-network fetching in particular lets API callers reach your internal network through a reference image URL — do not turn it on where callers are untrusted.

Oversized references, wrong MIME, failed downloads or addresses rejected by policy all return 400 before the task is created.

Upstream `chat.stream` has a hard limit of roughly 64 KiB per inline attachment; beyond that the gateway drops the WebSocket (1006). The service scales and re-encodes oversized PNG/JPEG/GIF/WebP reference images before sending: opaque images become JPEG, images with alpha stay PNG, all squeezed to about 60 KiB. If it cannot fit the limit, or the image is too large to decode, the request returns 400 before the task is created instead of waiting for upstream to disconnect.

## 🕳️ Pitfalls, said up front

- `gpt-4o` and `claude-sonnet-4` map to `muse-spark`, `dall-e-3` maps to `muse-image`, `sora` maps to `muse-video`. These are compatibility aliases only and do not imply the capability of the official models.
- Upstream gives one account exactly one VM and sessions are globally serial. `max_concurrency` is kept for compatibility; in practice each account runs one upstream turn at a time, and local concurrency only happens across different accounts.
- Video is single-clip, about 10 seconds at 720p; `duration` does not control upstream; aspect ratio only goes through the prompt; stitch longer video yourself.
- Reference images default to data URLs, base64 and public http(s) URLs; local files and private addresses are rejected unless the two switches above are set. Oversized, wrong-MIME or failed reference images return 400 before the task is created.
- The only required account cookies are `hatch_sess` and `hatch_vml`; `hatch_native_auth_device` is optional.
- On restart, `queued` tasks keep going; `running` tasks that already hold an account are marked `unknown` (they may have been submitted upstream and will not be replayed, so you are not billed twice); `running` tasks without an account go back to `queued` and continue. Admin sessions live in memory, so you log in again after a restart.
- Console backup is an online SQLite snapshot; restore verifies the backup, stages it as `muse2api.db.restore`, and swaps it in atomically after a service restart, so a running old process cannot overwrite the restore.
- Storage is `data/muse2api.db` (SQLite/WAL); on first start legacy `accounts.secure.json`, `accounts.json`, `tasks.json`, `events.json`, `api_key.secure` are migrated into the database, and the old files are kept (sanitized), not deleted.
- Account expiry only trusts the real `Set-Cookie` `Expires/Max-Age`; the old `CreatedAt + 48h` estimate no longer kicks accounts out of the scheduler pool — the estimate is display only.
- Treat the encrypted account blobs in `data/`, the database and generated media as sensitive data.

## 🧯 Troubleshooting, check these first

**Logged in to the console but see no accounts, or a test returns 401?**

The cookie expired. Log in to Muse in your browser again and update the account.

**The API returns 503 saying the capability is unavailable?**

Look at the `/api/session`, `/api/hatch/token` and Noise handshake errors in the log. Common causes: expired cookie (401), stale `hatch_vml` (403 — re-import the account), VM wake timeout.

**SSE is not realtime behind Nginx?**

Confirm `proxy_buffering off`, and keep the backend's `X-Accel-Buffering: no` header.

**Reference image endpoint returns 400 straight away?**

Check whether the error is "not an image", "over the limit" or "address rejected". Local files and private URLs are off by default; check the `MUSE2API_REF_IMAGE_*` switches if you need them. For multi-image requests also make sure `MUSE2API_MAX_UPLOAD_BYTES` in `.env` is big enough.

**Container reports `permission denied`?**

`data/` must be owned by the container user. Run `sudo make init-data`, or set `MUSE2API_UID/GID`.

**Tasks become `unknown` after a restart?**

The service does not know whether upstream finished, so it will not retry automatically. Verify by task id manually so you do not pay twice.

## 💾 Backup, restore and upgrade

### Backup

Docker:

```bash
make backup
```

Source + systemd:

```bash
sudo env MUSE2API_SYSTEMD_UNIT=muse2api make backup
```

The script stops the service briefly and archives `data/`. Archives go to `backups/` under the project by default.

### Restore

Docker:

```bash
docker compose stop muse2api
mv data "data.before-restore-$(date -u +%Y%m%dT%H%M%SZ)"
tar -xzf backups/muse2api-data-YYYYMMDDTHHMMSSZ.tar.gz -C .
sudo chown -R 10001:10001 data   # use your real MUSE2API_UID/GID if you changed them
docker compose up -d
```

Source + systemd:

```bash
sudo systemctl stop muse2api
cd /opt/muse2api
sudo mv data "data.before-restore-$(date -u +%Y%m%dT%H%M%SZ)"
sudo tar -xzf backups/muse2api-data-YYYYMMDDTHHMMSSZ.tar.gz -C .
sudo chown -R muse:muse data
sudo systemctl start muse2api
```

Do not overwrite the existing `data` in place. The archive contains encrypted account data and media — store it as a sensitive file.

### Upgrade

Docker:

```bash
make backup
docker compose build --pull
docker compose up -d
```

Source + systemd:

```bash
sudo env MUSE2API_SYSTEMD_UNIT=muse2api make backup
git pull
make build
sudo systemctl restart muse2api
```

## 🛠️ Local development

Needs Go 1.24+ and Node 24+; no Chromium/Chrome.

```bash
make test
make build
cp .env.example .env
go run ./cmd/muse2api
```

Frontend on its own:

```bash
cd web && npm run dev -- --port 7100
```

Vite proxies to `127.0.0.1:18610`.

## 🧭 Directory layout

```text
cmd/muse2api/             program entrypoint
internal/server/          HTTP server, admin API, task orchestration
internal/muse/capabilities/  upstream capability declarations
internal/muse/protocol/   driver interfaces, prompt templates
internal/muse/protocol/hatch/  pure protocol driver: Noise XX, protobuf frames, chat and media download
internal/refimage/        reference image parsing, size/MIME checks, SSRF protection
internal/storage/         AES-GCM account store, SQLite/WAL task/event/media repositories
internal/scheduler/       in-memory account index, class limits and lease scheduling
web/                     React + TypeScript admin console
browser-extension/       Chrome / Edge MV3 cookie export extension
deploy/                  Docker secrets, systemd, Nginx templates
docs/screenshots/        README screenshots
```

## 🛡️ Security and compliance

- Only import your own accounts. Do not mass-register, resell quota, or use it to evade upstream limits.
- Back up the admin password, the API key and `MUSE2API_CREDENTIAL_KEY` separately. Lose the credential key and old account cookies cannot be recovered.
- Use HTTPS in production. The service starts no browser and has no CDP port to expose.
- `data/` holds encrypted account data, the SQLite database and media — do not commit it, do not put it in a public backup.
- The local-file and private-network switches for reference images are off by default; only enable them when callers are trusted.

## 🧪 Fork-specific additions (this fork)

This fork (`gfazhqi/muse2api`, used for running a pool of farmed accounts) adds a few knobs, all **opt-in** so the default behaviour stays identical to upstream:

| Variable | Default | What it does |
|---|---|---|
| `MUSE2API_MEDIA_RETENTION_HOURS` | `0` (off) | Delete media files older than this many hours; `0` disables |
| `MUSE2API_MEDIA_DIR_MAX_BYTES` | `0` (off) | Byte budget for `data/media`; files are pruned oldest-first until it fits; `0` disables |
| `MUSE2API_TASK_RETENTION_HOURS` | `0` (off) | Prune finished tasks (`succeeded`/`failed`/`cancelled`) older than this; live rows are kept; `0` disables |
| `MUSE2API_JANITOR_INTERVAL_MINUTES` | `30` | How often the janitor pass runs (only when at least one retention/budget is set) |
| `MUSE2API_REQUIRE_VM_COOKIE` | `true` | Set to `0` to accept accounts that only have `hatch_sess` (no `hatch_vml` yet). Useful for freshly registered accounts where `hatch_vml` only appears once upstream assigns a VM |

Notes on the janitor:

- It only ever deletes files whose extension is `.png`, `.jpg`, `.jpeg`, `.webp` or `.mp4`; anything else in `data/media` (notes, `.gitkeep`, operator files) is left alone.
- If the media index cannot be read the pass fails closed and skips, so a broken index never turns into a mass delete.
- Orphan sweep has a 24h grace period and a 2 minute startup delay.
- Order of a pass: age retention wins over byte budget; orphans next; then byte budget; then rows whose file vanished; then old tasks.

Import behaviour added on top:

- `POST /admin/accounts` accepts `"skip_existing": true`, which skips accounts already in the pool by cookie identity (`hatch_sess` + `hatch_vml` when both are required). With it the call is idempotent: repeated imports of the same JSONL add nothing, and a call where every entry was skipped returns HTTP 200 with `{"count":0,"skipped":[...],"warning":"..."}`. Without the field the endpoint keeps upstream's behaviour (always adds, always 201).
- `scripts/import_farm.py` reads a farm JSONL, logs in to the admin API with credentials from `.env`, and posts each usable jar with `skip_existing: true`. Flags: `--jsonl` (default `/home/ubuntu/work/muse-farm/accounts.jsonl`), `--base` (default `http://127.0.0.1:18610`), `--dry-run`, `--label-prefix`.
- On start the store recomputes the `essential_ok` column for every account (`Store.RefreshEssentials`), so flipping `MUSE2API_REQUIRE_VM_COOKIE` takes effect on the next restart without re-importing credentials.

## License

[MIT](LICENSE)
