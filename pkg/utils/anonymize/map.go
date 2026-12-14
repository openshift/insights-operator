package anonymize

import (
	"regexp"
)

var SensitiveFieldPattern = regexp.MustCompile(`(?i)(token|key|secret|password|auth|url|host)`)

// Map redacts string values in m whose key matches SensitiveFieldPattern.
// Sensitivity propagates to all descendants so that nested fields like
// authorization.credentials are redacted even when "credentials" alone
// doesn't match the pattern — the parent "authorization" matches "auth".
func Map(m map[string]interface{}, sensitive bool) {
	for key, val := range m {
		isSensitive := sensitive || SensitiveFieldPattern.MatchString(key)
		switch v := val.(type) {
		case string:
			if isSensitive {
				m[key] = String(v)
			}
		case map[string]interface{}:
			Map(v, isSensitive)
		case []interface{}:
			slice(v, isSensitive)
		}
	}
}

func slice(s []interface{}, sensitive bool) {
	for i, item := range s {
		switch v := item.(type) {
		case map[string]interface{}:
			Map(v, sensitive)
		case string:
			if sensitive {
				s[i] = String(v)
			}
		}
	}
}
