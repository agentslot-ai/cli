package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

type stringSliceFlag []string

func (s *stringSliceFlag) String() string { return strings.Join(*s, ",") }
func (s *stringSliceFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func (a *App) requireConfirmation(action string) error {
	if a.Opts.Yes {
		return nil
	}
	if a.Opts.NoInput {
		return usageErr(fmt.Sprintf("confirmation required to %s", action), "Re-run with --yes to confirm non-interactively.")
	}
	fmt.Fprintf(a.IO.Err, "Confirm %s? [y/N]: ", action)
	line, _ := bufio.NewReader(a.IO.In).ReadString('\n')
	ans := strings.ToLower(strings.TrimSpace(line))
	if ans != "y" && ans != "yes" {
		return &CLIError{Code: "aborted", Message: "Aborted by user.", ExitCode: ExitConflict}
	}
	return nil
}

func (a *App) cmdOverview(ctx context.Context, args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.IO.Out, "Usage: agentslot overview [--json]\n\nDisplay workspace seats, onboarding checklist, attention items, and banners.")
		return nil
	}
	cc, err := a.controlClient(true)
	if err != nil {
		return err
	}
	var resp struct {
		Seats struct {
			Pro        struct{ Quota, Used int } `json:"pro"`
			Basic      struct{ Quota, Used int } `json:"basic"`
			FreeBridge struct {
				Quota, Used, Base, Bonus int
			} `json:"free_bridge"`
		} `json:"seats"`
		Onboarding map[string]bool  `json:"onboarding"`
		Attention  []map[string]any `json:"attention"`
		Banners    []map[string]any `json:"banners"`
	}
	var raw map[string]any
	if a.Opts.JSON {
		if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/overview", nil, &raw); err != nil {
			return err
		}
		return a.writeJSON(raw)
	}
	if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/overview", nil, &resp); err != nil {
		return err
	}
	fmt.Fprintf(a.IO.Out, "Seats:\n  Pro         : %d / %d used\n  Basic       : %d / %d used\n  Self-hosted : %d / %d used (%d base + %d bonus)\n",
		resp.Seats.Pro.Used, resp.Seats.Pro.Quota,
		resp.Seats.Basic.Used, resp.Seats.Basic.Quota,
		resp.Seats.FreeBridge.Used, resp.Seats.FreeBridge.Quota, resp.Seats.FreeBridge.Base, resp.Seats.FreeBridge.Bonus)
	fmt.Fprintf(a.IO.Out, "Attention     : %d instance(s)\n", len(resp.Attention))
	fmt.Fprintf(a.IO.Out, "Banners       : %d\n", len(resp.Banners))
	return nil
}

func (a *App) cmdRegions(ctx context.Context, args []string) error {
	if len(args) > 0 && hasHelpFlag(args) {
		fmt.Fprintln(a.IO.Out, "Usage: agentslot regions [list] [--json]")
		return nil
	}
	cc, err := a.controlClient(true)
	if err != nil {
		return err
	}
	var raw map[string]any
	if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/regions", nil, &raw); err != nil {
		return err
	}
	if a.Opts.JSON {
		return a.writeJSON(raw)
	}
	regions, _ := raw["regions"].([]any)
	tw := a.newTabWriter()
	fmt.Fprintln(tw, "CODE\tLABEL\tPRO STOCK\tBASIC STOCK\tPRO CLAUDE/GEMINI\tPRO CHATGPT/COPILOT\tBASIC CHATGPT/COPILOT")
	for _, item := range regions {
		m, _ := item.(map[string]any)
		stock, _ := m["stock"].(map[string]any)
		classes, _ := m["class_stock"].(map[string]any)
		claude, _ := classes["claude_gemini"].(map[string]any)
		codex, _ := classes["codex_copilot"].(map[string]any)
		fmt.Fprintf(tw, "%v\t%v\t%v\t%v\t%v\t%v\t%v\n", m["code"], m["label_en"], stock["pro"], stock["basic"],
			claude["pro"], codex["pro"], codex["basic"])
	}
	return tw.Flush()
}

func (a *App) cmdConnectors(ctx context.Context, args []string) error {
	if len(args) > 0 && hasHelpFlag(args) {
		fmt.Fprintln(a.IO.Out, "Usage: agentslot connectors [list] [--json]")
		return nil
	}
	cc, err := a.controlClient(true)
	if err != nil {
		return err
	}
	var raw map[string]any
	if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/connectors", nil, &raw); err != nil {
		return err
	}
	if a.Opts.JSON {
		return a.writeJSON(raw)
	}
	connectors, _ := raw["connectors"].([]any)
	tw := a.newTabWriter()
	fmt.Fprintln(tw, "TYPE\tLABEL\tAUTH\tOFFERED\tEXPERIMENTAL")
	for _, item := range connectors {
		m, _ := item.(map[string]any)
		exp, _ := m["experimental"].(bool)
		fmt.Fprintf(tw, "%v\t%v\t%v\t%v\t%v\n", m["type"], m["label"], m["authorization"], m["offered"], exp)
	}
	return tw.Flush()
}

func (a *App) cmdInstances(ctx context.Context, args []string) error {
	if len(args) == 0 || hasHelpFlag(args[:1]) {
		fmt.Fprintln(a.IO.Out, `Usage:
  agentslot instances list [--json]
  agentslot instances get <ins_...> [--json]
  agentslot instances create --tier pro|basic|bridge [--region <code>] [--alias <name>] [--connector managed|<type>]
                             [--class claude_gemini|codex_copilot|api_key] [--json]
  agentslot instances update <ins_...> (--alias <name> | --clear-alias) [--json]
  agentslot instances renew <ins_...> [--months 1] [--json]
  agentslot instances refresh <ins_...> [--yes] [--json]
  agentslot instances change-class <ins_...> [--class claude_gemini|codex_copilot|api_key] [--allow-ip-change] [--yes] [--json]
  agentslot instances rebuild <ins_...> [--yes] [--json]
  agentslot instances delete <ins_...> [--yes]
  agentslot instances providers <ins_...> [--json]
  agentslot instances wait <ins_...> [--timeout 120s] [--interval 2s] [--state awaiting_credentials|ready] [--json]
  agentslot instances set-key <ins_...> [--provider <id>] [--base-url <url>] (--api-key-env <VAR> | --api-key-stdin) [--test-only] [--json]
  agentslot instances import-account <ins_...> --provider codex|claude (--file <path> | --stdin) [--accept-risk] [--yes] [--json]
  agentslot instances bridge-rotate <ins_...> [--yes] [--json]
  agentslot instances usage <ins_...> [--window 1h|24h|7d|30d|all] [--json]
  agentslot instances quotas <ins_...> [--refresh | --history [--days 7]] [--json]

A pro or basic instance redeems one unused one-month seat of its tier when it is created; its seat
starts then and stays with the instance. renew extends the seat with unused seats, one month each.
refresh erases the instance's credentials, sign-in and data and brings it up again with the same
outbound IP; it may then hold another account of its class. change-class turns the instance to
another kind of account, keeping its seat, alias, access points and route groups: it erases the
credential, and the instance keeps its outbound IP unless the class is not free there, which needs
--allow-ip-change. Without --class it lists the classes and what each involves. import-account makes the account in another tool's sign-in file the instance's
subscription (Codex CLI's ~/.codex/auth.json, Claude Code's ~/.claude/.credentials.json, a
one-account CLIProxyAPI or Sub2API export, or a claude setup-token on stdin); importing a ChatGPT
account signs the tool the file came from out of it, so it asks for confirmation (--yes). Cloud instances cannot be deleted; they end when their seat expires. delete applies to
self-hosted instances. quotas shows what is left of the account or key the instance holds, for every
limit the vendor reports: --refresh reads it again from the vendor (at most once in 30 seconds),
--history lists the readings kept of each limit since the instance last started. --json prints the
cards as the API returns them.`)
		return nil
	}
	cc, err := a.controlClient(true)
	if err != nil {
		return err
	}

	switch args[0] {
	case "list", "ls":
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/instances", nil, &raw); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		list, _ := raw["instances"].([]any)
		if len(list) == 0 {
			fmt.Fprintln(a.IO.Out, "No instances found. Create a free self-hosted or cloud instance with 'agentslot instances create'.")
			return nil
		}
		tw := a.newTabWriter()
		fmt.Fprintln(tw, "ID\tALIAS\tTIER\tREGION\tPROVIDER\tSTATE\tMODELS")
		for _, item := range list {
			m, _ := item.(map[string]any)
			alias := "-"
			if v, ok := m["alias"].(string); ok && v != "" {
				alias = v
			}
			reg := "-"
			if v, ok := m["region"].(string); ok && v != "" {
				reg = v
			}
			fmt.Fprintf(tw, "%v\t%s\t%v\t%s\t%v\t%v\t%v\n",
				m["id"], alias, m["tier"], reg, m["provider_label"], m["display_state"], m["model_count"])
		}
		return tw.Flush()

	case "get", "show":
		if len(args) < 2 {
			return usageErr("instance ID is required", "Usage: agentslot instances get ins_...")
		}
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/instances/"+url.PathEscape(args[1]), nil, &raw); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		return a.writeJSON(raw)

	case "create":
		fsFlags := flag.NewFlagSet("instances create", flag.ContinueOnError)
		fsFlags.SetOutput(io.Discard)
		tier := fsFlags.String("tier", "", "Instance tier: pro, basic, or bridge")
		region := fsFlags.String("region", "", "City region code (required for pro/basic)")
		alias := fsFlags.String("alias", "", "Optional lowercase alias (1-32 chars)")
		connector := fsFlags.String("connector", "managed", "Connector type (default: managed)")
		class := fsFlags.String("class", "", "Account class of a cloud instance: claude_gemini, codex_copilot, or api_key (default)")
		if err := fsFlags.Parse(args[1:]); err != nil {
			return usageErr(err.Error(), "Run 'agentslot instances --help'.")
		}
		if *tier != "pro" && *tier != "basic" && *tier != "bridge" {
			return usageErr("--tier must be pro, basic, or bridge", "Example: agentslot instances create --tier bridge --alias local-ollama")
		}
		switch strings.TrimSpace(*class) {
		case "", "claude_gemini", "codex_copilot", "api_key":
		default:
			return usageErr("--class must be claude_gemini, codex_copilot, or api_key",
				"Example: agentslot instances create --tier pro --region us-west --class claude_gemini")
		}
		body := map[string]any{
			"tier":           *tier,
			"connector_type": *connector,
		}
		if c := strings.TrimSpace(*class); c != "" && *tier != "bridge" {
			body["account_class"] = c
		}
		if strings.TrimSpace(*region) != "" {
			body["region"] = strings.TrimSpace(*region)
		}
		if strings.TrimSpace(*alias) != "" {
			body["alias"] = strings.TrimSpace(*alias)
		}
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodPost, "/api/v1/instances", body, &raw); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		if a.Opts.Quiet {
			fmt.Fprintln(a.IO.Out, raw["id"])
			return nil
		}
		fmt.Fprintf(a.IO.Out, "Created instance %v (tier=%v, connector=%v, state=%v).\n", raw["id"], raw["tier"], raw["connector_type"], raw["display_state"])
		if b, ok := raw["bridge"].(map[string]any); ok {
			if cmd, ok := b["command"].(string); ok && cmd != "" {
				fmt.Fprintf(a.IO.Out, "\nBridge launch command (token shown once):\n  %s\n", cmd)
			}
		}
		return nil

	case "update", "rename":
		if len(args) < 2 {
			return usageErr("instance ID is required", "Usage: agentslot instances update ins_... --alias <name>")
		}
		id := args[1]
		fsFlags := flag.NewFlagSet("instances update", flag.ContinueOnError)
		fsFlags.SetOutput(io.Discard)
		alias := fsFlags.String("alias", "", "New instance alias")
		clearAlias := fsFlags.Bool("clear-alias", false, "Clear the instance alias")
		if err := fsFlags.Parse(args[2:]); err != nil {
			return usageErr(err.Error(), "Usage: agentslot instances update ins_... --alias <name>")
		}
		var aliasVal any
		if *clearAlias {
			aliasVal = nil
		} else if strings.TrimSpace(*alias) != "" {
			aliasVal = strings.TrimSpace(*alias)
		} else {
			return usageErr("pass --alias <name> or --clear-alias", "")
		}
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodPatch, "/api/v1/instances/"+url.PathEscape(id), map[string]any{"alias": aliasVal}, &raw); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		fmt.Fprintf(a.IO.Out, "Updated instance %s.\n", id)
		return nil

	case "renew":
		if len(args) < 2 {
			return usageErr("instance ID is required", "Usage: agentslot instances renew ins_... --months 1")
		}
		id := args[1]
		fsFlags := flag.NewFlagSet("instances renew", flag.ContinueOnError)
		fsFlags.SetOutput(io.Discard)
		months := fsFlags.Int("months", 1, "Months to renew by, one unused seat each (1-36)")
		if err := fsFlags.Parse(args[2:]); err != nil {
			return usageErr(err.Error(), "Usage: agentslot instances renew ins_... --months 1")
		}
		if *months < 1 || *months > 36 {
			return usageErr("--months must be between 1 and 36", "")
		}
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodPost, "/api/v1/instances/"+url.PathEscape(id)+"/renew", map[string]any{"months": *months}, &raw); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		end := "-"
		if seat, ok := raw["seat"].(map[string]any); ok {
			end = fmt.Sprint(seat["period_end"])
		}
		fmt.Fprintf(a.IO.Out, "Renewed instance %s by %d month(s); its seat now runs until %s.\n", id, *months, end)
		return nil

	case "refresh":
		if len(args) < 2 {
			return usageErr("instance ID is required", "Usage: agentslot instances refresh ins_... --yes")
		}
		id := args[1]
		if err := a.requireConfirmation("refresh instance " + id + ", erasing its credentials, sign-in and data while keeping its outbound IP"); err != nil {
			return err
		}
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodPost, "/api/v1/instances/"+url.PathEscape(id)+"/refresh", nil, &raw); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		fmt.Fprintf(a.IO.Out, "Refreshing instance %s; set its credential again once it is ready (state=%v).\n", id, raw["display_state"])
		return nil

	case "change-class":
		if len(args) < 2 || strings.HasPrefix(args[1], "-") {
			return usageErr("instance ID is required", "Usage: agentslot instances change-class ins_... --class codex_copilot --yes")
		}
		return a.changeAccountClass(ctx, cc, args[1], args[2:])

	case "delete", "rm":
		if len(args) < 2 {
			return usageErr("instance ID is required", "Usage: agentslot instances delete ins_... --yes")
		}
		id := args[1]
		if err := a.requireConfirmation("permanently delete self-hosted instance " + id); err != nil {
			return err
		}
		if _, err := cc.Do(ctx, http.MethodDelete, "/api/v1/instances/"+url.PathEscape(id), nil, nil); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(map[string]any{"deleted": true, "id": id})
		}
		fmt.Fprintf(a.IO.Out, "Deleted instance %s.\n", id)
		return nil

	case "rebuild":
		if len(args) < 2 {
			return usageErr("instance ID is required", "Usage: agentslot instances rebuild ins_... --yes")
		}
		id := args[1]
		if err := a.requireConfirmation("rebuild instance " + id); err != nil {
			return err
		}
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodPost, "/api/v1/instances/"+url.PathEscape(id)+"/rebuild", nil, &raw); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		fmt.Fprintf(a.IO.Out, "Triggered rebuild for instance %s (state=%v).\n", id, raw["display_state"])
		return nil

	case "providers":
		if len(args) < 2 {
			return usageErr("instance ID is required", "Usage: agentslot instances providers ins_...")
		}
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/instances/"+url.PathEscape(args[1])+"/providers", nil, &raw); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		list, _ := raw["providers"].([]any)
		tw := a.newTabWriter()
		fmt.Fprintln(tw, "ID\tLABEL\tGROUP")
		for _, item := range list {
			m, _ := item.(map[string]any)
			fmt.Fprintf(tw, "%v\t%v\t%v\n", m["id"], m["label"], m["group"])
		}
		return tw.Flush()

	case "wait":
		if len(args) < 2 {
			return usageErr("instance ID is required", "Usage: agentslot instances wait ins_... [--timeout 120s]")
		}
		id := args[1]
		fsFlags := flag.NewFlagSet("instances wait", flag.ContinueOnError)
		fsFlags.SetOutput(io.Discard)
		timeout := fsFlags.Duration("timeout", 2*time.Minute, "Max wait time")
		interval := fsFlags.Duration("interval", 2*time.Second, "Poll interval")
		targetState := fsFlags.String("state", "", "Wait for a specific display_state (default: wait until not initializing)")
		if err := fsFlags.Parse(args[2:]); err != nil {
			return usageErr(err.Error(), "Usage: agentslot instances wait ins_... [--timeout 120s]")
		}
		deadline := a.IO.Now().Add(*timeout)
		for {
			var raw map[string]any
			if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/instances/"+url.PathEscape(id), nil, &raw); err != nil {
				return err
			}
			state, _ := raw["display_state"].(string)
			done := false
			if *targetState != "" {
				done = state == *targetState
			} else {
				done = state != "initializing"
			}
			if done {
				if a.Opts.JSON {
					return a.writeJSON(raw)
				}
				fmt.Fprintf(a.IO.Out, "Instance %s is now %s.\n", id, state)
				return nil
			}
			if !a.IO.Now().Before(deadline) {
				return &CLIError{
					Code:     "wait_timeout",
					Message:  fmt.Sprintf("Timed out waiting for instance %s (still %s).", id, state),
					ExitCode: ExitConflict,
				}
			}
			if err := a.IO.Sleep(ctx, *interval); err != nil {
				return err
			}
		}

	case "set-key":
		if len(args) < 2 {
			return usageErr("instance ID is required", "Usage: agentslot instances set-key ins_... --provider anthropic --api-key-env ANTHROPIC_API_KEY")
		}
		id := args[1]
		fsFlags := flag.NewFlagSet("instances set-key", flag.ContinueOnError)
		fsFlags.SetOutput(io.Discard)
		provider := fsFlags.String("provider", "", "Provider ID (e.g. anthropic, openai, deepseek, openrouter, custom)")
		baseURL := fsFlags.String("base-url", "", "Optional custom/provider base URL")
		keyEnv := fsFlags.String("api-key-env", "", "Read upstream API key from this environment variable")
		keyStdin := fsFlags.Bool("api-key-stdin", false, "Read upstream API key from stdin")
		testOnly := fsFlags.Bool("test-only", false, "Test the API key without saving it")
		if err := fsFlags.Parse(args[2:]); err != nil {
			return usageErr(err.Error(), "Run 'agentslot instances --help'.")
		}
		var secret string
		switch {
		case *keyStdin:
			b, err := io.ReadAll(io.LimitReader(a.IO.In, 8192))
			if err != nil {
				return err
			}
			secret = strings.TrimSpace(string(b))
		case strings.TrimSpace(*keyEnv) != "":
			secret = strings.TrimSpace(os.Getenv(strings.TrimSpace(*keyEnv)))
			if secret == "" {
				return usageErr(fmt.Sprintf("environment variable %s is empty or unset", *keyEnv), "Export the provider API key first.")
			}
		default:
			return usageErr("pass --api-key-env <VAR> or --api-key-stdin (plaintext flags are intentionally disallowed)",
				"Example: agentslot instances set-key ins_... --provider anthropic --api-key-env ANTHROPIC_API_KEY")
		}
		if secret == "" {
			return usageErr("upstream API key is empty", "")
		}
		testReq := map[string]any{"secret": secret}
		if strings.TrimSpace(*provider) != "" {
			testReq["provider"] = strings.TrimSpace(*provider)
		}
		if strings.TrimSpace(*baseURL) != "" {
			testReq["base_url"] = strings.TrimSpace(*baseURL)
		}
		var testResp struct {
			TestID         string `json:"test_id"`
			Fingerprint    string `json:"fingerprint"`
			ProbeLatencyMS int    `json:"probe_latency_ms"`
			Models         []any  `json:"models"`
		}
		if _, err := cc.Do(ctx, http.MethodPost, "/api/v1/instances/"+url.PathEscape(id)+"/credentials/test", testReq, &testResp); err != nil {
			return err
		}
		if *testOnly {
			if a.Opts.JSON {
				return a.writeJSON(testResp)
			}
			fmt.Fprintf(a.IO.Out, "Credential test passed (fingerprint=%s, models=%d, latency=%dms). Not saved (--test-only).\n",
				testResp.Fingerprint, len(testResp.Models), testResp.ProbeLatencyMS)
			return nil
		}
		var detail map[string]any
		if _, err := cc.Do(ctx, http.MethodPost, "/api/v1/instances/"+url.PathEscape(id)+"/credentials/confirm", map[string]any{
			"test_id": testResp.TestID,
		}, &detail); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(detail)
		}
		fmt.Fprintf(a.IO.Out, "Saved credential to %s (state=%v, fingerprint=%v, models=%v).\n",
			id, detail["display_state"], detail["credential_fingerprint"], detail["model_count"])
		return nil

	case "import-account":
		if len(args) < 2 {
			return usageErr("instance ID is required", "Usage: agentslot instances import-account ins_... --provider codex --file ~/.codex/auth.json --yes")
		}
		id := args[1]
		fsFlags := flag.NewFlagSet("instances import-account", flag.ContinueOnError)
		fsFlags.SetOutput(io.Discard)
		provider := fsFlags.String("provider", "", "Subscription the file signs in to: codex (ChatGPT) or claude")
		file := fsFlags.String("file", "", "Read the sign-in file from this path")
		fromStdin := fsFlags.Bool("stdin", false, "Read the sign-in file (or a claude setup-token) from stdin")
		acceptRisk := fsFlags.Bool("accept-risk", false, "Accept the subscription's risk note (required for claude)")
		if err := fsFlags.Parse(args[2:]); err != nil {
			return usageErr(err.Error(), "Run 'agentslot instances --help'.")
		}
		prov := strings.TrimSpace(*provider)
		if prov == "" {
			return usageErr("--provider is required", "Pass --provider codex or --provider claude; 'agentslot instances providers <ins_...>' lists which take a file.")
		}
		const maxImportFile = 64 << 10
		var text []byte
		switch {
		case *fromStdin && strings.TrimSpace(*file) != "":
			return usageErr("pass either --file or --stdin, not both", "")
		case *fromStdin:
			b, err := io.ReadAll(io.LimitReader(a.IO.In, maxImportFile+1))
			if err != nil {
				return err
			}
			text = b
		case strings.TrimSpace(*file) != "":
			path := strings.TrimSpace(*file)
			if rest, ok := strings.CutPrefix(path, "~/"); ok {
				home := a.IO.HomeDir
				if home == "" {
					home, _ = os.UserHomeDir()
				}
				path = filepath.Join(home, rest)
			}
			st, err := os.Stat(path)
			if err != nil {
				return usageErr(err.Error(), "")
			}
			if st.Size() > maxImportFile {
				return usageErr(fmt.Sprintf("%s is larger than 64 KB, more than one account's sign-in file", *file), "Export one account and import that file.")
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return usageErr(err.Error(), "")
			}
			text = b
		default:
			return usageErr("pass --file <path> or --stdin", "Example: agentslot instances import-account ins_... --provider codex --file ~/.codex/auth.json --yes")
		}
		if len(text) > maxImportFile {
			return usageErr("the sign-in file is larger than 64 KB, more than one account's", "Export one account and import that file.")
		}
		if strings.TrimSpace(string(text)) == "" {
			return usageErr("the sign-in file is empty", "")
		}
		if err := a.requireConfirmation("import a " + prov + " account into instance " + id + " (a ChatGPT sign-in is renewed, which signs the tool the file came from out of it)"); err != nil {
			return err
		}
		body := map[string]any{"provider": prov, "files": []string{string(text)}}
		if *acceptRisk {
			body["confirm_risk"] = true
		}
		// A Claude account may first need the instance rebuilt with more memory, and any account an
		// outbound IP without another account of its vendor (202, or 503 egress_provisioning while
		// such an IP is bought); the import is sent again until the instance is ready, for at most two
		// minutes.
		deadline := a.IO.Now().Add(2 * time.Minute)
		preparing := false
		for {
			var resp struct {
				State    string         `json:"state"`
				Message  string         `json:"message"`
				Instance map[string]any `json:"instance"`
			}
			status, err := cc.Do(ctx, http.MethodPost, "/api/v1/instances/"+url.PathEscape(id)+"/signin/import", body, &resp)
			var ce *CLIError
			switch {
			case err == nil && status != http.StatusAccepted:
				if a.Opts.JSON {
					return a.writeJSON(resp.Instance)
				}
				fmt.Fprintf(a.IO.Out, "Imported %v account into %s (state=%v, fingerprint=%v, models=%v).\n",
					resp.Instance["provider_label"], id, resp.Instance["display_state"], resp.Instance["credential_fingerprint"], resp.Instance["model_count"])
				return nil
			case err == nil:
				if !preparing {
					fmt.Fprintln(a.IO.Err, resp.Message)
				}
				preparing = true
			case preparing && errors.As(err, &ce) && (ce.Code == "not_ready" || ce.Code == "slot_unreachable"):
			case errors.As(err, &ce) && ce.Code == "egress_provisioning":
				if !preparing {
					fmt.Fprintln(a.IO.Err, ce.Message)
				}
				preparing = true
			default:
				return err
			}
			if a.IO.Now().After(deadline) {
				return &CLIError{Code: "timeout", Message: "The instance is still being prepared for the account.", ExitCode: ExitRuntime,
					Hint: "Run the same import again in a minute."}
			}
			if err := a.IO.Sleep(ctx, 3*time.Second); err != nil {
				return err
			}
		}

	case "bridge-rotate":
		if len(args) < 2 {
			return usageErr("instance ID is required", "Usage: agentslot instances bridge-rotate ins_... --yes")
		}
		id := args[1]
		if err := a.requireConfirmation("rotate self-hosted bridge token for " + id); err != nil {
			return err
		}
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodPost, "/api/v1/instances/"+url.PathEscape(id)+"/bridge/rotate", nil, &raw); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		if a.Opts.Quiet {
			fmt.Fprintln(a.IO.Out, raw["token"])
			return nil
		}
		fmt.Fprintf(a.IO.Out, "Rotated bridge token (shown once):\n  Token  : %v\n  Command: %v\n", raw["token"], raw["command"])
		return nil

	case "usage":
		if len(args) < 2 {
			return usageErr("instance ID is required", "Usage: agentslot instances usage ins_... [--window 24h]")
		}
		return a.fetchUsage(ctx, cc, "/api/v1/instances/"+url.PathEscape(args[1])+"/usage", args[2:])

	case "quotas":
		if len(args) < 2 {
			return usageErr("instance ID is required", "Usage: agentslot instances quotas ins_... [--refresh | --history [--days 7]]")
		}
		return a.instanceQuotas(ctx, cc, args[1], args[2:])

	default:
		return usageErr(fmt.Sprintf("unknown instances subcommand %q", args[0]), "Run 'agentslot instances --help'.")
	}
}

// instanceQuotas prints an instance's quota cards, their refresh or their history. The control
// plane answers each in Magpie's own form, {"object":"list","data":[...]}.
func (a *App) instanceQuotas(ctx context.Context, cc *ControlClient, id string, args []string) error {
	fsFlags := flag.NewFlagSet("instances quotas", flag.ContinueOnError)
	fsFlags.SetOutput(io.Discard)
	refresh := fsFlags.Bool("refresh", false, "Read the quotas again from the vendor")
	history := fsFlags.Bool("history", false, "List the readings kept of each limit")
	days := fsFlags.Int("days", 7, "Days of history, 1 to 30")
	hint := "Usage: agentslot instances quotas ins_... [--refresh | --history [--days 7]]"
	if err := fsFlags.Parse(args); err != nil {
		return usageErr(err.Error(), hint)
	}
	if *refresh && *history {
		return usageErr("--refresh and --history cannot be combined", hint)
	}
	if *days < 1 || *days > 30 {
		return usageErr(fmt.Sprintf("invalid --days %d", *days), "Use a whole number from 1 to 30.")
	}
	base := "/api/v1/instances/" + url.PathEscape(id)
	var list struct {
		Object string           `json:"object"`
		Data   []map[string]any `json:"data"`
	}
	switch {
	case *refresh:
		if _, err := cc.Do(ctx, http.MethodPost, base+"/quotas/refresh", nil, &list); err != nil {
			return err
		}
	case *history:
		if _, err := cc.Do(ctx, http.MethodGet, base+"/quotas/history?days="+strconv.Itoa(*days), nil, &list); err != nil {
			return err
		}
	default:
		var detail struct {
			Quotas []map[string]any `json:"quotas"`
		}
		if _, err := cc.Do(ctx, http.MethodGet, base, nil, &detail); err != nil {
			return err
		}
		list.Object, list.Data = "list", detail.Quotas
	}
	if list.Data == nil {
		list.Data = []map[string]any{}
	}
	if a.Opts.JSON {
		return a.writeJSON(map[string]any{"object": "list", "data": list.Data})
	}
	tw := a.newTabWriter()
	if *history {
		fmt.Fprintln(tw, "PROVIDER\tACCOUNT\tLIMIT\tREADINGS\tLAST READ\tLEFT")
		for _, h := range list.Data {
			lines, _ := h["lines"].([]any)
			for _, item := range lines {
				line, _ := item.(map[string]any)
				points, _ := line["points"].([]any)
				last, left := "-", "-"
				if len(points) > 0 {
					p, _ := points[len(points)-1].(map[string]any)
					last, left = fmt.Sprint(p["at"]), fmt.Sprintf("%v%%", p["left"])
				}
				fmt.Fprintf(tw, "%v\t%v\t%v\t%d\t%s\t%s\n", h["provider"], h["user"], line["name"], len(points), last, left)
			}
		}
		return tw.Flush()
	}
	fmt.Fprintln(tw, "CARD\tACCOUNT\tLIMIT\tLEFT\tRESETS")
	for _, c := range list.Data {
		if _, vm2api := c["account_tier"]; vm2api {
			printVM2APIQuotaCard(tw, c)
			continue
		}
		windows, _ := c["windows"].([]any)
		if balance, _ := c["balance"].(string); balance != "" {
			fmt.Fprintf(tw, "%v\t%v\tbalance\t%s\t-\n", c["name"], valueOr(c["user"], "-"), balance)
		}
		for _, item := range windows {
			w, _ := item.(map[string]any)
			if text, _ := w["text"].(bool); text {
				continue
			}
			left := "unlimited"
			if unlimited, _ := w["unlimited"].(bool); !unlimited {
				used, _ := w["used"].(float64)
				left = fmt.Sprintf("%.0f%%", 100-min(max(used, 0), 100))
			}
			fmt.Fprintf(tw, "%v\t%v\t%v\t%s\t%v\n", c["name"], valueOr(c["user"], "-"), w["name"], left, valueOr(w["resetsAt"], "-"))
		}
	}
	return tw.Flush()
}

// vm2apiQuotaWindows are the windows a VM2API quota card tells, by their field suffix.
var vm2apiQuotaWindows = []struct{ key, name string }{
	{"5h", "5 hours"}, {"7d", "7 days"}, {"7d_sonnet", "7 days · Sonnet"}, {"7d_oi", "7 days · Fable"},
}

// printVM2APIQuotaCard prints a VM2API slot's card: for each window it reports, the share left and the
// reset, which VM2API tells in Unix seconds.
func printVM2APIQuotaCard(tw io.Writer, c map[string]any) {
	card := fmt.Sprintf("VM2API · %v", valueOr(c["account_tier"], "-"))
	for _, w := range vm2apiQuotaWindows {
		used, ok := c["utilization_"+w.key].(float64)
		if !ok {
			continue
		}
		left := fmt.Sprintf("%.0f%%", 100-min(max(used*100, 0), 100))
		if status, _ := c["status_"+w.key].(string); status == "rejected" || status == "rate_limited" {
			left = "0%"
		}
		reset := "-"
		switch v := c["reset_"+w.key].(type) {
		case string:
			if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
				reset = time.Unix(n, 0).UTC().Format(time.RFC3339)
			} else if v != "" {
				reset = v
			}
		case float64:
			if v > 0 {
				reset = time.Unix(int64(v), 0).UTC().Format(time.RFC3339)
			}
		}
		fmt.Fprintf(tw, "%s\t-\t%s\t%s\t%s\n", card, w.name, left, reset)
	}
}

func valueOr(v any, empty string) any {
	if s, ok := v.(string); !ok || s == "" {
		return empty
	}
	return v
}

func (a *App) cmdRouteGroups(ctx context.Context, args []string) error {
	if len(args) == 0 || hasHelpFlag(args[:1]) {
		fmt.Fprintln(a.IO.Out, `Usage:
  agentslot route-groups list [--json]
  agentslot route-groups create --name <name> [--routing <routing>] [--stays <stays>] [--member <ins_id[:weight]> ...] [--json]
  agentslot route-groups update <rtg_...> --name <name> [--routing <routing>] [--stays <stays>] [--member <ins_id[:weight]> ...] [--json]
  agentslot route-groups delete <rtg_...> [--yes]

A route group routes the way the workspace's Magpie relay routes a routing group:
  --routing  smart (default; the member with quota to spare that renews soonest), order, usage, pace,
             drain, pace-drain, fast, rotate, weight (by each member's :weight)
  --stays    auto (default; while the member's cache is worth keeping), session, turn, off, strict
Members are given in order. --strategy priority|weighted_affinity is still read as order|weight.`)
		return nil
	}
	cc, err := a.controlClient(true)
	if err != nil {
		return err
	}
	switch args[0] {
	case "list", "ls":
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/route-groups", nil, &raw); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		list, _ := raw["route_groups"].([]any)
		tw := a.newTabWriter()
		fmt.Fprintln(tw, "ID\tNAME\tROUTING\tSTAYS\tMEMBERS")
		for _, item := range list {
			m, _ := item.(map[string]any)
			members, _ := m["members"].([]any)
			unreachable := 0
			for _, mem := range members {
				if mm, _ := mem.(map[string]any); mm["unreachable"] == true {
					unreachable++
				}
			}
			count := fmt.Sprint(len(members))
			if unreachable > 0 {
				count += fmt.Sprintf(" (%d unreachable)", unreachable)
			}
			fmt.Fprintf(tw, "%v\t%v\t%v\t%v\t%s\n", m["id"], m["name"], m["routing"], m["stays"], count)
		}
		return tw.Flush()

	case "create":
		body, err := parseRouteGroupFlags(args[1:])
		if err != nil {
			return err
		}
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodPost, "/api/v1/route-groups", body, &raw); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		if a.Opts.Quiet {
			fmt.Fprintln(a.IO.Out, raw["id"])
			return nil
		}
		fmt.Fprintf(a.IO.Out, "Created route group %v (%v, routing=%v, stays=%v).\n", raw["id"], raw["name"], raw["routing"], raw["stays"])
		return nil

	case "update":
		if len(args) < 2 {
			return usageErr("route group ID is required", "Usage: agentslot route-groups update rtg_... --name <name> --member ins_...")
		}
		id := args[1]
		body, err := parseRouteGroupFlags(args[2:])
		if err != nil {
			return err
		}
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodPut, "/api/v1/route-groups/"+url.PathEscape(id), body, &raw); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		fmt.Fprintf(a.IO.Out, "Updated route group %s.\n", id)
		return nil

	case "delete", "rm":
		if len(args) < 2 {
			return usageErr("route group ID is required", "Usage: agentslot route-groups delete rtg_... --yes")
		}
		id := args[1]
		if err := a.requireConfirmation("delete route group " + id); err != nil {
			return err
		}
		if _, err := cc.Do(ctx, http.MethodDelete, "/api/v1/route-groups/"+url.PathEscape(id), nil, nil); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(map[string]any{"deleted": true, "id": id})
		}
		fmt.Fprintf(a.IO.Out, "Deleted route group %s.\n", id)
		return nil

	default:
		return usageErr(fmt.Sprintf("unknown route-groups subcommand %q", args[0]), "Use list, create, update, or delete.")
	}
}

func parseRouteGroupFlags(args []string) (map[string]any, error) {
	fsFlags := flag.NewFlagSet("route-groups", flag.ContinueOnError)
	fsFlags.SetOutput(io.Discard)
	name := fsFlags.String("name", "", "Route group name")
	routingFlag := fsFlags.String("routing", "", "Routing: smart, order, usage, pace, drain, pace-drain, fast, rotate or weight")
	stays := fsFlags.String("stays", "", "How long a conversation keeps its member: auto, session, turn, off or strict")
	strategy := fsFlags.String("strategy", "", "Deprecated: priority (order) or weighted_affinity (weight)")
	var membersFlag stringSliceFlag
	fsFlags.Var(&membersFlag, "member", "Member instance ID or instance_id:weight (repeatable)")
	if err := fsFlags.Parse(args); err != nil {
		return nil, usageErr(err.Error(), "Run 'agentslot route-groups --help'.")
	}
	if strings.TrimSpace(*name) == "" {
		return nil, usageErr("--name is required", "")
	}
	members := make([]map[string]any, 0, len(membersFlag))
	for _, spec := range membersFlag {
		id, wStr, hasW := strings.Cut(strings.TrimSpace(spec), ":")
		item := map[string]any{"instance_id": id}
		if hasW {
			w, err := strconv.Atoi(wStr)
			if err != nil {
				return nil, usageErr(fmt.Sprintf("invalid member weight in %q", spec), "Format: ins_...:100")
			}
			item["weight"] = w
		}
		members = append(members, item)
	}
	body := map[string]any{"name": strings.TrimSpace(*name), "members": members}
	for key, v := range map[string]string{"routing": *routingFlag, "stays": *stays, "strategy": *strategy} {
		if v = strings.TrimSpace(v); v != "" {
			body[key] = v
		}
	}
	return body, nil
}

func (a *App) cmdAccessPoints(ctx context.Context, args []string) error {
	if len(args) == 0 || hasHelpFlag(args[:1]) {
		fmt.Fprintln(a.IO.Out, `Usage:
  agentslot access-points list [--json]
  agentslot access-points create --name <name> [--instance <ins_...> | --route-group <rtg_...>] [--max-concurrency <n>] [--save-key] [--json] [-q]
  agentslot access-points update <acp_...> --name <name> [--route-group <rtg_...>] [--max-concurrency <n>] [--json]
  agentslot access-points reveal <acp_...> [--save-key] [--json] [-q]
  agentslot access-points rotate <acp_...> [--yes] [--save-key] [--json] [-q]
  agentslot access-points revoke <acp_...> [--yes]
  agentslot access-points usage <acp_...> [--window 1h|24h|7d|30d|all] [--json]`)
		return nil
	}
	cc, err := a.controlClient(true)
	if err != nil {
		return err
	}
	switch args[0] {
	case "list", "ls":
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/access-points", nil, &raw); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		list, _ := raw["access_points"].([]any)
		tw := a.newTabWriter()
		fmt.Fprintln(tw, "ID\tNAME\tPREFIX\tREVEALABLE\tSTATUS")
		for _, item := range list {
			m, _ := item.(map[string]any)
			status := "active"
			if m["revoked_at"] != nil {
				status = "revoked"
			}
			fmt.Fprintf(tw, "%v\t%v\t%v...\t%v\t%s\n", m["id"], m["name"], m["token_prefix"], m["token_revealable"], status)
		}
		return tw.Flush()

	case "create":
		fsFlags := flag.NewFlagSet("access-points create", flag.ContinueOnError)
		fsFlags.SetOutput(io.Discard)
		name := fsFlags.String("name", "", "Access point name")
		instance := fsFlags.String("instance", "", "Instance ID to serve alone, instead of a route group")
		rg := fsFlags.String("route-group", "", "Default route group ID")
		maxConc := fsFlags.Int("max-concurrency", 0, "Optional concurrency limit")
		saveKey := fsFlags.Bool("save-key", false, "Save the returned asl_... token into local CLI credentials")
		if err := fsFlags.Parse(args[1:]); err != nil {
			return usageErr(err.Error(), "Run 'agentslot access-points --help'.")
		}
		if strings.TrimSpace(*name) == "" {
			return usageErr("--name is required", "")
		}
		body := map[string]any{"name": strings.TrimSpace(*name)}
		if strings.TrimSpace(*instance) != "" {
			if strings.TrimSpace(*rg) != "" {
				return usageErr("--instance and --route-group cannot be combined", "")
			}
			body["instance_id"] = strings.TrimSpace(*instance)
		}
		if strings.TrimSpace(*rg) != "" {
			body["default_route_group_id"] = strings.TrimSpace(*rg)
		}
		if *maxConc > 0 {
			body["max_concurrency"] = *maxConc
		}
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodPost, "/api/v1/access-points", body, &raw); err != nil {
			return err
		}
		if *saveKey {
			if tok, ok := raw["token"].(string); ok && tok != "" {
				creds := a.loadCredentials()
				creds.GatewayAPIKey = tok
				_ = a.saveCredentials(creds)
			}
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		if a.Opts.Quiet {
			fmt.Fprintln(a.IO.Out, raw["token"])
			return nil
		}
		fmt.Fprintf(a.IO.Out, "Created access point token (shown once):\n  %v\n", raw["token"])
		return nil

	case "update":
		if len(args) < 2 {
			return usageErr("access point ID is required", "Usage: agentslot access-points update acp_... --name <name>")
		}
		id := args[1]
		fsFlags := flag.NewFlagSet("access-points update", flag.ContinueOnError)
		fsFlags.SetOutput(io.Discard)
		name := fsFlags.String("name", "", "Access point name")
		rg := fsFlags.String("route-group", "", "Default route group ID")
		maxConc := fsFlags.Int("max-concurrency", 0, "Optional concurrency limit")
		if err := fsFlags.Parse(args[2:]); err != nil {
			return usageErr(err.Error(), "Run 'agentslot access-points --help'.")
		}
		if strings.TrimSpace(*name) == "" {
			return usageErr("--name is required", "")
		}
		body := map[string]any{"name": strings.TrimSpace(*name)}
		if strings.TrimSpace(*rg) != "" {
			body["default_route_group_id"] = strings.TrimSpace(*rg)
		}
		if *maxConc > 0 {
			body["max_concurrency"] = *maxConc
		}
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodPatch, "/api/v1/access-points/"+url.PathEscape(id), body, &raw); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		fmt.Fprintf(a.IO.Out, "Updated access point %s.\n", id)
		return nil

	case "reveal":
		if len(args) < 2 {
			return usageErr("access point ID is required", "Usage: agentslot access-points reveal acp_...")
		}
		id := args[1]
		fsFlags := flag.NewFlagSet("access-points reveal", flag.ContinueOnError)
		fsFlags.SetOutput(io.Discard)
		saveKey := fsFlags.Bool("save-key", false, "Save revealed asl_... token locally")
		_ = fsFlags.Parse(args[2:])
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodPost, "/api/v1/access-points/"+url.PathEscape(id)+"/reveal", nil, &raw); err != nil {
			return err
		}
		if *saveKey {
			if tok, ok := raw["token"].(string); ok && tok != "" {
				creds := a.loadCredentials()
				creds.GatewayAPIKey = tok
				_ = a.saveCredentials(creds)
			}
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		if a.Opts.Quiet {
			fmt.Fprintln(a.IO.Out, raw["token"])
			return nil
		}
		fmt.Fprintf(a.IO.Out, "Revealed access point token (shown once):\n  %v\n", raw["token"])
		return nil

	case "rotate":
		if len(args) < 2 {
			return usageErr("access point ID is required", "Usage: agentslot access-points rotate acp_... --yes")
		}
		id := args[1]
		fsFlags := flag.NewFlagSet("access-points rotate", flag.ContinueOnError)
		fsFlags.SetOutput(io.Discard)
		saveKey := fsFlags.Bool("save-key", false, "Save rotated asl_... token locally")
		_ = fsFlags.Parse(args[2:])
		if err := a.requireConfirmation("rotate token for access point " + id + " (old token stops working immediately)"); err != nil {
			return err
		}
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodPost, "/api/v1/access-points/"+url.PathEscape(id)+"/rotate", nil, &raw); err != nil {
			return err
		}
		if *saveKey {
			if tok, ok := raw["token"].(string); ok && tok != "" {
				creds := a.loadCredentials()
				creds.GatewayAPIKey = tok
				_ = a.saveCredentials(creds)
			}
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		if a.Opts.Quiet {
			fmt.Fprintln(a.IO.Out, raw["token"])
			return nil
		}
		fmt.Fprintf(a.IO.Out, "Rotated access point token (shown once):\n  %v\n", raw["token"])
		return nil

	case "revoke", "delete", "rm":
		if len(args) < 2 {
			return usageErr("access point ID is required", "Usage: agentslot access-points revoke acp_... --yes")
		}
		id := args[1]
		if err := a.requireConfirmation("revoke access point " + id); err != nil {
			return err
		}
		if _, err := cc.Do(ctx, http.MethodDelete, "/api/v1/access-points/"+url.PathEscape(id), nil, nil); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(map[string]any{"revoked": true, "id": id})
		}
		fmt.Fprintf(a.IO.Out, "Revoked access point %s.\n", id)
		return nil

	case "usage":
		if len(args) < 2 {
			return usageErr("access point ID is required", "Usage: agentslot access-points usage acp_... [--window 24h]")
		}
		return a.fetchUsage(ctx, cc, "/api/v1/access-points/"+url.PathEscape(args[1])+"/usage", args[2:])

	default:
		return usageErr(fmt.Sprintf("unknown access-points subcommand %q", args[0]), "Run 'agentslot access-points --help'.")
	}
}

func (a *App) cmdUsage(ctx context.Context, args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.IO.Out, `Usage:
  agentslot usage [--window 1h|24h|7d|30d|all] [--json]
  agentslot usage failures [--window 24h] [--error <name>] [--instance <ins_...>] [--access-point <acp_...>] [--limit 50] [--json]

usage reports request and token metrics with failures by error name, instance, access point and
model. usage failures lists failed requests, the latest first, with the provider's error message;
keys and email addresses in messages are masked, and failed requests are kept for 7 days.`)
		return nil
	}
	cc, err := a.controlClient(true)
	if err != nil {
		return err
	}
	if len(args) > 0 && args[0] == "failures" {
		return a.fetchUsageFailures(ctx, cc, args[1:])
	}
	return a.fetchUsage(ctx, cc, "/api/v1/usage", args)
}

// maxFailureMessageColumn bounds the message shown per failed request in text output.
const maxFailureMessageColumn = 100

func (a *App) fetchUsageFailures(ctx context.Context, cc *ControlClient, args []string) error {
	fsFlags := flag.NewFlagSet("usage failures", flag.ContinueOnError)
	fsFlags.SetOutput(io.Discard)
	window := fsFlags.String("window", "24h", "Time window: 1h, 24h, 7d, 30d, or all")
	errName := fsFlags.String("error", "", "Only failures of this name, such as rate_limit_error or http_503")
	instance := fsFlags.String("instance", "", "Only failures this instance answered")
	accessPoint := fsFlags.String("access-point", "", "Only failures of requests through this access point")
	limit := fsFlags.Int("limit", 50, "Failed requests to list, 1 to 200")
	if err := fsFlags.Parse(args); err != nil {
		return usageErr(err.Error(), "Run 'agentslot usage --help'.")
	}
	if fsFlags.NArg() > 0 {
		return usageErr(fmt.Sprintf("unexpected argument %q", fsFlags.Arg(0)), "Run 'agentslot usage --help'.")
	}
	switch *window {
	case "1h", "24h", "7d", "30d", "all":
	default:
		return usageErr(fmt.Sprintf("invalid --window %q", *window), "Use 1h, 24h, 7d, 30d, or all.")
	}
	if *limit < 1 || *limit > 200 {
		return usageErr(fmt.Sprintf("invalid --limit %d", *limit), "Use a limit between 1 and 200.")
	}
	q := url.Values{"window": {*window}, "limit": {strconv.Itoa(*limit)}}
	for name, v := range map[string]string{"error": *errName, "instance_id": *instance, "access_point_id": *accessPoint} {
		if v != "" {
			q.Set(name, v)
		}
	}
	var raw map[string]any
	if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/usage/failures?"+q.Encode(), nil, &raw); err != nil {
		return err
	}
	if a.Opts.JSON {
		return a.writeJSON(raw)
	}
	failures, _ := raw["failures"].([]any)
	fmt.Fprintf(a.IO.Out, "Failed requests (%s, kept %v days):\n", *window, raw["retention_days"])
	if len(failures) == 0 {
		fmt.Fprintln(a.IO.Out, "  None.")
		return nil
	}
	tw := tabwriter.NewWriter(a.IO.Out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "  TIME\tSTATUS\tERROR\tINSTANCE\tMODEL\tMESSAGE")
	for _, item := range failures {
		f, _ := item.(map[string]any)
		at, _ := f["at"].(string)
		if t, err := time.Parse(time.RFC3339Nano, at); err == nil {
			at = t.Local().Format("01-02 15:04:05")
		}
		msg, _ := f["message"].(string)
		if r := []rune(msg); len(r) > maxFailureMessageColumn {
			msg = string(r[:maxFailureMessageColumn]) + "…"
		}
		fmt.Fprintf(tw, "  %s\t%v\t%v\t%v\t%v\t%v\n", at, orDash(f["status"]), f["error"], orDash(f["instance_id"]), orDash(f["model"]), orDash(msg))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if more, _ := raw["has_more"].(bool); more {
		fmt.Fprintln(a.IO.Out, "  More failed requests match; raise --limit or narrow with --error, --instance or --access-point.")
	}
	return nil
}

func (a *App) fetchUsage(ctx context.Context, cc *ControlClient, path string, args []string) error {
	fsFlags := flag.NewFlagSet("usage", flag.ContinueOnError)
	fsFlags.SetOutput(io.Discard)
	window := fsFlags.String("window", "24h", "Time window: 1h, 24h, 7d, 30d, or all")
	if err := fsFlags.Parse(args); err != nil {
		return usageErr(err.Error(), "Use --window 1h, 24h, 7d, 30d, or all.")
	}
	switch *window {
	case "1h", "24h", "7d", "30d", "all":
	default:
		return usageErr(fmt.Sprintf("invalid --window %q", *window), "Use 1h, 24h, 7d, 30d, or all.")
	}
	var raw map[string]any
	if _, err := cc.Do(ctx, http.MethodGet, path+"?window="+url.QueryEscape(*window), nil, &raw); err != nil {
		return err
	}
	if a.Opts.JSON {
		return a.writeJSON(raw)
	}
	totals, _ := raw["totals"].(map[string]any)
	hit := "-"
	if rate, ok := totals["cache_hit_rate"].(float64); ok {
		hit = fmt.Sprintf("%.1f%%", rate*100)
	}
	var failed float64
	errs, _ := totals["errors"].(map[string]any)
	for _, v := range errs {
		n, _ := v.(float64)
		failed += n
	}
	fmt.Fprintf(a.IO.Out, "Usage (%s):\n  Requests   : %v (%v succeeded, %v canceled, %v failed)\n  Input Tok  : %v\n  Output Tok : %v\n  Cache Read : %v (hit rate %s)\n",
		*window, totals["requests"], totals["successes"], totals["canceled"], failed, totals["input_tokens"], totals["output_tokens"], totals["cache_read_tokens"], hit)
	sources, _ := raw["error_sources"].([]any)
	if len(sources) == 0 {
		return nil
	}
	const shown = 10
	fmt.Fprintln(a.IO.Out, "Failures by source:")
	tw := tabwriter.NewWriter(a.IO.Out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "  ERROR\tCOUNT\tINSTANCE\tACCESS POINT\tMODEL\tLAST")
	for _, item := range sources[:min(len(sources), shown)] {
		s, _ := item.(map[string]any)
		last, _ := s["last_at"].(string)
		if t, err := time.Parse(time.RFC3339Nano, last); err == nil {
			last = t.Local().Format("01-02 15:04")
		}
		fmt.Fprintf(tw, "  %v\t%v\t%v\t%v\t%v\t%s\n", s["error"], s["count"], orDash(s["instance_id"]), orDash(s["access_point_id"]), orDash(s["model"]), last)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if len(sources) > shown {
		fmt.Fprintf(a.IO.Out, "  ... %d more; --json lists them all.\n", len(sources)-shown)
	}
	return nil
}

func (a *App) cmdRoutes(ctx context.Context, args []string) error {
	if len(args) == 0 || hasHelpFlag(args[:1]) {
		fmt.Fprintln(a.IO.Out, `Usage: agentslot routes live [--json]

Shows the requests the gateway is routing now and those it finished in the last ten
minutes. Use --json for recorded attempt details, including outcome categories and timings.`)
		return nil
	}
	if args[0] != "live" {
		return usageErr(fmt.Sprintf("unknown routes subcommand %q", args[0]), "Run 'agentslot routes --help'.")
	}
	if len(args) > 1 {
		return usageErr(fmt.Sprintf("unexpected argument %q", args[1]), "Run 'agentslot routes --help'.")
	}
	cc, err := a.controlClient(true)
	if err != nil {
		return err
	}
	var raw map[string]any
	if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/routes/live", nil, &raw); err != nil {
		return err
	}
	if a.Opts.JSON {
		return a.writeJSON(raw)
	}
	switch raw["state"] {
	case "not_ready":
		fmt.Fprintln(a.IO.Out, "Live routes are not available yet: create a managed instance and sign it in.")
		return nil
	case "unsupported":
		fmt.Fprintln(a.IO.Out, "Live routes are not supported in this workspace yet.")
		return nil
	}
	routes, _ := raw["routes"].([]any)
	fmt.Fprintf(a.IO.Out, "Live routes (%v going, state %v):\n", raw["active"], raw["state"])
	if ids, _ := raw["unreachable_instance_ids"].([]any); len(ids) > 0 {
		names := make([]string, len(ids))
		for i, id := range ids {
			names[i] = fmt.Sprint(id)
		}
		fmt.Fprintf(a.IO.Out, "  Not reachable by the relay, left out of route groups: %s\n", strings.Join(names, ", "))
	}
	if len(routes) == 0 {
		fmt.Fprintln(a.IO.Out, "  No requests in the last ten minutes.")
		return nil
	}
	tw := tabwriter.NewWriter(a.IO.Out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "  STARTED\tPHASE\tTRY\tINSTANCE\tMODEL\tSTATUS\tTTFT\tDURATION")
	for _, item := range routes {
		r, _ := item.(map[string]any)
		started, _ := r["started_at"].(string)
		if t, err := time.Parse(time.RFC3339Nano, started); err == nil {
			started = t.Local().Format("15:04:05")
		}
		fmt.Fprintf(tw, "  %s\t%v\t%v\t%v\t%v\t%v\t%s\t%s\n", started, r["phase"], r["attempt"], orDash(r["instance_id"]), orDash(r["model"]),
			orDash(r["status"]), msOrDash(r["ttft_ms"]), msOrDash(r["duration_ms"]))
	}
	return tw.Flush()
}

func orDash(v any) any {
	if v == nil || v == "" {
		return "-"
	}
	return v
}

func msOrDash(v any) string {
	if ms, ok := v.(float64); ok && ms > 0 {
		return fmt.Sprintf("%.0fms", ms)
	}
	return "-"
}

func (a *App) cmdBilling(ctx context.Context, args []string) error {
	if len(args) > 0 && hasHelpFlag(args[:1]) {
		fmt.Fprintln(a.IO.Out, `Usage:
  agentslot billing [get] [--json]
  agentslot billing checkout --tier pro|basic [--units 1] [--method crypto|card] [--network <id> --asset <symbol>] [--instance <ins_...>] [--json]
  agentslot billing order <chk_...> [--json]
  agentslot billing redeem <code> [--json]
  agentslot billing redeem --code-stdin [--json]

Seats are sold as one-month units, not tied to a city. Creating a pro or basic instance redeems one;
renewing an instance redeems more. Stablecoins (--method crypto, the default when available) are paid
to an address derived for the order; billing get lists the accepted networks and tokens. --instance
renews that instance with the bought months as soon as they are paid.

billing redeem redeems a redemption code: the workspace receives the code's one-month seats, which
work like bought seats. Case, spaces and hyphens in the code are ignored. Owners and admins only.`)
		return nil
	}
	cc, err := a.controlClient(true)
	if err != nil {
		return err
	}
	sub := "get"
	rest := args
	if len(args) > 0 {
		sub = args[0]
		rest = args[1:]
	}
	switch sub {
	case "get", "status":
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/billing", nil, &raw); err != nil {
			return err
		}
		return a.writeJSON(raw)

	case "checkout":
		fsFlags := flag.NewFlagSet("billing checkout", flag.ContinueOnError)
		fsFlags.SetOutput(io.Discard)
		tier := fsFlags.String("tier", "", "Seat tier: pro or basic")
		units := fsFlags.Int("units", 1, "Number of one-month seats (1-100)")
		method := fsFlags.String("method", "", "Payment method: crypto (recommended) or card")
		network := fsFlags.String("network", "", "Stablecoin network, for example tron or base")
		asset := fsFlags.String("asset", "", "Stablecoin token, for example USDT or USDC")
		instance := fsFlags.String("instance", "", "Renew this instance (ins_...) with the bought months")
		const usage = "Usage: agentslot billing checkout --tier pro --units 1 --method crypto --network tron --asset USDT"
		if err := fsFlags.Parse(rest); err != nil {
			return usageErr(err.Error(), usage)
		}
		if *tier != "pro" && *tier != "basic" && strings.TrimSpace(*instance) == "" {
			return usageErr("--tier must be pro or basic", usage)
		}
		if *method != "" && *method != "crypto" && *method != "card" {
			return usageErr("--method must be crypto or card", usage)
		}
		body := map[string]any{"units": *units}
		for k, v := range map[string]string{"tier": *tier, "method": *method, "network": *network, "asset": strings.ToUpper(*asset),
			"instance_id": *instance} {
			if v = strings.TrimSpace(v); v != "" {
				body[k] = v
			}
		}
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodPost, "/api/v1/checkouts", body, &raw); err != nil {
			return err
		}
		orderID, _ := raw["order_id"].(string)
		checkoutURL, _ := raw["checkout_url"].(string)
		if strings.HasPrefix(checkoutURL, "/") {
			// A stablecoin order is paid by transfer; its instructions come from the order.
			var order map[string]any
			if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/checkouts/"+url.PathEscape(orderID), nil, &order); err != nil {
				return err
			}
			if a.Opts.JSON {
				return a.writeJSON(order)
			}
			return a.printOrder(order)
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		fmt.Fprintf(a.IO.Out, "Order %s\nCheckout URL:\n  %s\n", orderID, checkoutURL)
		return nil

	case "order":
		if len(rest) < 1 {
			return usageErr("order ID is required", "Usage: agentslot billing order chk_...")
		}
		var order map[string]any
		if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/checkouts/"+url.PathEscape(rest[0]), nil, &order); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(order)
		}
		return a.printOrder(order)

	case "redeem":
		fsFlags := flag.NewFlagSet("billing redeem", flag.ContinueOnError)
		fsFlags.SetOutput(io.Discard)
		fromStdin := fsFlags.Bool("code-stdin", false, "Read the redemption code from stdin")
		const usage = "Usage: agentslot billing redeem <code>   or   printf '%s' \"$CODE\" | agentslot billing redeem --code-stdin"
		if err := fsFlags.Parse(rest); err != nil {
			return usageErr(err.Error(), usage)
		}
		code := strings.Join(fsFlags.Args(), "")
		if *fromStdin {
			if code != "" {
				return usageErr("give the code either as an argument or on stdin, not both", usage)
			}
			raw, err := io.ReadAll(io.LimitReader(a.IO.In, 4096))
			if err != nil {
				return err
			}
			code = strings.TrimSpace(string(raw))
		}
		if code == "" {
			return usageErr("a redemption code is required", usage)
		}
		var redeemed map[string]any
		if _, err := cc.Do(ctx, http.MethodPost, "/api/v1/redemptions", map[string]any{"code": code}, &redeemed); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(redeemed)
		}
		fmt.Fprintf(a.IO.Out, "Redeemed: %v one-month %v seat(s) added to the workspace.\n", redeemed["units"], redeemed["tier"])
		fmt.Fprintln(a.IO.Out, "Create an instance with them, or renew one with: agentslot instances renew <ins_...> --months <n>")
		return nil

	default:
		return usageErr(fmt.Sprintf("unknown billing subcommand %q", sub), "Use get, checkout, order or redeem.")
	}
}

// printOrder prints a checkout order and, for a stablecoin order, what to send where.
func (a *App) printOrder(order map[string]any) error {
	fmt.Fprintf(a.IO.Out, "Order %v: %v one-month %v seat(s), %v\n", order["id"], order["units"], order["tier"], order["status"])
	c, ok := order["crypto"].(map[string]any)
	if !ok {
		return nil
	}
	fmt.Fprintf(a.IO.Out, "Send exactly %v %v on %v to:\n  %v\n", c["amount"], c["asset"], c["network_label"], c["address"])
	fmt.Fprintf(a.IO.Out, "Received so far: %v %v (%v). Pay before %v.\n", c["received"], c["asset"], c["status"], c["pay_before"])
	fmt.Fprintf(a.IO.Out, "Check progress with: agentslot billing order %v\n", order["id"])
	return nil
}

func (a *App) cmdNotifications(ctx context.Context, args []string) error {
	if len(args) > 0 && hasHelpFlag(args[:1]) {
		fmt.Fprintln(a.IO.Out, "Usage:\n  agentslot notifications [list] [--json]\n  agentslot notifications read")
		return nil
	}
	cc, err := a.controlClient(true)
	if err != nil {
		return err
	}
	sub := "list"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "list", "ls":
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/notifications", nil, &raw); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		list, _ := raw["notifications"].([]any)
		fmt.Fprintf(a.IO.Out, "Unread: %v\n", raw["unread"])
		for _, item := range list {
			m, _ := item.(map[string]any)
			fmt.Fprintf(a.IO.Out, "- [%v] %v: %v\n", m["kind"], m["title"], m["body"])
		}
		return nil
	case "read":
		if _, err := cc.Do(ctx, http.MethodPost, "/api/v1/notifications/read", nil, nil); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(map[string]any{"ok": true})
		}
		fmt.Fprintln(a.IO.Out, "Marked all notifications as read.")
		return nil
	default:
		return usageErr(fmt.Sprintf("unknown notifications subcommand %q", sub), "Use list or read.")
	}
}

func (a *App) cmdSettings(ctx context.Context, args []string) error {
	if len(args) > 0 && hasHelpFlag(args[:1]) {
		fmt.Fprintln(a.IO.Out, "Usage:\n  agentslot settings [get] [--json]\n  agentslot settings update [--workspace-name <name>] [--email-notifications true|false] [--json]")
		return nil
	}
	cc, err := a.controlClient(true)
	if err != nil {
		return err
	}
	sub := "get"
	rest := args
	if len(args) > 0 {
		sub = args[0]
		rest = args[1:]
	}
	switch sub {
	case "get":
		var raw map[string]any
		if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/settings", nil, &raw); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(raw)
		}
		fmt.Fprintf(a.IO.Out, "Workspace Name     : %v\nEmail Notifications: %v\n", raw["workspace_name"], raw["email_notifications"])
		return nil

	case "update":
		fsFlags := flag.NewFlagSet("settings update", flag.ContinueOnError)
		fsFlags.SetOutput(io.Discard)
		wsName := fsFlags.String("workspace-name", "", "Workspace display name")
		emailNotif := fsFlags.String("email-notifications", "", "true or false")
		if err := fsFlags.Parse(rest); err != nil {
			return usageErr(err.Error(), "Usage: agentslot settings update [--workspace-name <name>] [--email-notifications true|false]")
		}
		var current struct {
			WorkspaceName      string `json:"workspace_name"`
			EmailNotifications bool   `json:"email_notifications"`
		}
		if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/settings", nil, &current); err != nil {
			return err
		}
		if strings.TrimSpace(*wsName) != "" {
			current.WorkspaceName = strings.TrimSpace(*wsName)
		}
		if strings.TrimSpace(*emailNotif) != "" {
			b, err := strconv.ParseBool(strings.TrimSpace(*emailNotif))
			if err != nil {
				return usageErr("--email-notifications must be true or false", "")
			}
			current.EmailNotifications = b
		}
		var updated map[string]any
		if _, err := cc.Do(ctx, http.MethodPut, "/api/v1/settings", map[string]any{
			"workspace_name":      current.WorkspaceName,
			"email_notifications": current.EmailNotifications,
		}, &updated); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(updated)
		}
		fmt.Fprintf(a.IO.Out, "Updated settings: workspace=%v, email_notifications=%v\n", updated["workspace_name"], updated["email_notifications"])
		return nil

	default:
		return usageErr(fmt.Sprintf("unknown settings subcommand %q", sub), "Use get or update.")
	}
}

// changeAccountClass changes the account class of a cloud instance, or lists the classes it can
// change to when none is named.
func (a *App) changeAccountClass(ctx context.Context, cc *ControlClient, id string, args []string) error {
	fsFlags := flag.NewFlagSet("instances change-class", flag.ContinueOnError)
	fsFlags.SetOutput(io.Discard)
	class := fsFlags.String("class", "", "Account class: claude_gemini, codex_copilot or api_key")
	allowIPChange := fsFlags.Bool("allow-ip-change", false, "Let the instance move to another outbound IP of its city when its own cannot take the class")
	if err := fsFlags.Parse(args); err != nil {
		return usageErr(err.Error(), "Run 'agentslot instances --help'.")
	}
	path := "/api/v1/instances/" + url.PathEscape(id) + "/account-class"
	switch strings.TrimSpace(*class) {
	case "":
		var info struct {
			AccountClass        *string `json:"account_class"`
			ErasesCredential    bool    `json:"erases_credential"`
			AvailableAt         *string `json:"available_at"`
			IPChangeAvailableAt *string `json:"ip_change_available_at"`
			Options             []struct {
				AccountClass string `json:"account_class"`
				Available    bool   `json:"available"`
				Reason       string `json:"reason,omitempty"`
				KeepsIP      bool   `json:"keeps_ip"`
			} `json:"options"`
		}
		if _, err := cc.Do(ctx, http.MethodGet, path, nil, &info); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(info)
		}
		tw := a.newTabWriter()
		fmt.Fprintln(tw, "CLASS\tAVAILABLE\tOUTBOUND IP")
		for _, o := range info.Options {
			available, ip := "yes", "kept"
			if !o.Available {
				available, ip = "no ("+o.Reason+")", "-"
			} else if !o.KeepsIP {
				ip = "changes (--allow-ip-change)"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\n", o.AccountClass, available, ip)
		}
		return tw.Flush()
	case "claude_gemini", "codex_copilot", "api_key":
	default:
		return usageErr("--class must be claude_gemini, codex_copilot, or api_key",
			"Example: agentslot instances change-class ins_... --class codex_copilot --yes")
	}
	if err := a.requireConfirmation("change instance " + id + " to " + strings.TrimSpace(*class) + ", erasing its credentials, sign-in and data"); err != nil {
		return err
	}
	var raw map[string]any
	if _, err := cc.Do(ctx, http.MethodPost, path, map[string]any{"account_class": strings.TrimSpace(*class), "allow_ip_change": *allowIPChange}, &raw); err != nil {
		return err
	}
	if a.Opts.JSON {
		return a.writeJSON(raw)
	}
	fmt.Fprintf(a.IO.Out, "Changed instance %s to %s; set its credential once it is ready (state=%v).\n", id, strings.TrimSpace(*class), raw["display_state"])
	return nil
}
