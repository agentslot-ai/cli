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
