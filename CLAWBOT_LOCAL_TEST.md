# ClawBot Local Test

## What This PoC Can Validate

This PoC validates the website-visible login flow:

```text
FortuneClaw website /clawbot page
-> Next API proxy
-> local weclaw API
-> WeChat QR login
-> save weclaw credentials locally
```

It does not yet prove the full production flow:

```text
WeChat text message -> FortuneClaw /api/chat/stream -> WeChat reply
```

That final step still needs a real FortuneClaw test endpoint and token.

## Start weclaw QR API

From this directory:

```bash
go run . start -f
```

Expected successful startup before QR login:

```text
No WeChat accounts found; start the ClawBot web login page or run `weclaw login`.
[api] listening on 127.0.0.1:18011
Starting message bridge for 0 account(s)...
No account monitors started. API login endpoints remain available until shutdown.
```

There should be no default `opencode` or `copilot` agent startup attempt before a WeChat account exists.

## Start FortuneClaw Frontend

From `../fortuneclaw-fe-main/fortuneclaw-fe-main`:

```bash
pnpm install
pnpm dev
```

Then open:

```text
http://localhost:3000/zh-Hans/clawbot
```

Click `Get WeChat QR`, scan with WeChat, then click `I scanned it, confirm login`.

## Current Limitation

After web QR login saves a new weclaw credential, restart weclaw once so it loads the new account and starts message monitoring:

```bash
go run . start -f
```

A production version should start the monitor dynamically after web login.

## FortuneClaw Agent Config

For the full chat loop, copy `fortuneclaw-config.example.json` to the weclaw config path and replace endpoint/token with test values from the backend owner.

On Windows Go, the config path is usually:

```text
C:\Users\hp\.weclaw\config.json
```
