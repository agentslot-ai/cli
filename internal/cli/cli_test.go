package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentslot-ai/cli/internal/cli"
)

func runCLI(t *testing.T, ioCfg cli.IO, args ...string) (int, string, string) {
	t.Helper()
	var out, errBuf bytes.Buffer
	ioCfg.Out = &out
	ioCfg.Err = &errBuf
	if ioCfg.ConfigDir == "" {
		ioCfg.ConfigDir = filepath.Join(t.TempDir(), "config")
	}
	if ioCfg.HomeDir == "" {
		ioCfg.HomeDir = t.TempDir()
	}
	if ioCfg.WorkDir == "" {
		ioCfg.WorkDir = t.TempDir()
	}
	if ioCfg.Sleep == nil {
		ioCfg.Sleep = func(context.Context, time.Duration) error { return nil }
	}
	code := cli.Run(context.Background(), args, ioCfg)
	return code, out.String(), errBuf.String()
}

func TestOfflineDiscoveryCommands(t *testing.T) {
	// info --json
	code, out, errOut := runCLI(t, cli.IO{}, "info", "--json")
	if code != cli.ExitOK {
		t.Fatalf("info --json exited %d: %s", code, errOut)
	}
	var info map[string]any
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		t.Fatalf("info json invalid: %v\n%s", err, out)
	}
	if info["product"] != "AgentSlot" {
		t.Fatalf("unexpected product: %v", info["product"])
	}

	// schema
	code, out, errOut = runCLI(t, cli.IO{}, "schema")
	if code != cli.ExitOK {
		t.Fatalf("schema exited %d: %s", code, errOut)
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(out), &schema); err != nil {
		t.Fatalf("schema json invalid: %v", err)
	}
	cmds, _ := schema["commands"].([]any)
	if len(cmds) < 15 {
		t.Fatalf("expected >=15 commands in schema, got %d", len(cmds))
	}

	// errors --json
	code, out, errOut = runCLI(t, cli.IO{}, "errors", "invalid_token", "--json")
	if code != cli.ExitOK {
		t.Fatalf("errors invalid_token exited %d: %s", code, errOut)
	}
	if !strings.Contains(out, "invalid_token") {
		t.Fatalf("expected invalid_token in output: %s", out)
	}

	// guide
	code, out, _ = runCLI(t, cli.IO{}, "guide")
	if code != cli.ExitOK || !strings.Contains(out, "agentslot auth login") {
		t.Fatalf("guide failed: code=%d out=%s", code, out)
	}
}

func TestSkillCommands(t *testing.T) {
	// list
	code, out, errOut := runCLI(t, cli.IO{}, "skill", "list", "--json")
	if code != cli.ExitOK {
		t.Fatalf("skill list failed: %d %s", code, errOut)
	}
	var listed struct {
		Skills []struct {
			Name  string   `json:"name"`
			Files []string `json:"files"`
		} `json:"skills"`
	}
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Skills) != 1 || listed.Skills[0].Name != "agentslot" || len(listed.Skills[0].Files) < 5 {
		t.Fatalf("unexpected skills list: %+v", listed.Skills)
	}

	// show reference
	code, out, errOut = runCLI(t, cli.IO{}, "skill", "show", "agentslot", "--ref", "references/cli.md")
	if code != cli.ExitOK || !strings.Contains(out, "agentslot auth login") {
		t.Fatalf("skill show ref failed: %d %s", code, errOut)
	}

	// install into project dir
	workDir := t.TempDir()
	code, out, errOut = runCLI(t, cli.IO{WorkDir: workDir}, "skill", "install", "--target", "all", "--scope", "project", "--json")
	if code != cli.ExitOK {
		t.Fatalf("skill install failed: %d %s", code, errOut)
	}
	for _, rel := range []string{
		".agents/skills/agentslot/SKILL.md",
		".claude/skills/agentslot/SKILL.md",
		".claude/skills/agentslot/references/clients.md",
		".cursor/skills/agentslot/SKILL.md",
		".opencode/skills/agentslot/SKILL.md",
	} {
		if _, err := os.Stat(filepath.Join(workDir, rel)); err != nil {
			t.Fatalf("expected installed file %s: %v", rel, err)
		}
	}
}

func TestSetupMergingSafelyPreservesExistingConfig(t *testing.T) {
	home := t.TempDir()
	work := t.TempDir()

	// Seed existing ~/.claude/settings.json with unrelated fields.
	claudePath := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(claudePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claudePath, []byte(`{"theme":"dark","env":{"CUSTOM_FLAG":"1"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Dry run must NOT modify file.
	code, out, errOut := runCLI(t, cli.IO{HomeDir: home, WorkDir: work},
		"setup", "claude-code", "--api-key", "asl_test1234567890abcdef", "--dry-run", "--json")
	if code != cli.ExitOK {
		t.Fatalf("setup claude-code dry-run failed: %d %s", code, errOut)
	}
	if strings.Contains(out, "asl_test1234567890abcdef") {
		t.Fatalf("dry-run should mask raw secret by default:\n%s", out)
	}

	// Write must merge without losing theme or CUSTOM_FLAG.
	code, _, errOut = runCLI(t, cli.IO{HomeDir: home, WorkDir: work},
		"setup", "claude-code", "--api-key", "asl_test1234567890abcdef", "--write")
	if code != cli.ExitOK {
		t.Fatalf("setup claude-code write failed: %d %s", code, errOut)
	}
	raw, err := os.ReadFile(claudePath)
	if err != nil {
		t.Fatal(err)
	}
	var merged map[string]any
	if err := json.Unmarshal(raw, &merged); err != nil {
		t.Fatal(err)
	}
	if merged["theme"] != "dark" {
		t.Fatalf("existing theme lost: %+v", merged)
	}
	envMap := merged["env"].(map[string]any)
	if envMap["CUSTOM_FLAG"] != "1" || envMap["ANTHROPIC_AUTH_TOKEN"] != "asl_test1234567890abcdef" {
		t.Fatalf("unexpected merged env: %+v", envMap)
	}

	// Codex TOML upsert preserves other sections.
	codexPath := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(codexPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(codexPath, []byte("model = \"gpt-5\"\n\n[profiles.fast]\napproval_policy = \"never\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errOut = runCLI(t, cli.IO{HomeDir: home, WorkDir: work}, "setup", "codex", "--write")
	if code != cli.ExitOK {
		t.Fatalf("setup codex write failed: %d %s", code, errOut)
	}
	codexRaw, _ := os.ReadFile(codexPath)
	if !strings.Contains(string(codexRaw), "[profiles.fast]") || !strings.Contains(string(codexRaw), "[model_providers.agentslot]") {
		t.Fatalf("unexpected codex config:\n%s", string(codexRaw))
	}

	// OpenCode JSON merge.
	code, _, errOut = runCLI(t, cli.IO{HomeDir: home, WorkDir: work}, "setup", "opencode", "--model", "claude-sonnet-4-5", "--write")
	if code != cli.ExitOK {
		t.Fatalf("setup opencode write failed: %d %s", code, errOut)
	}
	ocRaw, err := os.ReadFile(filepath.Join(work, "opencode.json"))
	if err != nil || !strings.Contains(string(ocRaw), "claude-sonnet-4-5") || !strings.Contains(string(ocRaw), "{env:AGENTSLOT_API_KEY}") {
		t.Fatalf("unexpected opencode.json: %v\n%s", err, string(ocRaw))
	}
}

func TestGatewayModelsPingAndDoctor(t *testing.T) {
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("AgentSlot-Request-Id", "req_test_123")
		switch r.URL.Path {
		case "/healthz":
			_, _ = w.Write([]byte("ok"))
		case "/v1/models":
			if r.Header.Get("Authorization") != "Bearer asl_validtoken" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"type":"invalid_token","message":"bad key"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"claude-sonnet-4-5","owned_by":"anthropic"}]}`))
		case "/v1/chat/completions":
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer gw.Close()

	// models --json
	code, out, errOut := runCLI(t, cli.IO{HTTP: gw.Client()},
		"models", "--gateway", gw.URL, "--api-key", "asl_validtoken", "--json")
	if code != cli.ExitOK || !strings.Contains(out, "claude-sonnet-4-5") {
		t.Fatalf("models failed: code=%d out=%s err=%s", code, out, errOut)
	}

	// invalid token -> exit 3
	code, _, errOut = runCLI(t, cli.IO{HTTP: gw.Client()},
		"models", "--gateway", gw.URL, "--api-key", "asl_wrong", "--json")
	if code != cli.ExitAuth || !strings.Contains(errOut, "invalid_token") {
		t.Fatalf("expected ExitAuth (3), got %d err=%s", code, errOut)
	}

	// ping with inference probe
	code, out, errOut = runCLI(t, cli.IO{HTTP: gw.Client()},
		"ping", "--gateway", gw.URL, "--api-key", "asl_validtoken", "--model", "claude-sonnet-4-5", "--json")
	if code != cli.ExitOK || !strings.Contains(out, `"probe_reply": "OK"`) {
		t.Fatalf("ping failed: code=%d out=%s err=%s", code, out, errOut)
	}

	// doctor --json
	code, out, errOut = runCLI(t, cli.IO{HTTP: gw.Client()},
		"doctor", "--gateway", gw.URL, "--api-key", "asl_validtoken", "--json")
	if code != cli.ExitOK || !strings.Contains(out, `"gateway_health"`) {
		t.Fatalf("doctor failed: code=%d out=%s err=%s", code, out, errOut)
	}
}

func TestAuthDeviceFlowAndControlPlaneCommands(t *testing.T) {
	polls := 0
	var gotTestSecret string
	var confirmedTestID string

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/auth/cli/start":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_code":               "dev_code_123",
				"user_code":                 "ABCD-EFGH",
				"verification_url":          "https://app.agentslot.ai/cli-auth",
				"verification_url_complete": "https://app.agentslot.ai/cli-auth?code=ABCD-EFGH",
				"expires_in":                600,
				"interval":                  1,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/auth/cli/poll":
			polls++
			if polls == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "pending", "interval": 1})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":       "approved",
				"token":        "aslp_abcdefghijklmnopqrstuvwxyz234567",
				"token_prefix": "aslp_abcdefg",
				"api_token":    map[string]any{"id": "pat_aaaaaaaaaaaaaaaaaaaaaaaaaa", "name": "CLI"},
				"user":         map[string]any{"id": "usr_1", "email": "dev@example.com", "display_name": "Dev"},
				"tenant":       map[string]any{"id": "tnt_1", "name": "Acme", "role": "owner"},
				"gateway_url":  "https://api.agentslot.dev",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/me":
			if r.Header.Get("Authorization") != "Bearer aslp_abcdefghijklmnopqrstuvwxyz234567" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"code":"unauthenticated","message":"nope"}}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user":        map[string]any{"id": "usr_1", "email": "dev@example.com", "display_name": "Dev"},
				"tenant":      map[string]any{"id": "tnt_1", "name": "Acme", "role": "owner"},
				"csrf_token":  "",
				"gateway_url": "https://api.agentslot.dev",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/instances/ins_test/credentials/test":
			var req struct {
				Secret   string `json:"secret"`
				Provider string `json:"provider"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			gotTestSecret = req.Secret
			_ = json.NewEncoder(w).Encode(map[string]any{
				"test_id":          "tst_99",
				"fingerprint":      "...7890",
				"probe_latency_ms": 80,
				"models":           []map[string]any{{"id": "claude-sonnet-4-5"}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/instances/ins_test/credentials/confirm":
			var req struct {
				TestID string `json:"test_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			confirmedTestID = req.TestID
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                     "ins_test",
				"display_state":          "ready",
				"credential_fingerprint": "...7890",
				"model_count":            1,
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/api-tokens/pat_aaaaaaaaaaaaaaaaaaaaaaaaaa":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()

	cfgDir := filepath.Join(t.TempDir(), "agentslot")
	baseIO := cli.IO{ConfigDir: cfgDir, HTTP: api.Client()}

	// 1. Device login polls twice and stores credentials.json (0600).
	code, out, errOut := runCLI(t, baseIO, "auth", "login", "--api", api.URL, "--no-browser", "--json")
	if code != cli.ExitOK || !strings.Contains(out, `"authenticated": true`) {
		t.Fatalf("auth login failed: code=%d out=%s err=%s", code, out, errOut)
	}
	fi, err := os.Stat(filepath.Join(cfgDir, "credentials.json"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("credentials.json mode = %v err = %v, want 0600", fi, err)
	}

	// 2. auth status picks up stored token.
	code, out, errOut = runCLI(t, baseIO, "auth", "status", "--api", api.URL, "--json")
	if code != cli.ExitOK || !strings.Contains(out, "dev@example.com") {
		t.Fatalf("auth status failed: code=%d out=%s err=%s", code, out, errOut)
	}

	// 3. instances set-key reads secret safely from stdin and runs test -> confirm.
	stdinIO := baseIO
	stdinIO.In = strings.NewReader("sk-ant-secret-7890\n")
	code, out, errOut = runCLI(t, stdinIO, "instances", "set-key", "ins_test", "--api", api.URL, "--provider", "anthropic", "--api-key-stdin", "--json")
	if code != cli.ExitOK || gotTestSecret != "sk-ant-secret-7890" || confirmedTestID != "tst_99" {
		t.Fatalf("set-key failed: code=%d secret=%q testID=%q out=%s err=%s", code, gotTestSecret, confirmedTestID, out, errOut)
	}

	// 4. auth logout --revoke revokes server token and removes credentials file.
	code, out, errOut = runCLI(t, baseIO, "auth", "logout", "--api", api.URL, "--revoke", "--json")
	if code != cli.ExitOK || !strings.Contains(out, `"revoked_server": true`) {
		t.Fatalf("auth logout failed: code=%d out=%s err=%s", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "credentials.json")); !os.IsNotExist(err) {
		t.Fatalf("expected credentials.json removed, err=%v", err)
	}
}

func TestBillingCryptoCheckoutAndInstanceSeats(t *testing.T) {
	var checkout map[string]any
	var renewMonths float64
	var refreshed bool
	var changedClass map[string]any
	var redeemedCode string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/checkouts":
			_ = json.NewDecoder(r.Body).Decode(&checkout)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"order_id": "chk_c1", "checkout_url": "/billing/orders/chk_c1"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/checkouts/chk_c1":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "chk_c1", "tier": "pro", "units": 2, "status": "pending",
				"crypto": map[string]any{"network": "tron", "network_label": "TRON (TRC20)", "asset": "USDT", "address": "TXyz",
					"amount": "38", "received": "0", "status": "awaiting", "pay_before": "2026-12-04T10:00:00Z"}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/instances/ins_a/renew":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			renewMonths, _ = body["months"].(float64)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "ins_a", "seat": map[string]any{"period_end": "2027-02-10T08:00:00Z"}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/instances/ins_a/refresh":
			refreshed = true
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "ins_a", "display_state": "awaiting_credentials"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/instances/ins_a/account-class":
			_ = json.NewEncoder(w).Encode(map[string]any{"account_class": "claude_gemini", "erases_credential": true, "available_at": nil,
				"ip_change_available_at": nil, "options": []map[string]any{
					{"account_class": "claude_gemini", "available": false, "reason": "current", "keeps_ip": true},
					{"account_class": "codex_copilot", "available": true, "keeps_ip": false},
					{"account_class": "api_key", "available": true, "keeps_ip": true}}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/instances/ins_a/account-class":
			_ = json.NewDecoder(r.Body).Decode(&changedClass)
			if changedClass["allow_ip_change"] != true {
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "ip_change_required", "message": "Allow it."}})
				return
			}
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "ins_a", "account_class": "codex_copilot", "display_state": "awaiting_credentials"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/redemptions":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			redeemedCode, _ = body["code"].(string)
			if redeemedCode == "USED-CODE" {
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "redemption_used_up", "message": "Used up."}})
				return
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "rdm_1", "tier": "basic", "units": 3, "code_hint": "F2HN", "redeemed_at": "2026-12-04T10:00:00Z"})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/instances/ins_a":
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "not_deletable", "message": "Cloud instances stay with their seat."}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()
	baseIO := cli.IO{HTTP: api.Client()}
	auth := []string{"--api", api.URL, "--token", "aslp_testtoken"}

	code, out, errOut := runCLI(t, baseIO, append([]string{"billing", "checkout", "--tier", "pro", "--units", "2",
		"--method", "crypto", "--network", "tron", "--asset", "usdt"}, auth...)...)
	if code != cli.ExitOK || checkout["network"] != "tron" || checkout["asset"] != "USDT" || checkout["units"] != float64(2) ||
		!strings.Contains(out, "Send exactly 38 USDT") || !strings.Contains(out, "TXyz") {
		t.Fatalf("billing checkout: code=%d body=%v out=%q err=%q", code, checkout, out, errOut)
	}
	if code, _, _ = runCLI(t, baseIO, append([]string{"billing", "checkout", "--tier", "pro", "--method", "paypal"}, auth...)...); code != cli.ExitUsage {
		t.Fatalf("unknown method: code=%d, want usage error", code)
	}

	// A redemption code is read from stdin as well as from the argument list.
	stdinIO := baseIO
	stdinIO.In = strings.NewReader("k7qm-3xtr-9bwa-f2hn\n")
	code, out, errOut = runCLI(t, stdinIO, append([]string{"billing", "redeem", "--code-stdin"}, auth...)...)
	if code != cli.ExitOK || redeemedCode != "k7qm-3xtr-9bwa-f2hn" || !strings.Contains(out, "3 one-month basic seat(s)") {
		t.Fatalf("billing redeem: code=%d sent=%q out=%q err=%q", code, redeemedCode, out, errOut)
	}
	code, _, errOut = runCLI(t, baseIO, append([]string{"billing", "redeem", "USED-CODE", "--json"}, auth...)...)
	if code != cli.ExitConflict || !strings.Contains(errOut, "redemption_used_up") {
		t.Fatalf("billing redeem a used code: code=%d err=%q", code, errOut)
	}
	if code, _, _ = runCLI(t, baseIO, append([]string{"billing", "redeem"}, auth...)...); code != cli.ExitUsage {
		t.Fatalf("billing redeem without a code: code=%d, want usage error", code)
	}

	code, out, errOut = runCLI(t, baseIO, append([]string{"instances", "renew", "ins_a", "--months", "2"}, auth...)...)
	if code != cli.ExitOK || renewMonths != 2 || !strings.Contains(out, "2027-02-10") {
		t.Fatalf("instances renew: code=%d months=%v out=%q err=%q", code, renewMonths, out, errOut)
	}

	code, _, errOut = runCLI(t, baseIO, append([]string{"instances", "refresh", "ins_a", "--yes"}, auth...)...)
	if code != cli.ExitOK || !refreshed {
		t.Fatalf("instances refresh: code=%d err=%q", code, errOut)
	}

	// Without a class, change-class lists what each involves; a change asks first and names a new IP.
	code, out, errOut = runCLI(t, baseIO, append([]string{"instances", "change-class", "ins_a"}, auth...)...)
	if code != cli.ExitOK || changedClass != nil || !strings.Contains(out, "no (current)") || !strings.Contains(out, "changes (--allow-ip-change)") {
		t.Fatalf("instances change-class without a class: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, _, _ = runCLI(t, baseIO, append([]string{"instances", "change-class", "ins_a", "--class", "claude", "--yes"}, auth...)...); code != cli.ExitUsage {
		t.Fatalf("instances change-class to an unknown class: code=%d", code)
	}
	if code, _, _ = runCLI(t, baseIO, append([]string{"instances", "change-class", "ins_a", "--class", "codex_copilot", "--no-input"}, auth...)...); code == cli.ExitOK || changedClass != nil {
		t.Fatalf("instances change-class without confirmation: code=%d sent=%v", code, changedClass)
	}
	code, _, errOut = runCLI(t, baseIO, append([]string{"instances", "change-class", "ins_a", "--class", "codex_copilot", "--yes", "--json"}, auth...)...)
	if code != cli.ExitConflict || !strings.Contains(errOut, "ip_change_required") {
		t.Fatalf("instances change-class that needs another IP: code=%d err=%q", code, errOut)
	}
	code, _, errOut = runCLI(t, baseIO, append([]string{"instances", "change-class", "ins_a", "--class", "codex_copilot", "--allow-ip-change", "--yes"}, auth...)...)
	if code != cli.ExitOK || changedClass["account_class"] != "codex_copilot" {
		t.Fatalf("instances change-class: code=%d sent=%v err=%q", code, changedClass, errOut)
	}

	// Cloud instances are not deleted: the conflict comes back with its structured code.
	code, _, errOut = runCLI(t, baseIO, append([]string{"instances", "delete", "ins_a", "--yes", "--json"}, auth...)...)
	if code != cli.ExitConflict || !strings.Contains(errOut, "not_deletable") {
		t.Fatalf("instances delete of a cloud instance: code=%d err=%s", code, errOut)
	}
}

func TestConnectorsAndAllowlistedInstanceCreate(t *testing.T) {
	var createdConnector, createdClass string
	allowVM2API := true
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/connectors":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"connectors": []map[string]any{
					{"type": "managed", "label": "Managed", "authorization": "api_key", "offered": true, "multi_provider": true},
					{"type": "vm2api", "label": "VM2API", "authorization": "api_key", "offered": true, "multi_provider": true, "experimental": true},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/instances":
			var req struct {
				Tier          string `json:"tier"`
				ConnectorType string `json:"connector_type"`
				Alias         string `json:"alias"`
				AccountClass  string `json:"account_class"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			createdConnector = req.ConnectorType
			createdClass = req.AccountClass
			if req.ConnectorType == "vm2api" && !allowVM2API {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error": map[string]any{"code": "connector_not_allowed", "message": "restricted to allowlisted test accounts"},
				})
				return
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":             "ins_vmtest000000000000000001",
				"tier":           req.Tier,
				"connector_type": req.ConnectorType,
				"display_state":  "initializing",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()

	baseIO := cli.IO{HTTP: api.Client()}

	// Table output renders EXPERIMENTAL column safely for both omitted and true values.
	code, out, errOut := runCLI(t, baseIO, "connectors", "list", "--api", api.URL, "--token", "aslp_testtoken")
	if code != cli.ExitOK {
		t.Fatalf("connectors list failed: code=%d err=%s", code, errOut)
	}
	if !strings.Contains(out, "EXPERIMENTAL") || !strings.Contains(out, "vm2api") || !strings.Contains(out, "true") || strings.Contains(out, "<nil>") {
		t.Fatalf("unexpected connectors table:\n%s", out)
	}

	// Creating a vm2api instance passes connector_type and displays it in output.
	code, out, errOut = runCLI(t, baseIO, "instances", "create", "--api", api.URL, "--token", "aslp_testtoken",
		"--tier", "basic", "--region", "us-nyc", "--connector", "vm2api", "--alias", "vm-lab")
	if code != cli.ExitOK || createdConnector != "vm2api" || !strings.Contains(out, "connector=vm2api") {
		t.Fatalf("instances create vm2api: code=%d connector=%q out=%q err=%q", code, createdConnector, out, errOut)
	}

	// The account class is passed for a cloud instance; an unknown one is a usage error.
	code, _, errOut = runCLI(t, baseIO, "instances", "create", "--api", api.URL, "--token", "aslp_testtoken",
		"--tier", "pro", "--region", "us-nyc", "--class", "claude_gemini", "--json")
	if code != cli.ExitOK || createdClass != "claude_gemini" {
		t.Fatalf("instances create --class: code=%d class=%q err=%q", code, createdClass, errOut)
	}
	code, _, _ = runCLI(t, baseIO, "instances", "create", "--api", api.URL, "--token", "aslp_testtoken",
		"--tier", "pro", "--class", "claude", "--json")
	if code != cli.ExitUsage {
		t.Fatalf("instances create with an unknown class: code=%d, want %d", code, cli.ExitUsage)
	}

	// Non-allowlisted 403 maps cleanly to ExitAuth with structured error code.
	allowVM2API = false
	code, _, errOut = runCLI(t, baseIO, "instances", "create", "--api", api.URL, "--token", "aslp_testtoken",
		"--tier", "basic", "--connector", "vm2api", "--json")
	if code != cli.ExitAuth || !strings.Contains(errOut, "connector_not_allowed") {
		t.Fatalf("forbidden vm2api create: code=%d err=%s", code, errOut)
	}
}

func TestAccessPointForInstance(t *testing.T) {
	var got map[string]any
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = nil
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"access_point": map[string]any{"id": "acp_1"}, "token": "asl_secret"})
	}))
	defer api.Close()
	baseIO := cli.IO{HTTP: api.Client()}
	args := []string{"access-points", "create", "--api", api.URL, "--token", "aslp_testtoken", "--name", "nyc", "--instance", "ins_1"}

	code, out, errOut := runCLI(t, baseIO, append(args, "-q")...)
	if code != cli.ExitOK || strings.TrimSpace(out) != "asl_secret" || got["instance_id"] != "ins_1" || got["default_route_group_id"] != nil {
		t.Fatalf("create: code=%d body=%v out=%q err=%q", code, got, out, errOut)
	}
	// An access point has one target.
	if code, _, _ = runCLI(t, baseIO, append(args, "--route-group", "rtg_1")...); code != cli.ExitUsage {
		t.Fatalf("create with two targets: code=%d, want usage error", code)
	}
}

func TestInstanceQuotas(t *testing.T) {
	var asked []string
	card := map[string]any{"provider": "claude", "name": "Claude Code", "user": "je***@example.com",
		"windows": []any{map[string]any{"name": "5 hours", "used": 42.0, "resetsAt": "2026-12-04T12:00:00Z"}, map[string]any{"name": "note", "text": true}}}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		switch r.URL.Path {
		case "/api/v1/instances/ins_1":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "ins_1", "quotas": []any{card}})
		case "/api/v1/instances/ins_1/quotas/refresh":
			_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []any{card}})
		case "/api/v1/instances/ins_1/quotas/history":
			_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []any{map[string]any{"provider": "claude", "user": "je***@example.com",
				"lines": []any{map[string]any{"name": "5 hours", "points": []any{map[string]any{"at": "2026-12-04T08:00:00Z", "left": 90}}}}}}})
		case "/api/v1/instances/ins_2/quotas/refresh":
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "instance_not_ready", "message": "not running"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	baseIO := cli.IO{HTTP: api.Client()}
	auth := []string{"--api", api.URL, "--token", "aslp_testtoken"}
	run := func(args ...string) (int, string, string) {
		return runCLI(t, baseIO, append(append([]string{"instances", "quotas"}, args...), auth...)...)
	}

	code, out, errOut := run("ins_1")
	if code != cli.ExitOK || !strings.Contains(out, "Claude Code") || !strings.Contains(out, "58%") || strings.Contains(out, "note") {
		t.Fatalf("cards: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, _ = run("ins_1", "--refresh", "--json")
	var list struct {
		Object string           `json:"object"`
		Data   []map[string]any `json:"data"`
	}
	if code != cli.ExitOK || json.Unmarshal([]byte(out), &list) != nil || list.Object != "list" || len(list.Data) != 1 || list.Data[0]["user"] != "je***@example.com" {
		t.Fatalf("refresh: code=%d out=%q", code, out)
	}
	if code, out, _ = run("ins_1", "--history", "--days", "3"); code != cli.ExitOK || !strings.Contains(out, "90%") {
		t.Fatalf("history: code=%d out=%q", code, out)
	}
	want := []string{"GET /api/v1/instances/ins_1", "POST /api/v1/instances/ins_1/quotas/refresh", "GET /api/v1/instances/ins_1/quotas/history?days=3"}
	if strings.Join(asked, "\n") != strings.Join(want, "\n") {
		t.Errorf("asked %q", asked)
	}
	if code, _, _ = run("ins_1", "--refresh", "--history"); code != cli.ExitUsage {
		t.Errorf("refresh with history: code=%d", code)
	}
	if code, _, _ = run("ins_1", "--history", "--days", "90"); code != cli.ExitUsage {
		t.Errorf("days out of range: code=%d", code)
	}
	if code, _, _ = run("ins_2", "--refresh"); code != cli.ExitConflict {
		t.Errorf("not running: code=%d", code)
	}
}

func TestRoutesLive(t *testing.T) {
	state := "live"
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/routes/live" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"state": state, "active": 1, "routes": []any{
			map[string]any{"id": "b", "started_at": "2026-12-04T10:00:05Z", "instance_id": "ins_2", "model": "m2", "attempt": 2, "fallback": true, "phase": "attempt", "failed": false,
				"requested_model": "default/m2", "attempt_details": "partial", "attempts": []any{
					map[string]any{"attempt": 1, "instance_id": "ins_1", "status": 429, "reason": "quota_exhausted", "send_ms": 0},
					map[string]any{"attempt": 2, "instance_id": "ins_2"},
				}},
			map[string]any{"id": "a", "started_at": "2026-12-04T10:00:00Z", "instance_id": "ins_1", "model": "m1", "attempt": 1, "fallback": false, "phase": "done",
				"status": 200, "failed": false, "ttft_ms": 300, "duration_ms": 900, "finished_at": "2026-12-04T10:00:01Z"},
		}, "unreachable_instance_ids": []any{"ins_3"}})
	}))
	defer api.Close()
	baseIO := cli.IO{HTTP: api.Client()}
	auth := []string{"--api", api.URL, "--token", "aslp_testtoken"}

	code, out, errOut := runCLI(t, baseIO, append([]string{"routes", "live"}, auth...)...)
	if code != cli.ExitOK || !strings.Contains(out, "1 going") || !strings.Contains(out, "ins_2") || !strings.Contains(out, "300ms") ||
		!strings.Contains(out, "Not reachable by the relay, left out of route groups: ins_3") {
		t.Fatalf("routes live: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, _ = runCLI(t, baseIO, append([]string{"routes", "live", "--json"}, auth...)...)
	var got struct {
		Routes []map[string]any `json:"routes"`
	}
	if code != cli.ExitOK || json.Unmarshal([]byte(out), &got) != nil || len(got.Routes) != 2 {
		t.Fatalf("routes live --json: code=%d out=%q", code, out)
	}
	attempts, _ := got.Routes[0]["attempts"].([]any)
	if len(attempts) != 2 || got.Routes[0]["attempt_details"] != "partial" || got.Routes[0]["requested_model"] != "default/m2" {
		t.Fatalf("route attempt diagnostics not preserved: %s", out)
	}
	first, _ := attempts[0].(map[string]any)
	if first["reason"] != "quota_exhausted" || first["instance_id"] != "ins_1" || first["send_ms"] != float64(0) {
		t.Fatalf("first attempt fields not preserved: %s", out)
	}
	if _, ok := got.Routes[1]["attempts"]; ok {
		t.Fatalf("unexpected attempt details for a legacy route: %s", out)
	}
	state = "unsupported"
	if code, out, _ = runCLI(t, baseIO, append([]string{"routes", "live"}, auth...)...); code != cli.ExitOK || !strings.Contains(out, "not supported") {
		t.Fatalf("unsupported relay: code=%d out=%q", code, out)
	}
	if code, _, _ = runCLI(t, baseIO, append([]string{"routes", "dead"}, auth...)...); code != cli.ExitUsage {
		t.Fatalf("unknown subcommand: code=%d", code)
	}
}

func TestUsageWindows(t *testing.T) {
	var asked []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.RequestURI())
		_ = json.NewEncoder(w).Encode(map[string]any{"window": r.URL.Query().Get("window"), "totals": map[string]any{"requests": 3, "successes": 3, "canceled": 0}})
	}))
	defer api.Close()
	baseIO := cli.IO{HTTP: api.Client()}
	auth := []string{"--api", api.URL, "--token", "aslp_testtoken"}
	for _, w := range []string{"30d", "all"} {
		if code, out, errOut := runCLI(t, baseIO, append([]string{"usage", "--window", w}, auth...)...); code != cli.ExitOK || !strings.Contains(out, "Usage ("+w+")") {
			t.Fatalf("usage --window %s: code=%d out=%q err=%q", w, code, out, errOut)
		}
	}
	if code, _, _ := runCLI(t, baseIO, append([]string{"usage", "--window", "1y"}, auth...)...); code != cli.ExitUsage {
		t.Fatalf("usage --window 1y: code=%d, want usage error", code)
	}
	if strings.Join(asked, " ") != "/api/v1/usage?window=30d /api/v1/usage?window=all" {
		t.Errorf("asked %q", asked)
	}
}

func TestUsageErrorSources(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"window": "24h",
			"totals": map[string]any{"requests": 10, "successes": 6, "canceled": 1, "errors": map[string]any{"rate_limit_error": 2, "http_503": 1}},
			"error_sources": []any{
				map[string]any{"error": "rate_limit_error", "instance_id": "ins_1", "access_point_id": "acp_1", "model": "claude-sonnet", "count": 2, "last_at": "2026-12-04T10:05:00Z"},
				map[string]any{"error": "http_503", "instance_id": "", "access_point_id": "acp_1", "model": "claude-sonnet", "count": 1, "last_at": "2026-12-04T10:00:00Z"},
			}})
	}))
	defer api.Close()
	baseIO := cli.IO{HTTP: api.Client()}
	auth := []string{"--api", api.URL, "--token", "aslp_testtoken"}
	code, out, errOut := runCLI(t, baseIO, append([]string{"usage"}, auth...)...)
	if code != cli.ExitOK || !strings.Contains(out, "3 failed") || !strings.Contains(out, "Failures by source:") ||
		!strings.Contains(out, "rate_limit_error") || !strings.Contains(out, "ins_1") || !strings.Contains(out, "http_503") {
		t.Fatalf("usage: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, _ = runCLI(t, baseIO, append([]string{"usage", "--json"}, auth...)...)
	var got struct {
		ErrorSources []map[string]any `json:"error_sources"`
	}
	if code != cli.ExitOK || json.Unmarshal([]byte(out), &got) != nil || len(got.ErrorSources) != 2 {
		t.Fatalf("usage --json: code=%d out=%q", code, out)
	}
}

func TestUsageFailures(t *testing.T) {
	var asked []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/usage/failures" {
			http.NotFound(w, r)
			return
		}
		asked = append(asked, r.URL.RawQuery)
		_ = json.NewEncoder(w).Encode(map[string]any{"retention_days": 7, "has_more": true, "failures": []any{
			map[string]any{"at": "2026-12-04T10:05:00Z", "instance_id": "ins_1", "access_point_id": "acp_1", "model": "claude-sonnet",
				"status": 429, "error": "rate_limit_error", "message": "You have reached your 5-hour usage limit. " + strings.Repeat("x", 200), "duration_ms": 900},
			map[string]any{"at": "2026-12-04T10:00:00Z", "instance_id": "", "access_point_id": "acp_1", "model": "claude-sonnet",
				"status": 503, "error": "http_503", "message": "", "duration_ms": 10},
		}})
	}))
	defer api.Close()
	baseIO := cli.IO{HTTP: api.Client()}
	auth := []string{"--api", api.URL, "--token", "aslp_testtoken"}
	code, out, errOut := runCLI(t, baseIO, append([]string{"usage", "failures", "--error", "rate_limit_error", "--instance", "ins_1", "--limit", "2"}, auth...)...)
	if code != cli.ExitOK || !strings.Contains(out, "kept 7 days") || !strings.Contains(out, "5-hour usage limit") ||
		strings.Contains(out, strings.Repeat("x", 120)) || !strings.Contains(out, "http_503") || !strings.Contains(out, "raise --limit") {
		t.Fatalf("usage failures: code=%d out=%q err=%q", code, out, errOut)
	}
	if len(asked) != 1 || asked[0] != "error=rate_limit_error&instance_id=ins_1&limit=2&window=24h" {
		t.Errorf("asked %q", asked)
	}
	code, out, _ = runCLI(t, baseIO, append([]string{"usage", "failures", "--json"}, auth...)...)
	var got struct {
		Failures []map[string]any `json:"failures"`
	}
	if code != cli.ExitOK || json.Unmarshal([]byte(out), &got) != nil || len(got.Failures) != 2 {
		t.Fatalf("usage failures --json: code=%d out=%q", code, out)
	}
	for _, bad := range [][]string{{"--limit", "0"}, {"--limit", "201"}, {"--window", "1y"}, {"extra"}} {
		if code, _, _ := runCLI(t, baseIO, append(append([]string{"usage", "failures"}, bad...), auth...)...); code != cli.ExitUsage {
			t.Errorf("usage failures %v: code=%d, want usage error", bad, code)
		}
	}
}

func TestInstanceQuotasVM2API(t *testing.T) {
	card := map[string]any{"platform": "anthropic", "account_tier": "max", "utilization_5h": 0.42, "reset_5h": "1796230200",
		"status_5h": "allowed", "utilization_7d_oi": 1.0, "status_7d_oi": "rejected", "readAt": "2026-12-05T08:00:00Z"}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "ins_v", "connector_type": "vm2api", "quotas": []any{card}})
	}))
	defer api.Close()
	code, out, errOut := runCLI(t, cli.IO{HTTP: api.Client()}, "instances", "quotas", "ins_v", "--api", api.URL, "--token", "aslp_testtoken")
	if code != cli.ExitOK || !strings.Contains(out, "VM2API · max") || !strings.Contains(out, "58%") || !strings.Contains(out, "2026-12-02T") ||
		!strings.Contains(out, "7 days · Fable") || strings.Contains(out, "7 days · Sonnet") {
		t.Fatalf("vm2api quotas: code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestInstancesImportAccount(t *testing.T) {
	var bodies []map[string]any
	calls := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/api/v1/instances/") || !strings.HasSuffix(r.URL.Path, "/signin/import") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		calls++
		switch {
		case strings.Contains(r.URL.Path, "ins_claude") && calls == 1:
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "resizing", "message": "Preparing the instance for a Claude account."})
		case strings.Contains(r.URL.Path, "ins_claude") && calls == 2:
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "not_ready", "message": "The instance's slot is not ready."}})
		case strings.Contains(r.URL.Path, "ins_multi"):
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "import_rejected",
				"message": "The account could not be imported: these files hold 2 accounts."}})
		default:
			provider, _ := body["provider"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{"instance": map[string]any{
				"id": "ins_x", "provider": provider, "provider_label": map[string]string{"codex": "ChatGPT", "claude": "Claude"}[provider],
				"display_state": "ready", "credential_kind": "subscription", "credential_fingerprint": "bo***@example.com", "model_count": 3,
			}})
		}
	}))
	defer api.Close()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	authJSON := `{"tokens":{"refresh_token":"rt"}}`
	if err := os.WriteFile(filepath.Join(home, ".codex", "auth.json"), []byte(authJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	baseIO := cli.IO{HTTP: api.Client(), HomeDir: home}
	auth := []string{"--api", api.URL, "--token", "aslp_testtoken"}

	// Without --yes a non-interactive run asks for confirmation and sends nothing.
	code, _, errOut := runCLI(t, baseIO, append([]string{"instances", "import-account", "ins_a", "--provider", "codex", "--file", "~/.codex/auth.json", "--no-input"}, auth...)...)
	if code != cli.ExitUsage || len(bodies) != 0 {
		t.Fatalf("unconfirmed import: code=%d calls=%d err=%s", code, len(bodies), errOut)
	}
	// A file is required, and only one source.
	if code, _, _ := runCLI(t, baseIO, append([]string{"instances", "import-account", "ins_a", "--provider", "codex", "--yes"}, auth...)...); code != cli.ExitUsage {
		t.Fatalf("no file: code=%d", code)
	}

	code, out, errOut := runCLI(t, baseIO, append([]string{"instances", "import-account", "ins_a", "--provider", "codex", "--file", "~/.codex/auth.json", "--yes", "--json"}, auth...)...)
	if code != cli.ExitOK || !strings.Contains(out, `"credential_kind": "subscription"`) {
		t.Fatalf("codex import: code=%d out=%s err=%s", code, out, errOut)
	}
	files, _ := bodies[0]["files"].([]any)
	if bodies[0]["provider"] != "codex" || len(files) != 1 || files[0] != authJSON || bodies[0]["confirm_risk"] != nil {
		t.Fatalf("codex import body = %v", bodies[0])
	}

	// A Claude setup-token on stdin, waiting out the instance's preparation.
	calls = 0
	stdinIO := baseIO
	stdinIO.In = strings.NewReader("sk-ant-oat01-token\n")
	code, out, errOut = runCLI(t, stdinIO, append([]string{"instances", "import-account", "ins_claude", "--provider", "claude", "--stdin", "--accept-risk", "--yes"}, auth...)...)
	if code != cli.ExitOK || calls != 3 || !strings.Contains(out, "Imported Claude account into ins_claude") || !strings.Contains(errOut, "Preparing the instance") {
		t.Fatalf("claude import: code=%d calls=%d out=%q err=%q", code, calls, out, errOut)
	}
	if last := bodies[len(bodies)-1]; last["confirm_risk"] != true {
		t.Fatalf("claude import body = %v", last)
	}

	// The slot's refusal is passed on as a usage error.
	code, _, errOut = runCLI(t, baseIO, append([]string{"instances", "import-account", "ins_multi", "--provider", "codex", "--file", "~/.codex/auth.json", "--yes", "--json"}, auth...)...)
	if code != cli.ExitUsage || !strings.Contains(errOut, "import_rejected") {
		t.Fatalf("rejected import: code=%d err=%s", code, errOut)
	}
}
