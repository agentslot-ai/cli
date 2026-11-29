package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

func (a *App) cmdAuth(ctx context.Context, args []string) error {
	if len(args) == 0 || hasHelpFlag(args[:1]) {
		_, _ = io.WriteString(a.IO.Out, `Usage:
  agentslot auth login [--no-browser] [--start-only] [--poll <device_code>] [--token-stdin] [--name <client-name>]
  agentslot auth status [--json]
  agentslot auth logout [--revoke]
  agentslot auth tokens list [--json]
  agentslot auth tokens create --name <name> [--expires-days <n>] [--json]
  agentslot auth tokens revoke <pat_...> [--yes]

Examples:
  agentslot auth login
  agentslot auth login --no-browser --start-only --json
  printf '%s' "$AGENTSLOT_TOKEN" | agentslot auth login --token-stdin
`)
		return nil
	}
	switch args[0] {
	case "login":
		return a.cmdAuthLogin(ctx, args[1:])
	case "status", "whoami":
		return a.cmdAuthStatus(ctx, args[1:])
	case "logout":
		return a.cmdAuthLogout(ctx, args[1:])
	case "tokens", "token":
		return a.cmdAuthTokens(ctx, args[1:])
	default:
		return usageErr(fmt.Sprintf("unknown auth subcommand %q", args[0]), "Use login, status, logout, or tokens.")
	}
}

type cliAuthStartResp struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURL         string `json:"verification_url"`
	VerificationURLComplete string `json:"verification_url_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

type cliAuthPollResp struct {
	Status      string `json:"status"`
	Interval    int    `json:"interval,omitempty"`
	Token       string `json:"token,omitempty"`
	TokenPrefix string `json:"token_prefix,omitempty"`
	APIToken    *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"api_token,omitempty"`
	User *struct {
		ID          string `json:"id"`
		Email       string `json:"email"`
		DisplayName string `json:"display_name"`
	} `json:"user,omitempty"`
	Tenant *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Role string `json:"role"`
	} `json:"tenant,omitempty"`
	GatewayURL string `json:"gateway_url,omitempty"`
}

func (a *App) cmdAuthLogin(ctx context.Context, args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.IO.Out, `Usage: agentslot auth login [flags]

Sign in to the AgentSlot control plane using either:
  1. Browser device-code authorization (default; works headless with --no-browser)
  2. Existing Personal API Token via stdin (--token-stdin)

Flags:
  --no-browser          Do not auto-open a browser window; print the login URL and code
  --start-only          Start device flow and immediately return device_code + verification_url_complete
  --poll <device_code>  Poll an existing device_code (add --wait to keep polling until approved)
  --wait                Keep polling when used with --poll
  --token-stdin         Read an aslp_... Personal API Token from stdin and save it
  --name <label>        Client label shown on the approval screen (default: hostname)
  --timeout <dur>       Maximum wait time for device approval (default: 10m)`)
		return nil
	}
	fsFlags := flag.NewFlagSet("auth login", flag.ContinueOnError)
	fsFlags.SetOutput(io.Discard)
	noBrowser := fsFlags.Bool("no-browser", false, "Do not launch a browser automatically")
	startOnly := fsFlags.Bool("start-only", false, "Start device flow and exit immediately with verification URL and device_code")
	pollCode := fsFlags.String("poll", "", "Poll an existing device_code")
	waitPoll := fsFlags.Bool("wait", false, "Wait for approval when using --poll")
	tokenStdin := fsFlags.Bool("token-stdin", false, "Read aslp_... token from stdin")
	clientName := fsFlags.String("name", "", "Client label displayed in console")
	timeout := fsFlags.Duration("timeout", 10*time.Minute, "Max wait timeout for browser approval")
	if err := fsFlags.Parse(args); err != nil {
		return usageErr(err.Error(), "Run 'agentslot auth login --help'.")
	}

	// Mode 1: Direct PAT via stdin.
	if *tokenStdin {
		raw, err := io.ReadAll(io.LimitReader(a.IO.In, 4096))
		if err != nil {
			return err
		}
		tok := strings.TrimSpace(string(raw))
		if !strings.HasPrefix(tok, "aslp_") {
			return usageErr("stdin does not contain a valid aslp_... Personal API Token",
				"Create a token in Console -> Settings -> CLI 与 API 令牌 and pipe it into --token-stdin.")
		}
		return a.verifyAndSavePAT(ctx, tok)
	}

	cc, err := a.controlClient(false)
	if err != nil {
		return err
	}

	// Mode 2: Poll an existing device_code.
	if strings.TrimSpace(*pollCode) != "" {
		return a.pollDeviceAuth(ctx, cc, strings.TrimSpace(*pollCode), 3*time.Second, *timeout, *waitPoll)
	}

	// Mode 3: Start a new device authorization request.
	label := strings.TrimSpace(*clientName)
	if label == "" {
		if host, err := os.Hostname(); err == nil && host != "" {
			label = "agentslot-cli (" + host + ")"
		} else {
			label = "agentslot-cli"
		}
	}
	var started cliAuthStartResp
	if _, err := cc.Do(ctx, http.MethodPost, "/api/auth/cli/start", map[string]any{
		"client_name": label,
	}, &started); err != nil {
		return err
	}

	if *startOnly {
		if a.Opts.JSON {
			return a.writeJSON(started)
		}
		fmt.Fprintf(a.IO.Out, "Verification URL : %s\n", started.VerificationURLComplete)
		fmt.Fprintf(a.IO.Out, "Verification Code: %s\n", started.UserCode)
		fmt.Fprintf(a.IO.Out, "Device Code      : %s\n", started.DeviceCode)
		fmt.Fprintf(a.IO.Out, "\nAfter approving in the browser, run:\n  agentslot auth login --poll %s --wait\n", started.DeviceCode)
		return nil
	}

	// Present instructions on stderr when --json so stdout remains pure JSON on completion.
	promptWriter := a.IO.Out
	if a.Opts.JSON {
		promptWriter = a.IO.Err
	}
	fmt.Fprintf(promptWriter, "Open this URL in your browser to authorize AgentSlot CLI:\n  %s\n\nVerification code: %s\n",
		started.VerificationURLComplete, started.UserCode)

	if !*noBrowser && !a.Opts.NoInput {
		if err := a.openBrowser(started.VerificationURLComplete); err == nil {
			fmt.Fprintln(promptWriter, "Browser opened. Waiting for approval...")
		} else {
			fmt.Fprintln(promptWriter, "Waiting for approval...")
		}
	} else {
		fmt.Fprintln(promptWriter, "Waiting for approval...")
	}

	interval := time.Duration(started.Interval) * time.Second
	if interval < time.Second {
		interval = 3 * time.Second
	}
	waitDur := *timeout
	if started.ExpiresIn > 0 && time.Duration(started.ExpiresIn)*time.Second < waitDur {
		waitDur = time.Duration(started.ExpiresIn) * time.Second
	}
	return a.pollDeviceAuth(ctx, cc, started.DeviceCode, interval, waitDur, true)
}

func (a *App) pollDeviceAuth(ctx context.Context, cc *ControlClient, deviceCode string, interval, timeout time.Duration, keepWaiting bool) error {
	deadline := a.IO.Now().Add(timeout)
	for {
		var polled cliAuthPollResp
		_, err := cc.Do(ctx, http.MethodPost, "/api/auth/cli/poll", map[string]any{
			"device_code": deviceCode,
		}, &polled)
		if err != nil {
			return err
		}
		if polled.Status == "approved" && polled.Token != "" {
			creds := a.loadCredentials()
			creds.ManagementToken = polled.Token
			creds.TokenPrefix = polled.TokenPrefix
			if polled.APIToken != nil {
				creds.TokenID = polled.APIToken.ID
			}
			if polled.User != nil {
				creds.UserEmail = polled.User.Email
			}
			if polled.Tenant != nil {
				creds.TenantID = polled.Tenant.ID
				creds.TenantName = polled.Tenant.Name
			}
			if polled.GatewayURL != "" {
				creds.GatewayURL = polled.GatewayURL
			}
			if err := a.saveCredentials(creds); err != nil {
				return err
			}
			if a.Opts.APIURL != "" {
				cfg := a.loadConfig()
				cfg.APIURL = a.resolveAPIURL()
				if polled.GatewayURL != "" {
					cfg.GatewayURL = polled.GatewayURL
				}
				_ = a.saveConfig(cfg)
			}
			if a.Opts.JSON {
				return a.writeJSON(map[string]any{
					"authenticated": true,
					"token_prefix":  creds.TokenPrefix,
					"token_id":      creds.TokenID,
					"user":          polled.User,
					"tenant":        polled.Tenant,
					"gateway_url":   a.resolveGatewayURL(),
				})
			}
			fmt.Fprintf(a.IO.Out, "Signed in as %s (workspace: %s, token: %s...).\n", creds.UserEmail, creds.TenantName, creds.TokenPrefix)
			return nil
		}
		if !keepWaiting {
			if a.Opts.JSON {
				return a.writeJSON(map[string]any{"status": "pending", "interval": polled.Interval})
			}
			fmt.Fprintln(a.IO.Out, "Authorization is still pending. Approve it in your browser and run poll again.")
			return nil
		}
		if !a.IO.Now().Before(deadline) {
			return &CLIError{
				Code:     "login_timeout",
				Message:  "Timed out waiting for browser authorization.",
				ExitCode: ExitConflict,
				Hint:     "Run 'agentslot auth login' again to generate a fresh verification code.",
			}
		}
		sleepDur := interval
		if polled.Interval > 0 {
			sleepDur = time.Duration(polled.Interval) * time.Second
		}
		if err := a.IO.Sleep(ctx, sleepDur); err != nil {
			return err
		}
	}
}

func (a *App) verifyAndSavePAT(ctx context.Context, tok string) error {
	cc := &ControlClient{
		BaseURL: a.resolveAPIURL(),
		Token:   tok,
		HTTP:    a.httpClient(30 * time.Second),
	}
	var me struct {
		User struct {
			ID          string `json:"id"`
			Email       string `json:"email"`
			DisplayName string `json:"display_name"`
		} `json:"user"`
		Tenant struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Role string `json:"role"`
		} `json:"tenant"`
		GatewayURL string `json:"gateway_url"`
	}
	if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/me", nil, &me); err != nil {
		return err
	}
	creds := a.loadCredentials()
	creds.ManagementToken = tok
	creds.TokenPrefix = tok
	if len(creds.TokenPrefix) > 12 {
		creds.TokenPrefix = creds.TokenPrefix[:12]
	}
	creds.TokenID = ""
	creds.UserEmail = me.User.Email
	creds.TenantID = me.Tenant.ID
	creds.TenantName = me.Tenant.Name
	if me.GatewayURL != "" {
		creds.GatewayURL = me.GatewayURL
	}
	if err := a.saveCredentials(creds); err != nil {
		return err
	}
	if a.Opts.JSON {
		return a.writeJSON(map[string]any{
			"authenticated": true,
			"token_prefix":  creds.TokenPrefix,
			"user":          me.User,
			"tenant":        me.Tenant,
			"gateway_url":   a.resolveGatewayURL(),
		})
	}
	fmt.Fprintf(a.IO.Out, "Saved token %s... for %s (workspace: %s).\n", creds.TokenPrefix, me.User.Email, me.Tenant.Name)
	return nil
}

func (a *App) openBrowser(rawURL string) error {
	if a.IO.OpenURL != nil {
		return a.IO.OpenURL(rawURL)
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return errors.New("refusing to open non-http URL")
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", rawURL)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	default:
		cmd = exec.Command("xdg-open", rawURL)
	}
	return cmd.Start()
}

func (a *App) cmdAuthStatus(ctx context.Context, args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.IO.Out, "Usage: agentslot auth status [--json]\n\nVerify and display the active AgentSlot CLI identity.")
		return nil
	}
	tok, src := a.resolveManagementToken()
	if tok == "" {
		if a.Opts.JSON {
			return a.writeJSON(map[string]any{
				"authenticated": false,
				"api_url":       a.resolveAPIURL(),
				"gateway_url":   a.resolveGatewayURL(),
			})
		}
		fmt.Fprintln(a.IO.Out, "Not signed in. Run 'agentslot auth login' or set AGENTSLOT_TOKEN.")
		return nil
	}
	cc, err := a.controlClient(true)
	if err != nil {
		return err
	}
	var me map[string]any
	if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/me", nil, &me); err != nil {
		return err
	}
	prefix := tok
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}
	if a.Opts.JSON {
		me["authenticated"] = true
		me["token_source"] = src
		me["token_prefix"] = prefix
		me["api_url"] = cc.BaseURL
		return a.writeJSON(me)
	}
	userMap, _ := me["user"].(map[string]any)
	tenantMap, _ := me["tenant"].(map[string]any)
	fmt.Fprintf(a.IO.Out, "Signed in : %v (%v)\n", userMap["email"], userMap["display_name"])
	fmt.Fprintf(a.IO.Out, "Workspace : %v (%v, role=%v)\n", tenantMap["name"], tenantMap["id"], tenantMap["role"])
	fmt.Fprintf(a.IO.Out, "Token     : %s... (%s)\n", prefix, src)
	fmt.Fprintf(a.IO.Out, "API URL   : %s\n", cc.BaseURL)
	fmt.Fprintf(a.IO.Out, "Gateway   : %v\n", me["gateway_url"])
	return nil
}

func (a *App) cmdAuthLogout(ctx context.Context, args []string) error {
	fsFlags := flag.NewFlagSet("auth logout", flag.ContinueOnError)
	fsFlags.SetOutput(io.Discard)
	revoke := fsFlags.Bool("revoke", false, "Also revoke the stored Personal API Token on the server")
	if err := fsFlags.Parse(args); err != nil {
		return usageErr(err.Error(), "Usage: agentslot auth logout [--revoke]")
	}
	creds := a.loadCredentials()
	revokedServer := false
	if *revoke && creds.TokenID != "" && creds.ManagementToken != "" {
		cc := &ControlClient{
			BaseURL: a.resolveAPIURL(),
			Token:   creds.ManagementToken,
			HTTP:    a.httpClient(15 * time.Second),
		}
		if _, err := cc.Do(ctx, http.MethodDelete, "/api/v1/api-tokens/"+url.PathEscape(creds.TokenID), nil, nil); err == nil {
			revokedServer = true
		}
	}
	if err := a.deleteCredentials(); err != nil {
		return err
	}
	if a.Opts.JSON {
		return a.writeJSON(map[string]any{
			"logged_out":     true,
			"revoked_server": revokedServer,
		})
	}
	if revokedServer {
		fmt.Fprintln(a.IO.Out, "Logged out and revoked the CLI Personal API Token on the server.")
	} else {
		fmt.Fprintln(a.IO.Out, "Cleared local AgentSlot CLI credentials.")
	}
	return nil
}

func (a *App) cmdAuthTokens(ctx context.Context, args []string) error {
	if len(args) == 0 || hasHelpFlag(args[:1]) {
		fmt.Fprintln(a.IO.Out, `Usage:
  agentslot auth tokens list [--json]
  agentslot auth tokens create --name <name> [--expires-days <1..365>] [--json] [-q]
  agentslot auth tokens revoke <pat_...> [--yes]`)
		return nil
	}
	cc, err := a.controlClient(true)
	if err != nil {
		return err
	}
	switch args[0] {
	case "list", "ls":
		var resp struct {
			APITokens []struct {
				ID          string  `json:"id"`
				Name        string  `json:"name"`
				TokenPrefix string  `json:"token_prefix"`
				CreatedAt   string  `json:"created_at"`
				LastUsedAt  *string `json:"last_used_at"`
				ExpiresAt   *string `json:"expires_at"`
				RevokedAt   *string `json:"revoked_at"`
			} `json:"api_tokens"`
		}
		if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/api-tokens", nil, &resp); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(resp)
		}
		if len(resp.APITokens) == 0 {
			fmt.Fprintln(a.IO.Out, "No Personal API Tokens found.")
			return nil
		}
		tw := a.newTabWriter()
		fmt.Fprintln(tw, "ID\tNAME\tPREFIX\tSTATUS\tLAST USED")
		for _, t := range resp.APITokens {
			status := "active"
			if t.RevokedAt != nil {
				status = "revoked"
			}
			lastUsed := "-"
			if t.LastUsedAt != nil {
				lastUsed = *t.LastUsedAt
			}
			fmt.Fprintf(tw, "%s\t%s\t%s...\t%s\t%s\n", t.ID, t.Name, t.TokenPrefix, status, lastUsed)
		}
		return tw.Flush()

	case "create":
		fsFlags := flag.NewFlagSet("auth tokens create", flag.ContinueOnError)
		fsFlags.SetOutput(io.Discard)
		name := fsFlags.String("name", "", "Token display name")
		expiresDays := fsFlags.Int("expires-days", 0, "Optional expiry in days (1-365; 0 = never)")
		if err := fsFlags.Parse(args[1:]); err != nil {
			return usageErr(err.Error(), "Usage: agentslot auth tokens create --name <name> [--expires-days 90]")
		}
		if strings.TrimSpace(*name) == "" {
			return usageErr("--name is required", "Example: agentslot auth tokens create --name ci-agent --expires-days 90")
		}
		body := map[string]any{"name": strings.TrimSpace(*name)}
		if *expiresDays > 0 {
			body["expires_in_days"] = *expiresDays
		}
		var resp map[string]any
		if _, err := cc.Do(ctx, http.MethodPost, "/api/v1/api-tokens", body, &resp); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(resp)
		}
		if a.Opts.Quiet {
			fmt.Fprintln(a.IO.Out, resp["token"])
			return nil
		}
		fmt.Fprintf(a.IO.Out, "Created Personal API Token (shown once):\n  %v\n", resp["token"])
		return nil

	case "revoke", "delete", "rm":
		if len(args) < 2 {
			return usageErr("token ID is required", "Usage: agentslot auth tokens revoke pat_... --yes")
		}
		id := strings.TrimSpace(args[1])
		if err := a.requireConfirmation(fmt.Sprintf("revoke API token %s", id)); err != nil {
			return err
		}
		if _, err := cc.Do(ctx, http.MethodDelete, "/api/v1/api-tokens/"+url.PathEscape(id), nil, nil); err != nil {
			return err
		}
		if a.Opts.JSON {
			return a.writeJSON(map[string]any{"revoked": true, "id": id})
		}
		fmt.Fprintf(a.IO.Out, "Revoked API token %s.\n", id)
		return nil

	default:
		return usageErr(fmt.Sprintf("unknown auth tokens subcommand %q", args[0]), "Use list, create, or revoke.")
	}
}
