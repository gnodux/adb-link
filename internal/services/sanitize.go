package services

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/gnodux/adb-link/internal/models"
)

var sensitiveOptionKeyRE = regexp.MustCompile(`(?i)(pass|secret|token|key|credential|auth)`)

// SanitizeDatasourceConfig returns a deep-copied config with the connection
// password and credential-like options masked. The input is never mutated.
func SanitizeDatasourceConfig(cfg models.DatasourceConfig) models.DatasourceConfig {
	out := cfg
	if out.Connection.Password != "" {
		out.Connection.Password = "***"
	}
	if len(cfg.Options) > 0 {
		out.Options = maskOptions(cfg.Options)
	}
	return out
}

func maskOptions(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		if sensitiveOptionKeyRE.MatchString(k) {
			out[k] = "***"
			continue
		}
		switch val := v.(type) {
		case map[string]any:
			out[k] = maskOptions(val)
		case map[string]string:
			cp := make(map[string]string, len(val))
			for sk, sv := range val {
				if sensitiveOptionKeyRE.MatchString(sk) {
					cp[sk] = "***"
				} else {
					cp[sk] = sv
				}
			}
			out[k] = cp
		default:
			out[k] = v
		}
	}
	return out
}

// SensitiveOptionValues collects string values of credential-like option keys
// so they can be passed to RedactSecrets.
func SensitiveOptionValues(options map[string]any) []string {
	var vals []string
	for k, v := range options {
		if !sensitiveOptionKeyRE.MatchString(k) {
			continue
		}
		if s, ok := v.(string); ok && s != "" {
			vals = append(vals, s)
		}
	}
	return vals
}

// RedactSecrets removes credential values (raw and URL-escaped forms) from an
// error message before it is returned to a client. Empty secrets are ignored.
func RedactSecrets(err error, secrets ...string) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	for _, s := range secrets {
		if s == "" {
			continue
		}
		msg = strings.ReplaceAll(msg, s, "***")
		msg = strings.ReplaceAll(msg, url.QueryEscape(s), "***")
		msg = strings.ReplaceAll(msg, url.PathEscape(s), "***")
	}
	const maxLen = 400
	if len(msg) > maxLen {
		msg = msg[:maxLen] + "…"
	}
	return msg
}
