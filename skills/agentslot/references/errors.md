# Error & Troubleshooting Reference

Always inspect the live embedded error catalog via `agentslot errors --json` and capture `AgentSlot-Request-Id` from failing gateway responses.

## Gateway Errors (`https://api.agentslot.dev`)

| Status | Error type | Cause | Resolution |
|---|---|---|---|
| `400` | `invalid_request` | Path is not a gateway endpoint or HTTP method does not match | Verify base URL: `/v1/messages` uses root `https://api.agentslot.dev`; OpenAI SDKs use `https://api.agentslot.dev/v1` |
| `401` | `invalid_token` | Access point token (`asl_...`) missing, malformed, or revoked | Check `AGENTSLOT_API_KEY`; ensure you did not pass an `aslp_` management token to the gateway; run `agentslot access-points list --json` |
| `413` | `request_too_large` | Request body exceeds 32 MB | Trim large attachments or conversation context |
| `503` | `no_available_instance` | Account has no running instance matching the route/model, or router is unreachable | Run `agentslot instances list --json` and `agentslot route-groups list --json`; fix `awaiting_credentials`, `credentials_outdated`, or `suspended_overdue` instances |

## Instance Display States

| `display_state` | Meaning | Action |
|---|---|---|
| `initializing` | Container sandbox and static outbound IP are provisioning (~30s) | Run `agentslot instances wait ins_...` |
| `awaiting_credentials` | Slot ready for an API key or `agentslot-bridge` tunnel | Run `agentslot instances set-key` or start `agentslot-bridge` |
| `ready` | Healthy and serving traffic | None |
| `cooling_down` | Upstream returned 429 or exhausted balance (`retry_after` set) | Traffic automatically fails over to other route-group members; top up provider if balance exhausted |
| `credentials_outdated` | Upstream rejected stored API key | Replace key with `agentslot instances set-key ins_...` |
| `network_error` | Egress cannot reach upstream | Platform auto-alerts and recovers; traffic fails over if backup instances exist |
| `suspended_overdue` | Subscription overdue past grace period or bridge count above allowance | Inspect `agentslot billing get --json` or delete excess bridges |

## Control Plane Errors (`https://app.agentslot.ai/api/*`)

| Status | Code | Meaning & fix |
|---|---|---|
| `401` | `unauthenticated` | Missing, expired, or revoked `aslp_` token. Run `agentslot auth login` or set `AGENTSLOT_TOKEN` |
| `403` | `session_required` | Endpoint requires an interactive browser cookie session (e.g., approving CLI device login) |
| `409` | `no_seat` / `insufficient_stock` | No available seat quota or city stock. Check `agentslot regions list --json` and `agentslot billing get --json` |
| `409` | `not_ready` | Instance container is still starting; run `agentslot instances wait ins_...` |
| `422` | `credential_rejected` / `rate_limited` / `upstream_unreachable` | Upstream provider rejected the key or probe during `set-key`; check provider ID, key scope, and base URL |
