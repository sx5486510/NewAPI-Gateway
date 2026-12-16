package model

import (
	"NewAPI-Gateway/common"
	"encoding/json"
	"strconv"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupModelRouteTestDB(t *testing.T) {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open in-memory sqlite: %v", err)
	}

	DB = db
	if err := DB.AutoMigrate(&Provider{}, &ProviderToken{}, &ModelRoute{}, &ModelRouteSystemPromptSnapshot{}, &ModelPricing{}, &UsageLog{}, &Option{}, &SystemPrompt{}); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}

	common.OptionMapRWMutex.Lock()
	common.OptionMap = map[string]string{
		routingUsageWindowHoursOptionKey: "24",
		routingBaseWeightFactorOptionKey: "1",
		routingValueScoreFactorOptionKey: "0",
		routingHealthEnabledOptionKey:    "false",
	}
	common.OptionMapRWMutex.Unlock()
	common.GlobalRouteCooldown = common.NewRouteCooldownManager(func() common.RouteCooldownConfig {
		return common.RouteCooldownConfig{Enabled: false}
	})
}

func TestModelRouteOverviewCooldownCauseJSONContract(t *testing.T) {
	status := ModelRouteOverviewItem{
		CooldownCauseHTTPStatus:  429,
		CooldownCauseReasonCode:  "rate_limited",
		CooldownCauseMessage:     "Too many requests",
		CooldownCauseTriggeredAt: 123,
		CooldownTriggerCount:     3,
	}
	data, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"cooldown_cause_http_status", "cooldown_cause_reason_code", "cooldown_cause_message", "cooldown_cause_triggered_at", "cooldown_trigger_count"} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("missing %s in %s", key, data)
		}
	}
}

func TestRouteSystemPromptPatchDistinguishesOmittedNullAndNumeric(t *testing.T) {
	tests := []struct {
		body       string
		wantUpdate bool
		wantValue  interface{}
	}{
		{body: `{}`, wantUpdate: false},
		{body: `{"system_prompt_id":null}`, wantUpdate: true, wantValue: nil},
		{body: `{"system_prompt_id":12}`, wantUpdate: true, wantValue: 12},
	}
	for _, tt := range tests {
		var patch ModelRoutePatch
		if err := json.Unmarshal([]byte(tt.body), &patch); err != nil {
			t.Fatalf("unmarshal %s: %v", tt.body, err)
		}
		value, ok := patch.ToUpdates()["system_prompt_id"]
		if ok != tt.wantUpdate || (ok && value != tt.wantValue) {
			t.Fatalf("patch %s produced value %#v, present %v", tt.body, value, ok)
		}
	}
}

func TestRouteSystemPromptBindingAcceptsAnyExistingPreset(t *testing.T) {
	setupModelRouteTestDB(t)
	route := ModelRoute{ModelName: "gpt-4", ProviderId: 1, ProviderTokenId: 1, Enabled: true}
	if err := DB.Create(&route).Error; err != nil {
		t.Fatal(err)
	}
	matching := SystemPrompt{Name: "matching", ModelName: "gpt-4", Content: "content"}
	other := SystemPrompt{Name: "other", ModelName: "gpt-4o", Content: "content"}
	if err := DB.Create(&matching).Error; err != nil {
		t.Fatal(err)
	}
	if err := DB.Create(&other).Error; err != nil {
		t.Fatal(err)
	}

	if err := UpdateModelRouteFields(route.Id, map[string]interface{}{"system_prompt_id": matching.Id}); err != nil {
		t.Fatalf("bind matching preset: %v", err)
	}
	var stored ModelRoute
	if err := DB.First(&stored, route.Id).Error; err != nil {
		t.Fatal(err)
	}
	if stored.SystemPromptId == nil || *stored.SystemPromptId != matching.Id {
		t.Fatalf("matching binding was not stored: %+v", stored)
	}
	if err := UpdateModelRouteFields(route.Id, map[string]interface{}{"system_prompt_id": other.Id}); err != nil {
		t.Fatalf("expected cross-model preset to be accepted: %v", err)
	}
	if err := UpdateModelRouteFields(route.Id, map[string]interface{}{"system_prompt_id": 99999}); err == nil || err.Error() != "system prompt not found" {
		t.Fatalf("expected stable missing preset error, got %v", err)
	}
}

func TestBuildRouteAttemptsSkipsRuntimeUnavailableProvider(t *testing.T) {
	setupModelRouteTestDB(t)
	provider := &Provider{
		Name:         "embedded-test",
		BaseURL:      "http://127.0.0.1:29001",
		ApiKey:       "test-key",
		ProviderType: ProviderTypeKeyOnly,
		Status:       common.UserStatusEnabled,
		Priority:     0,
		Weight:       10,
	}
	if err := DB.Create(provider).Error; err != nil {
		t.Fatal(err)
	}
	token := &ProviderToken{
		ProviderId: provider.Id,
		SkKey:      "test-token",
		Status:     common.UserStatusEnabled,
	}
	if err := DB.Create(token).Error; err != nil {
		t.Fatal(err)
	}
	route := &ModelRoute{
		ModelName:       "fixture-model",
		ProviderTokenId: token.Id,
		ProviderId:      provider.Id,
		Enabled:         true,
		Priority:        0,
		Weight:          10,
	}
	if err := DB.Create(route).Error; err != nil {
		t.Fatal(err)
	}

	common.SetProviderRuntimeAvailable(provider.Id, false)
	t.Cleanup(func() { common.ClearProviderRuntimeAvailability(provider.Id) })

	if _, err := BuildRouteAttemptsByPriority("fixture-model", ""); err == nil {
		t.Fatal("expected no route when provider runtime unavailable")
	}

	common.SetProviderRuntimeAvailable(provider.Id, true)
	attempts, err := BuildRouteAttemptsByPriority("fixture-model", "")
	if err != nil {
		t.Fatalf("build route attempts: %v", err)
	}
	if len(attempts) == 0 || len(attempts[0]) == 0 {
		t.Fatal("expected route attempts after marking available")
	}
	if attempts[0][0].Token.Id != token.Id {
		t.Fatalf("expected token %d, got %d", token.Id, attempts[0][0].Token.Id)
	}
}

func TestBuildRouteAttemptsSkipsEmbeddedProvidersOwnedByOtherInstances(t *testing.T) {
	setupModelRouteTestDB(t)
	t.Setenv("GATEWAY_INSTANCE_ID", "dev-19")

	localProvider := &Provider{
		Name:         "__embedded_cpa__@dev-19",
		BaseURL:      "http://127.0.0.1:29001",
		ApiKey:       "local-key",
		ProviderType: ProviderTypeKeyOnly,
		Status:       common.UserStatusEnabled,
	}
	if err := DB.Create(localProvider).Error; err != nil {
		t.Fatalf("create local provider: %v", err)
	}
	localToken := &ProviderToken{
		ProviderId: localProvider.Id,
		SkKey:      "local-token",
		Status:     common.UserStatusEnabled,
	}
	if err := DB.Create(localToken).Error; err != nil {
		t.Fatalf("create local token: %v", err)
	}
	if err := DB.Create(&ModelRoute{
		ModelName:       "fixture-model",
		ProviderTokenId: localToken.Id,
		ProviderId:      localProvider.Id,
		Enabled:         true,
	}).Error; err != nil {
		t.Fatalf("create local route: %v", err)
	}

	remoteProvider := &Provider{
		Name:         "__embedded_cpa__@prod-37",
		BaseURL:      "http://127.0.0.1:29002",
		ApiKey:       "remote-key",
		ProviderType: ProviderTypeKeyOnly,
		Status:       common.UserStatusEnabled,
	}
	if err := DB.Create(remoteProvider).Error; err != nil {
		t.Fatalf("create remote provider: %v", err)
	}
	remoteToken := &ProviderToken{
		ProviderId: remoteProvider.Id,
		SkKey:      "remote-token",
		Status:     common.UserStatusEnabled,
	}
	if err := DB.Create(remoteToken).Error; err != nil {
		t.Fatalf("create remote token: %v", err)
	}
	if err := DB.Create(&ModelRoute{
		ModelName:       "fixture-model",
		ProviderTokenId: remoteToken.Id,
		ProviderId:      remoteProvider.Id,
		Enabled:         true,
	}).Error; err != nil {
		t.Fatalf("create remote route: %v", err)
	}

	attempts, err := BuildRouteAttemptsByPriority("fixture-model", "")
	if err != nil {
		t.Fatalf("build route attempts: %v", err)
	}
	if len(attempts) != 1 || len(attempts[0]) != 1 {
		t.Fatalf("expected only the local embedded provider route, got %#v", attempts)
	}
	if attempts[0][0].Provider.Id != localProvider.Id {
		t.Fatalf("expected local provider %d, got %d", localProvider.Id, attempts[0][0].Provider.Id)
	}
}

func TestRouteSystemPromptPatchClearAndOmission(t *testing.T) {
	setupModelRouteTestDB(t)
	prompt := SystemPrompt{Name: "preset", ModelName: "gpt-4", Content: "content"}
	if err := DB.Create(&prompt).Error; err != nil {
		t.Fatal(err)
	}
	route := ModelRoute{ModelName: "gpt-4", ProviderId: 1, ProviderTokenId: 1, Enabled: true, SystemPromptId: &prompt.Id}
	if err := DB.Create(&route).Error; err != nil {
		t.Fatal(err)
	}

	var omitted ModelRoutePatch
	if err := json.Unmarshal([]byte(`{"enabled":false}`), &omitted); err != nil {
		t.Fatal(err)
	}
	if err := UpdateModelRouteFields(route.Id, omitted.ToUpdates()); err != nil {
		t.Fatal(err)
	}
	var stored ModelRoute
	if err := DB.First(&stored, route.Id).Error; err != nil {
		t.Fatal(err)
	}
	if stored.SystemPromptId == nil || *stored.SystemPromptId != prompt.Id {
		t.Fatal("omitted binding changed")
	}

	var clear ModelRoutePatch
	if err := json.Unmarshal([]byte(`{"system_prompt_id":null}`), &clear); err != nil {
		t.Fatal(err)
	}
	if err := UpdateModelRouteFields(route.Id, clear.ToUpdates()); err != nil {
		t.Fatal(err)
	}
	if err := DB.First(&stored, route.Id).Error; err != nil {
		t.Fatal(err)
	}
	if stored.SystemPromptId != nil {
		t.Fatalf("expected cleared binding, got %v", *stored.SystemPromptId)
	}
}

func TestBatchRouteSystemPromptMissingBindingRollsBackAllChanges(t *testing.T) {
	setupModelRouteTestDB(t)
	prompt := SystemPrompt{Name: "wrong", ModelName: "gpt-other", Content: "content"}
	if err := DB.Create(&prompt).Error; err != nil {
		t.Fatal(err)
	}
	route1 := ModelRoute{ModelName: "gpt-4", ProviderId: 1, ProviderTokenId: 1, Enabled: true}
	route2 := ModelRoute{ModelName: "gpt-4", ProviderId: 1, ProviderTokenId: 2, Enabled: true}
	if err := DB.Create(&route1).Error; err != nil {
		t.Fatal(err)
	}
	if err := DB.Create(&route2).Error; err != nil {
		t.Fatal(err)
	}
	disabled := false
	err := BatchUpdateModelRoutes([]ModelRoutePatch{
		{Id: route1.Id, Enabled: &disabled},
		{Id: route2.Id, SystemPromptId: NullableSystemPromptID{Set: true, Value: func() *int { id := prompt.Id + 99999; return &id }()}},
	})
	if err == nil {
		t.Fatal("expected invalid binding")
	}
	var stored ModelRoute
	if err := DB.First(&stored, route1.Id).Error; err != nil {
		t.Fatal(err)
	}
	if !stored.Enabled {
		t.Fatal("expected first update rolled back")
	}
}

func insertRouteCandidate(t *testing.T, providerID int, tokenID int, priority int, weight int) {
	t.Helper()

	provider := Provider{
		Id:       providerID,
		Name:     "provider",
		BaseURL:  "https://example.com",
		Status:   common.UserStatusEnabled,
		Priority: priority,
		Weight:   weight,
	}
	if err := DB.Create(&provider).Error; err != nil {
		t.Fatalf("create provider: %v", err)
	}

	token := ProviderToken{
		Id:         tokenID,
		ProviderId: providerID,
		Name:       "token",
		GroupName:  "default",
		Status:     common.UserStatusEnabled,
		Priority:   priority,
		Weight:     weight,
	}
	if err := DB.Create(&token).Error; err != nil {
		t.Fatalf("create token: %v", err)
	}

	route := ModelRoute{
		ModelName:       "gpt-test",
		ProviderId:      providerID,
		ProviderTokenId: tokenID,
		Enabled:         true,
		Priority:        priority,
		Weight:          weight,
	}
	if err := DB.Create(&route).Error; err != nil {
		t.Fatalf("create route: %v", err)
	}
}

func TestBuildRouteAttemptsIgnoresPriorityTiers(t *testing.T) {
	setupModelRouteTestDB(t)

	insertRouteCandidate(t, 1, 101, 100, 10)
	insertRouteCandidate(t, 2, 102, 0, 10)

	plan, err := BuildRouteAttemptsByPriority("gpt-test", "")
	if err != nil {
		t.Fatalf("build route attempts: %v", err)
	}
	if len(plan) != 1 {
		t.Fatalf("expected a single retry group when priority is ignored, got %d", len(plan))
	}
	if len(plan[0]) != 2 {
		t.Fatalf("expected both routes in the same retry group, got %d", len(plan[0]))
	}
}

func TestBuildRouteAttemptsFiltersRoutesAboveDefaultPriceGuardLimit(t *testing.T) {
	setupModelRouteTestDB(t)

	insertRouteCandidate(t, 1, 101, 0, 10)
	insertRouteCandidate(t, 2, 102, 0, 10)
	if err := DB.Create(&ModelPricing{ProviderId: 1, ModelName: "gpt-test", ModelRatio: 10, CompletionRatio: 1}).Error; err != nil {
		t.Fatalf("create affordable pricing: %v", err)
	}
	if err := DB.Create(&ModelPricing{ProviderId: 2, ModelName: "gpt-test", ModelRatio: 40, CompletionRatio: 1}).Error; err != nil {
		t.Fatalf("create expensive pricing: %v", err)
	}

	plan, err := BuildRouteAttemptsByPriority("gpt-test", "")
	if err != nil {
		t.Fatalf("build route attempts: %v", err)
	}
	if len(plan) != 1 || len(plan[0]) != 1 {
		t.Fatalf("expected only the affordable route to participate, got %#v", plan)
	}
	if plan[0][0].Route.ProviderId != 1 {
		t.Fatalf("expected provider 1 to remain, got provider %d", plan[0][0].Route.ProviderId)
	}
}

func TestBuildRouteAttemptsKeepsExpensiveRoutesWhenPriceGuardDisabled(t *testing.T) {
	setupModelRouteTestDB(t)
	common.OptionMapRWMutex.Lock()
	common.OptionMap[routingPriceGuardEnabledOptionKey] = "false"
	common.OptionMapRWMutex.Unlock()

	insertRouteCandidate(t, 1, 101, 0, 10)
	if err := DB.Create(&ModelPricing{ProviderId: 1, ModelName: "gpt-test", ModelRatio: 40, CompletionRatio: 1}).Error; err != nil {
		t.Fatalf("create expensive pricing: %v", err)
	}

	plan, err := BuildRouteAttemptsByPriority("gpt-test", "")
	if err != nil {
		t.Fatalf("build route attempts: %v", err)
	}
	if len(plan) != 1 || len(plan[0]) != 1 {
		t.Fatalf("expected expensive route to participate when price guard is disabled, got %#v", plan)
	}
}

func TestBuildRouteAttemptsDeduplicatesSameProviderTokenAcrossModelAliases(t *testing.T) {
	setupModelRouteTestDB(t)
	provider := Provider{Id: 1, Name: "provider", Status: common.UserStatusEnabled}
	token := ProviderToken{Id: 101, ProviderId: 1, Name: "token", GroupName: "default", Status: common.UserStatusEnabled}
	if err := DB.Create(&provider).Error; err != nil {
		t.Fatal(err)
	}
	if err := DB.Create(&token).Error; err != nil {
		t.Fatal(err)
	}
	routes := []ModelRoute{
		{ModelName: "deepseek-v4-flash", ProviderId: 1, ProviderTokenId: 101, Enabled: true},
		{ModelName: "deepseek/deepseek-v4-flash", ProviderId: 1, ProviderTokenId: 101, Enabled: true},
	}
	if err := DB.Create(&routes).Error; err != nil {
		t.Fatal(err)
	}
	common.SetProviderRuntimeAvailable(1, true)
	if err := DB.Create(&ModelPricing{ProviderId: 1, ModelName: "deepseek-v4-flash", EnableGroups: `["default"]`}).Error; err != nil {
		t.Fatal(err)
	}
	attempts, err := BuildRouteAttemptsByPriority("deepseek-v4-flash", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 1 || len(attempts[0]) != 1 {
		t.Fatalf("expected one token candidate, got %#v", attempts)
	}
}

func TestComputeRouteContributionIgnoresManualWeight(t *testing.T) {
	lowWeight := computeRouteContribution(-10, 1, 1, 1, 0)
	highWeight := computeRouteContribution(100, 1, 1, 1, 0)

	if lowWeight != highWeight {
		t.Fatalf("expected manual weight to be ignored, got low=%f high=%f", lowWeight, highWeight)
	}
	if lowWeight <= 0 {
		t.Fatalf("expected positive baseline contribution, got %f", lowWeight)
	}
}

func TestUpdateModelRouteFieldsNormalizesClientRestrictions(t *testing.T) {
	setupModelRouteTestDB(t)

	route := ModelRoute{
		ModelName:       "gpt-test",
		ProviderId:      1,
		ProviderTokenId: 101,
		Enabled:         true,
		AllowCodex:      true,
	}
	if err := DB.Create(&route).Error; err != nil {
		t.Fatalf("create route: %v", err)
	}

	if err := UpdateModelRouteFields(route.Id, map[string]interface{}{
		"allow_codex":   true,
		"allow_cc":      true,
		"block_clients": true,
	}); err != nil {
		t.Fatalf("update route: %v", err)
	}

	var stored ModelRoute
	if err := DB.First(&stored, route.Id).Error; err != nil {
		t.Fatalf("load route: %v", err)
	}
	if stored.AllowCodex {
		t.Fatal("expected allow_codex to be cleared when block_clients is enabled")
	}
	if stored.AllowCC {
		t.Fatal("expected allow_cc to be cleared when block_clients is enabled")
	}
	if !stored.BlockClients {
		t.Fatal("expected block_clients to be saved")
	}
}

func TestBatchUpdateModelRoutesSavesDisabledRouteAndOverviewReadsIt(t *testing.T) {
	setupModelRouteTestDB(t)

	provider := Provider{
		Id:      1,
		Name:    "provider",
		BaseURL: "https://example.com",
		Status:  common.UserStatusEnabled,
	}
	if err := DB.Create(&provider).Error; err != nil {
		t.Fatalf("create provider: %v", err)
	}

	token := ProviderToken{
		Id:         101,
		ProviderId: 1,
		Name:       "token",
		GroupName:  "default",
		Status:     common.UserStatusEnabled,
	}
	if err := DB.Create(&token).Error; err != nil {
		t.Fatalf("create token: %v", err)
	}

	route := ModelRoute{
		ModelName:       "gpt-test",
		ProviderId:      1,
		ProviderTokenId: 101,
		Enabled:         true,
	}
	if err := DB.Create(&route).Error; err != nil {
		t.Fatalf("create route: %v", err)
	}

	enabled := false
	if err := BatchUpdateModelRoutes([]ModelRoutePatch{{
		Id:      route.Id,
		Enabled: &enabled,
	}}); err != nil {
		t.Fatalf("batch update route: %v", err)
	}

	var stored ModelRoute
	if err := DB.First(&stored, route.Id).Error; err != nil {
		t.Fatalf("load route: %v", err)
	}
	if stored.Enabled {
		t.Fatal("expected batch update to persist enabled=false")
	}

	overview, err := GetModelRouteOverview("", 0, false)
	if err != nil {
		t.Fatalf("get route overview: %v", err)
	}
	if len(overview) != 1 {
		t.Fatalf("expected one overview route, got %d", len(overview))
	}
	if overview[0].Enabled {
		t.Fatal("expected overview to read enabled=false")
	}
}

func TestGetModelRouteOverviewIncludesTokenQuota(t *testing.T) {
	setupModelRouteTestDB(t)

	provider := Provider{
		Id:     1,
		Name:   "provider",
		Status: common.UserStatusEnabled,
	}
	if err := DB.Create(&provider).Error; err != nil {
		t.Fatalf("create provider: %v", err)
	}

	tokens := []ProviderToken{
		{
			Id:          101,
			ProviderId:  1,
			Name:        "limited",
			Status:      common.UserStatusEnabled,
			RemainQuota: 250000,
			UsedQuota:   750000,
		},
		{
			Id:             102,
			ProviderId:     1,
			Name:           "unlimited",
			Status:         common.UserStatusEnabled,
			UnlimitedQuota: true,
		},
	}
	if err := DB.Create(&tokens).Error; err != nil {
		t.Fatalf("create tokens: %v", err)
	}

	routes := []ModelRoute{
		{ModelName: "finite-model", ProviderId: 1, ProviderTokenId: 101, Enabled: true},
		{ModelName: "unlimited-model", ProviderId: 1, ProviderTokenId: 102, Enabled: true},
		{ModelName: "orphan-model", ProviderId: 1, ProviderTokenId: 103, Enabled: true},
	}
	if err := DB.Create(&routes).Error; err != nil {
		t.Fatalf("create routes: %v", err)
	}

	overview, err := GetModelRouteOverview("", 0, false)
	if err != nil {
		t.Fatalf("get route overview: %v", err)
	}
	if len(overview) != 3 {
		t.Fatalf("expected three overview routes, got %d", len(overview))
	}

	byModel := make(map[string]*ModelRouteOverviewItem, len(overview))
	for _, item := range overview {
		byModel[item.ModelName] = item
	}

	finite := byModel["finite-model"]
	if finite == nil {
		t.Fatal("finite route missing from overview")
	}
	if finite.TokenUnlimitedQuota == nil || *finite.TokenUnlimitedQuota ||
		finite.TokenRemainQuota == nil || *finite.TokenRemainQuota != 250000 ||
		finite.TokenUsedQuota == nil || *finite.TokenUsedQuota != 750000 {
		t.Fatalf("unexpected finite token quota: %+v", finite)
	}

	unlimited := byModel["unlimited-model"]
	if unlimited == nil || unlimited.TokenUnlimitedQuota == nil || !*unlimited.TokenUnlimitedQuota {
		t.Fatalf("expected unlimited token quota: %+v", unlimited)
	}

	orphan := byModel["orphan-model"]
	if orphan == nil {
		t.Fatal("orphan route missing from overview")
	}
	if orphan.TokenUnlimitedQuota != nil || orphan.TokenRemainQuota != nil || orphan.TokenUsedQuota != nil {
		t.Fatalf("expected missing token quota to remain nil: %+v", orphan)
	}
}

func TestRebuildRoutesForProviderPreservesDisabledRoute(t *testing.T) {
	setupModelRouteTestDB(t)

	route := ModelRoute{
		ModelName:       "gpt-test",
		ProviderId:      1,
		ProviderTokenId: 101,
		Enabled:         false,
	}
	if err := DB.Create(&route).Error; err != nil {
		t.Fatalf("create route: %v", err)
	}
	if err := UpdateModelRouteFields(route.Id, map[string]interface{}{"enabled": false}); err != nil {
		t.Fatalf("disable route: %v", err)
	}

	if err := RebuildRoutesForProvider(1, []ModelRoute{
		{
			ModelName:       "gpt-test",
			ProviderId:      1,
			ProviderTokenId: 101,
			Enabled:         true,
		},
	}); err != nil {
		t.Fatalf("rebuild routes: %v", err)
	}

	var stored ModelRoute
	if err := DB.First(&stored, "provider_id = ? AND provider_token_id = ? AND model_name = ?", 1, 101, "gpt-test").Error; err != nil {
		t.Fatalf("load rebuilt route: %v", err)
	}
	if stored.Enabled {
		t.Fatal("expected disabled route to remain disabled after rebuild")
	}
}

func TestRebuildRoutesForProviderPreservesExistingRouteIDAndSettings(t *testing.T) {
	setupModelRouteTestDB(t)

	route := ModelRoute{
		ModelName:       "gpt-test",
		ProviderId:      1,
		ProviderTokenId: 101,
		Enabled:         false,
		Priority:        1,
		Weight:          2,
		AllowCodex:      true,
		AllowCC:         true,
	}
	if err := DB.Create(&route).Error; err != nil {
		t.Fatalf("create route: %v", err)
	}
	otherRoute := ModelRoute{
		ModelName:       "other-model",
		ProviderId:      2,
		ProviderTokenId: 201,
		Enabled:         true,
	}
	if err := DB.Create(&otherRoute).Error; err != nil {
		t.Fatalf("create other provider route: %v", err)
	}
	if err := UpdateModelRouteFields(route.Id, map[string]interface{}{"enabled": false}); err != nil {
		t.Fatalf("disable route: %v", err)
	}

	if err := RebuildRoutesForProvider(1, []ModelRoute{{
		ModelName:       "gpt-test",
		ProviderId:      1,
		ProviderTokenId: 101,
		Enabled:         true,
		Priority:        9,
		Weight:          10,
	}}); err != nil {
		t.Fatalf("rebuild routes: %v", err)
	}

	var stored ModelRoute
	if err := DB.First(&stored, "provider_id = ? AND provider_token_id = ? AND model_name = ?", 1, 101, "gpt-test").Error; err != nil {
		t.Fatalf("load rebuilt route: %v", err)
	}
	if stored.Id != route.Id {
		t.Fatalf("expected route ID %d to be preserved, got %d", route.Id, stored.Id)
	}
	if stored.Enabled {
		t.Fatal("expected enabled setting to be preserved")
	}
	if !stored.AllowCodex || !stored.AllowCC || stored.BlockClients {
		t.Fatalf("expected client restrictions to be preserved, got codex=%v cc=%v block=%v", stored.AllowCodex, stored.AllowCC, stored.BlockClients)
	}
	if stored.Priority != 9 || stored.Weight != 10 {
		t.Fatalf("expected generated priority and weight to refresh, got priority=%d weight=%d", stored.Priority, stored.Weight)
	}
}

func TestRebuildRoutesForProviderAddsAndRemovesRoutes(t *testing.T) {
	setupModelRouteTestDB(t)

	existing := []ModelRoute{
		{ModelName: "keep", ProviderId: 1, ProviderTokenId: 101, Enabled: true},
		{ModelName: "remove", ProviderId: 1, ProviderTokenId: 102, Enabled: true},
	}
	if err := DB.Create(&existing).Error; err != nil {
		t.Fatalf("create existing routes: %v", err)
	}

	if err := RebuildRoutesForProvider(1, []ModelRoute{
		{ModelName: "keep", ProviderId: 1, ProviderTokenId: 101, Enabled: true},
		{ModelName: "add", ProviderId: 1, ProviderTokenId: 103, Enabled: true},
	}); err != nil {
		t.Fatalf("rebuild routes: %v", err)
	}

	var routes []ModelRoute
	if err := DB.Where("provider_id = ?", 1).Order("model_name").Find(&routes).Error; err != nil {
		t.Fatalf("load routes: %v", err)
	}
	if len(routes) != 2 || routes[0].ModelName != "add" || routes[1].ModelName != "keep" {
		t.Fatalf("expected add and keep routes, got %#v", routes)
	}
}

func TestRebuildRoutesForProviderDeduplicatesExistingRows(t *testing.T) {
	setupModelRouteTestDB(t)
	rows := []ModelRoute{
		{ModelName: "deepseek-v4-flash", ProviderId: 1, ProviderTokenId: 101, Enabled: true},
		{ModelName: "deepseek-v4-flash", ProviderId: 1, ProviderTokenId: 101, Enabled: false},
	}
	if err := DB.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if err := RebuildRoutesForProvider(1, []ModelRoute{{ModelName: "deepseek-v4-flash", ProviderId: 1, ProviderTokenId: 101, Enabled: true}}); err != nil {
		t.Fatalf("rebuild routes: %v", err)
	}
	var count int64
	if err := DB.Model(&ModelRoute{}).Where("provider_id = ? AND provider_token_id = ? AND model_name = ?", 1, 101, "deepseek-v4-flash").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected one route after rebuild, got %d", count)
	}
}

func TestRebuildRoutesForProviderDeletesLargeStaleSetInBatches(t *testing.T) {
	setupModelRouteTestDB(t)
	rows := make([]ModelRoute, 1100)
	for i := range rows {
		rows[i] = ModelRoute{ModelName: "stale-" + strconv.Itoa(i), ProviderId: 1, ProviderTokenId: 101, Enabled: true}
	}
	if err := DB.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if err := RebuildRoutesForProvider(1, nil); err != nil {
		t.Fatalf("rebuild routes with large stale set: %v", err)
	}
	var count int64
	if err := DB.Model(&ModelRoute{}).Where("provider_id = ?", 1).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("expected all stale routes removed, got %d", count)
	}
}

func TestUpdateModelRouteFieldsRejectsMissingRoute(t *testing.T) {
	setupModelRouteTestDB(t)

	if err := UpdateModelRouteFields(999, map[string]interface{}{"enabled": false}); err == nil {
		t.Fatal("expected missing route update to fail")
	}
}

func TestBatchUpdateModelRoutesRollsBackWhenRouteMissing(t *testing.T) {
	setupModelRouteTestDB(t)

	route := ModelRoute{
		ModelName:       "gpt-test",
		ProviderId:      1,
		ProviderTokenId: 101,
		Enabled:         true,
	}
	if err := DB.Create(&route).Error; err != nil {
		t.Fatalf("create route: %v", err)
	}

	disabled := false
	err := BatchUpdateModelRoutes([]ModelRoutePatch{
		{Id: route.Id, Enabled: &disabled},
		{Id: 999, Enabled: &disabled},
	})
	if err == nil {
		t.Fatal("expected batch with missing route to fail")
	}

	var stored ModelRoute
	if err := DB.First(&stored, route.Id).Error; err != nil {
		t.Fatalf("load route: %v", err)
	}
	if !stored.Enabled {
		t.Fatal("expected valid route update to be rolled back")
	}
}

func TestBuildRouteAttemptsAppliesTokenClientRestriction(t *testing.T) {
	setupModelRouteTestDB(t)

	provider := &Provider{
		Name:         "token-restriction-test",
		BaseURL:      "http://127.0.0.1:29002",
		ApiKey:       "test-key",
		ProviderType: ProviderTypeKeyOnly,
		Status:       common.UserStatusEnabled,
		Priority:     0,
		Weight:       10,
	}
	if err := DB.Create(provider).Error; err != nil {
		t.Fatal(err)
	}

	// 令牌层限制：只许 cc 客户端。路由层不设限制。
	token := &ProviderToken{
		ProviderId: provider.Id,
		SkKey:      "cc-only-token",
		Status:     common.UserStatusEnabled,
		AllowCC:    true,
	}
	if err := DB.Create(token).Error; err != nil {
		t.Fatal(err)
	}

	route := &ModelRoute{
		ModelName:       "token-restriction-model",
		ProviderTokenId: token.Id,
		ProviderId:      provider.Id,
		Enabled:         true,
		Priority:        0,
		Weight:          10,
	}
	if err := DB.Create(route).Error; err != nil {
		t.Fatal(err)
	}

	// cc 客户端：令牌与路由都放行 → 应选中
	attempts, err := BuildRouteAttemptsByPriority("token-restriction-model", "cc")
	if err != nil {
		t.Fatalf("expected cc client to reach the cc-only token: %v", err)
	}
	if len(attempts) == 0 || len(attempts[0]) == 0 {
		t.Fatal("expected at least one attempt for cc client")
	}

	// codex 客户端：令牌层拒绝 → 应无可用路由
	if _, err := BuildRouteAttemptsByPriority("token-restriction-model", "codex"); err == nil {
		t.Fatal("expected codex client to be rejected by token-level restriction")
	}

	// 泛客户端：令牌层保留给 cc，泛客户端也应被拒
	if _, err := BuildRouteAttemptsByPriority("token-restriction-model", ""); err == nil {
		t.Fatal("expected generic client to be rejected by token-level restriction")
	}
}

func TestBuildRouteAttemptsRequiresBothRouteAndTokenToAllow(t *testing.T) {
	setupModelRouteTestDB(t)

	provider := &Provider{
		Name:         "serial-and-test",
		BaseURL:      "http://127.0.0.1:29003",
		ApiKey:       "test-key",
		ProviderType: ProviderTypeKeyOnly,
		Status:       common.UserStatusEnabled,
		Priority:     0,
		Weight:       10,
	}
	if err := DB.Create(provider).Error; err != nil {
		t.Fatal(err)
	}

	// 令牌只许 codex，路由只许 cc —— 交集为空，任何客户端都进不来。
	token := &ProviderToken{
		ProviderId: provider.Id,
		SkKey:      "codex-only-token",
		Status:     common.UserStatusEnabled,
		AllowCodex: true,
	}
	if err := DB.Create(token).Error; err != nil {
		t.Fatal(err)
	}
	route := &ModelRoute{
		ModelName:       "serial-and-model",
		ProviderTokenId: token.Id,
		ProviderId:      provider.Id,
		Enabled:         true,
		Priority:        0,
		Weight:          10,
		AllowCC:         true,
	}
	if err := DB.Create(route).Error; err != nil {
		t.Fatal(err)
	}

	for _, clientType := range []string{"codex", "cc", ""} {
		if _, err := BuildRouteAttemptsByPriority("serial-and-model", clientType); err == nil {
			t.Fatalf("expected empty intersection to reject client %q", clientType)
		}
	}
}

func TestModelRoutePatchNormalizeReasoningContent(t *testing.T) {
	enabled := true
	patch := ModelRoutePatch{Id: 1, NormalizeReasoningContent: &enabled}
	if got := patch.ToUpdates()["normalize_reasoning_content"]; got != true {
		t.Fatalf("enabled patch: got %v, want true", got)
	}

	disabled := false
	patch.NormalizeReasoningContent = &disabled
	if got := patch.ToUpdates()["normalize_reasoning_content"]; got != false {
		t.Fatalf("disabled patch: got %v, want false", got)
	}

	if _, ok := (&ModelRoutePatch{Id: 1}).ToUpdates()["normalize_reasoning_content"]; ok {
		t.Fatal("omitted patch must not write the column")
	}
}

func TestModelRouteNormalizeReasoningContentSurvivesRebuild(t *testing.T) {
	setupModelRouteTestDB(t)

	route := ModelRoute{
		ModelName:                 "deepseek-v4.1-flash",
		ProviderId:                1,
		ProviderTokenId:           1,
		Enabled:                   true,
		NormalizeReasoningContent: true,
	}
	if err := DB.Create(&route).Error; err != nil {
		t.Fatalf("create route: %v", err)
	}

	generated := ModelRoute{
		ModelName:       route.ModelName,
		ProviderId:      route.ProviderId,
		ProviderTokenId: route.ProviderTokenId,
		Enabled:         true,
		Priority:        7,
		Weight:          20,
	}
	if err := RebuildRoutesForProvider(route.ProviderId, []ModelRoute{generated}); err != nil {
		t.Fatalf("rebuild routes: %v", err)
	}

	var rows []ModelRoute
	if err := DB.Where("model_name = ?", route.ModelName).Find(&rows).Error; err != nil {
		t.Fatalf("load routes: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("route count = %d, want 1 (existing row must be reused)", len(rows))
	}
	if !rows[0].NormalizeReasoningContent {
		t.Fatal("existing route lost normalize_reasoning_content after rebuild")
	}
	if rows[0].Priority != generated.Priority || rows[0].Weight != generated.Weight {
		t.Fatalf("rebuild should still refresh priority/weight: got %d/%d", rows[0].Priority, rows[0].Weight)
	}
}
