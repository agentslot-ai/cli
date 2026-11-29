package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type modelItem struct {
	ID          string `json:"id"`
	OwnedBy     string `json:"owned_by,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
}

func (a *App) cmdModels(ctx context.Context, args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.IO.Out, `Usage: agentslot models [--protocol openai|anthropic] [--json] [-q]

List available model IDs through the AgentSlot inference gateway (/v1/models).
Requires --api-key, AGENTSLOT_API_KEY, ANTHROPIC_AUTH_TOKEN (asl_...), or a saved gateway key.`)
		return nil
	}
	fsFlags := flag.NewFlagSet("models", flag.ContinueOnError)
	fsFlags.SetOutput(io.Discard)
	protocol := fsFlags.String("protocol", "openai", "Response format: openai or anthropic")
	if err := fsFlags.Parse(args); err != nil {
		return usageErr(err.Error(), "Run 'agentslot models --help'.")
	}

	gw, err := a.gatewayClient(true)
	if err != nil {
		return err
	}
	headers := map[string]string{}
	if strings.EqualFold(*protocol, "anthropic") {
		headers["anthropic-version"] = "2023-06-01"
		headers["x-api-key"] = gw.APIKey
	} else if !strings.EqualFold(*protocol, "openai") {
		return usageErr(fmt.Sprintf("unknown --protocol %q", *protocol), "Use --protocol openai or --protocol anthropic.")
	}

	res, err := gw.Do(ctx, http.MethodGet, "/v1/models", headers, nil)
	if err != nil {
		return err
	}
	if res.Status >= 400 {
		return mapGatewayError(res)
	}

	var parsed struct {
		Data []modelItem `json:"data"`
	}
	if err := json.Unmarshal(res.Body, &parsed); err != nil {
		return &CLIError{
			Code:       "decode_error",
			Message:    fmt.Sprintf("Unexpected /v1/models payload: %v", err),
			ExitCode:   ExitRuntime,
			HTTPStatus: res.Status,
		}
	}

	if a.Opts.JSON {
		return a.writeJSON(map[string]any{
			"gateway_url": gw.BaseURL,
			"protocol":    strings.ToLower(*protocol),
			"request_id":  res.RequestID,
			"latency_ms":  res.LatencyMS,
			"count":       len(parsed.Data),
			"models":      parsed.Data,
		})
	}
	if a.Opts.Quiet {
		for _, m := range parsed.Data {
			fmt.Fprintln(a.IO.Out, m.ID)
		}
		return nil
	}
	if len(parsed.Data) == 0 {
		fmt.Fprintln(a.IO.Out, "No models available on this access point yet. Ensure at least one instance is ready and in the active route group.")
		return nil
	}
	tw := a.newTabWriter()
	fmt.Fprintln(tw, "MODEL ID\tOWNER / DISPLAY")
	for _, m := range parsed.Data {
		meta := m.OwnedBy
		if meta == "" {
			meta = m.DisplayName
		}
		fmt.Fprintf(tw, "%s\t%s\n", m.ID, meta)
	}
	return tw.Flush()
}

func (a *App) cmdPing(ctx context.Context, args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.IO.Out, `Usage: agentslot ping [--model <id>] [--protocol chat|messages|responses] [--json]

Verify gateway reachability (/healthz), access point token (/v1/models), and optionally run a minimal inference probe.`)
		return nil
	}
	fsFlags := flag.NewFlagSet("ping", flag.ContinueOnError)
	fsFlags.SetOutput(io.Discard)
	model := fsFlags.String("model", "", "Optional model ID for a minimal live inference probe")
	protocol := fsFlags.String("protocol", "chat", "Inference probe protocol: chat, messages, or responses")
	if err := fsFlags.Parse(args); err != nil {
		return usageErr(err.Error(), "Run 'agentslot ping --help'.")
	}

	gw, err := a.gatewayClient(false)
	if err != nil {
		return err
	}

	// 1. Public healthz check.
	healthRes, err := gw.Do(ctx, http.MethodGet, "/healthz", nil, nil)
	if err != nil {
		return err
	}
	result := map[string]any{
		"gateway_url":       gw.BaseURL,
		"healthz_ok":        healthRes.Status >= 200 && healthRes.Status < 300,
		"healthz_status":    healthRes.Status,
		"healthz_latency_ms": healthRes.LatencyMS,
	}
	if healthRes.Status >= 400 {
		if a.Opts.JSON {
			_ = a.writeJSON(result)
		}
		return &CLIError{
			Code:       "gateway_unhealthy",
			Message:    fmt.Sprintf("Gateway /healthz returned HTTP %d.", healthRes.Status),
			ExitCode:   ExitRuntime,
			HTTPStatus: healthRes.Status,
		}
	}

	// 2. If API key is available, test /v1/models.
	if gw.APIKey != "" {
		modRes, err := gw.Do(ctx, http.MethodGet, "/v1/models", nil, nil)
		if err != nil {
			return err
		}
		if modRes.Status >= 400 {
			return mapGatewayError(modRes)
		}
		var parsed struct {
			Data []modelItem `json:"data"`
		}
		_ = json.Unmarshal(modRes.Body, &parsed)
		result["auth_ok"] = true
		result["models_count"] = len(parsed.Data)
		result["models_latency_ms"] = modRes.LatencyMS
		result["request_id"] = modRes.RequestID
	} else if *model != "" {
		return authErr("missing_api_key", "Gateway Access Point token (asl_...) is required for --model probe.", "Set AGENTSLOT_API_KEY or pass --api-key asl_...")
	} else {
		result["auth_ok"] = false
	}

	// 3. Optional minimal inference probe.
	if strings.TrimSpace(*model) != "" {
		probePath, probeHeaders, probeBody, err := buildProbePayload(*protocol, strings.TrimSpace(*model), gw.APIKey)
		if err != nil {
			return err
		}
		probeRes, err := gw.Do(ctx, http.MethodPost, probePath, probeHeaders, probeBody)
		if err != nil {
			return err
		}
		if probeRes.Status >= 400 {
			return mapGatewayError(probeRes)
		}
		result["probe_ok"] = true
		result["probe_protocol"] = strings.ToLower(*protocol)
		result["probe_model"] = strings.TrimSpace(*model)
		result["probe_latency_ms"] = probeRes.LatencyMS
		result["probe_request_id"] = probeRes.RequestID
		result["probe_reply"] = extractProbeText(probeRes.Body)
	}

	if a.Opts.JSON {
		return a.writeJSON(result)
	}
	fmt.Fprintf(a.IO.Out, "Gateway %s: /healthz OK (%dms)\n", gw.BaseURL, healthRes.LatencyMS)
	if gw.APIKey != "" {
		fmt.Fprintf(a.IO.Out, "Access Point token: OK (%v models, %vms, req=%v)\n",
			result["models_count"], result["models_latency_ms"], result["request_id"])
	} else {
		fmt.Fprintln(a.IO.Out, "Access Point token: skipped (set AGENTSLOT_API_KEY=asl_... to verify models & inference)")
	}
	if strings.TrimSpace(*model) != "" {
		fmt.Fprintf(a.IO.Out, "Inference probe (%s / %s): OK (%vms, req=%v) -> %q\n",
			*protocol, strings.TrimSpace(*model), result["probe_latency_ms"], result["probe_request_id"], result["probe_reply"])
	}
	return nil
}

func buildProbePayload(protocol, model, apiKey string) (string, map[string]string, map[string]any, error) {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "chat", "openai":
		return "/v1/chat/completions", nil, map[string]any{
			"model":      model,
			"max_tokens": 16,
			"messages":   []map[string]string{{"role": "user", "content": "Reply with OK"}},
		}, nil
	case "messages", "anthropic":
		return "/v1/messages", map[string]string{
			"anthropic-version": "2023-06-01",
			"x-api-key":         apiKey,
		}, map[string]any{
			"model":      model,
			"max_tokens": 16,
			"messages":   []map[string]string{{"role": "user", "content": "Reply with OK"}},
		}, nil
	case "responses":
		return "/v1/responses", nil, map[string]any{
			"model":             model,
			"max_output_tokens": 16,
			"input":             "Reply with OK",
		}, nil
	default:
		return "", nil, nil, usageErr(fmt.Sprintf("unknown --protocol %q", protocol), "Use --protocol chat, messages, or responses.")
	}
}

func extractProbeText(raw []byte) string {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return ""
	}
	// Chat Completions: choices[0].message.content
	if choices, ok := body["choices"].([]any); ok && len(choices) > 0 {
		if ch, ok := choices[0].(map[string]any); ok {
			if msg, ok := ch["message"].(map[string]any); ok {
				if text, ok := msg["content"].(string); ok {
					return strings.TrimSpace(text)
				}
			}
		}
	}
	// Anthropic Messages: content[0].text
	if content, ok := body["content"].([]any); ok && len(content) > 0 {
		if blk, ok := content[0].(map[string]any); ok {
			if text, ok := blk["text"].(string); ok {
				return strings.TrimSpace(text)
			}
		}
	}
	// OpenAI Responses: output_text or output[0].content[0].text
	if text, ok := body["output_text"].(string); ok && text != "" {
		return strings.TrimSpace(text)
	}
	if out, ok := body["output"].([]any); ok && len(out) > 0 {
		if item, ok := out[0].(map[string]any); ok {
			if content, ok := item["content"].([]any); ok && len(content) > 0 {
				if blk, ok := content[0].(map[string]any); ok {
					if text, ok := blk["text"].(string); ok {
						return strings.TrimSpace(text)
					}
				}
			}
		}
	}
	return ""
}

func mapGatewayError(res gatewayResponse) error {
	var body struct {
		Error struct {
			Type    string `json:"type"`
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(res.Body, &body)
	code := strings.TrimSpace(body.Error.Type)
	if code == "" {
		code = strings.TrimSpace(body.Error.Code)
	}
	if code == "" {
		code = fmt.Sprintf("http_%d", res.Status)
	}
	msg := strings.TrimSpace(body.Error.Message)
	if msg == "" {
		msg = fmt.Sprintf("Gateway returned HTTP %d", res.Status)
	}
	if res.RequestID != "" {
		msg = fmt.Sprintf("%s (request_id=%s)", msg, res.RequestID)
	}
	exitCode := ExitRuntime
	hint := "Run 'agentslot errors --json' to inspect gateway error remediation steps."
	switch res.Status {
	case http.StatusBadRequest:
		exitCode = ExitUsage
	case http.StatusUnauthorized, http.StatusForbidden:
		exitCode = ExitAuth
		hint = "Verify AGENTSLOT_API_KEY uses an active Access Point token starting with 'asl_' (not 'aslp_')."
	case http.StatusNotFound:
		exitCode = ExitNotFound
	case http.StatusServiceUnavailable:
		exitCode = ExitConflict
		hint = "Ensure at least one instance is ready and in the active route group ('agentslot instances list')."
	}
	return &CLIError{
		Code:       code,
		Message:    msg,
		ExitCode:   exitCode,
		Hint:       hint,
		HTTPStatus: res.Status,
	}
}

type doctorCheck struct {
	Name   string         `json:"name"`
	Status string         `json:"status"` // ok, warn, fail, skip
	Detail string         `json:"detail"`
	Hint   string         `json:"hint,omitempty"`
	Data   map[string]any `json:"data,omitempty"`
}

func (a *App) cmdDoctor(ctx context.Context, args []string) error {
	if hasHelpFlag(args) {
		fmt.Fprintln(a.IO.Out, `Usage: agentslot doctor [--json]

Diagnose CLI configuration, control-plane authentication, gateway connectivity, available models, installed skills, and local coding tools.`)
		return nil
	}
	var checks []doctorCheck
	overallOK := true

	// 1. CLI & Config Dir.
	cfgDir, _ := a.configDir()
	checks = append(checks, doctorCheck{
		Name:   "cli",
		Status: "ok",
		Detail: fmt.Sprintf("agentslot %s (config: %s)", Version, cfgDir),
		Data: map[string]any{
			"version":     Version,
			"config_dir":  cfgDir,
			"api_url":     a.resolveAPIURL(),
			"gateway_url": a.resolveGatewayURL(),
		},
	})

	// 2. Control-plane authentication.
	tok, tokSrc := a.resolveManagementToken()
	if tok == "" {
		checks = append(checks, doctorCheck{
			Name:   "control_plane_auth",
			Status: "warn",
			Detail: "Not signed in to control plane",
			Hint:   "Run 'agentslot auth login' or set AGENTSLOT_TOKEN (aslp_...) to manage instances and access points.",
		})
	} else {
		cc, _ := a.controlClient(false)
		var me struct {
			User struct {
				Email string `json:"email"`
			} `json:"user"`
			Tenant struct {
				ID   string `json:"id"`
				Name string `json:"name"`
				Role string `json:"role"`
			} `json:"tenant"`
			GatewayURL string `json:"gateway_url"`
		}
		if _, err := cc.Do(ctx, http.MethodGet, "/api/v1/me", nil, &me); err != nil {
			overallOK = false
			checks = append(checks, doctorCheck{
				Name:   "control_plane_auth",
				Status: "fail",
				Detail: fmt.Sprintf("Token from %s failed verification: %v", tokSrc, err),
				Hint:   "Run 'agentslot auth login' to issue a fresh Personal API Token.",
			})
		} else {
			checks = append(checks, doctorCheck{
				Name:   "control_plane_auth",
				Status: "ok",
				Detail: fmt.Sprintf("Signed in as %s (%s / %s) via %s", me.User.Email, me.Tenant.Name, me.Tenant.Role, tokSrc),
				Data: map[string]any{
					"source":      tokSrc,
					"email":       me.User.Email,
					"tenant_id":   me.Tenant.ID,
					"tenant_name": me.Tenant.Name,
					"gateway_url": me.GatewayURL,
				},
			})
		}
	}

	// 3. Gateway healthz.
	gw, _ := a.gatewayClient(false)
	hRes, hErr := gw.Do(ctx, http.MethodGet, "/healthz", nil, nil)
	if hErr != nil {
		overallOK = false
		checks = append(checks, doctorCheck{
			Name:   "gateway_health",
			Status: "fail",
			Detail: fmt.Sprintf("Gateway %s unreachable: %v", gw.BaseURL, hErr),
			Hint:   "Verify internet connectivity or override --gateway / AGENTSLOT_GATEWAY_URL.",
		})
	} else if hRes.Status >= 400 {
		overallOK = false
		checks = append(checks, doctorCheck{
			Name:   "gateway_health",
			Status: "fail",
			Detail: fmt.Sprintf("Gateway %s returned HTTP %d", gw.BaseURL, hRes.Status),
		})
	} else {
		checks = append(checks, doctorCheck{
			Name:   "gateway_health",
			Status: "ok",
			Detail: fmt.Sprintf("%s reachable (%dms)", gw.BaseURL, hRes.LatencyMS),
			Data:   map[string]any{"url": gw.BaseURL, "latency_ms": hRes.LatencyMS},
		})
	}

	// 4. Gateway Access Point token & models.
	gwKey, gwKeySrc := a.resolveGatewayAPIKey()
	if gwKey == "" {
		checks = append(checks, doctorCheck{
			Name:   "gateway_access_point",
			Status: "warn",
			Detail: "No gateway access point token (asl_...) configured in env or credentials",
			Hint:   "Export AGENTSLOT_API_KEY=asl_... or run 'agentslot access-points list' / 'agentslot setup <client>'.",
		})
	} else if hErr == nil {
		mRes, mErr := gw.Do(ctx, http.MethodGet, "/v1/models", nil, nil)
		if mErr != nil || mRes.Status >= 400 {
			overallOK = false
			detail := fmt.Sprintf("Access point token (%s) failed /v1/models", gwKeySrc)
			if mErr != nil {
				detail += ": " + mErr.Error()
			} else {
				detail += fmt.Sprintf(" (HTTP %d)", mRes.Status)
			}
			checks = append(checks, doctorCheck{
				Name:   "gateway_access_point",
				Status: "fail",
				Detail: detail,
				Hint:   "Confirm AGENTSLOT_API_KEY is an active asl_... token and at least one instance is ready.",
			})
		} else {
			var parsed struct {
				Data []modelItem `json:"data"`
			}
			_ = json.Unmarshal(mRes.Body, &parsed)
			sample := []string{}
			for i, m := range parsed.Data {
				if i >= 5 {
					break
				}
				sample = append(sample, m.ID)
			}
			status := "ok"
			hint := ""
			if len(parsed.Data) == 0 {
				status = "warn"
				hint = "Token is valid but 0 models are exposed. Add credentials to an instance or connect agentslot-bridge."
			}
			checks = append(checks, doctorCheck{
				Name:   "gateway_access_point",
				Status: status,
				Detail: fmt.Sprintf("Valid token (%s): %d models available (%dms)", gwKeySrc, len(parsed.Data), mRes.LatencyMS),
				Hint:   hint,
				Data:   map[string]any{"source": gwKeySrc, "models_count": len(parsed.Data), "sample_models": sample, "request_id": mRes.RequestID},
			})
		}
	}

	// 5. Local tools & skills detection.
	home, _ := a.homeDir()
	wd, _ := a.workDir()
	installedTools := map[string]bool{}
	for _, bin := range []string{"claude", "codex", "opencode", "cursor", "agentslot-bridge"} {
		_, err := exec.LookPath(bin)
		installedTools[bin] = err == nil
	}
	skillLocations := []string{}
	for _, candidate := range []string{
		filepath.Join(wd, ".agents", "skills", "agentslot", "SKILL.md"),
		filepath.Join(wd, ".claude", "skills", "agentslot", "SKILL.md"),
		filepath.Join(home, ".agents", "skills", "agentslot", "SKILL.md"),
		filepath.Join(home, ".claude", "skills", "agentslot", "SKILL.md"),
	} {
		if _, err := os.Stat(candidate); err == nil {
			skillLocations = append(skillLocations, filepath.Dir(candidate))
		}
	}
	skillStatus := "ok"
	skillDetail := fmt.Sprintf("AgentSlot Skill found in %d location(s)", len(skillLocations))
	skillHint := ""
	if len(skillLocations) == 0 {
		skillStatus = "warn"
		skillDetail = "AgentSlot Skill is not installed in this project or home directory"
		skillHint = "Run 'agentslot skill install --target all --scope project' (or --scope user)."
	}
	checks = append(checks, doctorCheck{
		Name:   "local_skills",
		Status: skillStatus,
		Detail: skillDetail,
		Hint:   skillHint,
		Data:   map[string]any{"locations": skillLocations, "detected_binaries": installedTools},
	})

	if a.Opts.JSON {
		return a.writeJSON(map[string]any{
			"ok":     overallOK,
			"checks": checks,
		})
	}
	for _, c := range checks {
		tag := strings.ToUpper(c.Status)
		fmt.Fprintf(a.IO.Out, "[%-4s] %-22s %s\n", tag, c.Name, c.Detail)
		if c.Hint != "" {
			fmt.Fprintf(a.IO.Out, "       -> %s\n", c.Hint)
		}
	}
	return nil
}
