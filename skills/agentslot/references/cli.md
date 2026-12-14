# AgentSlot CLI Reference (`agentslot`)

Use `--json` on every command when invoking `agentslot` from an AI agent or script.

## Global Flags & Environment Variables

| Flag | Env var | Default | Purpose |
|---|---|---|---|
| `--json` | — | `false` | Emit structured JSON on stdout and structured JSON errors on stderr |
| `--api <url>` | `AGENTSLOT_API` | `https://app.agentslot.ai` | Control plane origin |
| `--gateway <url>` | `AGENTSLOT_GATEWAY_URL` | `https://api.agentslot.dev` | Unified inference gateway URL |
| `--token <aslp_...>` | `AGENTSLOT_TOKEN` | Saved `~/.config/agentslot/credentials.json` | Control-plane Personal API Token |
| `--api-key <asl_...>` | `AGENTSLOT_API_KEY` | — | Gateway Access Point token |
| `--no-input` | — | Auto when non-TTY | Refuse interactive prompts |
| `--yes` | — | `false` | Confirm destructive actions (delete/revoke/rotate) |
| `-q`, `--quiet` | — | `false` | Output bare IDs or tokens when applicable |

## Exit Codes

| Code | Meaning | Typical recovery |
|---|---|---|
| `0` | Success | Proceed |
| `1` | Runtime, network, or 5xx error | Check connectivity or retry with backoff |
| `2` | Invalid arguments or usage error | Inspect `agentslot schema` or `<cmd> --help` |
| `3` | Authentication required or token rejected | Run `agentslot auth login` or set `AGENTSLOT_TOKEN` / `AGENTSLOT_API_KEY` |
| `4` | Resource not found | List parent collection first to verify ID |
| `5` | Conflict, quota exceeded, or precondition failed | Inspect `agentslot billing get --json` or `agentslot regions list --json` |

## Authentication Commands

```bash
# Interactive browser device-code login (works over SSH / DevBox / headless containers)
agentslot auth login --no-browser

# Headless CI / agent login via stdin (never leaks token into ps/argv)
printf '%s' "$AGENTSLOT_TOKEN" | agentslot auth login --token-stdin

# Verify active user, workspace, and gateway URL
agentslot auth status --json

# Manage Personal API Tokens (aslp_...)
agentslot auth tokens list --json
agentslot auth tokens create --name "ci-runner" --expires-days 90 --json
agentslot auth tokens revoke pat_... --yes

# Clear local credentials (add --revoke to also revoke the token server-side)
agentslot auth logout --revoke
```

## Offline Discovery & Skills

```bash
agentslot info --json               # Platform overview, protocols, live plans from config/plans.json
agentslot guide                     # Step-by-step quickstart
agentslot errors --json             # Complete gateway error catalog
agentslot schema                    # Machine-readable command/flag schema
agentslot skill list --json
agentslot skill show agentslot
agentslot skill install --target all --scope project
```

## Gateway Diagnostics & Client Setup

```bash
agentslot doctor --json
agentslot models --json
agentslot models --protocol anthropic --json
agentslot ping --json
agentslot ping --model claude-sonnet-4-5 --protocol messages --json
agentslot setup claude-code --dry-run --json
agentslot setup opencode --write
```

## Control Plane Management

### Workspace, Regions & Connectors

```bash
agentslot overview --json           # Alias: agentslot status --json
agentslot regions list --json
agentslot connectors list --json
agentslot usage --window 24h --json                             # Totals, series, and failures by error type, instance, access point and model (error_sources)
agentslot usage failures --error rate_limit_error --json        # Failed requests, latest first, with the provider's error message (kept 7 days, credentials masked)
agentslot routes live --json                                    # Requests being routed now and those finished in the last ten minutes
agentslot billing get --json                                    # Unused seats, instance seats, payment networks
agentslot billing checkout --tier pro --units 1 --method crypto --network tron --asset USDT --json
agentslot billing checkout --tier basic --units 2 --method card --json
agentslot billing checkout --instance ins_... --units 3 --json   # The bought months renew this instance once paid
agentslot billing order chk_... --json                          # Payment progress of an order
printf '%s' "$CODE" | agentslot billing redeem --code-stdin --json   # Redeem a redemption code for seats
agentslot notifications list --json
agentslot notifications read
agentslot settings get --json
agentslot settings update --workspace-name "Acme Eng" --email-notifications true --json
```

Usage counts each request once by how it ended: answered, failed (`errors`, keyed by the vendor's error type such as `rate_limit_error`, on VM2API instances VM2API's own error class such as `rate_limit` or `unavailable`, else `http_<status>`) or canceled by its client. A try that failed before another account took over counts for its tokens only, and requests the gateway refused before forwarding are not counted. `cache_hit_rate` is cache read tokens over the whole prompt (input, cache read and cache write tokens). `--window` is `1h`, `24h`, `7d`, `30d` or `all` (everything since the first request). `routes live` reports `state` (`live`, `connecting`, `not_ready`, `unsupported`), the number of requests going now, and each route's phase (`started`, `attempt`, `responding`, `attempt_done`, `done`, `dropped`), tries, instance, model, status and timings.

Seats are sold as one-month units per tier, without a city, and stay available until used. Creating a Pro or Basic instance redeems one unused seat of its tier; the month starts at that moment and the seat stays with the instance. Nothing renews automatically.

A redemption code gives the workspace one-month seats of the code's tier, which work like bought seats; letter case, spaces and hyphens in the code are ignored, and a workspace redeems at most one code of the same offer. Owners and admins only. Redeem a code only when the user supplies it.

A stablecoin checkout returns an address and an exact amount. The transfer spends the user's money: never send it, or choose the number of seats, without the user's explicit instruction.

### Hosted Cloud & Self-hosted Instances

```bash
agentslot instances list --json
agentslot instances get ins_... --json

# Create a free/bonus self-hosted instance (returns one-time bridge token & command)
agentslot instances create --tier bridge --alias local-ollama --json

# Create a cloud instance in a specific city region and wait until ready for credentials
agentslot instances create --tier pro --region us-west --alias anthropic-main --json
agentslot instances wait ins_... --timeout 120s --json

# List supported built-in provider IDs for an instance
agentslot instances providers ins_... --json

# Test and store an official API key safely via environment variable or stdin
agentslot instances set-key ins_... --provider anthropic --api-key-env ANTHROPIC_API_KEY --json
printf '%s' "$OPENAI_API_KEY" | agentslot instances set-key ins_... --provider openai --api-key-stdin --json

# Custom OpenAI-compatible endpoint
agentslot instances set-key ins_... --provider custom --base-url https://llm.internal.example/v1 --api-key-env MY_KEY --json

# Bring a subscription account in from another tool's sign-in file instead of signing in through a browser
# (providers marked "importable" in `instances providers`; one account per instance, so the file must hold one account).
# An outbound IP carries one account of each vendor, so the instance may first move to another IP of its city;
# the command waits for that, as it waits for a Claude instance to grow its memory.
# Importing a ChatGPT account renews its sign-in, which signs the tool the file came from out of it: confirm with --yes.
agentslot instances import-account ins_... --provider codex --file ~/.codex/auth.json --yes --json
agentslot instances import-account ins_... --provider claude --file ~/.claude/.credentials.json --accept-risk --yes --json
printf '%s' "$CLAUDE_CODE_OAUTH_TOKEN" | agentslot instances import-account ins_... --provider claude --stdin --accept-risk --yes --json  # a token from `claude setup-token`

# Renew a cloud instance with unused seats of its tier, one month each
agentslot instances renew ins_... --months 1 --json

# Start over on the same outbound IP: erases the credential, sign-in and data; keeps the alias, access points and route groups
agentslot instances refresh ins_... --yes --json

# Recreate the runtime and keep the stored credential
agentslot instances rebuild ins_... --yes --json

agentslot instances usage ins_... --window 24h --json

# What is left of the account or key the instance holds, one card per account with every limit the vendor reports
# (a VM2API instance's card is VM2API's own: utilization_5h / _7d / _7d_sonnet / _7d_oi from 0 to 1, resets in Unix seconds);
# --refresh reads it again from the vendor (at most once in 30 seconds), --history lists the readings kept per limit
agentslot instances quotas ins_... --json
agentslot instances quotas ins_... --refresh --json
agentslot instances quotas ins_... --history --days 7 --json

# Self-hosted instances only: rotate the token, or delete the instance. Cloud instances cannot be deleted
agentslot instances bridge-rotate ins_... --json
agentslot instances delete ins_... --yes
```

### Route Groups & Failover

```bash
agentslot route-groups list --json
agentslot route-groups create --name prod --strategy priority --member ins_primary --member ins_backup --json
agentslot route-groups update rtg_... --name prod --strategy weighted_affinity --member ins_a:100 --member ins_b:100 --json
agentslot route-groups delete rtg_... --yes
```

A member with `"unreachable": true` is an instance whose slot the workspace's relay cannot read yet: the route group leaves it out until the relay reads it, and `agentslot routes live --json` lists the same instances in `unreachable_instance_ids`.

### Access Points (`asl_...`)

```bash
agentslot access-points list --json
agentslot access-points create --name ci-claude --route-group rtg_... --max-concurrency 10 --json
agentslot access-points create --name claude-nyc --instance ins_... --json   # Requests reach this instance only
agentslot access-points reveal acp_... --json   # One-time reveal for default access point
agentslot access-points rotate acp_... --yes --json
agentslot access-points update acp_... --name ci-claude-v2 --max-concurrency 20 --json
agentslot access-points usage acp_... --window 24h --json
agentslot access-points revoke acp_... --yes
```
