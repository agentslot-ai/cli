# AgentSlot CLI & Agent Skills

Official open-source CLI and [Agent Skills](https://agentskills.io) package for **[AgentSlot](https://agentslot.ai)** — isolated BYOK cloud hosting for official AI API keys with fixed city static outbound IPs, free local bridges, and one unified multi-protocol inference gateway (`https://api.agentslot.dev`).

- **Zero-dependency Go binary**: Pure Go standard library with embedded platform catalog (`config/`) and official Agent Skills (`skills/agentslot/`).
- **Agent-native contract**: Every command supports global `--json` output, deterministic exit codes (`0–5`), non-interactive safety (`--no-input`, `--yes`), and machine-readable command discovery (`agentslot schema`).
- **Safe credential handling**: Upstream API keys are never accepted via plaintext CLI flags — only via `--api-key-env <VAR>` or `--api-key-stdin`.
- **BYOK & zero prompt storage**: AgentSlot does not sell or resell models, tokens, or third-party subscriptions, and never stores prompts or model responses.

---

## Installation

### Option 1: Official install script (recommended)

macOS / Linux:

```bash
curl -fsSL https://agentslot.ai/install.sh | sh
```

Windows PowerShell:

```powershell
irm https://agentslot.ai/install.ps1 | iex
```

Or install directly from GitHub Releases:

```bash
curl -fsSL https://raw.githubusercontent.com/agentslot-ai/cli/main/install.sh | sh
```

### Option 2: Go install

Requires Go 1.24+:

```bash
go install github.com/agentslot-ai/cli/cmd/agentslot@latest
```

### Option 3: Prebuilt archives

Download precompiled archives (`darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`, `windows/amd64`) and `SHA256SUMS` from [GitHub Releases](https://github.com/agentslot-ai/cli/releases).

---

## Install Official Agent Skills

The official `agentslot` skill is bundled offline inside the CLI binary and also published in this repository under [`skills/agentslot/`](skills/agentslot/) with a Claude Code plugin marketplace manifest at [`.claude-plugin/marketplace.json`](.claude-plugin/marketplace.json).

### Via CLI (works offline for Claude Code, Codex, Cursor, OpenCode)

```bash
agentslot skill install --target all
```

To install into the current project instead of user home directories:

```bash
agentslot skill install --target all --scope project
```

### Via Claude Code plugin marketplace

```bash
claude plugin marketplace add agentslot-ai/cli
claude plugin install agentslot@agentslot
```

### Machine-readable web discovery

- `https://agentslot.ai/llms.txt`
- `https://agentslot.ai/.well-known/skills/index.json`
- `https://agentslot.ai/openapi/console.yaml`

---

## Quick Start

```bash
# 1. Inspect endpoints, protocols, and seat tiers offline
agentslot info --json

# 2. Authenticate via browser device code (issues a revocable aslp_ Personal API Token)
agentslot auth login

# 3. Diagnose CLI, auth, gateway health, models, and local coding tools
agentslot doctor --json

# 4. Preview or safely merge local client configuration
agentslot setup claude-code --dry-run --json
agentslot setup claude-code --write
```

---

## Command Reference

| Command | Auth | Purpose |
| --- | --- | --- |
| `agentslot info` | None | Platform endpoints, protocols, seat tiers, and bridge quotas (offline) |
| `agentslot guide` | None | Step-by-step onboarding reference |
| `agentslot errors [type]` | None | Gateway error catalog with remediation actions |
| `agentslot schema` | None | Machine-readable JSON catalog of all commands, flags, and exit codes |
| `agentslot skill <list\|show\|install>` | None | Inspect or install bundled AgentSlot Agent Skills |
| `agentslot doctor` | Optional | End-to-end diagnostics for auth, gateway reachability, models, and local tools |
| `agentslot models` | `asl_...` | List available models from `https://api.agentslot.dev/v1/models` |
| `agentslot ping` | `asl_...` | Verify gateway health, token validity, and optional model inference round-trip |
| `agentslot setup <client>` | Optional | Print or safely merge configs (`claude-code`, `codex`, `opencode`, `cursor`, `cline`, `roo-code`, `windsurf`, `cherry-studio`, `magpie`, `sdk-python`, `sdk-ts`, `env`) |
| `agentslot auth <login\|status\|logout\|tokens>` | Mixed | Browser device-code login, PAT login (`--token-stdin`), and Personal API Token lifecycle |
| `agentslot overview` | `aslp_...` | Unused and active seats, onboarding checklist, alerts, and renewal reminders |
| `agentslot regions list` | `aslp_...` | Cities open for new instances and their current stock, by tier and by account class |
| `agentslot connectors list` | `aslp_...` | Supported upstream connector types |
| `agentslot instances <list\|get\|create\|update\|renew\|refresh\|change-class\|rebuild\|delete\|providers\|wait\|usage\|quotas\|set-key\|import-account\|bridge-rotate>` | `aslp_...` | Full cloud slot & local bridge lifecycle management, including importing a subscription account from another tool's sign-in file and changing a seat to another kind of account |
| `agentslot route-groups <list\|create\|update\|delete>` | `aslp_...` | Route groups of instances and how requests are routed among them |
| `agentslot access-points <list\|create\|update\|reveal\|rotate\|revoke\|usage>` | `aslp_...` | Gateway access points (`asl_...`) |
| `agentslot usage [failures]` | `aslp_...` | Account-wide request, latency, cache, and token usage metrics, with failures by error type, instance, access point and model; `failures` lists failed requests with the provider's error message (kept 7 days, credentials masked) |
| `agentslot billing <get\|checkout\|order\|redeem>` | `aslp_...` | Inspect seats, buy one-month seats with stablecoins or card, follow a payment, or redeem a code for seats |
| `agentslot notifications <list\|read>` | `aslp_...` | Workspace notifications |
| `agentslot settings <get\|update>` | `aslp_...` | Workspace name and email notification preferences |

### Token Prefixes

- `asl_...` — Gateway Access Point token (`AGENTSLOT_API_KEY`) for `https://api.agentslot.dev/v1/*`
- `aslp_...` — Control Plane Personal API Token (`AGENTSLOT_TOKEN`) for `https://app.agentslot.ai/api/v1/*`
- `aslb_...` — Local Bridge tunnel token (`AGENTSLOT_BRIDGE_TOKEN`) for `agentslot-bridge`

### Deterministic Exit Codes

| Exit code | Meaning |
| --- | --- |
| `0` | Success |
| `1` | Runtime or network error |
| `2` | Invalid arguments or usage |
| `3` | Authentication or authorization failure |
| `4` | Resource not found |
| `5` | Conflict or quota limit |

---

## Building from Source

```bash
go vet ./...
go test -race ./...
make build
./agentslot version --json
```

Cross-compile all 5 release archives and `SHA256SUMS`:

```bash
make dist VERSION=v0.2.0
```

---

## Links

- Website: [https://agentslot.ai](https://agentslot.ai)
- CLI & Skills Documentation: [https://agentslot.ai/docs/cli/](https://agentslot.ai/docs/cli/)
- Console: [https://app.agentslot.ai](https://app.agentslot.ai)
- Gateway Endpoint: `https://api.agentslot.dev`

## License

[MIT](LICENSE)
