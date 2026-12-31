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
| `network_error` | Egress cannot reach upstream, or the platform cannot reach the instance's host | Platform auto-alerts and recovers; do not refresh the instance, which would erase its sign-in; traffic fails over if backup instances exist |
| `suspended_overdue` | The instance's seat ended and was not renewed within the grace period, or the number of self-hosted instances is above the allowance | Renew with `agentslot instances renew ins_...`, or delete excess bridges |

## Control Plane Errors (`https://app.agentslot.ai/api/*`)

| Status | Code | Meaning & fix |
|---|---|---|
| `401` | `unauthenticated` | Missing, expired, or revoked `aslp_` token. Run `agentslot auth login` or set `AGENTSLOT_TOKEN` |
| `403` | `session_required` | Endpoint requires an interactive browser cookie session (e.g., approving CLI device login) |
| `402` | `no_seat` | No unused one-month seat of the tier, or fewer than the months to renew. Buy seats with `agentslot billing checkout` |
| `409` | `insufficient_stock` | No city can take a new instance of this tier right now, so seats are not sold. Try again later |
| `503` | `egress_provisioning` | The instance's fixed outbound IP is being bought and checked (usually under a minute). Send the same `instances create` again in about 10 seconds; nothing was created and no seat was used |
| `503` | `no_capacity` | The city is out of stock for a new instance, or no outbound IP there is free for the requested `--class`. Choose a city whose `class_stock.<class>.<tier>` in `agentslot regions list --json` is above 0, or try again later; no seat was used |
| `409` | `account_class_mismatch` | The instance's account class does not take this credential (a Claude/Gemini instance takes no ChatGPT/Copilot account or API key, and so on). Change it with `agentslot instances change-class ins_... --class <class> --yes`, which erases the credential, or create an instance of the right `--class` |
| `409` | `ip_change_required` | The class needs another outbound IP, because the instance's own is not free for it. Confirm with the user that the IP may change, then add `--allow-ip-change` |
| `409` | `account_class_fixed` / `account_class_busy` / `same_account_class` | Self-hosted and VM2API instances have no class to change; the instance is starting, moving or already changing; or it already has the class |
| `429` | `ip_change_limited` | An instance can move to another outbound IP once every 24 hours. Classes that keep the IP are not affected |
| `400` | `invalid_account_class` | `--class` must be `claude_gemini`, `codex_copilot` or `api_key` |
| `503` | `vendor_ip_unavailable` | A subscription sign-in, import or change of class needs an outbound IP free for the class (an IP carries one Claude/Gemini instance and one ChatGPT/Copilot instance at most, each held from creation, and takes no other Claude/Gemini instance once a Claude account was used there), and the city has none right now. Try again later |
| `409` | `region_not_sellable` | The city is closed for new instances. Choose another city |
| `409` | `not_deletable` | Cloud instances stay with their seat. Use `agentslot instances refresh ins_... --yes` to start over |
| `409` | `not_refreshable` | The instance is still starting, is being removed, or is a self-hosted instance |
| `429` | `rebuild_limited` | An instance can be refreshed or rebuilt once every 24 hours |
| `503` | `host_unreachable` | The platform cannot reach the instance's host right now, so a refresh was refused: it would not help and would erase the sign-in. Nothing was changed; try again later, the instance works again by itself once the host is reached |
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
