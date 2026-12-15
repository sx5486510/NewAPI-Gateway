package model

import "testing"

func TestRebuildRoutesUsesProviderModelStatusAcrossRefreshes(t *testing.T) {
	setupModelRouteTestDB(t)

	if err := RebuildRoutesForProvider(7, []ModelRoute{{
		ModelName: "new-model", ProviderId: 7, ProviderTokenId: 70, Enabled: true,
	}}); err != nil {
		t.Fatalf("initial rebuild: %v", err)
	}
	var route ModelRoute
	if err := DB.First(&route).Error; err != nil {
		t.Fatalf("load initial route: %v", err)
	}
	if route.Enabled {
		t.Fatal("newly discovered model should start disabled")
	}

	if err := UpdateModelRouteFields(route.Id, map[string]interface{}{"enabled": true}); err != nil {
		t.Fatalf("enable model: %v", err)
	}
	if err := RebuildRoutesForProvider(7, nil); err != nil {
		t.Fatalf("remove model during refresh: %v", err)
	}
	if err := RebuildRoutesForProvider(7, []ModelRoute{{
		ModelName: "new-model", ProviderId: 7, ProviderTokenId: 70, Enabled: false,
	}}); err != nil {
		t.Fatalf("restore model: %v", err)
	}
	if err := DB.First(&route).Error; err != nil {
		t.Fatalf("load restored route: %v", err)
	}
	if !route.Enabled {
		t.Fatal("restored model should retain its enabled state")
	}
}

func TestRouteMatchesCanonicalAndUpstreamModelNames(t *testing.T) {
	const gatewayName = "gateway-deepseek"
	const upstreamName = "mistral-vibe/deepseek-v4-1-flash-1017"
	mapping := map[string]string{
		gatewayName: upstreamName,
	}
	lookup := buildProviderModelAliasLookup(mapping)

	if !routeMatchesRequestedModel(
		gatewayName,
		gatewayName,
		gatewayName,
		"gateway-deepseek",
		lookup,
	) {
		t.Fatal("Gateway model name should match the route")
	}
	if !routeMatchesRequestedModel(
		gatewayName,
		upstreamName,
		upstreamName,
		upstreamName,
		lookup,
	) {
		t.Fatal("upstream model name should still resolve to its Gateway route")
	}
}
