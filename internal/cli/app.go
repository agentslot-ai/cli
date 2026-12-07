// Package cli implements the AgentSlot CLI (cmd/agentslot).
//
// It is designed for both developers and autonomous coding agents: every command supports
// structured --json output, deterministic exit codes, non-interactive safety, offline platform
// discovery from embedded config/ and skills/, gateway diagnostics, local client config setup,
// and full control-plane management via Personal API Tokens (aslp_...).
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"text/tabwriter"
	"time"
)

// Version is stamped at build time via -ldflags "-X github.com/agentslot-ai/cli/internal/cli.Version=...".
var Version = "dev"

const (
	DefaultSiteURL    = "https://agentslot.ai"
	DefaultAPIURL     = "https://app.agentslot.ai"
	DefaultGatewayURL = "https://api.agentslot.dev"
)

// Deterministic exit codes for scripts and coding agents.
const (
	ExitOK       = 0
	ExitRuntime  = 1
	ExitUsage    = 2
	ExitAuth     = 3
	ExitNotFound = 4
	ExitConflict = 5
)

// CLIError represents a structured, actionable error returned by a command.
type CLIError struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	ExitCode   int    `json:"exit_code"`
	Hint       string `json:"hint,omitempty"`
	HTTPStatus int    `json:"http_status,omitempty"`
}

func (e *CLIError) Error() string { return e.Message }

func usageErr(msg, hint string) error {
	return &CLIError{Code: "invalid_arguments", Message: msg, ExitCode: ExitUsage, Hint: hint}
}

func authErr(code, msg, hint string) error {
	if code == "" {
		code = "unauthenticated"
	}
	return &CLIError{Code: code, Message: msg, ExitCode: ExitAuth, Hint: hint}
}

// IO holds streams and environment overrides (injectable in tests).
type IO struct {
	In        io.Reader
	Out       io.Writer
	Err       io.Writer
	IsTTY     bool
	ConfigDir string
	HomeDir   string
	WorkDir   string
	HTTP      *http.Client
	Now       func() time.Time
	Sleep     func(context.Context, time.Duration) error
	OpenURL   func(string) error
}

// DefaultIO returns production OS-backed IO streams.
func DefaultIO() IO {
	fi, err := os.Stdin.Stat()
	isTTY := err == nil && (fi.Mode()&os.ModeCharDevice) != 0
	return IO{
		In:    os.Stdin,
		Out:   os.Stdout,
		Err:   os.Stderr,
		IsTTY: isTTY,
	}
}

// GlobalOptions holds global CLI flags accepted before or after any subcommand.
type GlobalOptions struct {
	JSON        bool
	Quiet       bool
	Yes         bool
	NoInput     bool
	APIURL      string
	GatewayURL  string
	Token       string
	APIKey      string
	InsecureTLS bool
}

// App is an initialized CLI invocation.
type App struct {
	IO   IO
	Opts GlobalOptions
}

// Run executes the CLI and returns its process exit code.
func Run(ctx context.Context, args []string, ioCfg IO) int {
	if ioCfg.Out == nil {
		ioCfg.Out = os.Stdout
	}
	if ioCfg.Err == nil {
		ioCfg.Err = os.Stderr
	}
	if ioCfg.In == nil {
		ioCfg.In = os.Stdin
	}
	if ioCfg.Now == nil {
		ioCfg.Now = time.Now
	}
	if ioCfg.Sleep == nil {
		ioCfg.Sleep = func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-t.C:
				return nil
			}
		}
	}

	opts, rest, err := extractGlobalFlags(args)
	app := &App{IO: ioCfg, Opts: opts}
	if !ioCfg.IsTTY {
		app.Opts.NoInput = true
	}
	if err != nil {
		return app.handleError(err)
	}
	if len(rest) == 0 || rest[0] == "-h" || rest[0] == "--help" || rest[0] == "help" {
		if len(rest) > 1 && rest[0] == "help" {
			return app.handleError(app.dispatch(ctx, append(rest[1:], "--help")))
		}
		app.printRootHelp()
		return ExitOK
	}
	if err := app.dispatch(ctx, rest); err != nil {
		return app.handleError(err)
	}
	return ExitOK
}

// extractGlobalFlags strips global flags from anywhere in args while preserving subcommand flags.
func extractGlobalFlags(args []string) (GlobalOptions, []string, error) {
	var opts GlobalOptions
	rest := make([]string, 0, len(args))
	passthrough := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if passthrough {
			rest = append(rest, arg)
			continue
		}
		if arg == "--" {
			passthrough = true
			rest = append(rest, arg)
			continue
		}
		takeVal := func(name string) (string, error) {
			if i+1 >= len(args) {
				return "", usageErr(fmt.Sprintf("flag %s requires a value", name), "")
			}
			i++
			return args[i], nil
		}
		switch {
		case arg == "--json":
			opts.JSON = true
		case arg == "-q" || arg == "--quiet":
			opts.Quiet = true
		case arg == "-y" || arg == "--yes":
			opts.Yes = true
		case arg == "--no-input" || arg == "--non-interactive":
			opts.NoInput = true
		case arg == "--insecure":
			opts.InsecureTLS = true
		case arg == "--api":
			v, err := takeVal("--api")
			if err != nil {
				return opts, nil, err
			}
			opts.APIURL = v
		case strings.HasPrefix(arg, "--api="):
			opts.APIURL = strings.TrimPrefix(arg, "--api=")
		case arg == "--gateway":
			v, err := takeVal("--gateway")
			if err != nil {
				return opts, nil, err
			}
			opts.GatewayURL = v
		case strings.HasPrefix(arg, "--gateway="):
			opts.GatewayURL = strings.TrimPrefix(arg, "--gateway=")
		case arg == "--token":
			v, err := takeVal("--token")
			if err != nil {
				return opts, nil, err
			}
			opts.Token = v
		case strings.HasPrefix(arg, "--token="):
			opts.Token = strings.TrimPrefix(arg, "--token=")
		case arg == "--api-key":
			v, err := takeVal("--api-key")
			if err != nil {
				return opts, nil, err
			}
			opts.APIKey = v
		case strings.HasPrefix(arg, "--api-key="):
			opts.APIKey = strings.TrimPrefix(arg, "--api-key=")
		default:
			rest = append(rest, arg)
		}
	}
	return opts, rest, nil
}

func (a *App) dispatch(ctx context.Context, args []string) error {
	cmd, sub := args[0], args[1:]
	switch cmd {
	case "version", "--version", "-v":
		return a.cmdVersion()
	case "info":
		return a.cmdInfo(sub)
	case "guide":
		return a.cmdGuide(sub)
	case "errors":
		return a.cmdErrors(sub)
	case "schema":
		return a.cmdSchema(sub)
	case "skill", "skills":
		return a.cmdSkill(sub)
	case "models":
		return a.cmdModels(ctx, sub)
	case "ping", "test":
		return a.cmdPing(ctx, sub)
	case "doctor":
		return a.cmdDoctor(ctx, sub)
	case "setup":
		return a.cmdSetup(ctx, sub)
	case "auth":
		return a.cmdAuth(ctx, sub)
	case "overview", "status":
		return a.cmdOverview(ctx, sub)
	case "regions":
		return a.cmdRegions(ctx, sub)
	case "connectors":
		return a.cmdConnectors(ctx, sub)
	case "instances", "instance":
		return a.cmdInstances(ctx, sub)
	case "route-groups", "route-group", "rg":
		return a.cmdRouteGroups(ctx, sub)
	case "access-points", "access-point", "ap":
		return a.cmdAccessPoints(ctx, sub)
	case "usage":
		return a.cmdUsage(ctx, sub)
	case "routes":
		return a.cmdRoutes(ctx, sub)
	case "billing":
		return a.cmdBilling(ctx, sub)
	case "notifications":
		return a.cmdNotifications(ctx, sub)
	case "settings":
		return a.cmdSettings(ctx, sub)
	default:
		return usageErr(fmt.Sprintf("unknown command %q", cmd), "Run 'agentslot --help' or 'agentslot schema' to see available commands.")
	}
}

func (a *App) handleError(err error) int {
	var ce *CLIError
	if !errors.As(err, &ce) {
		ce = &CLIError{
			Code:     "runtime_error",
			Message:  err.Error(),
			ExitCode: ExitRuntime,
		}
	}
	if ce.ExitCode == 0 {
		ce.ExitCode = ExitRuntime
	}
	if a.Opts.JSON {
		_ = writeJSONOut(a.IO.Err, map[string]any{"error": ce})
	} else {
		fmt.Fprintf(a.IO.Err, "Error (%s): %s\n", ce.Code, ce.Message)
		if ce.Hint != "" {
			fmt.Fprintf(a.IO.Err, "Hint: %s\n", ce.Hint)
		}
	}
	return ce.ExitCode
}

func (a *App) writeJSON(v any) error {
	return writeJSONOut(a.IO.Out, v)
}

func writeJSONOut(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func (a *App) newTabWriter() *tabwriter.Writer {
	return tabwriter.NewWriter(a.IO.Out, 0, 2, 2, ' ', 0)
}

func (a *App) cmdVersion() error {
	if a.Opts.JSON {
		return a.writeJSON(map[string]any{
			"name":    "agentslot",
			"version": Version,
		})
	}
	fmt.Fprintf(a.IO.Out, "agentslot %s\n", Version)
	return nil
}

func (a *App) printRootHelp() {
	fmt.Fprintf(a.IO.Out, `AgentSlot CLI (%s) — isolated BYOK AI API key hosting & unified inference gateway

Usage:
  agentslot <command> [subcommand] [flags]

Discovery & Agent Skills (no login required):
  info            Show platform overview, endpoints, protocols, and seat tiers
  guide           Print quickstart and agent integration guide
  errors [type]   Inspect gateway error catalog and resolution steps
  schema          Emit machine-readable JSON catalog of all CLI commands
  skill           List, inspect, or install the official AgentSlot Agent Skill

Gateway & Local Client Setup (uses AGENTSLOT_API_KEY or saved config):
  doctor          Check CLI, auth, gateway connectivity, models, and local tools
  models          List available models through the gateway (/v1/models)
  ping            Test gateway health, token validity, and optional inference probe
  setup <client>  Print or safely write config for Claude Code, Codex, OpenCode, Cursor, SDKs

Control Plane Management (requires 'agentslot auth login' or AGENTSLOT_TOKEN):
  auth            Sign in via browser device code, inspect session, or manage API tokens (aslp_)
  overview        Show workspace seat quotas, onboarding progress, and alerts (alias: status)
  regions         List sellable city regions, inventory stock, and seat quotas
  connectors      List supported connector types
  instances       Manage cloud and self-hosted instances (create, wait, set-key, bridge-rotate)
  route-groups    Manage multi-instance failover route groups
  access-points   Manage gateway access point tokens (asl_...)
  usage           Inspect workspace request and token metrics
  routes          Watch requests as the gateway routes them (routes live)
  billing         Inspect one-month seats, buy them with stablecoins or card, or redeem a code
  notifications   List or mark account notifications as read
  settings        View or update workspace name and email notification settings

Global Flags:
  --json               Emit structured JSON on stdout (and JSON errors on stderr)
  --api <url>          Control plane origin (env: AGENTSLOT_API, default: %s)
  --gateway <url>      Inference gateway URL (env: AGENTSLOT_GATEWAY_URL, default: %s)
  --token <aslp_...>   Control plane Personal API Token (env: AGENTSLOT_TOKEN)
  --api-key <asl_...>  Gateway Access Point token (env: AGENTSLOT_API_KEY)
  --yes, -y            Confirm destructive operations without prompting
  --no-input           Disable interactive prompts (auto-enabled when non-TTY)
  --quiet, -q          Output minimal values (IDs or tokens) when supported

Run 'agentslot <command> --help' for command details.
`, Version, DefaultAPIURL, DefaultGatewayURL)
}

func hasHelpFlag(args []string) bool {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			return true
		}
		if a == "--" {
			return false
		}
	}
	return false
}
