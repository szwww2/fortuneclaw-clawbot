# ClawBot Service Deployment

This PoC can run as a server-side ClawBot/weclaw service behind FortuneClaw `user-service`.

## Runtime Contract

- HTTP listen address: `WECLAW_API_ADDR`, default `0.0.0.0:18011` in containers.
- Health endpoint: `GET /health`.
- Readiness endpoint: `GET /readyz`.
- QR login endpoints consumed by FortuneClaw backend:
  - `POST /api/login/qrcode`
  - `POST /api/login/confirm`
- After `POST /api/login/confirm` succeeds, the service saves credentials, initializes the configured default agent, and starts a message monitor for that bot account. Restarting the service is no longer required.
- When QR confirm is called through the authenticated FortuneClaw backend, the backend persists `fortune_user_id <-> ilink_bot_id` in `clawbot_connections`.
- For stable chat after the web page is closed, configure `FORTUNECLAW_INTERNAL_STREAM_URL` and `FORTUNECLAW_SERVICE_TOKEN`. The service then calls the backend internal ClawBot stream endpoint with `ilink_bot_id`; the backend resolves the bound FortuneClaw user and forwards to chat-service with trusted server-side user context.
- The old browser-token binding remains useful for local PoC fallback only. Production should use the internal service credential path.

## Local Docker Compose

From this repository root:

```bash
docker compose -f deploy/docker-compose.clawbot.yml up --build
```

Point `fortune-server` user config at the service:

```yaml
user:
  clawbot:
    base_url: "http://127.0.0.1:18011"
    timeout: "10s"
    service_token: "change-me"
```

Point ClawBot at the internal backend stream endpoint:

```bash
FORTUNECLAW_INTERNAL_STREAM_URL=http://127.0.0.1:8081/api/clawbot/internal/chat/stream
FORTUNECLAW_SERVICE_TOKEN=change-me
```

## Kubernetes

`deploy/k8s/clawbot-service.yaml` is a template for the service named `clawbot-main`. The backend configs use `http://clawbot-main.default.svc.cluster.local` as the service URL.

Before applying it, provide a real image in `${CLAWBOT_IMAGE}` and a `clawbot-config` secret containing:

- `fortuneclaw_stream_url`
- `fortuneclaw_internal_stream_url`
- `fortuneclaw_service_token`

## Remaining Production Work

- Replace local file credentials with encrypted or secret-backed storage if required by security review.
- Persist `ilink_bot_id + wechat_user_id -> topic_id` so chat context survives ClawBot restarts.
- Add metrics and structured logs before production rollout.
