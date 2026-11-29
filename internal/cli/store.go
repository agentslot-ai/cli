package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// FileConfig stores non-secret user defaults in config.json.
type FileConfig struct {
	APIURL     string `json:"api_url,omitempty"`
	GatewayURL string `json:"gateway_url,omitempty"`
}

// Credentials stores sensitive CLI tokens in credentials.json (0600).
type Credentials struct {
	ManagementToken string `json:"management_token,omitempty"`
	TokenPrefix     string `json:"token_prefix,omitempty"`
	TokenID         string `json:"token_id,omitempty"`
	UserEmail       string `json:"user_email,omitempty"`
	TenantID        string `json:"tenant_id,omitempty"`
	TenantName      string `json:"tenant_name,omitempty"`
	GatewayURL      string `json:"gateway_url,omitempty"`
	GatewayAPIKey   string `json:"gateway_api_key,omitempty"`
}

func (a *App) homeDir() (string, error) {
	if a.IO.HomeDir != "" {
		return a.IO.HomeDir, nil
	}
	return os.UserHomeDir()
}

func (a *App) workDir() (string, error) {
	if a.IO.WorkDir != "" {
		return a.IO.WorkDir, nil
	}
	return os.Getwd()
}

func (a *App) configDir() (string, error) {
	if a.IO.ConfigDir != "" {
		return a.IO.ConfigDir, nil
	}
	if env := strings.TrimSpace(os.Getenv("AGENTSLOT_CONFIG_DIR")); env != "" {
		return env, nil
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "agentslot"), nil
	}
	home, err := a.homeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "agentslot"), nil
}

func (a *App) loadConfig() FileConfig {
	dir, err := a.configDir()
	if err != nil {
		return FileConfig{}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return FileConfig{}
	}
	var cfg FileConfig
	_ = json.Unmarshal(raw, &cfg)
	return cfg
}

func (a *App) saveConfig(cfg FileConfig) error {
	dir, err := a.configDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "config.json"), append(raw, '\n'), 0o600)
}

func (a *App) loadCredentials() Credentials {
	dir, err := a.configDir()
	if err != nil {
		return Credentials{}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "credentials.json"))
	if err != nil {
		return Credentials{}
	}
	var creds Credentials
	_ = json.Unmarshal(raw, &creds)
	return creds
}

func (a *App) saveCredentials(creds Credentials) error {
	dir, err := a.configDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "credentials.json"), append(raw, '\n'), 0o600)
}

func (a *App) deleteCredentials() error {
	dir, err := a.configDir()
	if err != nil {
		return err
	}
	err = os.Remove(filepath.Join(dir, "credentials.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (a *App) resolveAPIURL() string {
	for _, candidate := range []string{
		a.Opts.APIURL,
		os.Getenv("AGENTSLOT_API"),
		a.loadConfig().APIURL,
		DefaultAPIURL,
	} {
		if v := strings.TrimRight(strings.TrimSpace(candidate), "/"); v != "" {
			return v
		}
	}
	return DefaultAPIURL
}

func (a *App) resolveGatewayURL() string {
	for _, candidate := range []string{
		a.Opts.GatewayURL,
		os.Getenv("AGENTSLOT_GATEWAY_URL"),
		a.loadConfig().GatewayURL,
		a.loadCredentials().GatewayURL,
		DefaultGatewayURL,
	} {
		if v := strings.TrimRight(strings.TrimSpace(candidate), "/"); v != "" {
			return v
		}
	}
	return DefaultGatewayURL
}

func (a *App) resolveManagementToken() (token string, source string) {
	if v := strings.TrimSpace(a.Opts.Token); v != "" {
		return v, "flag"
	}
	if v := strings.TrimSpace(os.Getenv("AGENTSLOT_TOKEN")); v != "" {
		return v, "env:AGENTSLOT_TOKEN"
	}
	if v := strings.TrimSpace(a.loadCredentials().ManagementToken); v != "" {
		return v, "credentials"
	}
	return "", ""
}

func (a *App) resolveGatewayAPIKey() (key string, source string) {
	if v := strings.TrimSpace(a.Opts.APIKey); v != "" {
		return v, "flag"
	}
	for _, envName := range []string{"AGENTSLOT_API_KEY", "ANTHROPIC_AUTH_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(envName)); strings.HasPrefix(v, "asl_") {
			return v, "env:" + envName
		}
	}
	if v := strings.TrimSpace(a.loadCredentials().GatewayAPIKey); v != "" {
		return v, "credentials"
	}
	return "", ""
}
