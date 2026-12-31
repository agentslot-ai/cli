package cli

import (
	"fmt"
	"strings"

	"github.com/agentslot-ai/cli/config"
)

func (a *App) cmdInfo(args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.IO.Out, "Usage: agentslot info [--json]\n\nPrint AgentSlot platform overview, endpoints, protocols, and seat tiers from the embedded config.")
		return nil
	}
	plans, err := config.LoadPlans()
	if err != nil {
		return err
	}
	payload := map[string]any{
		"product":     "AgentSlot",
		"positioning": "Isolated BYOK cloud hosting for your official AI API keys with fixed city static outbound IPs, free self-hosted instances, and one unified multi-protocol inference gateway.",
		"compliance":  "AgentSlot does not sell or resell AI models, tokens, or third-party subscriptions. Fees cover isolated container runtime, static outbound IP, and gateway infrastructure only. Prompts and responses are never stored.",
		"urls": map[string]string{
			"site":             DefaultSiteURL,
			"docs":             DefaultSiteURL + "/docs/",
			"llms_txt":         DefaultSiteURL + "/llms.txt",
			"skills_discovery": DefaultSiteURL + "/.well-known/skills/index.json",
			"openapi_console":  DefaultSiteURL + "/openapi/console.yaml",
			"console":          a.resolveAPIURL(),
			"gateway":          a.resolveGatewayURL(),
		},
		"protocols": []map[string]string{
			{"name": "Anthropic Messages", "path": "/v1/messages", "auth": "x-api-key or Authorization: Bearer asl_..."},
			{"name": "Anthropic Token Counting", "path": "/v1/messages/count_tokens", "auth": "x-api-key or Authorization: Bearer asl_..."},
			{"name": "OpenAI Responses", "path": "/v1/responses", "auth": "Authorization: Bearer asl_..."},
			{"name": "OpenAI Chat Completions", "path": "/v1/chat/completions", "auth": "Authorization: Bearer asl_..."},
			{"name": "Model Discovery", "path": "/v1/models", "auth": "Authorization: Bearer asl_... (Anthropic format if anthropic-version header set)"},
		},
		"token_prefixes": map[string]string{
			"asl_":  "Gateway Access Point token (for api.agentslot.dev)",
			"aslp_": "Control Plane Personal API Token (for app.agentslot.ai/api/v1/*)",
			"aslb_": "Self-hosted tunnel token (for agentslot-bridge)",
		},
		"plans": plans,
	}
	if a.Opts.JSON {
		return a.writeJSON(payload)
	}

	proSeat, _ := plans.Seat("pro")
	basicSeat, _ := plans.Seat("basic")
	fmt.Fprintf(a.IO.Out, `AgentSlot — Isolated BYOK Cloud Hosting & Unified Inference Gateway

Endpoints:
  Website & Docs : %s/docs/
  LLMs Index     : %s/llms.txt
  Skills Index   : %s/.well-known/skills/index.json
  Console OpenAPI: %s/openapi/console.yaml
  Console / API  : %s
  Gateway        : %s

Inference Protocols:
  POST /v1/messages                Anthropic Messages (Claude Code, Anthropic SDK)
  POST /v1/messages/count_tokens   Anthropic token counting
  POST /v1/responses               OpenAI Responses (Codex)
  POST /v1/chat/completions        OpenAI Chat Completions (Cursor, OpenCode, Cline, SDKs)
  GET  /v1/models                  Model list (auto-selects Anthropic or OpenAI format)

Tiers & Capacity (USD / month, BYOK — never includes model usage):
  Self-hosted : $0  (%d free self-hosted slots per account, +%d/Basic seat, +%d/Pro seat)
  Basic Seat  : $%d / instance / month (isolated container, encrypted vault, shared static IP)
  Pro Seat    : $%d / instance / month (isolated container, encrypted vault, residential/ISP static IP exclusive per vendor)

Token Prefixes:
  asl_...   Gateway Access Point token (AGENTSLOT_API_KEY)
  aslp_...  Control Plane Personal API Token (AGENTSLOT_TOKEN)
  aslb_...  Self-hosted tunnel token (AGENTSLOT_BRIDGE_TOKEN)

Next steps:
  agentslot skill install          Install AgentSlot Skill into Claude Code / Codex / Cursor / OpenCode
  agentslot auth login             Sign in to manage instances, route groups, and access points
  agentslot doctor                 Verify gateway reachability, token, and local coding tools
`,
		DefaultSiteURL, DefaultSiteURL, DefaultSiteURL, DefaultSiteURL,
		a.resolveAPIURL(), a.resolveGatewayURL(),
		plans.FreeBridgeSlots, plans.BridgeBonusPerBasic, plans.BridgeBonusPerPro,
		basicSeat.PriceMonthly, proSeat.PriceMonthly,
	)
	return nil
}

func (a *App) cmdGuide(args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.IO.Out, "Usage: agentslot guide [--json]\n\nPrint a step-by-step onboarding and agent integration guide.")
		return nil
	}
	steps := []map[string]any{
		{
			"step":     1,
			"title":    "Install Agent Skill (optional, recommended for AI coding agents)",
			"commands": []string{"agentslot skill install --target all --scope project"},
		},
		{
			"step":     2,
			"title":    "Sign in to the Control Plane (browser device code or PAT)",
			"commands": []string{"agentslot auth login", "export AGENTSLOT_TOKEN='aslp_...'"},
		},
		{
			"step":     3,
			"title":    "Create a free self-hosted or cloud BYOK instance",
			"commands": []string{
				"agentslot instances create --tier bridge --alias local-ollama --json",
				"agentslot instances create --tier pro --region us-west --class claude_gemini --alias claude-main --json",
				"agentslot instances wait <instance_id>",
				"agentslot instances set-key <instance_id> --provider anthropic --api-key-env ANTHROPIC_API_KEY",
			},
		},
		{
			"step":     4,
			"title":    "Reveal or mint a Gateway Access Point token (asl_...)",
			"commands": []string{
				"agentslot access-points list --json",
				"agentslot access-points create --name dev-laptop --json",
				"agentslot access-points create --name claude-nyc --instance <instance_id> --json",
			},
		},
		{
			"step":     5,
			"title":    "Configure coding tools and verify end-to-end",
			"commands": []string{
				"export AGENTSLOT_API_KEY='asl_...'",
				"agentslot setup claude-code --dry-run",
				"agentslot setup claude-code --write",
				"agentslot doctor",
				"agentslot ping --model <model-id>",
			},
		},
	}
	if a.Opts.JSON {
		return a.writeJSON(map[string]any{
			"gateway_url": a.resolveGatewayURL(),
			"console_url": a.resolveAPIURL(),
			"steps":       steps,
		})
	}
	fmt.Fprintln(a.IO.Out, "AgentSlot Quickstart Guide")
	fmt.Fprintln(a.IO.Out, strings.Repeat("=", 26))
	for _, s := range steps {
		fmt.Fprintf(a.IO.Out, "\n%d. %s\n", s["step"], s["title"])
		for _, c := range s["commands"].([]string) {
			fmt.Fprintf(a.IO.Out, "   $ %s\n", c)
		}
	}
	return nil
}

func (a *App) cmdErrors(args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.IO.Out, "Usage: agentslot errors [error_type] [--json]\n\nInspect the embedded gateway error catalog.")
		return nil
	}
	errs, err := config.LoadGatewayErrors()
	if err != nil {
		return err
	}
	if len(args) > 0 {
		query := strings.TrimSpace(args[0])
		for _, e := range errs {
			if e.Type == query {
				if a.Opts.JSON {
					return a.writeJSON(e)
				}
				fmt.Fprintf(a.IO.Out, "%s (HTTP %d)\n  EN: %s\n      Action: %s\n  ZH: %s\n      处理: %s\n",
					e.Type, e.Status, e.Summary.EN, e.Action.EN, e.Summary.ZH, e.Action.ZH)
				return nil
			}
		}
		return &CLIError{
			Code:     "not_found",
			Message:  fmt.Sprintf("Unknown gateway error type %q.", query),
			ExitCode: ExitNotFound,
			Hint:     "Run 'agentslot errors' without arguments to list all gateway error types.",
		}
	}
	if a.Opts.JSON {
		return a.writeJSON(map[string]any{"errors": errs})
	}
	tw := a.newTabWriter()
	fmt.Fprintln(tw, "STATUS\tTYPE\tSUMMARY\tACTION")
	for _, e := range errs {
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\n", e.Status, e.Type, e.Summary.EN, e.Action.EN)
	}
	return tw.Flush()
}

type schemaCommand struct {
	Name        string   `json:"name"`
	Summary     string   `json:"summary"`
	Auth        string   `json:"auth"`
	Subcommands []string `json:"subcommands,omitempty"`
	Examples    []string `json:"examples,omitempty"`
}

func (a *App) cmdSchema(args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.IO.Out, "Usage: agentslot schema\n\nOutput a machine-readable JSON catalog of all CLI commands, auth modes, and exit codes.")
		return nil
	}
	doc := map[string]any{
		"name":    "agentslot",
		"version": Version,
		"global_flags": []map[string]string{
			{"flag": "--json", "type": "bool", "description": "Emit structured JSON output on stdout and JSON errors on stderr"},
			{"flag": "--api", "type": "string", "env": "AGENTSLOT_API", "description": "Control plane origin URL"},
			{"flag": "--gateway", "type": "string", "env": "AGENTSLOT_GATEWAY_URL", "description": "Inference gateway base URL"},
			{"flag": "--token", "type": "string", "env": "AGENTSLOT_TOKEN", "description": "Personal API Token (aslp_...)"},
			{"flag": "--api-key", "type": "string", "env": "AGENTSLOT_API_KEY", "description": "Gateway Access Point token (asl_...)"},
			{"flag": "--yes", "type": "bool", "description": "Confirm destructive operations without prompting"},
			{"flag": "--no-input", "type": "bool", "description": "Never prompt on stdin (auto-enabled for non-TTY)"},
			{"flag": "--quiet", "type": "bool", "description": "Print concise bare IDs or tokens when supported"},
		},
		"exit_codes": map[string]int{
			"ok":            ExitOK,
			"runtime_error": ExitRuntime,
			"invalid_usage": ExitUsage,
			"auth_error":    ExitAuth,
			"not_found":     ExitNotFound,
			"conflict":      ExitConflict,
		},
		"commands": []schemaCommand{
			{Name: "version", Summary: "Print CLI version", Auth: "none"},
			{Name: "info", Summary: "Platform overview, URLs, protocols, and seat tiers from embedded config", Auth: "none", Examples: []string{"agentslot info --json"}},
			{Name: "guide", Summary: "Step-by-step onboarding guide", Auth: "none"},
			{Name: "errors", Summary: "Inspect gateway error catalog", Auth: "none", Examples: []string{"agentslot errors --json", "agentslot errors invalid_token"}},
			{Name: "schema", Summary: "Print this machine-readable CLI schema JSON", Auth: "none"},
			{Name: "skill", Summary: "List, print, or install official AgentSlot Agent Skills", Auth: "none", Subcommands: []string{"list", "show", "install"}, Examples: []string{"agentslot skill install --target all --scope project"}},
			{Name: "doctor", Summary: "Diagnose CLI, auth, gateway health, models, and local client configs", Auth: "optional", Examples: []string{"agentslot doctor --json"}},
			{Name: "models", Summary: "List models available to an access point via /v1/models", Auth: "gateway_api_key", Examples: []string{"agentslot models --json"}},
			{Name: "ping", Summary: "Check gateway health, token validity, and optional inference round-trip", Auth: "gateway_api_key", Examples: []string{"agentslot ping --model claude-sonnet-4-5 --json"}},
			{Name: "setup", Summary: "Print or safely write client config for coding agents and SDKs", Auth: "optional", Subcommands: []string{"claude-code", "codex", "opencode", "env", "cursor", "cline", "roo-code", "windsurf", "cherry-studio", "magpie", "sdk-python", "sdk-ts"}, Examples: []string{"agentslot setup claude-code --dry-run --json", "agentslot setup opencode --write"}},
			{Name: "auth", Summary: "Sign in via device code or PAT, check status, manage Personal API Tokens", Auth: "mixed", Subcommands: []string{"login", "status", "logout", "tokens list", "tokens create", "tokens revoke"}, Examples: []string{"agentslot auth login --no-browser --start-only --json"}},
			{Name: "overview", Summary: "Workspace seat quotas, onboarding checklist, alerts, and banners", Auth: "management_token"},
			{Name: "regions", Summary: "List sellable city regions with their stock by tier and by account class (class_stock)", Auth: "management_token", Subcommands: []string{"list"}},
			{Name: "connectors", Summary: "List supported connector types", Auth: "management_token", Subcommands: []string{"list"}},
			{Name: "instances", Summary: "Create for an account class (redeeming a one-month seat), inspect, wait, set-key, import a subscription account from another tool's sign-in file, renew, refresh, change to another account class, rebuild and rotate self-hosted instances; read their quotas; delete self-hosted instances", Auth: "management_token", Subcommands: []string{"list", "get", "create", "update", "renew", "refresh", "change-class", "rebuild", "delete", "providers", "wait", "usage", "quotas", "set-key", "import-account", "bridge-rotate"}, Examples: []string{"agentslot instances create --tier basic --region us-nyc --class codex_copilot --json", "agentslot instances renew ins_... --months 1 --json", "agentslot instances change-class ins_... --class codex_copilot --yes --json", "agentslot instances quotas ins_... --refresh --json", "agentslot instances import-account ins_... --provider codex --file ~/.codex/auth.json --yes --json"}},
			{Name: "route-groups", Summary: "Manage route groups of instances, routed by the workspace's Magpie relay: --routing smart|order|usage|pace|drain|pace-drain|fast|rotate|weight, --stays auto|session|turn|off|strict", Auth: "management_token", Subcommands: []string{"list", "create", "update", "delete"}, Examples: []string{"agentslot route-groups create --name team --routing smart --member ins_a --member ins_b --json", "agentslot route-groups update rtg_... --name team --routing weight --member ins_a:300 --member ins_b:100 --json"}},
			{Name: "access-points", Summary: "Manage gateway access points (asl_...)", Auth: "management_token", Subcommands: []string{"list", "create", "update", "reveal", "rotate", "revoke", "usage"}},
			{Name: "usage", Summary: "Account-wide gateway request and token usage metrics, each request counted once by how it ended, with failures by error type, instance, access point and model; failures lists failed requests with the provider's error message (kept 7 days, credentials masked)", Auth: "management_token", Subcommands: []string{"failures"}, Examples: []string{"agentslot usage --window 24h --json", "agentslot usage failures --error rate_limit_error --window 24h --json"}},
			{Name: "routes", Summary: "Read live and recently finished requests, recorded attempt details and unreachable instances", Auth: "management_token", Subcommands: []string{"live"}, Examples: []string{"agentslot routes live --json"}},
			{Name: "billing", Summary: "Inspect unused one-month seats and instance seats, buy seats with stablecoins or card, follow an order, or redeem a redemption code for seats", Auth: "management_token", Subcommands: []string{"get", "checkout", "order", "redeem"}, Examples: []string{"agentslot billing checkout --tier pro --units 1 --method crypto --network tron --asset USDT --json", "printf '%s' \"$CODE\" | agentslot billing redeem --code-stdin --json"}},
			{Name: "notifications", Summary: "List account notifications or mark all as read", Auth: "management_token", Subcommands: []string{"list", "read"}},
			{Name: "settings", Summary: "View or update workspace name and email notification preference", Auth: "management_token", Subcommands: []string{"get", "update"}},
		},
	}
	return a.writeJSON(doc)
}
