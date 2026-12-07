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

The installer also registers the **AgentSlot Bridge** app and the `agentslot-bridge://` link handler for the current user (a locally generated app in `~/Applications` on macOS, a Start menu entry and per-user URL protocol on Windows, a desktop entry on Linux). Re-run `agentslot-bridge register-app --api https://app.agentslot.ai` to repair it, or `unregister-app` to remove it.

### 3. Connect from the Console (interactive users)

On the instance page, **Connect this computer** opens `agentslot-bridge://connect?token=aslb_...`. The tool opens a terminal window, shows the instance and workspace owner the token belongs to (from `GET /api/v1/bridge/instance`), and continues only after the user confirms. It then saves the connection, optionally signs in to subscriptions, and registers a background service that resumes at login:

| OS | Service | Log |
|---|---|---|
| macOS | LaunchAgent `ai.agentslot.bridge` | `~/Library/Logs/AgentSlot/bridge.log` |
| Linux | systemd user unit `agentslot-bridge.service` | `~/.local/state/agentslot/bridge.log` |
| Windows | `AgentSlot Bridge` entry under the user's Run key | `%LOCALAPPDATA%\AgentSlot\logs\bridge.log` |

One service keeps every saved connection online with a single built-in runtime. Manage it with:

```bash
agentslot-bridge service status          # running state and per-instance connection state
agentslot-bridge service restart         # e.g. after `agentslot-bridge login claude`
agentslot-bridge service stop            # stop until next login (macOS/Linux) or next start
agentslot-bridge service uninstall       # stop and no longer start at login; saved connections stay
agentslot-bridge service run             # run in the foreground instead of as a service
```

Saved connections live in `<user config dir>/agentslot/bridge-service.json` (mode 0600, contains tokens). A connection whose token is rotated stops retrying and reports `unauthorized` until it is connected again.

Links never carry the console origin or other flags: the origin is fixed when the app is registered, so a web page cannot point the tool at another server. Agents should not open these links on a user's behalf; use the commands below for unattended setups.

### 4. Connect a Local Server or Local API Key (terminal / automation)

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

### 5. Verify & Route

```bash
agentslot instances get ins_... --json    # Verify display_state == "ready" and bridge.connected == true
agentslot models --json                   # Local models now appear under your access point
```

## Troubleshooting

- **Instance shows `awaiting_credentials`**: The tunnel has not connected yet or has not reported any models. Verify the local server responds on `--local` and `agentslot-bridge` is running.
- **Instance shows `suspended_overdue`**: Cloud seats ended and the number of self-hosted instances exceeds the remaining free + bonus allowance. Forwarding pauses without deleting instances or tokens; renew seats or delete excess self-hosted instances to resume automatically.
- **Token rejected on connect**: Rotate with `agentslot instances bridge-rotate ins_...` and update `AGENTSLOT_BRIDGE_TOKEN`, or click **Connect this computer** again for a background-service connection.
- **Clicking Connect this computer does nothing**: The link handler is not registered (installed before link support, or no desktop session on Linux). Re-run the installer or `agentslot-bridge register-app --api https://app.agentslot.ai`.
- **Background service not running**: Check `agentslot-bridge service status` and the log path above; on Linux without a systemd user instance, use `agentslot-bridge service run` in a terminal or process manager.
