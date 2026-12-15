package service

import (
	"NewAPI-Gateway/common"
	"NewAPI-Gateway/model"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestFetchOpenAIModelsDoesNotDuplicateV1Path(t *testing.T) {
	var requestedPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestedPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"test-model"}]}`))
	}))
	defer server.Close()

	models, err := fetchOpenAIModels(server.URL+"/v1", "test-key")
	if err != nil {
		t.Fatalf("fetchOpenAIModels() error = %v", err)
	}
	if requestedPath != "/v1/models" {
		t.Fatalf("requested path = %q, want %q", requestedPath, "/v1/models")
	}
	if want := []string{"test-model"}; !reflect.DeepEqual(models, want) {
		t.Fatalf("models = %v, want %v", models, want)
	}
}

func TestSyncPricingRenamesModelAndPreservesUpstreamName(t *testing.T) {
	setupRebuildBlocklistTestDB(t)

	const upstreamName = "mistral-vibe/deepseek-v4-1-flash-1017"
	const gatewayName = "deepseek-v4.1-flash-1017"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/pricing" {
			t.Errorf("path = %q, want /api/pricing", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"model_name":"mistral-vibe/deepseek-v4-1-flash-1017","enable_groups":["default"]}]}`))
	}))
	defer server.Close()

	provider := &model.Provider{
		Id:                10,
		Name:              "mapped-full-provider",
		ModelAliasMapping: `{"deepseek-v4.1-flash-1017":"mistral-vibe/deepseek-v4-1-flash-1017"}`,
	}
	if err := model.DB.Create(provider).Error; err != nil {
		t.Fatalf("create provider: %v", err)
	}
	if err := model.DB.Create(&model.ProviderToken{
		ProviderId: provider.Id, UpstreamTokenId: 100, Name: "default", GroupName: "default", Status: 1,
	}).Error; err != nil {
		t.Fatalf("create provider token: %v", err)
	}

	if err := syncPricing(NewUpstreamClient(server.URL, "test-token", 0), provider); err != nil {
		t.Fatalf("syncPricing: %v", err)
	}
	pricing, err := model.GetModelPricingByProvider(provider.Id)
	if err != nil {
		t.Fatalf("load pricing: %v", err)
	}
	if len(pricing) != 1 || pricing[0].ModelName != gatewayName || pricing[0].UpstreamModelName != upstreamName {
		t.Fatalf("pricing = %#v, want Gateway name %q and upstream name %q", pricing, gatewayName, upstreamName)
	}

	common.OptionMap["RouteModelBlocklist"] = "deepseek-v4-*"
	if err := RebuildProviderRoutes(provider.Id); err != nil {
		t.Fatalf("RebuildProviderRoutes: %v", err)
	}
	var routes []model.ModelRoute
	if err := model.DB.Where("provider_id = ?", provider.Id).Find(&routes).Error; err != nil {
		t.Fatalf("load routes: %v", err)
	}
	if len(routes) != 1 || routes[0].ModelName != gatewayName || routes[0].UpstreamModelName != upstreamName {
		t.Fatalf("routes = %#v, want one route with Gateway name %q and upstream name %q", routes, gatewayName, upstreamName)
	}
}

func TestCollectRequiredTokenGroups(t *testing.T) {
	pricingList := []*model.ModelPricing{
		{EnableGroups: `["default", "vip"]`},
		{EnableGroups: `["beta", " "]`},
		{EnableGroups: `["vip"]`},
		{EnableGroups: `invalid json`},
	}

	got := collectRequiredTokenGroups(pricingList)
	want := []string{"beta", "default", "vip"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("collectRequiredTokenGroups() = %v, want %v", got, want)
	}
}

func TestGetMissingTokenGroups(t *testing.T) {
	requiredGroups := []string{"beta", "default", "vip"}
	tokens := []UpstreamToken{
		{Group: ""},
		{Group: " vip "},
	}

	got := getMissingTokenGroups(requiredGroups, tokens)
	want := []string{"beta"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("getMissingTokenGroups() = %v, want %v", got, want)
	}
}

func TestProviderRebuildLockSerializesSameProvider(t *testing.T) {
	lock := providerRebuildLock(987654)
	lock.Lock()
	entered := make(chan struct{})
	released := make(chan struct{})
	go func() {
		lock.Lock()
		close(entered)
		lock.Unlock()
		close(released)
	}()
	select {
	case <-entered:
		t.Fatal("second rebuild acquired the provider lock too early")
	case <-time.After(20 * time.Millisecond):
	}
	lock.Unlock()
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("second rebuild did not acquire the provider lock after release")
	}
}
