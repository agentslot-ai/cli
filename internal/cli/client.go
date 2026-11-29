package cli

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

func (a *App) httpClient(timeout time.Duration) *http.Client {
	if a.IO.HTTP != nil {
		return a.IO.HTTP
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if a.Opts.InsecureTLS {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
	}
}

// ControlClient talks to the AgentSlot Console API (https://app.agentslot.ai).
type ControlClient struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

func (a *App) controlClient(requireAuth bool) (*ControlClient, error) {
	tok, _ := a.resolveManagementToken()
	if requireAuth && tok == "" {
		return nil, authErr(
			"not_authenticated",
			"Not signed in to AgentSlot control plane.",
			"Run 'agentslot auth login' or set AGENTSLOT_TOKEN (aslp_...) from Console -> Settings.",
		)
	}
	return &ControlClient{
		BaseURL: a.resolveAPIURL(),
		Token:   tok,
		HTTP:    a.httpClient(30 * time.Second),
	}, nil
}

type apiErrorPayload struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (c *ControlClient) Do(ctx context.Context, method, path string, reqBody, out any) (int, error) {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return 0, &CLIError{Code: "encode_error", Message: err.Error(), ExitCode: ExitRuntime}
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, bodyReader)
	if err != nil {
		return 0, &CLIError{Code: "invalid_url", Message: err.Error(), ExitCode: ExitUsage}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "agentslot-cli/"+Version)
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, &CLIError{
			Code:     "network_error",
			Message:  fmt.Sprintf("Failed to reach %s: %v", c.BaseURL, err),
			ExitCode: ExitRuntime,
			Hint:     "Check network connectivity or override the origin with --api / AGENTSLOT_API.",
		}
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, &CLIError{Code: "read_error", Message: err.Error(), ExitCode: ExitRuntime}
	}
	if resp.StatusCode >= 400 {
		return resp.StatusCode, mapControlError(resp.StatusCode, raw)
	}
	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, &CLIError{
				Code:       "decode_error",
				Message:    fmt.Sprintf("Unexpected JSON response from %s %s: %v", method, path, err),
				ExitCode:   ExitRuntime,
				HTTPStatus: resp.StatusCode,
			}
		}
	}
	return resp.StatusCode, nil
}

func mapControlError(status int, raw []byte) error {
	var ep apiErrorPayload
	_ = json.Unmarshal(raw, &ep)
	code := strings.TrimSpace(ep.Error.Code)
	msg := strings.TrimSpace(ep.Error.Message)
	if code == "" {
		code = fmt.Sprintf("http_%d", status)
	}
	if msg == "" {
		msg = http.StatusText(status)
	}
	exitCode := ExitRuntime
	hint := ""
	switch status {
	case http.StatusBadRequest:
		exitCode = ExitUsage
	case http.StatusUnauthorized, http.StatusForbidden:
		exitCode = ExitAuth
		if code == "unauthenticated" {
			hint = "Run 'agentslot auth login' or export a valid AGENTSLOT_TOKEN (aslp_...)."
		}
	case http.StatusNotFound:
		exitCode = ExitNotFound
	case http.StatusConflict, http.StatusGone, http.StatusUnprocessableEntity:
		exitCode = ExitConflict
	}
	return &CLIError{
		Code:       code,
		Message:    msg,
		ExitCode:   exitCode,
		Hint:       hint,
		HTTPStatus: status,
	}
}

// GatewayClient talks to the unified inference gateway (https://api.agentslot.dev).
type GatewayClient struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

func (a *App) gatewayClient(requireKey bool) (*GatewayClient, error) {
	key, _ := a.resolveGatewayAPIKey()
	if requireKey && key == "" {
		return nil, authErr(
			"missing_api_key",
			"Gateway Access Point token (asl_...) is not set.",
			"Pass --api-key asl_..., export AGENTSLOT_API_KEY, or run 'agentslot access-points list' after signing in.",
		)
	}
	return &GatewayClient{
		BaseURL: a.resolveGatewayURL(),
		APIKey:  key,
		HTTP:    a.httpClient(45 * time.Second),
	}, nil
}

type gatewayResponse struct {
	Status    int
	RequestID string
	Body      []byte
	LatencyMS int64
}

func (g *GatewayClient) Do(ctx context.Context, method, path string, headers map[string]string, reqBody any) (gatewayResponse, error) {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return gatewayResponse{}, &CLIError{Code: "encode_error", Message: err.Error(), ExitCode: ExitRuntime}
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.BaseURL+path, bodyReader)
	if err != nil {
		return gatewayResponse{}, &CLIError{Code: "invalid_url", Message: err.Error(), ExitCode: ExitUsage}
	}
	req.Header.Set("User-Agent", "agentslot-cli/"+Version)
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if g.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+g.APIKey)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	start := time.Now()
	resp, err := g.HTTP.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return gatewayResponse{LatencyMS: latency}, &CLIError{
			Code:     "gateway_unreachable",
			Message:  fmt.Sprintf("Failed to reach gateway %s: %v", g.BaseURL, err),
			ExitCode: ExitRuntime,
			Hint:     "Check network connectivity or override the gateway URL with --gateway / AGENTSLOT_GATEWAY_URL.",
		}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return gatewayResponse{Status: resp.StatusCode, LatencyMS: latency}, &CLIError{
			Code:     "read_error",
			Message:  err.Error(),
			ExitCode: ExitRuntime,
		}
	}
	return gatewayResponse{
		Status:    resp.StatusCode,
		RequestID: resp.Header.Get("AgentSlot-Request-Id"),
		Body:      raw,
		LatencyMS: latency,
	}, nil
}
