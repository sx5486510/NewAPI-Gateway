package model

import "testing"

func TestResolveProviderGatewayModelName(t *testing.T) {
	const upstreamName = "mistral-vibe/deepseek-v4-1-flash-1017"

	if got, ok := ResolveProviderGatewayModelName(map[string]string{
		"deepseek-v4.1-flash-1017": upstreamName,
	}, upstreamName); !ok || got != "deepseek-v4.1-flash-1017" {
		t.Fatalf("resolved model = %q, %v, want canonical name", got, ok)
	}
	if got, ok := ResolveProviderGatewayModelName(map[string]string{
		"first-name":  upstreamName,
		"second-name": upstreamName,
	}, upstreamName); ok || got != "" {
		t.Fatalf("ambiguous mapping = %q, %v, want no mapping", got, ok)
	}
}
