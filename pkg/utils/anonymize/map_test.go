package anonymize

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_Map(t *testing.T) {
	m := map[string]interface{}{
		"receivers": []interface{}{
			map[string]interface{}{
				"name": "test-receiver",
				"webhook_configs": []interface{}{
					map[string]interface{}{
						"url":        "https://example.com/webhook",
						"max_alerts": 5,
					},
				},
				"email_configs": []interface{}{
					map[string]interface{}{
						"to":            "oncall@example.com",
						"smarthost":     "smtp.example.com:587",
						"auth_password": "pass",
						"send_resolved": true,
					},
				},
				"slack_configs": []interface{}{
					map[string]interface{}{
						"api_url": "https://hooks.slack.com/services/T00/B00/XXXX",
						"channel": "#alerts",
					},
				},
			},
		},
		"route": map[string]interface{}{
			"receiver": "test-receiver",
			"group_by": []interface{}{"namespace"},
		},
		"inhibit_rules": []interface{}{
			map[string]interface{}{
				"source_matchers": []interface{}{`severity="critical"`},
				"target_matchers": []interface{}{`severity="warning"`},
				"equal":           []interface{}{"namespace"},
			},
		},
	}

	Map(m, false)

	receivers := m["receivers"].([]interface{})
	recv := receivers[0].(map[string]interface{})

	// Sensitive keys anonymized
	whCfg := recv["webhook_configs"].([]interface{})[0].(map[string]interface{})
	assert.Equal(t, String("https://example.com/webhook"), whCfg["url"])
	assert.Equal(t, 5, whCfg["max_alerts"])

	emailCfg := recv["email_configs"].([]interface{})[0].(map[string]interface{})
	assert.Equal(t, "oncall@example.com", emailCfg["to"])
	assert.Equal(t, String("smtp.example.com:587"), emailCfg["smarthost"])
	assert.Equal(t, String("pass"), emailCfg["auth_password"])
	assert.Equal(t, true, emailCfg["send_resolved"])

	slackCfg := recv["slack_configs"].([]interface{})[0].(map[string]interface{})
	assert.Equal(t, String("https://hooks.slack.com/services/T00/B00/XXXX"), slackCfg["api_url"])
	assert.Equal(t, "#alerts", slackCfg["channel"])

	// Receiver name preserved
	assert.Equal(t, "test-receiver", recv["name"])

	// Route and inhibit rules unchanged
	route := m["route"].(map[string]interface{})
	assert.Equal(t, "test-receiver", route["receiver"])
	assert.Equal(t, []interface{}{"namespace"}, route["group_by"])

	rules := m["inhibit_rules"].([]interface{})
	rule := rules[0].(map[string]interface{})
	assert.Equal(t, []interface{}{`severity="critical"`}, rule["source_matchers"])
	assert.Equal(t, []interface{}{`severity="warning"`}, rule["target_matchers"])
}

func Test_Map_nestedCredentials(t *testing.T) {
	m := map[string]interface{}{
		"receivers": []interface{}{
			map[string]interface{}{
				"name": "bearer-receiver",
				"webhook_configs": []interface{}{
					map[string]interface{}{
						"http_config": map[string]interface{}{
							"authorization": map[string]interface{}{
								"type":        "Bearer",
								"credentials": "my-bearer-token",
							},
							"basic_auth": map[string]interface{}{
								"username": "admin",
								"password": "s3cret",
							},
						},
						"url": "https://webhook.example.com/alert",
					},
				},
			},
		},
		"route": map[string]interface{}{
			"receiver": "bearer-receiver",
			"routes": []interface{}{
				map[string]interface{}{
					"receiver": "bearer-receiver",
					"matchers": []interface{}{`severity="critical"`},
				},
			},
		},
	}

	Map(m, false)

	receivers := m["receivers"].([]interface{})
	whCfgs := receivers[0].(map[string]interface{})["webhook_configs"].([]interface{})
	httpCfg := whCfgs[0].(map[string]interface{})["http_config"].(map[string]interface{})

	// authorization.credentials anonymized via parent "authorization" matching "auth"
	authz := httpCfg["authorization"].(map[string]interface{})
	assert.Equal(t, String("Bearer"), authz["type"])
	assert.Equal(t, String("my-bearer-token"), authz["credentials"])

	// basic_auth children anonymized via parent "basic_auth" matching "auth"
	basicAuth := httpCfg["basic_auth"].(map[string]interface{})
	assert.Equal(t, String("admin"), basicAuth["username"])
	assert.Equal(t, String("s3cret"), basicAuth["password"])

	// url is anonymized by its own key matching the pattern
	assert.Equal(t, String("https://webhook.example.com/alert"), whCfgs[0].(map[string]interface{})["url"])

	// route structure is preserved (non-sensitive nested maps)
	route := m["route"].(map[string]interface{})
	assert.Equal(t, "bearer-receiver", route["receiver"])
	routes := route["routes"].([]interface{})
	subRoute := routes[0].(map[string]interface{})
	assert.Equal(t, "bearer-receiver", subRoute["receiver"])
	assert.Equal(t, []interface{}{`severity="critical"`}, subRoute["matchers"])
}
