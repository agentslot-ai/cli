# AgentSlot Gateway API Reference

Base URL: `https://api.agentslot.dev`

## Authentication

Pass your Access Point token (`asl_...`) in either header (if both are sent, they must match):

- `Authorization: Bearer asl_your_access_point_token`
- `x-api-key: asl_your_access_point_token`

Revoking an access point takes effect immediately across all gateway nodes.

## Inference Endpoints

| Method | Path | Protocol | Notes |
|---|---|---|---|
| `POST` | `/v1/messages` | Anthropic Messages | Streaming & non-streaming; passes `anthropic-version` and `anthropic-beta` through |
| `POST` | `/v1/messages/count_tokens` | Anthropic Token Counting | Forwarded when upstream supports it |
| `POST` | `/v1/responses` | OpenAI Responses | Streaming & non-streaming |
| `POST` | `/v1/chat/completions` | OpenAI Chat Completions | Streaming & non-streaming |
| `GET` | `/v1/models` | Model discovery | Returns Anthropic format if `anthropic-version` header is present, OpenAI format otherwise |
| `GET` | `/healthz` | Health check | Public liveness probe (`ok`) |

## Model Routing Syntax

| `model` field value | Routing behavior |
|---|---|
| `claude-sonnet-4-5` | Routes via the access point's default route group |
| `<route-group>/<model>` | Routes via a specific route group |
| `<instance-alias>/up/<model>` | Pins the request directly to a specific instance (uses alias when lowercase alphanumeric + hyphens, else instance ID with `_` replaced by `-`) |

Run `agentslot models --json` (or `GET /v1/models`) to see every model name currently available to the active access point. Each model is listed once, under its own name; instance-pinned names (`<instance-alias>/up/<model>`) are not listed but can still be requested.

## Route Groups, Session Stickiness & Failover

- **Strategies**:
  - `priority`: Uses the first healthy instance in order; returns new sessions to the highest-priority instance once recovered.
  - `weighted_affinity`: Distributes new sessions across healthy instances while keeping each session pinned.
- **Session stickiness**: Pass `AgentSlot-Session-Id: <conversation-id>` (coding agents such as Claude Code and OpenCode are also recognized automatically) so multi-turn conversations remain on one instance to preserve provider prompt cache.
- **Failover**: If the selected instance fails before streaming output starts (429 rate limit, invalid key, unreachable egress, temporary upstream error), the request automatically fails over to the next healthy member in the route group. Once output starts streaming, the request does not switch mid-stream.

## Limits & Tracing

- Maximum request body size: **32 MB**.
- Per-access-point and per-instance concurrency limits are enforced according to dashboard / CLI settings.
- Every response includes `AgentSlot-Request-Id` — capture this header when logging or debugging issues.
