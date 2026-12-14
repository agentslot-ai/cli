# Error & Troubleshooting Reference

Always inspect the live embedded error catalog via `agentslot errors --json` and capture `AgentSlot-Request-Id` from failing gateway responses.

## Gateway Errors (`https://api.agentslot.dev`)

| Status | Error type | Cause | Resolution |
|---|---|---|---|
| `400` | `invalid_request` | Path is not a gateway endpoint or HTTP method does not match | Verify base URL: `/v1/messages` uses root `https://api.agentslot.dev`; OpenAI SDKs use `https://api.agentslot.dev/v1` |
| `401` | `invalid_token` | Access point token (`asl_...`) missing, malformed, or revoked | Check `AGENTSLOT_API_KEY`; ensure you did not pass an `aslp_` management token to the gateway; run `agentslot access-points list --json` |
| `403` | `account_sign_in_expired` | The subscription account of the instance the request was routed to lost its sign-in; the response carries `X-Should-Retry: false` and names the instance | Sign the account in again on the instance page in the console; the instance shows `credentials_outdated` until then |
| `413` | `request_too_large` | Request body exceeds 32 MB | Trim large attachments or conversation context |
| `503` | `no_available_instance` | Account has no running instance matching the route/model, or router is unreachable | Run `agentslot instances list --json` and `agentslot route-groups list --json`; fix `awaiting_credentials`, `credentials_outdated`, or `suspended_overdue` instances |

## Instance Display States

| `display_state` | Meaning | Action |
|---|---|---|
| `initializing` | Container sandbox and static outbound IP are provisioning (~30s) | Run `agentslot instances wait ins_...` |
| `awaiting_credentials` | Slot ready for an API key, a subscription account or an `agentslot-bridge` tunnel | Run `agentslot instances set-key`, import a subscription account's sign-in file with `agentslot instances import-account`, or start `agentslot-bridge` |
| `ready` | Healthy and serving traffic | None |
| `cooling_down` | Upstream returned 429 or exhausted balance (`retry_after` set) | Traffic automatically fails over to other route-group members; top up provider if balance exhausted |
| `credentials_outdated` | Upstream rejected the stored API key, or a subscription account's sign-in expired | Replace the key with `agentslot instances set-key ins_...`, or sign the account in again on the instance page |
| `network_error` | Egress cannot reach upstream | Platform auto-alerts and recovers; traffic fails over if backup instances exist |
| `suspended_overdue` | The instance's seat ended and was not renewed within the grace period, or the number of self-hosted instances is above the allowance | Renew with `agentslot instances renew ins_...`, or delete excess bridges |

## Control Plane Errors (`https://app.agentslot.ai/api/*`)

| Status | Code | Meaning & fix |
|---|---|---|
| `401` | `unauthenticated` | Missing, expired, or revoked `aslp_` token. Run `agentslot auth login` or set `AGENTSLOT_TOKEN` |
| `403` | `session_required` | Endpoint requires an interactive browser cookie session (e.g., approving CLI device login) |
| `402` | `no_seat` | No unused one-month seat of the tier, or fewer than the months to renew. Buy seats with `agentslot billing checkout` |
| `409` | `insufficient_stock` | No city can take a new instance of this tier right now, so seats are not sold. Try again later |
| `503` | `egress_provisioning` | The instance's fixed outbound IP is being bought and checked (usually under a minute). Send the same `instances create` again in about 10 seconds; nothing was created and no seat was used |
| `503` | `no_capacity` | The city is out of stock for a new instance. Choose another city from `agentslot regions list --json` or try again later; no seat was used |
| `503` | `vendor_ip_unavailable` | A subscription sign-in or import needs an outbound IP without another account of the same vendor (an IP carries one Claude, one OpenAI, one Google, one GitHub and one Cursor account at most), and the city has none right now. Try again later |
| `409` | `region_not_sellable` | The city is closed for new instances. Choose another city |
| `409` | `not_deletable` | Cloud instances stay with their seat. Use `agentslot instances refresh ins_... --yes` to start over |
| `409` | `not_refreshable` | The instance is still starting, is being removed, or is a self-hosted instance |
| `429` | `rebuild_limited` | An instance can be refreshed or rebuilt once every 24 hours |
| `409` | `no_seat_to_renew` / `seat_ended` | The instance holds no seat, or its seat has ended for good. Create a new instance instead |
| `400` | `invalid_network` | The network or token is not accepted. `agentslot billing get --json` lists the accepted ones |
| `503` | `checkout_unavailable` | The payment method is not available right now. Try the other one |
| `429` | `too_many_checkouts` | Too many seat checkouts left unpaid within 24 hours. Pay an open checkout or try again later |
| `404` | `redemption_not_found` | No redemption code matches. Check the code with the user |
| `410` | `redemption_expired` | The redemption code has expired or has been withdrawn |
| `409` | `redemption_used_up` / `redemption_already_redeemed` | The code has been redeemed as many times as allowed, or the workspace already redeemed a code of the same offer |
| `429` | `redemption_rate_limited` | Ten codes could not be redeemed within the last hour. Try again later |
| `409` | `not_ready` | Instance container is still starting; run `agentslot instances wait ins_...` |
| `422` | `credential_rejected` / `rate_limited` / `upstream_unreachable` | Upstream provider rejected the key or probe during `set-key`; check provider ID, key scope, and base URL |
