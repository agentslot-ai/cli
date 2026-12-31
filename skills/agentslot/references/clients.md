# Client & SDK Integration Reference

All clients connect to the unified AgentSlot gateway (`https://api.agentslot.dev`) using an **Access Point token** (`asl_...`).

Use `agentslot setup <client>` to generate exact configs, or add `--dry-run --json` to preview a file merge before `--write`.

## Supported `agentslot setup` Targets

| Target | Protocol | File modified by `--write` |
|---|---|---|
| `claude-code` | Anthropic Messages (`/v1/messages`) | `~/.claude/settings.json` (merges `env`) |
| `codex` | OpenAI Responses (`/v1/responses`) | `~/.codex/config.toml` (upserts `[model_providers.agentslot]`) |
| `opencode` | OpenAI Chat Completions (`/v1/chat/completions`) | `./opencode.json` (merges `provider.agentslot`) |
| `env` | All | `./.env` (upserts `AGENTSLOT_API_KEY` & `AGENTSLOT_GATEWAY_URL`) |
| `cursor` | Chat Completions | Prints settings table (GUI config) |
| `cline` | Chat Completions | Prints settings table (GUI config) |
| `windsurf` | Chat Completions | Prints settings table (GUI config) |
| `cherry-studio` | Chat Completions (root URL without `/v1`) | Prints settings table (GUI config) |
| `magpie` | Remote Magpie | Prints `magpie provider add` command |
| `sdk-python` | OpenAI & Anthropic Python SDKs | Prints ready-to-run Python snippet |
| `sdk-ts` | OpenAI & Anthropic TypeScript SDKs | Prints ready-to-run TypeScript snippet |

## Claude Code

Uses the Anthropic Messages protocol directly against `https://api.agentslot.dev` (no `/v1` suffix):

```bash
export ANTHROPIC_BASE_URL="https://api.agentslot.dev"
export ANTHROPIC_AUTH_TOKEN="asl_your_access_point_token"
```

Or persistent `~/.claude/settings.json` (can be applied via `agentslot setup claude-code --write`):

```json
{
  "env": {
    "ANTHROPIC_BASE_URL": "https://api.agentslot.dev",
    "ANTHROPIC_AUTH_TOKEN": "asl_your_access_point_token"
  }
}
```

## Codex

Uses the OpenAI Responses protocol (`~/.codex/config.toml`, applied via `agentslot setup codex --write`):

```toml
model = "your-model-id"
model_provider = "agentslot"

[model_providers.agentslot]
name = "AgentSlot"
base_url = "https://api.agentslot.dev/v1"
env_key = "AGENTSLOT_API_KEY"
wire_api = "responses"
```

And export `AGENTSLOT_API_KEY="asl_your_access_point_token"`.

## OpenCode

`opencode.json` (applied via `agentslot setup opencode --write`):

```json
{
  "$schema": "https://opencode.ai/config.json",
  "provider": {
    "agentslot": {
      "npm": "@ai-sdk/openai-compatible",
      "name": "AgentSlot",
      "options": {
        "baseURL": "https://api.agentslot.dev/v1",
        "apiKey": "{env:AGENTSLOT_API_KEY}"
      },
      "models": {
        "your-model-id": {}
      }
    }
  }
}
```

## Cursor, Cline, Roo Code, Windsurf, Cherry Studio

- **Cursor / Cline / Roo Code / Windsurf**: Base URL `https://api.agentslot.dev/v1`, API key `asl_...`, Model ID from `agentslot models`.
- **Cherry Studio**: Set API host to `https://api.agentslot.dev` (Cherry Studio appends `/v1` automatically).

## Magpie (Local Multi-Tool Router)

```bash
magpie provider add remote-magpie asl_your_access_point_token url=https://api.agentslot.dev id=agentslot
magpie models
magpie claude agentslot/your-model-id
```

Always include `https://` in `url=...`; omitting the scheme causes Magpie to use plain HTTP.

This is the recommended setup for users with several coding tools or computers. The illustrated guide is at https://agentslot.ai/docs/magpie/ (Chinese: https://agentslot.ai/zh/docs/magpie/).

## Application SDKs

### Python (OpenAI SDK)

```python
import os
from openai import OpenAI

client = OpenAI(
    base_url="https://api.agentslot.dev/v1",
    api_key=os.environ["AGENTSLOT_API_KEY"],
)
```

### Python (Anthropic SDK)

```python
import os
from anthropic import Anthropic

client = Anthropic(
    base_url="https://api.agentslot.dev",
    api_key=os.environ["AGENTSLOT_API_KEY"],
)
```

### TypeScript (OpenAI / Anthropic SDK)

```ts
import OpenAI from "openai";

const client = new OpenAI({
  baseURL: "https://api.agentslot.dev/v1",
  apiKey: process.env.AGENTSLOT_API_KEY,
});
```
