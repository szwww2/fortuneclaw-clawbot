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
```

## Kubernetes

`deploy/k8s/clawbot-service.yaml` is a template for the service named `clawbot-main`. The backend configs use `http://clawbot-main.default.svc.cluster.local` as the service URL.

Before applying it, provide a real image in `${CLAWBOT_IMAGE}` and a `clawbot-config` secret containing:

- `fortuneclaw_stream_url`
- `fortuneclaw_api_key` if the FortuneClaw gateway requires a test or service token

## Remaining Production Work

- Replace local file credentials with encrypted or secret-backed storage if required by security review.
- Decide whether ClawBot calls FortuneClaw through user access tokens, an internal service token, or a dedicated ClawBot auth flow.
- Add metrics and structured logs before production rollout.
