package service

import (
	"NewAPI-Gateway/common"
	"encoding/json"
	"strings"
	"testing"
)

func TestConfiguredRequestRedactionIsIndependentOfTraceSetting(t *testing.T) {
	previousTraceEnabled := common.LLMTraceEnabled
	common.LLMTraceEnabled = false
	previousOptionMap := make(map[string]string)
	common.OptionMapRWMutex.Lock()
	for key, value := range common.OptionMap {
		previousOptionMap[key] = value
	}
	common.OptionMap = map[string]string{
		"LLMRequestRedactionEnabled": "true",
		"LLMRedactionWords":          "private-marker",
	}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.LLMTraceEnabled = previousTraceEnabled
		common.OptionMapRWMutex.Lock()
		common.OptionMap = previousOptionMap
		common.OptionMapRWMutex.Unlock()
	})

	body := []byte(`{"content":"private-marker"}`)
	if got := string(redactConfiguredLLMRequestBody(body)); strings.Contains(got, "private-marker") {
		t.Fatalf("request was not redacted with tracing disabled: %s", got)
	}
}

func TestRedactLLMRequestJSONCredentialFields(t *testing.T) {
	body := []byte(`{"model":"gpt-4","messages":[{"role":"user","content":"hello"},{"role":"tool","content":{"password":"p@ss word","nested":{"access_token":"token-value"}}}],"tools":[{"function":{"parameters":{"properties":{"password":{"type":"string","description":"Password field"}}}}}],"api_key":"key-value","temperature":0.25}`)
	got := redactLLMRequestBody(body, "")

	var request map[string]any
	if err := json.Unmarshal(got, &request); err != nil {
		t.Fatalf("redacted body is invalid JSON: %v", err)
	}
	if request["api_key"] != "[REDACTED]" {
		t.Fatalf("api_key = %#v", request["api_key"])
	}
	if request["model"] != "gpt-4" || request["temperature"] != 0.25 {
		t.Fatalf("non-sensitive fields changed: %#v", request)
	}
	messages := request["messages"].([]any)
	toolContent := messages[1].(map[string]any)["content"].(map[string]any)
	if toolContent["password"] != "[REDACTED]" {
		t.Fatalf("password = %#v", toolContent["password"])
	}
	nested := toolContent["nested"].(map[string]any)
	if nested["access_token"] != "[REDACTED]" {
		t.Fatalf("access_token = %#v", nested["access_token"])
	}
	if messages[0].(map[string]any)["content"] != "hello" {
		t.Fatalf("ordinary content changed: %#v", messages[0])
	}
	tools := request["tools"].([]any)
	parameters := tools[0].(map[string]any)["function"].(map[string]any)["parameters"].(map[string]any)
	properties := parameters["properties"].(map[string]any)
	passwordSchema := properties["password"].(map[string]any)
	if passwordSchema["type"] != "string" || passwordSchema["description"] != "Password field" {
		t.Fatalf("tool JSON schema was changed: %#v", passwordSchema)
	}
}

func TestRedactLLMRequestTextCredentialsAndKnownTokens(t *testing.T) {
	body := []byte("password=hunter2 api_key: sk-abcdefghijklmnopqrstuvwxyz123456 Bearer ghp_abcdefghijklmnopqrstuvwxyz0123456789AB Authorization: Bearer generic-token-value")
	got := string(redactLLMRequestBody(body, ""))
	for _, sensitive := range []string{"hunter2", "sk-abcdefghijklmnopqrstuvwxyz123456", "ghp_abcdefghijklmnopqrstuvwxyz0123456789AB", "generic-token-value"} {
		if strings.Contains(got, sensitive) {
			t.Fatalf("sensitive value %q survived: %s", sensitive, got)
		}
	}
	if !strings.Contains(got, "password=[REDACTED]") || !strings.Contains(got, "Bearer [REDACTED]") {
		t.Fatalf("labels or bearer scheme were not preserved: %s", got)
	}
}

func TestRedactLLMRequestPrivateKeyAndDatabaseURL(t *testing.T) {
	body := []byte("connect postgres://agent:db-password@db.example.test/app\n-----BEGIN PRIVATE KEY-----\nprivate-key-material\n-----END PRIVATE KEY-----")
	got := string(redactLLMRequestBody(body, ""))
	for _, sensitive := range []string{"db-password", "private-key-material"} {
		if strings.Contains(got, sensitive) {
			t.Fatalf("sensitive value %q survived: %s", sensitive, got)
		}
	}
	if !strings.Contains(got, "postgres://agent:[REDACTED]@db.example.test/app") {
		t.Fatalf("database URL structure was not preserved: %s", got)
	}
}

func TestRedactLLMRequestConfiguredTermsCaseInsensitively(t *testing.T) {
	body := []byte(`{"messages":[{"role":"user","content":"my Internal-Password is ABC123"}]}`)
	got := string(redactLLMRequestBody(body, "internal-password\nabc123\n"))
	if strings.Contains(strings.ToLower(got), "internal-password") || strings.Contains(got, "ABC123") {
		t.Fatalf("configured term survived: %s", got)
	}
	if strings.Count(got, "[REDACTED]") != 2 {
		t.Fatalf("expected two replacements, got %s", got)
	}
}

func TestRedactLLMRequestPreservesUnchangedAndMalformedBodies(t *testing.T) {
	unchanged := []byte("{ \"model\" : \"gpt-4\", \"messages\" : [] }")
	if got := redactLLMRequestBody(unchanged, ""); string(got) != string(unchanged) {
		t.Fatalf("unchanged JSON body was rewritten: %s", got)
	}
	malformed := []byte("not-json password='top secret'")
	got := string(redactLLMRequestBody(malformed, ""))
	if strings.Contains(got, "top secret") || !strings.Contains(got, "password='[REDACTED]'") {
		t.Fatalf("malformed JSON fallback did not redact text: %s", got)
	}
	if got := redactLLMRequestBody([]byte(""), "term"); len(got) != 0 {
		t.Fatalf("empty body changed: %q", got)
	}
}

func TestRedactLLMRequestPreservesJSONNumbersWhenChanged(t *testing.T) {
	body := []byte(`{"password":"secret","large":123456789012345678901234567890}`)
	got := string(redactLLMRequestBody(body, ""))
	if !strings.Contains(got, `"large":123456789012345678901234567890`) {
		t.Fatalf("large JSON number changed: %s", got)
	}
}
