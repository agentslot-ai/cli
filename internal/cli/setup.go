package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type setupClientInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Protocol    string `json:"protocol"`
	SupportsWrite bool `json:"supports_write"`
	DefaultFile string `json:"default_file,omitempty"`
}

var supportedSetupClients = []setupClientInfo{
	{ID: "claude-code", Name: "Claude Code", Protocol: "Anthropic Messages (/v1/messages)", SupportsWrite: true, DefaultFile: "~/.claude/settings.json"},
	{ID: "codex", Name: "Codex", Protocol: "OpenAI Responses (/v1/responses)", SupportsWrite: true, DefaultFile: "~/.codex/config.toml"},
	{ID: "opencode", Name: "OpenCode", Protocol: "OpenAI Chat Completions (/v1/chat/completions)", SupportsWrite: true, DefaultFile: "./opencode.json"},
	{ID: "env", Name: "Environment (.env)", Protocol: "All protocols", SupportsWrite: true, DefaultFile: "./.env"},
	{ID: "cursor", Name: "Cursor", Protocol: "OpenAI Chat Completions (/v1/chat/completions)", SupportsWrite: false},
	{ID: "cline", Name: "Cline", Protocol: "OpenAI Chat Completions (/v1/chat/completions)", SupportsWrite: false},
	{ID: "roo-code", Name: "Roo Code", Protocol: "OpenAI Chat Completions (/v1/chat/completions)", SupportsWrite: false},
	{ID: "windsurf", Name: "Windsurf", Protocol: "OpenAI Chat Completions (/v1/chat/completions)", SupportsWrite: false},
	{ID: "cherry-studio", Name: "Cherry Studio", Protocol: "OpenAI Chat Completions (root URL without /v1)", SupportsWrite: false},
	{ID: "magpie", Name: "Magpie CLI", Protocol: "Remote Magpie", SupportsWrite: false},
	{ID: "sdk-python", Name: "Python SDK (OpenAI & Anthropic)", Protocol: "OpenAI & Anthropic SDKs", SupportsWrite: false},
	{ID: "sdk-ts", Name: "TypeScript SDK (OpenAI & Anthropic)", Protocol: "OpenAI & Anthropic SDKs", SupportsWrite: false},
}

func (a *App) cmdSetup(_ context.Context, args []string) error {
	if len(args) == 0 || hasHelpFlag(args[:1]) || args[0] == "list" {
		if len(args) > 0 && args[0] == "list" && a.Opts.JSON {
			return a.writeJSON(map[string]any{"clients": supportedSetupClients})
		}
		fmt.Fprintln(a.IO.Out, `Usage: agentslot setup <client> [flags]

Generate or safely merge AgentSlot gateway configuration for coding tools and SDKs.

Supported clients:
  claude-code     Merge ANTHROPIC_BASE_URL & ANTHROPIC_AUTH_TOKEN into ~/.claude/settings.json
  codex           Upsert [model_providers.agentslot] into ~/.codex/config.toml
  opencode        Merge provider.agentslot into ./opencode.json
  env             Upsert AGENTSLOT_GATEWAY_URL & AGENTSLOT_API_KEY into ./.env
  cursor          Print Cursor OpenAI-compatible settings
  cline           Print Cline settings
  roo-code        Print Roo Code settings
  windsurf        Print Windsurf settings
  cherry-studio   Print Cherry Studio settings (root URL without /v1)
  magpie          Print 'magpie provider add' commands
  sdk-python      Print Python OpenAI & Anthropic SDK snippets
  sdk-ts          Print TypeScript OpenAI & Anthropic SDK snippets

Flags:
  --write           Write/merge directly to the target config file (supported clients only)
  --dry-run         Preview the merged file content without writing to disk (default)
  --file <path>     Override the destination config file path
  --model <id>      Pre-fill model ID in snippets/config (default: your-model-id)
  --show-secret     Include plaintext access point token in preview output (default: masked when from env/store)`)
		return nil
	}

	clientID := strings.ToLower(strings.TrimSpace(args[0]))
	fsFlags := flag.NewFlagSet("setup", flag.ContinueOnError)
	fsFlags.SetOutput(io.Discard)
	doWrite := fsFlags.Bool("write", false, "Write merged configuration to disk")
	dryRun := fsFlags.Bool("dry-run", false, "Preview merged configuration without modifying disk")
	fileOverride := fsFlags.String("file", "", "Override target file path")
	model := fsFlags.String("model", "your-model-id", "Model ID placeholder or concrete model name")
	showSecret := fsFlags.Bool("show-secret", false, "Show plaintext token in preview output")
	if err := fsFlags.Parse(args[1:]); err != nil {
		return usageErr(err.Error(), "Run 'agentslot setup --help'.")
	}
	if *dryRun {
		*doWrite = false
	}

	gwURL := a.resolveGatewayURL()
	rawKey, keySource := a.resolveGatewayAPIKey()
	hasRealKey := rawKey != ""
	effectiveKey := rawKey
	if effectiveKey == "" {
		effectiveKey = "asl_your_access_point_token"
	}
	previewKey := effectiveKey
	if hasRealKey && !*showSecret {
		previewKey = maskToken(rawKey)
	}

	switch clientID {
	case "claude-code", "claude":
		return a.setupClaudeCode(gwURL, effectiveKey, previewKey, *fileOverride, *doWrite, hasRealKey, keySource)
	case "codex":
		return a.setupCodex(gwURL, *model, *fileOverride, *doWrite)
	case "opencode":
		return a.setupOpenCode(gwURL, *model, *fileOverride, *doWrite)
	case "env":
		return a.setupDotEnv(gwURL, effectiveKey, previewKey, *fileOverride, *doWrite, hasRealKey, keySource)
	case "cursor", "cline", "roo-code", "windsurf", "cherry-studio", "magpie", "sdk-python", "sdk-ts":
		if *doWrite {
			return usageErr(fmt.Sprintf("%q does not support --write (GUI or code snippet target)", clientID), "Omit --write to print the exact configuration.")
		}
		return a.setupSnippetOnly(clientID, gwURL, previewKey, *model)
	default:
		return usageErr(fmt.Sprintf("unknown setup client %q", clientID), "Run 'agentslot setup --help' to see supported clients.")
	}
}

func maskToken(tok string) string {
	if len(tok) <= 12 {
		return tok
	}
	return tok[:10] + "..." + tok[len(tok)-4:]
}

func (a *App) setupClaudeCode(gwURL, writeKey, previewKey, fileOverride string, doWrite, hasRealKey bool, keySource string) error {
	targetPath := fileOverride
	if targetPath == "" {
		home, err := a.homeDir()
		if err != nil {
			return err
		}
		targetPath = filepath.Join(home, ".claude", "settings.json")
	}

	mergedWrite, err := mergeClaudeSettings(targetPath, gwURL, writeKey)
	if err != nil {
		return err
	}
	mergedPreview, err := mergeClaudeSettings(targetPath, gwURL, previewKey)
	if err != nil {
		return err
	}

	if doWrite {
		if !hasRealKey {
			return usageErr("cannot --write Claude Code settings without an Access Point token",
				"Pass --api-key asl_... or export AGENTSLOT_API_KEY first.")
		}
		if err := writeFileAtomic(targetPath, mergedWrite, 0o600); err != nil {
			return err
		}
	}

	res := map[string]any{
		"client":     "claude-code",
		"protocol":   "anthropic-messages",
		"file":       targetPath,
		"written":    doWrite,
		"key_source": keySource,
		"env": map[string]string{
			"ANTHROPIC_BASE_URL":   gwURL,
			"ANTHROPIC_AUTH_TOKEN": previewKey,
		},
		"preview": string(mergedPreview),
	}
	if a.Opts.JSON {
		return a.writeJSON(res)
	}
	if doWrite {
		fmt.Fprintf(a.IO.Out, "Updated %s with AgentSlot Anthropic Messages settings.\n", targetPath)
		fmt.Fprintln(a.IO.Out, "Verify with: agentslot ping --protocol messages --model <model-id>")
		return nil
	}
	fmt.Fprintf(a.IO.Out, "# Claude Code (%s)\n# Preview only — pass --write to update the file safely.\n\n%s\n", targetPath, string(mergedPreview))
	return nil
}

func mergeClaudeSettings(path, gwURL, apiKey string) ([]byte, error) {
	root := map[string]any{}
	if existing, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(existing))) > 0 {
		if err := json.Unmarshal(existing, &root); err != nil {
			return nil, &CLIError{
				Code:     "invalid_existing_config",
				Message:  fmt.Sprintf("Existing %s is not valid JSON: %v", path, err),
				ExitCode: ExitConflict,
			}
		}
	}
	envMap, _ := root["env"].(map[string]any)
	if envMap == nil {
		envMap = map[string]any{}
	}
	envMap["ANTHROPIC_BASE_URL"] = gwURL
	envMap["ANTHROPIC_AUTH_TOKEN"] = apiKey
	root["env"] = envMap
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func (a *App) setupCodex(gwURL, model, fileOverride string, doWrite bool) error {
	targetPath := fileOverride
	if targetPath == "" {
		home, err := a.homeDir()
		if err != nil {
			return err
		}
		targetPath = filepath.Join(home, ".codex", "config.toml")
	}
	existingBytes, _ := os.ReadFile(targetPath)
	merged := upsertCodexTOML(string(existingBytes), gwURL+"/v1", model)
	if doWrite {
		if err := writeFileAtomic(targetPath, []byte(merged), 0o600); err != nil {
			return err
		}
	}
	res := map[string]any{
		"client":   "codex",
		"protocol": "openai-responses",
		"file":     targetPath,
		"written":  doWrite,
		"env_required": map[string]string{
			"AGENTSLOT_API_KEY": "asl_your_access_point_token",
		},
		"preview": merged,
	}
	if a.Opts.JSON {
		return a.writeJSON(res)
	}
	if doWrite {
		fmt.Fprintf(a.IO.Out, "Updated %s with [model_providers.agentslot].\n", targetPath)
		fmt.Fprintln(a.IO.Out, "Ensure AGENTSLOT_API_KEY is exported in your shell before running codex.")
		return nil
	}
	fmt.Fprintf(a.IO.Out, "# Codex (%s)\n# Export AGENTSLOT_API_KEY=\"asl_...\" in your shell. Pass --write to apply.\n\n%s", targetPath, merged)
	return nil
}

var (
	tomlModelProviderLine = regexp.MustCompile(`(?m)^model_provider\s*=\s*.*$`)
	tomlSectionHeader     = regexp.MustCompile(`(?m)^\[([^\]]+)\]\s*$`)
)

func upsertCodexTOML(existing, baseURL, model string) string {
	block := fmt.Sprintf(`[model_providers.agentslot]
name = "AgentSlot"
base_url = %q
env_key = "AGENTSLOT_API_KEY"
wire_api = "responses"
`, baseURL)

	trimmed := strings.TrimSpace(existing)
	if trimmed == "" {
		return fmt.Sprintf("model = %q\nmodel_provider = \"agentslot\"\n\n%s", model, block)
	}

	// Update top-level model_provider if present before first section; otherwise prepend it.
	firstSectionIdx := len(existing)
	if loc := tomlSectionHeader.FindStringIndex(existing); loc != nil {
		firstSectionIdx = loc[0]
	}
	header := existing[:firstSectionIdx]
	body := existing[firstSectionIdx:]
	if tomlModelProviderLine.MatchString(header) {
		header = tomlModelProviderLine.ReplaceAllString(header, `model_provider = "agentslot"`)
	} else {
		header = strings.TrimRight(header, "\n")
		if header != "" {
			header += "\n"
		}
		header += "model_provider = \"agentslot\"\n\n"
	}

	// Replace existing [model_providers.agentslot] section if present.
	matches := tomlSectionHeader.FindAllStringSubmatchIndex(body, -1)
	replaced := false
	for i, m := range matches {
		secName := strings.TrimSpace(body[m[2]:m[3]])
		if secName == "model_providers.agentslot" {
			secStart := m[0]
			secEnd := len(body)
			if i+1 < len(matches) {
				secEnd = matches[i+1][0]
			}
			body = body[:secStart] + block + "\n" + strings.TrimLeft(body[secEnd:], "\n")
			replaced = true
			break
		}
	}
	if !replaced {
		body = strings.TrimRight(body, "\n")
		if body != "" {
			body += "\n\n"
		}
		body += block
	}
	return strings.TrimRight(header+body, "\n") + "\n"
}

func (a *App) setupOpenCode(gwURL, model, fileOverride string, doWrite bool) error {
	targetPath := fileOverride
	if targetPath == "" {
		wd, err := a.workDir()
		if err != nil {
			return err
		}
		targetPath = filepath.Join(wd, "opencode.json")
	}
	root := map[string]any{}
	if existing, err := os.ReadFile(targetPath); err == nil && len(strings.TrimSpace(string(existing))) > 0 {
		if err := json.Unmarshal(existing, &root); err != nil {
			return &CLIError{
				Code:     "invalid_existing_config",
				Message:  fmt.Sprintf("Existing %s is not valid JSON: %v", targetPath, err),
				ExitCode: ExitConflict,
			}
		}
	}
	if _, ok := root["$schema"]; !ok {
		root["$schema"] = "https://opencode.ai/config.json"
	}
	providers, _ := root["provider"].(map[string]any)
	if providers == nil {
		providers = map[string]any{}
	}
	providers["agentslot"] = map[string]any{
		"npm":  "@ai-sdk/openai-compatible",
		"name": "AgentSlot",
		"options": map[string]any{
			"baseURL": gwURL + "/v1",
			"apiKey":  "{env:AGENTSLOT_API_KEY}",
		},
		"models": map[string]any{
			model: map[string]any{},
		},
	}
	root["provider"] = providers
	merged, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	merged = append(merged, '\n')
	if doWrite {
		if err := writeFileAtomic(targetPath, merged, 0o644); err != nil {
			return err
		}
	}
	res := map[string]any{
		"client":   "opencode",
		"protocol": "openai-chat-completions",
		"file":     targetPath,
		"written":  doWrite,
		"preview":  string(merged),
	}
	if a.Opts.JSON {
		return a.writeJSON(res)
	}
	if doWrite {
		fmt.Fprintf(a.IO.Out, "Updated %s with provider.agentslot (uses {env:AGENTSLOT_API_KEY}).\n", targetPath)
		return nil
	}
	fmt.Fprintf(a.IO.Out, "# OpenCode (%s)\n# Preview only — pass --write to update the file.\n\n%s", targetPath, string(merged))
	return nil
}

func (a *App) setupDotEnv(gwURL, writeKey, previewKey, fileOverride string, doWrite, hasRealKey bool, keySource string) error {
	targetPath := fileOverride
	if targetPath == "" {
		wd, err := a.workDir()
		if err != nil {
			return err
		}
		targetPath = filepath.Join(wd, ".env")
	}
	existing, _ := os.ReadFile(targetPath)
	mergedWrite := upsertDotEnv(string(existing), map[string]string{
		"AGENTSLOT_GATEWAY_URL": gwURL,
		"AGENTSLOT_API_KEY":     writeKey,
	})
	mergedPreview := upsertDotEnv(string(existing), map[string]string{
		"AGENTSLOT_GATEWAY_URL": gwURL,
		"AGENTSLOT_API_KEY":     previewKey,
	})
	if doWrite {
		if !hasRealKey {
			return usageErr("cannot --write .env without an Access Point token",
				"Pass --api-key asl_... or export AGENTSLOT_API_KEY first.")
		}
		if err := writeFileAtomic(targetPath, []byte(mergedWrite), 0o600); err != nil {
			return err
		}
	}
	res := map[string]any{
		"client":     "env",
		"file":       targetPath,
		"written":    doWrite,
		"key_source": keySource,
		"preview":    mergedPreview,
	}
	if a.Opts.JSON {
		return a.writeJSON(res)
	}
	if doWrite {
		fmt.Fprintf(a.IO.Out, "Updated %s with AGENTSLOT_GATEWAY_URL and AGENTSLOT_API_KEY.\n", targetPath)
		return nil
	}
	fmt.Fprintf(a.IO.Out, "# .env (%s)\n# Preview only — pass --write to update the file.\n\n%s", targetPath, mergedPreview)
	return nil
}

func upsertDotEnv(existing string, updates map[string]string) string {
	lines := []string{}
	if strings.TrimSpace(existing) != "" {
		lines = strings.Split(strings.TrimRight(existing, "\n"), "\n")
	}
	seen := map[string]bool{}
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		k, _, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if val, exists := updates[k]; exists {
			lines[i] = fmt.Sprintf("%s=%s", k, val)
			seen[k] = true
		}
	}
	for _, k := range []string{"AGENTSLOT_GATEWAY_URL", "AGENTSLOT_API_KEY"} {
		if val, ok := updates[k]; ok && !seen[k] {
			lines = append(lines, fmt.Sprintf("%s=%s", k, val))
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

func (a *App) setupSnippetOnly(clientID, gwURL, previewKey, model string) error {
	var title, baseURL, snippet string
	switch clientID {
	case "cursor", "cline", "roo-code", "windsurf":
		title = strings.ToUpper(clientID[:1]) + clientID[1:]
		baseURL = gwURL + "/v1"
		snippet = fmt.Sprintf(`Provider / Mode : OpenAI Compatible
Base URL        : %s
API Key         : %s
Model ID        : %s (run 'agentslot models' to list exact model IDs)`, baseURL, previewKey, model)
	case "cherry-studio":
		title = "Cherry Studio"
		baseURL = gwURL
		snippet = fmt.Sprintf(`Provider Type   : OpenAI Compatible
API Host        : %s   (omit /v1 — Cherry Studio appends it automatically)
API Key         : %s
Model ID        : %s`, baseURL, previewKey, model)
	case "magpie":
		title = "Magpie CLI"
		baseURL = gwURL
		snippet = fmt.Sprintf(`magpie provider add remote-magpie %s url=%s id=agentslot
magpie models
magpie claude agentslot/%s`, previewKey, baseURL, model)
	case "sdk-python":
		title = "Python SDK"
		baseURL = gwURL + "/v1"
		snippet = fmt.Sprintf(`# OpenAI Python SDK
import os
from openai import OpenAI

client = OpenAI(
    base_url=%q,
    api_key=os.environ["AGENTSLOT_API_KEY"],
)

# Anthropic Python SDK
from anthropic import Anthropic

anthropic_client = Anthropic(
    base_url=%q,
    api_key=os.environ["AGENTSLOT_API_KEY"],
)`, gwURL+"/v1", gwURL)
	case "sdk-ts":
		title = "TypeScript SDK"
		baseURL = gwURL + "/v1"
		snippet = fmt.Sprintf(`// OpenAI TypeScript SDK
import OpenAI from "openai";

const openai = new OpenAI({
  baseURL: %q,
  apiKey: process.env.AGENTSLOT_API_KEY,
});

// Anthropic TypeScript SDK
import Anthropic from "@anthropic-ai/sdk";

const anthropic = new Anthropic({
  baseURL: %q,
  apiKey: process.env.AGENTSLOT_API_KEY,
});`, gwURL+"/v1", gwURL)
	}

	if a.Opts.JSON {
		return a.writeJSON(map[string]any{
			"client":   clientID,
			"name":     title,
			"base_url": baseURL,
			"model":    model,
			"snippet":  snippet,
		})
	}
	fmt.Fprintf(a.IO.Out, "# %s\n\n%s\n", title, snippet)
	return nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".agentslot-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
