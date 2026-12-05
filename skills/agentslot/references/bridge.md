# Self-hosted Reference (`agentslot-bridge`)

Self-hosted instances let you connect local AI subscriptions, API keys, or self-hosted model servers (Ollama, vLLM, LM Studio, llama.cpp) into the unified AgentSlot gateway over an encrypted outbound WebSocket tunnel — no public IP or inbound firewall ports required.

> **Who it's for:** Best suited for users who can manage their own local network, outbound IP/proxy, and runtime environment. Self-hosted instances run directly on your machine and do not include a cloud isolated environment or fixed outbound IP.

## Free & Bonus Self-hosted Slots

- Every account includes free self-hosted slots by default (check exact allowance via `agentslot info --json` or `agentslot overview --json`).
- Each active paid cloud seat grants additional bonus self-hosted slots.
- Self-hosted instances **never consume paid cloud seats** and can be mixed with cloud instances in the same route group for automatic failover.

## Setup Flow

### 1. Create a Self-hosted Instance

```bash
agentslot instances create --tier bridge --alias local-ollama --json
```

The response includes a one-time `bridge.token` (`aslb_...`) and ready-to-run `bridge.command`. If you lose the token later, rotate it with:

```bash
agentslot instances bridge-rotate ins_... --json
```

### 2. Install Native `agentslot-bridge`

macOS / Linux:

```bash
curl -fsSL https://app.agentslot.ai/downloads/agentslot-bridge/install.sh | sh
```

Windows PowerShell:

```powershell
irm https://app.agentslot.ai/downloads/agentslot-bridge/install.ps1 | iex
```

### 3. Connect a Local Server or Local API Key

**Option A — Point at an existing local OpenAI-compatible server (Ollama, vLLM, LM Studio):**

```bash
export AGENTSLOT_BRIDGE_TOKEN="aslb_..."
agentslot-bridge --api https://app.agentslot.ai --local http://127.0.0.1:11434
```

Pass `--local-key <key>` if your local inference server requires authentication.

**Option B — Use the built-in managed runtime with local API keys:**

```bash
agentslot-bridge provider add openai <your-key>
agentslot-bridge models
agentslot-bridge --api https://app.agentslot.ai --token "$AGENTSLOT_BRIDGE_TOKEN"
```

### 4. Verify & Route

```bash
agentslot instances get ins_... --json    # Verify display_state == "ready" and bridge.connected == true
agentslot models --json                   # Local models now appear under your access point
```

## Troubleshooting

- **Instance shows `awaiting_credentials`**: The tunnel has not connected yet or has not reported any models. Verify the local server responds on `--local` and `agentslot-bridge` is running.
- **Instance shows `suspended_overdue`**: Cloud seats ended and the number of self-hosted instances exceeds the remaining free + bonus allowance. Forwarding pauses without deleting instances or tokens; renew seats or delete excess self-hosted instances to resume automatically.
- **Token rejected on connect**: Rotate with `agentslot instances bridge-rotate ins_...` and update `AGENTSLOT_BRIDGE_TOKEN`.
