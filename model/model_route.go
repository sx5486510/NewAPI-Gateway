package model

import (
	"NewAPI-Gateway/common"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	defaultRoutingUsageWindowHours       = 24
	defaultRoutingBaseWeightFactor       = 0.2
	defaultRoutingValueScoreFactor       = 0.8
	defaultRoutingHealthEnabled          = true
	defaultRoutingPriceGuardEnabled      = true
	defaultRoutingPriceGuardMaxUnitPrice = 75.0

	routingUsageWindowHoursOptionKey       = "RoutingUsageWindowHours"
	routingBaseWeightFactorOptionKey       = "RoutingBaseWeightFactor"
	routingValueScoreFactorOptionKey       = "RoutingValueScoreFactor"
	routingHealthEnabledOptionKey          = "RoutingHealthAdjustmentEnabled"
	routingPriceGuardEnabledOptionKey      = "RoutingPriceGuardEnabled"
	routingPriceGuardMaxUnitPriceOptionKey = "RoutingPriceGuardMaxUnitPrice"

	sqliteSingleInChunkSize = 800
	sqlitePairInChunkSize   = 400
)

var balanceNumberPattern = regexp.MustCompile(`[-+]?\d*\.?\d+`)

func chunkInts(values []int, chunkSize int) [][]int {
	if len(values) == 0 {
		return nil
	}
	if chunkSize <= 0 || len(values) <= chunkSize {
		return [][]int{values}
	}
	result := make([][]int, 0, (len(values)+chunkSize-1)/chunkSize)
	for start := 0; start < len(values); start += chunkSize {
		end := start + chunkSize
		if end > len(values) {
			end = len(values)
		}
		result = append(result, values[start:end])
	}
	return result
}

func chunkStrings(values []string, chunkSize int) [][]string {
	if len(values) == 0 {
		return nil
	}
	if chunkSize <= 0 || len(values) <= chunkSize {
		return [][]string{values}
	}
	result := make([][]string, 0, (len(values)+chunkSize-1)/chunkSize)
	for start := 0; start < len(values); start += chunkSize {
		end := start + chunkSize
		if end > len(values) {
			end = len(values)
		}
		result = append(result, values[start:end])
	}
	return result
}

type ModelRoute struct {
	Id                        int    `json:"id"`
	ModelName                 string `json:"model_name" gorm:"type:varchar(255);index;not null"`
	UpstreamModelName         string `json:"upstream_model_name,omitempty" gorm:"type:varchar(255)"`
	ProviderTokenId           int    `json:"provider_token_id" gorm:"index;not null"`
	ProviderId                int    `json:"provider_id" gorm:"index;not null"`
	Enabled                   bool   `json:"enabled" gorm:"default:true"`
	Priority                  int    `json:"priority" gorm:"default:0;index"`
	Weight                    int    `json:"weight" gorm:"default:10"`
	AllowCodex                bool   `json:"allow_codex" gorm:"default:false"`
	AllowCC                   bool   `json:"allow_cc" gorm:"default:false"`
	BlockClients              bool   `json:"block_clients" gorm:"default:false"`
	SystemPromptId            *int   `json:"system_prompt_id" gorm:"index"`
	ConvertMessagesToChat     bool   `json:"convert_messages_to_chat" gorm:"default:false"`
	NormalizeReasoningContent bool   `json:"normalize_reasoning_content" gorm:"default:false"`
	// HealthResetAt 是健康度统计基线（Unix 秒）。大于 0 时，早于该时间戳的
	// usage_logs 不再计入该路由的成功/失败次数与健康值。
	HealthResetAt int64 `json:"health_reset_at" gorm:"default:0"`
}

// ModelRouteSystemPromptSnapshot keeps a route's prompt binding while the
// upstream temporarily omits that model during synchronization.
type ModelRouteSystemPromptSnapshot struct {
	Id              int    `json:"id"`
	ProviderId      int    `json:"provider_id" gorm:"uniqueIndex:idx_route_prompt_snapshot_route"`
	ModelName       string `json:"model_name" gorm:"type:varchar(255);uniqueIndex:idx_route_prompt_snapshot_route"`
	ProviderTokenId int    `json:"provider_token_id" gorm:"uniqueIndex:idx_route_prompt_snapshot_route"`
	SystemPromptId  int    `json:"system_prompt_id"`
}

// IsClientAllowed checks if a route allows the specified client type.
// 判定逻辑集中在 EvaluateClientRestriction，与 ProviderToken 共用同一张真值表。
func (mr *ModelRoute) IsClientAllowed(clientType string) bool {
	mr.NormalizeClientRestrictions()
	return EvaluateClientRestriction(clientType, mr.AllowCodex, mr.AllowCC, mr.BlockClients)
}

func (mr *ModelRoute) NormalizeClientRestrictions() {
	if mr.BlockClients {
		mr.AllowCodex = false
		mr.AllowCC = false
	}
	if mr.AllowCodex || mr.AllowCC {
		mr.BlockClients = false
	}
}

type ModelRoutePatch struct {
	Id                        int                    `json:"id"`
	Priority                  *int                   `json:"priority,omitempty"`
	Weight                    *int                   `json:"weight,omitempty"`
	Enabled                   *bool                  `json:"enabled,omitempty"`
	AllowCodex                *bool                  `json:"allow_codex,omitempty"`
	AllowCC                   *bool                  `json:"allow_cc,omitempty"`
	BlockClients              *bool                  `json:"block_clients,omitempty"`
	SystemPromptId            NullableSystemPromptID `json:"system_prompt_id"`
	ConvertMessagesToChat     *bool                  `json:"convert_messages_to_chat,omitempty"`
	NormalizeReasoningContent *bool                  `json:"normalize_reasoning_content,omitempty"`
}

// NullableSystemPromptID distinguishes an omitted field from an explicit JSON
// null while retaining an integer value for a selected preset.
type NullableSystemPromptID struct {
	Set   bool
	Value *int
}

func (id *NullableSystemPromptID) UnmarshalJSON(data []byte) error {
	id.Set = true
	if string(data) == "null" {
		id.Value = nil
		return nil
	}
	var value int
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	id.Value = &value
	return nil
}

func (p *ModelRoutePatch) ToUpdates() map[string]interface{} {
	updates := make(map[string]interface{})
	if p.Priority != nil {
		updates["priority"] = *p.Priority
	}
	if p.Weight != nil {
		updates["weight"] = *p.Weight
	}
	if p.Enabled != nil {
		updates["enabled"] = *p.Enabled
	}
	if p.AllowCodex != nil {
		updates["allow_codex"] = *p.AllowCodex
	}
	if p.AllowCC != nil {
		updates["allow_cc"] = *p.AllowCC
	}
	if p.BlockClients != nil {
		updates["block_clients"] = *p.BlockClients
	}
	if p.ConvertMessagesToChat != nil {
		updates["convert_messages_to_chat"] = *p.ConvertMessagesToChat
	}
	if p.NormalizeReasoningContent != nil {
		updates["normalize_reasoning_content"] = *p.NormalizeReasoningContent
	}
	if p.SystemPromptId.Set {
		if p.SystemPromptId.Value == nil {
			updates["system_prompt_id"] = nil
		} else {
			updates["system_prompt_id"] = *p.SystemPromptId.Value
		}
	}
	return updates
}

func normalizeModelRouteClientRestrictionUpdates(updates map[string]interface{}) {
	_, hasAllowCodex := updates["allow_codex"]
	_, hasAllowCC := updates["allow_cc"]
	_, hasBlockClients := updates["block_clients"]
	if !hasAllowCodex && !hasAllowCC && !hasBlockClients {
		return
	}

	route := ModelRoute{}
	if value, ok := updates["allow_codex"].(bool); ok {
		route.AllowCodex = value
	}
	if value, ok := updates["allow_cc"].(bool); ok {
		route.AllowCC = value
	}
	if value, ok := updates["block_clients"].(bool); ok {
		route.BlockClients = value
	}
	route.NormalizeClientRestrictions()

	updates["allow_codex"] = route.AllowCodex
	updates["allow_cc"] = route.AllowCC
	updates["block_clients"] = route.BlockClients
}

func normalizeModelRoutePatch(patch *ModelRoutePatch) {
	if patch.AllowCodex == nil && patch.AllowCC == nil && patch.BlockClients == nil {
		return
	}

	route := ModelRoute{}
	if patch.AllowCodex != nil {
		route.AllowCodex = *patch.AllowCodex
	}
	if patch.AllowCC != nil {
		route.AllowCC = *patch.AllowCC
	}
	if patch.BlockClients != nil {
		route.BlockClients = *patch.BlockClients
	}
	route.NormalizeClientRestrictions()

	patch.AllowCodex = &route.AllowCodex
	patch.AllowCC = &route.AllowCC
	patch.BlockClients = &route.BlockClients
}

type ModelRouteOverviewItem struct {
	Id                        int      `json:"id"`
	DisplayModelName          string   `json:"display_model_name"`
	ModelName                 string   `json:"model_name"`
	SystemPromptId            *int     `json:"system_prompt_id"`
	ProviderId                int      `json:"provider_id"`
	ProviderName              string   `json:"provider_name"`
	ProviderBaseURL           string   `json:"provider_base_url"`
	ProviderBalance           string   `json:"provider_balance"`
	ProviderStatus            int      `json:"provider_status"`
	ProviderDeleted           bool     `json:"provider_deleted"` // 供应商是否已删除（孤儿路由标识）
	ProviderTokenId           int      `json:"provider_token_id"`
	TokenName                 string   `json:"token_name"`
	TokenGroupName            string   `json:"token_group_name"`
	TokenStatus               int      `json:"token_status"`
	TokenUnlimitedQuota       *bool    `json:"token_unlimited_quota"`
	TokenRemainQuota          *int64   `json:"token_remain_quota"`
	TokenUsedQuota            *int64   `json:"token_used_quota"`
	AllowCodex                bool     `json:"allow_codex"`
	AllowCC                   bool     `json:"allow_cc"`
	BlockClients              bool     `json:"block_clients"`
	ConvertMessagesToChat     bool     `json:"convert_messages_to_chat"`
	NormalizeReasoningContent bool     `json:"normalize_reasoning_content"`
	Enabled                   bool     `json:"enabled"`
	Priority                  int      `json:"priority"`
	Weight                    int      `json:"weight"`
	BillingType               string   `json:"billing_type"`
	GroupRatio                float64  `json:"group_ratio"`
	PromptPricePer1M          *float64 `json:"prompt_price_per_1m"`
	CompletionPricePer1M      *float64 `json:"completion_price_per_1m"`
	PerCallPrice              *float64 `json:"per_call_price"`
	RecentUsageCostUSD        float64  `json:"recent_usage_cost_usd"`
	ValueScore                *float64 `json:"value_score"`
	UsageWindowHours          int      `json:"usage_window_hours"`
	BaseWeightFactor          float64  `json:"base_weight_factor"`
	ValueScoreFactor          float64  `json:"value_score_factor"`
	HealthAdjustmentEnabled   bool     `json:"health_adjustment_enabled"`
	HealthValue               int64    `json:"health_value"`
	HealthSuccessCount        int64    `json:"health_success_count"`
	HealthErrorCount          int64    `json:"health_error_count"`
	HealthSampleCount         int64    `json:"health_sample_count"`
	EffectiveSharePercent     *float64 `json:"effective_share_percent"`
	// Cooldown status fields
	CooldownInCooldown       bool   `json:"cooldown_in_cooldown"`
	CooldownReason           string `json:"cooldown_reason"`
	CooldownRemainingSecs    int    `json:"cooldown_remaining_secs"`
	CooldownHalfOpen         bool   `json:"cooldown_half_open"`
	CooldownHalfOpenInflight int    `json:"cooldown_half_open_inflight"`
	CooldownCauseHTTPStatus  int    `json:"cooldown_cause_http_status,omitempty"`
	CooldownCauseReasonCode  string `json:"cooldown_cause_reason_code,omitempty"`
	CooldownCauseMessage     string `json:"cooldown_cause_message,omitempty"`
	CooldownCauseTriggeredAt int64  `json:"cooldown_cause_triggered_at,omitempty"`
	CooldownTriggerCount     int    `json:"cooldown_trigger_count,omitempty"`
}

type modelRouteOverviewRow struct {
	Id                        int     `gorm:"column:id"`
	ModelName                 string  `gorm:"column:model_name"`
	SystemPromptId            *int    `gorm:"column:system_prompt_id"`
	ProviderId                int     `gorm:"column:provider_id"`
	ProviderName              string  `gorm:"column:provider_name"`
	ProviderBaseURL           string  `gorm:"column:provider_base_url"`
	ProviderBalance           string  `gorm:"column:provider_balance"`
	ProviderStatus            int     `gorm:"column:provider_status"`
	ProviderIdExists          *int    `gorm:"column:provider_id_exists"` // p.id IS NOT NULL 判断供应商是否存在
	ProviderTokenId           int     `gorm:"column:provider_token_id"`
	TokenName                 string  `gorm:"column:token_name"`
	TokenGroupName            string  `gorm:"column:token_group_name"`
	TokenStatus               int     `gorm:"column:token_status"`
	TokenUnlimitedQuota       *bool   `gorm:"column:token_unlimited_quota"`
	TokenRemainQuota          *int64  `gorm:"column:token_remain_quota"`
	TokenUsedQuota            *int64  `gorm:"column:token_used_quota"`
	AllowCodex                bool    `gorm:"column:allow_codex"`
	AllowCC                   bool    `gorm:"column:allow_cc"`
	BlockClients              bool    `gorm:"column:block_clients"`
	ConvertMessagesToChat     bool    `gorm:"column:convert_messages_to_chat"`
	NormalizeReasoningContent bool    `gorm:"column:normalize_reasoning_content"`
	Enabled                   bool    `gorm:"column:enabled"`
	Priority                  int     `gorm:"column:priority"`
	Weight                    int     `gorm:"column:weight"`
	PricingGroupRatio         string  `gorm:"column:pricing_group_ratio"`
	QuotaType                 int     `gorm:"column:quota_type"`
	ModelRatio                float64 `gorm:"column:model_ratio"`
	CompletionRatio           float64 `gorm:"column:completion_ratio"`
	ModelPrice                float64 `gorm:"column:model_price"`
}

type RouteAttempt struct {
	Route              ModelRoute
	Token              *ProviderToken
	Provider           *Provider
	Contribution       float64
	HealthValue        int64
	ValueScore         float64
	ProviderBalance    float64
	RecentUsageCostUSD float64
}

type routeRuntimeMetrics struct {
	UnitCostUSD        float64
	MaxUnitPriceUSD    float64
	ProviderBalanceUSD float64
	RecentUsageCostUSD float64
	ValueScore         float64
	HealthValue        int64
	HealthSuccessCount int64
	HealthErrorCount   int64
	HealthSampleCount  int64
}

type routingTuningConfig struct {
	UsageWindowHours       int
	BaseWeightFactor       float64
	ValueScoreFactor       float64
	HealthEnabled          bool
	PriceGuardEnabled      bool
	PriceGuardMaxUnitPrice float64
}

type routeHealthStats struct {
	SuccessCount int64
	ErrorCount   int64
	SampleCount  int64
	HealthValue  int64
}

// SelectProviderToken selects a provider token for a specific retry index.
// It is kept for compatibility with existing callers and now uses the dynamic route plan.
func SelectProviderToken(modelName string, retry int) (*ProviderToken, *Provider, string, error) {
	requestedModel := strings.TrimSpace(modelName)
	if requestedModel == "" {
		return nil, nil, "", errors.New("无效的模型名称")
	}

	plan, err := BuildRouteAttemptsByPriority(requestedModel, "")
	if err != nil {
		return nil, nil, "", err
	}
	if len(plan) == 0 {
		return nil, nil, "", errors.New("无可用的模型路由: " + requestedModel)
	}

	idx := retry
	if idx < 0 {
		idx = 0
	}
	if idx >= len(plan) {
		idx = len(plan) - 1
	}
	if len(plan[idx]) == 0 {
		return nil, nil, "", errors.New("路由选择失败")
	}
	chosen := plan[idx][0]
	return chosen.Token, chosen.Provider, chosen.Route.ModelName, nil
}

// BuildRouteAttemptsByPriority returns one retry group for compatibility with
// existing callers. Stored priority and weight no longer affect routing.
// It filters routes based on client type restrictions.
func BuildRouteAttemptsByPriority(modelName string, clientType string) ([][]RouteAttempt, error) {
	requestedModel := strings.TrimSpace(modelName)
	if requestedModel == "" {
		return nil, errors.New("无效的模型名称")
	}

	candidateRoutes, err := getCandidateRoutesByModel(requestedModel)
	if err != nil {
		return nil, err
	}
	if len(candidateRoutes) == 0 {
		return nil, errors.New("无可用的模型路由: " + requestedModel)
	}

	filteredRoutes := make([]ModelRoute, 0, len(candidateRoutes))
	for _, route := range candidateRoutes {
		if common.GlobalRouteCooldown.IsRouteSelectable(route.ProviderTokenId, route.ModelName) {
			filteredRoutes = append(filteredRoutes, route)
		}
	}
	candidateRoutes = filteredRoutes
	if len(candidateRoutes) == 0 {
		return nil, errors.New("无可用的模型路由: " + requestedModel)
	}
	config := loadRoutingTuningConfig()

	providerIds := make([]int, 0)
	providerSeen := make(map[int]bool)
	tokenIds := make([]int, 0)
	tokenSeen := make(map[int]bool)
	modelNames := make([]string, 0)
	modelSeen := make(map[string]bool)
	for _, route := range candidateRoutes {
		if !providerSeen[route.ProviderId] {
			providerSeen[route.ProviderId] = true
			providerIds = append(providerIds, route.ProviderId)
		}
		if !tokenSeen[route.ProviderTokenId] {
			tokenSeen[route.ProviderTokenId] = true
			tokenIds = append(tokenIds, route.ProviderTokenId)
		}
		if !modelSeen[route.ModelName] {
			modelSeen[route.ModelName] = true
			modelNames = append(modelNames, route.ModelName)
		}
	}

	providerLookup, err := loadProvidersByIDs(providerIds)
	if err != nil {
		return nil, err
	}
	tokenLookup, err := loadProviderTokensByIDs(tokenIds)
	if err != nil {
		return nil, err
	}

	metricLookup, err := buildRouteRuntimeMetrics(candidateRoutes, providerLookup, tokenLookup, modelNames, config)
	if err != nil {
		return nil, err
	}

	attempts := make([]RouteAttempt, 0, len(candidateRoutes))
	maxScore := 0.0
	for _, route := range candidateRoutes {
		provider := providerLookup[route.ProviderId]
		token := tokenLookup[route.ProviderTokenId]
		if provider == nil || token == nil {
			continue
		}
		if provider.Status != common.UserStatusEnabled || token.Status != common.UserStatusEnabled {
			continue
		}
		if common.IsEmbeddedCPAProviderName(provider.Name) && !common.IsLocalEmbeddedCPAProviderName(provider.Name) {
			continue
		}
		if !common.IsProviderRuntimeAvailable(route.ProviderId) {
			continue
		}
		// Filter by client type restrictions.
		// 路由层（管理员手动禁用）与令牌层（线路自身限制）串行与：两层都放行才可用。
		if !route.IsClientAllowed(clientType) {
			common.SysLog(fmt.Sprintf("[client-restriction] route_id=%d model=%s client_type=%q rejected by route restriction", route.Id, route.ModelName, clientType))
			continue
		}
		if !token.IsClientAllowed(clientType) {
			common.SysLog(fmt.Sprintf("[client-restriction] route_id=%d token_id=%d model=%s client_type=%q rejected by token restriction", route.Id, token.Id, route.ModelName, clientType))
			continue
		}
		metric := metricLookup[route.Id]
		if routeExceedsPriceGuard(metric, config) {
			continue
		}
		if metric.ValueScore > maxScore {
			maxScore = metric.ValueScore
		}
		attempts = append(attempts, RouteAttempt{
			Route:              route,
			Token:              token,
			Provider:           provider,
			HealthValue:        metric.HealthValue,
			ValueScore:         metric.ValueScore,
			ProviderBalance:    metric.ProviderBalanceUSD,
			RecentUsageCostUSD: metric.RecentUsageCostUSD,
		})
	}
	if len(attempts) == 0 {
		return nil, errors.New("鏃犲彲鐢ㄧ殑妯″瀷璺敱: " + requestedModel)
	}
	for i := range attempts {
		attempts[i].Contribution = computeRouteContribution(
			attempts[i].Route.Weight,
			attempts[i].ValueScore,
			maxScore,
			config.BaseWeightFactor,
			config.ValueScoreFactor,
		)
	}
	// A token can expose several upstream model aliases. Keep one route per
	// provider token in a retry plan so the same credential is never retried
	// multiple times for one request.
	uniqueAttempts := make([]RouteAttempt, 0, len(attempts))
	seenTokens := make(map[int]int, len(attempts))
	for _, attempt := range attempts {
		if previousIndex, seen := seenTokens[attempt.Route.ProviderTokenId]; seen {
			if routeModelMatchRank(attempt.Route.ModelName, requestedModel) < routeModelMatchRank(uniqueAttempts[previousIndex].Route.ModelName, requestedModel) {
				uniqueAttempts[previousIndex] = attempt
			}
			continue
		}
		seenTokens[attempt.Route.ProviderTokenId] = len(uniqueAttempts)
		uniqueAttempts = append(uniqueAttempts, attempt)
	}
	attempts = uniqueAttempts
	if config.HealthEnabled {
		return [][]RouteAttempt{orderAttemptsByHealthValue(attempts)}, nil
	}
	return [][]RouteAttempt{weightedShuffleAttempts(attempts)}, nil
}

func routeModelMatchRank(routeModelName, requestedModel string) int {
	if strings.EqualFold(strings.TrimSpace(routeModelName), strings.TrimSpace(requestedModel)) {
		return 0
	}
	routeNormalized := common.NormalizeModelName(routeModelName)
	requestedNormalized := common.NormalizeModelName(requestedModel)
	if routeNormalized != "" && routeNormalized == requestedNormalized {
		return 1
	}
	if routeNormalized != "" && common.ToVersionAgnosticKey(routeNormalized) == common.ToVersionAgnosticKey(requestedNormalized) {
		return 2
	}
	return 3
}

func getCandidateRoutesByModel(requestedModel string) ([]ModelRoute, error) {
	var allRoutes []ModelRoute
	if err := DB.Where("enabled = ?", true).
		Order("id ASC").Find(&allRoutes).Error; err != nil {
		return nil, err
	}
	if len(allRoutes) == 0 {
		return nil, nil
	}

	providerAliasLookupMap, err := loadProviderAliasLookups(allRoutes)
	if err != nil {
		return nil, err
	}

	requestedNormalized := common.NormalizeModelName(requestedModel)
	requestedVersionKey := common.ToVersionAgnosticKey(requestedNormalized)

	candidates := make([]ModelRoute, 0, len(allRoutes))
	for _, route := range allRoutes {
		lookup := providerAliasLookupMap[route.ProviderId]
		if routeMatchesRequestedModel(route.ModelName, requestedModel, requestedNormalized, requestedVersionKey, lookup) {
			candidates = append(candidates, route)
		}
	}
	return candidates, nil
}

func loadProviderAliasLookups(routes []ModelRoute) (map[int]providerModelAliasLookup, error) {
	providerIds := make([]int, 0)
	providerSet := make(map[int]bool)
	for _, route := range routes {
		if providerSet[route.ProviderId] {
			continue
		}
		providerSet[route.ProviderId] = true
		providerIds = append(providerIds, route.ProviderId)
	}

	lookups := make(map[int]providerModelAliasLookup)
	if len(providerIds) == 0 {
		return lookups, nil
	}

	var providers []Provider
	if err := DB.Select("id", "model_alias_mapping").Where("id IN ?", providerIds).Find(&providers).Error; err != nil {
		return nil, err
	}
	for _, p := range providers {
		mapping := ParseProviderAliasMapping(p.ModelAliasMapping)
		lookups[p.Id] = buildProviderModelAliasLookup(mapping)
	}
	return lookups, nil
}

func routeMatchesRequestedModel(routeModelName string, requestedModel string, requestedNormalized string,
	requestedVersionKey string, lookup providerModelAliasLookup) bool {
	routeName := strings.TrimSpace(routeModelName)
	if routeName == "" {
		return false
	}

	if strings.EqualFold(routeName, requestedModel) {
		return true
	}

	routeNormalized := common.NormalizeModelName(routeName)
	if requestedNormalized != "" && routeNormalized != "" && routeNormalized == requestedNormalized {
		return true
	}
	if requestedVersionKey != "" && routeNormalized != "" && common.ToVersionAgnosticKey(routeNormalized) == requestedVersionKey {
		return true
	}

	if mappedModel, ok := lookup.Resolve(requestedModel); ok {
		if strings.EqualFold(routeName, mappedModel) {
			return true
		}
		mappedNormalized := common.NormalizeModelName(mappedModel)
		if mappedNormalized != "" && routeNormalized != "" && mappedNormalized == routeNormalized {
			return true
		}
	}
	if gatewayModel, ok := lookup.ResolveGatewayName(requestedModel); ok {
		if strings.EqualFold(routeName, gatewayModel) {
			return true
		}
		gatewayNormalized := common.NormalizeModelName(gatewayModel)
		if gatewayNormalized != "" && routeNormalized != "" && gatewayNormalized == routeNormalized {
			return true
		}
	}
	return false
}

func loadProvidersByIDs(providerIds []int) (map[int]*Provider, error) {
	lookup := make(map[int]*Provider)
	if len(providerIds) == 0 {
		return lookup, nil
	}
	for _, batch := range chunkInts(providerIds, sqliteSingleInChunkSize) {
		var providers []Provider
		if err := DB.Where("id IN ?", batch).Find(&providers).Error; err != nil {
			return nil, err
		}
		for i := range providers {
			provider := providers[i]
			lookup[provider.Id] = &provider
		}
	}
	return lookup, nil
}

func loadProviderTokensByIDs(tokenIds []int) (map[int]*ProviderToken, error) {
	lookup := make(map[int]*ProviderToken)
	if len(tokenIds) == 0 {
		return lookup, nil
	}
	for _, batch := range chunkInts(tokenIds, sqliteSingleInChunkSize) {
		var tokens []ProviderToken
		if err := DB.Where("id IN ?", batch).Find(&tokens).Error; err != nil {
			return nil, err
		}
		for i := range tokens {
			token := tokens[i]
			lookup[token.Id] = &token
		}
	}
	return lookup, nil
}

func buildRouteRuntimeMetrics(routes []ModelRoute, providers map[int]*Provider, tokens map[int]*ProviderToken, modelNames []string, config routingTuningConfig) (map[int]routeRuntimeMetrics, error) {
	metrics := make(map[int]routeRuntimeMetrics)
	if len(routes) == 0 {
		return metrics, nil
	}

	providerIds := make([]int, 0, len(providers))
	for id := range providers {
		providerIds = append(providerIds, id)
	}

	groupRatioLookup := make(map[int]map[string]float64)
	for providerId, provider := range providers {
		groupRatioLookup[providerId] = parseGroupRatioMap(provider.PricingGroupRatio)
	}

	tokenIds := make([]int, 0, len(tokens))
	tokenGroupLookup := make(map[int]string)
	for tokenId, token := range tokens {
		tokenIds = append(tokenIds, tokenId)
		tokenGroupLookup[tokenId] = token.GroupName
	}

	pricingLookup := make(map[string]ModelPricing)
	if len(providerIds) > 0 && len(modelNames) > 0 {
		for _, providerBatch := range chunkInts(providerIds, sqlitePairInChunkSize) {
			for _, modelBatch := range chunkStrings(modelNames, sqlitePairInChunkSize) {
				var pricings []ModelPricing
				if err := DB.Where("provider_id IN ? AND model_name IN ?", providerBatch, modelBatch).Find(&pricings).Error; err != nil {
					return nil, err
				}
				for _, pricing := range pricings {
					pricingLookup[routePricingKey(pricing.ProviderId, pricing.ModelName)] = pricing
				}
			}
		}
	}

	usageLookup, err := loadRecentUsageCostByTokenModel(tokenIds, modelNames, config.UsageWindowHours)
	if err != nil {
		return nil, err
	}

	healthLookup, err := loadRouteHealthStatsByTokenModel(tokenIds, modelNames)
	if err != nil {
		return nil, err
	}

	for _, route := range routes {
		provider := providers[route.ProviderId]
		if provider == nil {
			continue
		}
		balanceUSD := parseBalanceUSD(provider.Balance)
		tokenGroup := tokenGroupLookup[route.ProviderTokenId]
		unitCostUSD := calcRouteUnitCostUSD(route.ProviderId, route.ModelName, tokenGroup, groupRatioLookup, pricingLookup)
		maxUnitPriceUSD := calcRouteMaxUnitPriceUSD(route.ProviderId, route.ModelName, tokenGroup, groupRatioLookup, pricingLookup)
		recentUsageUSD := usageLookup[routeUsageKey(route.ProviderTokenId, route.ModelName)]
		valueScore := computeRouteValueScore(unitCostUSD, balanceUSD, recentUsageUSD)
		healthStats := finalizeRouteHealthStat(
			healthLookup[routeUsageKey(route.ProviderTokenId, route.ModelName)],
			config,
		)
		metrics[route.Id] = routeRuntimeMetrics{
			UnitCostUSD:        unitCostUSD,
			MaxUnitPriceUSD:    maxUnitPriceUSD,
			ProviderBalanceUSD: balanceUSD,
			RecentUsageCostUSD: recentUsageUSD,
			ValueScore:         valueScore,
			HealthValue:        healthStats.HealthValue,
			HealthSuccessCount: healthStats.SuccessCount,
			HealthErrorCount:   healthStats.ErrorCount,
			HealthSampleCount:  healthStats.SampleCount,
		}
	}

	return metrics, nil
}

func routeExceedsPriceGuard(metric routeRuntimeMetrics, config routingTuningConfig) bool {
	if !config.PriceGuardEnabled || config.PriceGuardMaxUnitPrice <= 0 || metric.MaxUnitPriceUSD <= 0 {
		return false
	}
	return metric.MaxUnitPriceUSD > config.PriceGuardMaxUnitPrice
}

func weightedShuffleAttempts(attempts []RouteAttempt) []RouteAttempt {
	pool := make([]RouteAttempt, len(attempts))
	copy(pool, attempts)
	ordered := make([]RouteAttempt, 0, len(attempts))

	for len(pool) > 0 {
		totalWeight := 0.0
		for _, item := range pool {
			if item.Contribution > 0 {
				totalWeight += item.Contribution
			}
		}

		selectedIdx := 0
		if totalWeight > 0 {
			pick := rand.Float64() * totalWeight
			acc := 0.0
			for i, item := range pool {
				weight := item.Contribution
				if weight < 0 {
					weight = 0
				}
				acc += weight
				if pick <= acc {
					selectedIdx = i
					break
				}
			}
		} else {
			selectedIdx = rand.Intn(len(pool))
		}

		ordered = append(ordered, pool[selectedIdx])
		pool = append(pool[:selectedIdx], pool[selectedIdx+1:]...)
	}
	return ordered
}

func orderAttemptsByHealthValue(attempts []RouteAttempt) []RouteAttempt {
	if len(attempts) <= 1 {
		return attempts
	}

	grouped := make(map[int64][]RouteAttempt)
	healthValues := make([]int64, 0)
	seen := make(map[int64]bool)
	for _, attempt := range attempts {
		if !seen[attempt.HealthValue] {
			seen[attempt.HealthValue] = true
			healthValues = append(healthValues, attempt.HealthValue)
		}
		grouped[attempt.HealthValue] = append(grouped[attempt.HealthValue], attempt)
	}

	sort.Slice(healthValues, func(i, j int) bool {
		return healthValues[i] > healthValues[j]
	})

	ordered := make([]RouteAttempt, 0, len(attempts))
	for _, healthValue := range healthValues {
		bucket := grouped[healthValue]
		if len(bucket) == 1 {
			ordered = append(ordered, bucket[0])
			continue
		}
		ordered = append(ordered, weightedShuffleAttempts(bucket)...)
	}
	return ordered
}

func routePricingKey(providerId int, modelName string) string {
	return strconv.Itoa(providerId) + "#" + strings.TrimSpace(modelName)
}

func routeUsageKey(providerTokenId int, modelName string) string {
	return strconv.Itoa(providerTokenId) + "#" + strings.TrimSpace(modelName)
}

func routeModelTokenKey(modelName string, providerTokenId int) string {
	return strings.TrimSpace(modelName) + "|" + strconv.Itoa(providerTokenId)
}

func calcRouteUnitCostUSD(providerId int, modelName string, tokenGroup string, groupRatioLookup map[int]map[string]float64, pricingLookup map[string]ModelPricing) float64 {
	pricing, ok := pricingLookup[routePricingKey(providerId, modelName)]
	if !ok {
		return 0
	}
	groupRatioMap := groupRatioLookup[providerId]
	groupRatio := getGroupRatio(tokenGroup, groupRatioMap)

	if pricing.ModelPrice > 0 || pricing.QuotaType == 1 {
		cost := pricing.ModelPrice * groupRatio
		if cost < 0 {
			return 0
		}
		return cost
	}

	if pricing.ModelRatio <= 0 {
		return 0
	}
	promptPrice := pricing.ModelRatio * 2 * groupRatio
	completionRatio := pricing.CompletionRatio
	if completionRatio <= 0 {
		completionRatio = 1
	}
	completionPrice := promptPrice * completionRatio
	total := promptPrice + completionPrice
	if total < 0 {
		return 0
	}
	return total
}

func calcRouteMaxUnitPriceUSD(providerId int, modelName string, tokenGroup string, groupRatioLookup map[int]map[string]float64, pricingLookup map[string]ModelPricing) float64 {
	pricing, ok := pricingLookup[routePricingKey(providerId, modelName)]
	if !ok {
		return 0
	}
	groupRatioMap := groupRatioLookup[providerId]
	groupRatio := getGroupRatio(tokenGroup, groupRatioMap)

	if pricing.ModelPrice > 0 || pricing.QuotaType == 1 {
		price := pricing.ModelPrice * groupRatio
		if price < 0 {
			return 0
		}
		return price
	}

	if pricing.ModelRatio <= 0 {
		return 0
	}
	promptPrice := pricing.ModelRatio * 2 * groupRatio
	completionRatio := pricing.CompletionRatio
	if completionRatio <= 0 {
		completionRatio = 1
	}
	completionPrice := promptPrice * completionRatio
	maxUnitPrice := math.Max(promptPrice, completionPrice)
	if maxUnitPrice < 0 {
		return 0
	}
	return maxUnitPrice
}

func computeRouteValueScore(unitCostUSD float64, balanceUSD float64, recentUsageUSD float64) float64 {
	costScore := 0.5
	if unitCostUSD > 0 {
		costScore = 1 / (1 + unitCostUSD)
	}

	if balanceUSD < 0 {
		balanceUSD = 0
	}
	if recentUsageUSD < 0 {
		recentUsageUSD = 0
	}
	budgetScore := (balanceUSD + 1) / (balanceUSD + recentUsageUSD + 1)
	if budgetScore < 0 {
		budgetScore = 0
	}
	return costScore * budgetScore
}

func loadRoutingTuningConfig() routingTuningConfig {
	config := routingTuningConfig{
		UsageWindowHours:       defaultRoutingUsageWindowHours,
		BaseWeightFactor:       defaultRoutingBaseWeightFactor,
		ValueScoreFactor:       defaultRoutingValueScoreFactor,
		HealthEnabled:          defaultRoutingHealthEnabled,
		PriceGuardEnabled:      defaultRoutingPriceGuardEnabled,
		PriceGuardMaxUnitPrice: defaultRoutingPriceGuardMaxUnitPrice,
	}

	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()

	config.UsageWindowHours = parseOptionIntInRange(
		common.OptionMap[routingUsageWindowHoursOptionKey],
		defaultRoutingUsageWindowHours,
		1,
		24*30,
	)
	config.BaseWeightFactor = parseOptionFloatInRange(
		common.OptionMap[routingBaseWeightFactorOptionKey],
		defaultRoutingBaseWeightFactor,
		0,
		10,
	)
	config.ValueScoreFactor = parseOptionFloatInRange(
		common.OptionMap[routingValueScoreFactorOptionKey],
		defaultRoutingValueScoreFactor,
		0,
		10,
	)
	config.HealthEnabled = parseOptionBool(
		common.OptionMap[routingHealthEnabledOptionKey],
		defaultRoutingHealthEnabled,
	)
	config.PriceGuardEnabled = parseOptionBool(
		common.OptionMap[routingPriceGuardEnabledOptionKey],
		defaultRoutingPriceGuardEnabled,
	)
	config.PriceGuardMaxUnitPrice = parseOptionFloatInRange(
		common.OptionMap[routingPriceGuardMaxUnitPriceOptionKey],
		defaultRoutingPriceGuardMaxUnitPrice,
		0.000001,
		1000000,
	)
	if config.BaseWeightFactor == 0 && config.ValueScoreFactor == 0 {
		config.BaseWeightFactor = defaultRoutingBaseWeightFactor
		config.ValueScoreFactor = defaultRoutingValueScoreFactor
	}
	return config
}

func parseOptionBool(raw string, fallback bool) bool {
	text := strings.TrimSpace(strings.ToLower(raw))
	if text == "" {
		return fallback
	}
	switch text {
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	default:
		return fallback
	}
}

func parseOptionIntInRange(raw string, fallback int, min int, max int) int {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	if value < min || value > max {
		return fallback
	}
	return value
}

func parseOptionFloatInRange(raw string, fallback float64, min float64, max float64) float64 {
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return fallback
	}
	if value < min || value > max {
		return fallback
	}
	return value
}

func computeRouteContribution(_ int, valueScore float64, maxValueScore float64, baseWeightFactor float64, valueScoreFactor float64) float64 {
	if baseWeightFactor < 0 {
		baseWeightFactor = 0
	}
	if valueScoreFactor < 0 {
		valueScoreFactor = 0
	}
	if baseWeightFactor == 0 && valueScoreFactor == 0 {
		baseWeightFactor = defaultRoutingBaseWeightFactor
		valueScoreFactor = defaultRoutingValueScoreFactor
	}
	if maxValueScore <= 0 {
		return 1
	}
	normalized := valueScore / maxValueScore
	if normalized < 0 {
		normalized = 0
	}
	if normalized > 1 {
		normalized = 1
	}
	return baseWeightFactor + normalized*valueScoreFactor
}

func parseBalanceUSD(raw string) float64 {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0
	}
	text = strings.ReplaceAll(text, ",", "")
	text = strings.TrimPrefix(text, "$")
	text = strings.TrimPrefix(strings.ToLower(text), "usd")
	text = strings.TrimSpace(text)
	if value, err := strconv.ParseFloat(text, 64); err == nil && !math.IsNaN(value) && !math.IsInf(value, 0) {
		if value < 0 {
			return 0
		}
		return value
	}
	matched := balanceNumberPattern.FindString(text)
	if matched == "" {
		return 0
	}
	value, err := strconv.ParseFloat(matched, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return 0
	}
	return value
}

func loadRecentUsageCostByTokenModel(tokenIds []int, modelNames []string, usageWindowHours int) (map[string]float64, error) {
	usageLookup := make(map[string]float64)
	if len(tokenIds) == 0 || len(modelNames) == 0 {
		return usageLookup, nil
	}

	type usageRow struct {
		ProviderTokenId int     `gorm:"column:provider_token_id"`
		ModelName       string  `gorm:"column:model_name"`
		TotalCost       float64 `gorm:"column:total_cost"`
	}
	if usageWindowHours <= 0 {
		usageWindowHours = defaultRoutingUsageWindowHours
	}
	since := time.Now().Add(-time.Duration(usageWindowHours) * time.Hour).Unix()
	for _, tokenBatch := range chunkInts(tokenIds, sqlitePairInChunkSize) {
		for _, modelBatch := range chunkStrings(modelNames, sqlitePairInChunkSize) {
			var rows []usageRow
			if err := DB.Table("usage_logs").
				Select("provider_token_id, model_name, COALESCE(SUM(cost_usd), 0) AS total_cost").
				Where("created_at >= ? AND provider_token_id IN ? AND model_name IN ? AND status = 1", since, tokenBatch, modelBatch).
				Group("provider_token_id, model_name").
				Scan(&rows).Error; err != nil {
				return nil, err
			}
			for _, row := range rows {
				usageLookup[routeUsageKey(row.ProviderTokenId, row.ModelName)] = row.TotalCost
			}
		}
	}
	return usageLookup, nil
}

const (
	routeHealthSuccessCondition = "(status = 1 AND (error_message IS NULL OR TRIM(error_message) = ''))"
	routeHealthErrorCondition   = "(status <> 1 OR (error_message IS NOT NULL AND TRIM(error_message) <> ''))"
)

type routeHealthResetBaseline struct {
	ProviderTokenId int
	ModelName       string
	ResetAt         int64
}

// loadRouteHealthResetBaselines 返回当前整点小时内被手动重置过的路由基线。
// 这些路由的健康统计需要从重置时间点重新累计。
func loadRouteHealthResetBaselines(tokenIds []int, modelNames []string, hourStart int64) ([]routeHealthResetBaseline, error) {
	baselines := make([]routeHealthResetBaseline, 0)
	if len(tokenIds) == 0 || len(modelNames) == 0 {
		return baselines, nil
	}

	type resetRow struct {
		ProviderTokenId int    `gorm:"column:provider_token_id"`
		ModelName       string `gorm:"column:model_name"`
		HealthResetAt   int64  `gorm:"column:health_reset_at"`
	}

	seen := make(map[string]bool)
	for _, tokenBatch := range chunkInts(tokenIds, sqlitePairInChunkSize) {
		for _, modelBatch := range chunkStrings(modelNames, sqlitePairInChunkSize) {
			var rows []resetRow
			if err := DB.Model(&ModelRoute{}).
				Select("provider_token_id, model_name, health_reset_at").
				Where("provider_token_id IN ? AND model_name IN ? AND health_reset_at > ?", tokenBatch, modelBatch, hourStart).
				Scan(&rows).Error; err != nil {
				return nil, err
			}
			for _, row := range rows {
				key := routeUsageKey(row.ProviderTokenId, row.ModelName)
				if seen[key] {
					continue
				}
				seen[key] = true
				baselines = append(baselines, routeHealthResetBaseline{
					ProviderTokenId: row.ProviderTokenId,
					ModelName:       row.ModelName,
					ResetAt:         row.HealthResetAt,
				})
			}
		}
	}
	return baselines, nil
}

func queryRouteHealthStats(since int64, tokenIds []int, modelNames []string) (map[string]routeHealthStats, error) {
	statsLookup := make(map[string]routeHealthStats)
	if len(tokenIds) == 0 || len(modelNames) == 0 {
		return statsLookup, nil
	}

	type healthRow struct {
		ProviderTokenId int    `gorm:"column:provider_token_id"`
		ModelName       string `gorm:"column:model_name"`
		SuccessCount    int64  `gorm:"column:success_count"`
		ErrorCount      int64  `gorm:"column:error_count"`
		SampleCount     int64  `gorm:"column:sample_count"`
	}

	for _, tokenBatch := range chunkInts(tokenIds, sqlitePairInChunkSize) {
		for _, modelBatch := range chunkStrings(modelNames, sqlitePairInChunkSize) {
			var rows []healthRow
			if err := DB.Table("usage_logs").
				Select(
					"provider_token_id",
					"model_name",
					"SUM(CASE WHEN "+routeHealthSuccessCondition+" THEN 1 ELSE 0 END) AS success_count",
					"SUM(CASE WHEN "+routeHealthErrorCondition+" THEN 1 ELSE 0 END) AS error_count",
					"COUNT(*) AS sample_count",
				).
				Where("created_at >= ? AND provider_token_id IN ? AND model_name IN ?", since, tokenBatch, modelBatch).
				Group("provider_token_id, model_name").
				Scan(&rows).Error; err != nil {
				return nil, err
			}

			for _, row := range rows {
				statsLookup[routeUsageKey(row.ProviderTokenId, row.ModelName)] = routeHealthStats{
					SuccessCount: row.SuccessCount,
					ErrorCount:   row.ErrorCount,
					SampleCount:  row.SampleCount,
					HealthValue:  -row.ErrorCount,
				}
			}
		}
	}
	return statsLookup, nil
}

// queryRouteHealthStatForKey 统计单个路由在重置基线之后的健康数据。
// 基线为开区间：与重置同一秒的日志视为已被重置清除。
func queryRouteHealthStatForKey(since int64, providerTokenId int, modelName string) (routeHealthStats, error) {
	type healthRow struct {
		SuccessCount int64 `gorm:"column:success_count"`
		ErrorCount   int64 `gorm:"column:error_count"`
		SampleCount  int64 `gorm:"column:sample_count"`
	}
	var rows []healthRow
	if err := DB.Table("usage_logs").
		Select(
			"SUM(CASE WHEN "+routeHealthSuccessCondition+" THEN 1 ELSE 0 END) AS success_count",
			"SUM(CASE WHEN "+routeHealthErrorCondition+" THEN 1 ELSE 0 END) AS error_count",
			"COUNT(*) AS sample_count",
		).
		Where("created_at > ? AND provider_token_id = ? AND model_name = ?", since, providerTokenId, modelName).
		Scan(&rows).Error; err != nil {
		return routeHealthStats{}, err
	}
	if len(rows) == 0 {
		return routeHealthStats{}, nil
	}
	row := rows[0]
	return routeHealthStats{
		SuccessCount: row.SuccessCount,
		ErrorCount:   row.ErrorCount,
		SampleCount:  row.SampleCount,
		HealthValue:  -row.ErrorCount,
	}, nil
}

func loadRouteHealthStatsByTokenModel(tokenIds []int, modelNames []string) (map[string]routeHealthStats, error) {
	statsLookup := make(map[string]routeHealthStats)
	if len(tokenIds) == 0 || len(modelNames) == 0 {
		return statsLookup, nil
	}

	hourStart := time.Now().Truncate(time.Hour).Unix()
	resetBaselines, err := loadRouteHealthResetBaselines(tokenIds, modelNames, hourStart)
	if err != nil {
		return nil, err
	}

	resetKeys := make(map[string]bool, len(resetBaselines))
	for _, baseline := range resetBaselines {
		resetKeys[routeUsageKey(baseline.ProviderTokenId, baseline.ModelName)] = true
	}

	hourStats, err := queryRouteHealthStats(hourStart, tokenIds, modelNames)
	if err != nil {
		return nil, err
	}
	for key, stat := range hourStats {
		if resetKeys[key] {
			continue
		}
		statsLookup[key] = stat
	}

	// 被重置过的路由只统计重置时间之后的日志。
	for _, baseline := range resetBaselines {
		stat, err := queryRouteHealthStatForKey(baseline.ResetAt, baseline.ProviderTokenId, baseline.ModelName)
		if err != nil {
			return nil, err
		}
		statsLookup[routeUsageKey(baseline.ProviderTokenId, baseline.ModelName)] = stat
	}

	return statsLookup, nil
}

// finalizeRouteHealthStat 根据 usage_logs 聚合结果计算“本小时健康值”。
// 规则固定为：每个整点小时初始为 0，每失败 1 次减 1，成功不加不减。
func finalizeRouteHealthStat(stat routeHealthStats, _ routingTuningConfig) routeHealthStats {
	stat.HealthValue = -stat.ErrorCount
	return stat
}

// GetAllModelRoutes returns all routes with optional model name filter
func GetAllModelRoutes(modelName string, startIdx int, num int) ([]*ModelRoute, error) {
	var routes []*ModelRoute
	query := DB.Order("model_name ASC, id ASC")
	if modelName != "" {
		query = query.Where("model_name LIKE ?", "%"+modelName+"%")
	}
	err := query.Limit(num).Offset(startIdx).Find(&routes).Error
	return routes, err
}

// GetDistinctModels returns all unique model names available in routes
func GetDistinctModels() ([]string, error) {
	var models []string
	err := DB.Model(&ModelRoute{}).Where("enabled = ?", true).
		Distinct("model_name").Pluck("model_name", &models).Error
	return models, err
}

// GetAllRouteModels returns model names present in the management route table,
// including models that are currently disabled.
func GetAllRouteModels() ([]string, error) {
	var models []string
	err := DB.Model(&ModelRoute{}).Distinct("model_name").Order("model_name").Pluck("model_name", &models).Error
	return models, err
}

func (r *ModelRoute) Update() error {
	if err := ensureProviderModelStatusTable(DB); err != nil {
		return err
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(r).Updates(r).Error; err != nil {
			return err
		}
		return upsertProviderModelStatusWithDB(tx, r.ProviderId, r.ModelName, r.Enabled)
	})
	return err
}

func updateModelRouteFieldsWithDB(db *gorm.DB, id int, updates map[string]interface{}) error {
	var route ModelRoute
	if err := db.Select("id", "provider_id", "model_name").First(&route, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("模型路由不存在")
		}
		return err
	}
	result := db.Model(&ModelRoute{}).Where("id = ?", id).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return nil
	}
	if enabled, ok := updates["enabled"].(bool); ok {
		if err := upsertProviderModelStatusWithDB(db, route.ProviderId, route.ModelName, enabled); err != nil {
			return err
		}
		if err := db.Model(&ModelRoute{}).
			Where("provider_id = ? AND model_name = ?", route.ProviderId, route.ModelName).
			Update("enabled", enabled).Error; err != nil {
			return err
		}
	}
	return nil

}

func validateModelRoutePromptBinding(db *gorm.DB, id int, updates map[string]interface{}) error {
	value, selected := updates["system_prompt_id"]
	if !selected || value == nil {
		return nil
	}
	promptID, ok := value.(int)
	if !ok || promptID <= 0 {
		return errors.New("invalid system prompt binding")
	}
	_, err := lockSystemPromptByID(db, promptID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("system prompt not found")
		}
		return err
	}
	return nil
}

func UpdateModelRouteFields(id int, updates map[string]interface{}) error {
	if id <= 0 {
		return errors.New("无效的路由 ID")
	}
	if len(updates) == 0 {
		return errors.New("没有可更新的字段")
	}
	normalizeModelRouteClientRestrictionUpdates(updates)
	if err := ensureProviderModelStatusTable(DB); err != nil {
		return err
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := validateModelRoutePromptBinding(tx, id, updates); err != nil {
			return err
		}
		return updateModelRouteFieldsWithDB(tx, id, updates)
	})
}

// ResetModelRouteHealth 把当前时间写为该路由的健康统计基线，返回重置后的路由。
// 健康值/成功数/失败数均由 usage_logs 实时聚合，基线时间戳让此前的记录不再参与统计。
func ResetModelRouteHealth(id int) (*ModelRoute, error) {
	if id <= 0 {
		return nil, errors.New("无效的路由 ID")
	}
	var route ModelRoute
	if err := DB.First(&route, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("模型路由不存在")
		}
		return nil, err
	}
	resetAt := time.Now().Unix()
	if err := updateModelRouteFieldsWithDB(DB, id, map[string]interface{}{"health_reset_at": resetAt}); err != nil {
		return nil, err
	}
	route.HealthResetAt = resetAt
	return &route, nil
}

func BatchUpdateModelRoutes(patches []ModelRoutePatch) error {
	if len(patches) == 0 {
		return errors.New("更新列表为空")
	}
	if err := ensureProviderModelStatusTable(DB); err != nil {
		return err
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		normalized := make([]ModelRoutePatch, len(patches))
		copy(normalized, patches)
		for i := range normalized {
			patch := &normalized[i]
			if patch.Id <= 0 {
				return errors.New("存在无效的路由 ID")
			}
			normalizeModelRoutePatch(patch)
			if err := validateModelRoutePromptBinding(tx, patch.Id, patch.ToUpdates()); err != nil {
				return err
			}
		}
		for _, patch := range normalized {
			updates := patch.ToUpdates()
			if len(updates) == 0 {
				continue
			}
			if err := updateModelRouteFieldsWithDB(tx, patch.Id, updates); err != nil {
				return err
			}
		}
		return nil
	})
}

// CleanupOrphanModelRoutes 删除 provider_id 指向已删除供应商的孤儿路由，返回删除条数。
// 与启动时的 cleanupOrphanRoutes 共用同一套判定：LEFT JOIN providers 后主键为 NULL 即孤儿。
func CleanupOrphanModelRoutes() (int64, error) {
	var orphanIds []int
	err := DB.Table("model_routes AS mr").
		Joins("LEFT JOIN providers AS p ON p.id = mr.provider_id").
		Where("p.id IS NULL").
		Pluck("mr.id", &orphanIds).Error
	if err != nil {
		return 0, err
	}
	if len(orphanIds) == 0 {
		return 0, nil
	}

	var deleted int64
	for _, batch := range chunkInts(orphanIds, sqliteSingleInChunkSize) {
		result := DB.Where("id IN ?", batch).Delete(&ModelRoute{})
		if result.Error != nil {
			return deleted, result.Error
		}
		deleted += result.RowsAffected
	}
	return deleted, nil
}

func GetModelRouteOverview(modelName string, providerId int, enabledOnly bool) ([]*ModelRouteOverviewItem, error) {
	config := loadRoutingTuningConfig()

	query := DB.Table("model_routes AS mr").
		Select(strings.Join([]string{
			"mr.id",
			"mr.model_name",
			"mr.system_prompt_id",
			"mr.provider_id",
			"COALESCE(p.name, '') AS provider_name",
			"COALESCE(p.base_url, '') AS provider_base_url",
			"COALESCE(p.balance, '') AS provider_balance",
			"COALESCE(p.status, 0) AS provider_status",
			"p.id AS provider_id_exists", // 用于判断供应商是否存在（NULL = 已删除）
			"mr.provider_token_id",
			"COALESCE(pt.name, '') AS token_name",
			"COALESCE(pt.group_name, '') AS token_group_name",
			"COALESCE(pt.status, 0) AS token_status",
			"pt.unlimited_quota AS token_unlimited_quota",
			"pt.remain_quota AS token_remain_quota",
			"pt.used_quota AS token_used_quota",
			"mr.allow_codex",
			"mr.allow_cc",
			"mr.block_clients",
			"mr.convert_messages_to_chat",
			"mr.normalize_reasoning_content",
			"mr.enabled",
			"mr.priority",
			"mr.weight",
			"COALESCE(p.pricing_group_ratio, '') AS pricing_group_ratio",
			"COALESCE(mp.quota_type, 0) AS quota_type",
			"COALESCE(mp.model_ratio, 0) AS model_ratio",
			"COALESCE(mp.completion_ratio, 0) AS completion_ratio",
			"COALESCE(mp.model_price, 0) AS model_price",
		}, ", ")).
		Joins("LEFT JOIN providers AS p ON p.id = mr.provider_id").
		Joins("LEFT JOIN provider_tokens AS pt ON pt.id = mr.provider_token_id").
		Joins("LEFT JOIN model_pricings AS mp ON mp.provider_id = mr.provider_id AND mp.model_name = mr.model_name")

	if modelName != "" {
		query = query.Where("mr.model_name LIKE ?", "%"+modelName+"%")
	}
	if providerId > 0 {
		query = query.Where("mr.provider_id = ?", providerId)
	}
	if enabledOnly {
		query = query.Where("mr.enabled = ?", true)
	}

	var rows []modelRouteOverviewRow
	err := query.Order("mr.model_name ASC, mr.provider_id ASC, mr.provider_token_id ASC, mr.id ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	ratioCache := make(map[int]map[string]float64)
	aliasDisplayLookupCache := make(map[int]providerModelAliasReverseLookup)

	providerIds := make([]int, 0)
	providerSeen := make(map[int]bool)
	for _, row := range rows {
		if providerSeen[row.ProviderId] {
			continue
		}
		providerSeen[row.ProviderId] = true
		providerIds = append(providerIds, row.ProviderId)
	}
	if len(providerIds) > 0 {
		for _, batch := range chunkInts(providerIds, sqliteSingleInChunkSize) {
			var providers []Provider
			if err := DB.Select("id", "model_alias_mapping").Where("id IN ?", batch).Find(&providers).Error; err != nil {
				return nil, err
			}
			for _, p := range providers {
				aliasDisplayLookupCache[p.Id] = buildProviderModelAliasReverseLookup(ParseProviderAliasMapping(p.ModelAliasMapping))
			}
		}
	}

	items := make([]*ModelRouteOverviewItem, 0, len(rows))
	for _, row := range rows {
		groupRatioMap, ok := ratioCache[row.ProviderId]
		if !ok {
			groupRatioMap = parseGroupRatioMap(row.PricingGroupRatio)
			ratioCache[row.ProviderId] = groupRatioMap
		}
		groupRatio := getGroupRatio(row.TokenGroupName, groupRatioMap)
		item := &ModelRouteOverviewItem{
			Id:                        row.Id,
			DisplayModelName:          "",
			ModelName:                 row.ModelName,
			SystemPromptId:            row.SystemPromptId,
			ProviderId:                row.ProviderId,
			ProviderName:              row.ProviderName,
			ProviderBaseURL:           row.ProviderBaseURL,
			ProviderBalance:           row.ProviderBalance,
			ProviderStatus:            row.ProviderStatus,
			ProviderDeleted:           row.ProviderIdExists == nil,
			ProviderTokenId:           row.ProviderTokenId,
			TokenName:                 row.TokenName,
			TokenGroupName:            row.TokenGroupName,
			TokenStatus:               row.TokenStatus,
			TokenUnlimitedQuota:       row.TokenUnlimitedQuota,
			TokenRemainQuota:          row.TokenRemainQuota,
			TokenUsedQuota:            row.TokenUsedQuota,
			AllowCodex:                row.AllowCodex,
			AllowCC:                   row.AllowCC,
			BlockClients:              row.BlockClients,
			ConvertMessagesToChat:     row.ConvertMessagesToChat,
			NormalizeReasoningContent: row.NormalizeReasoningContent,
			Enabled:                   row.Enabled,
			Priority:                  row.Priority,
			Weight:                    row.Weight,
			GroupRatio:                groupRatio,
			UsageWindowHours:          config.UsageWindowHours,
			BaseWeightFactor:          config.BaseWeightFactor,
			ValueScoreFactor:          config.ValueScoreFactor,
			HealthAdjustmentEnabled:   config.HealthEnabled,
		}
		if reverseLookup, ok := aliasDisplayLookupCache[row.ProviderId]; ok {
			if sourceModelName, matched := reverseLookup.ResolveByTarget(row.ModelName); matched {
				item.DisplayModelName = sourceModelName
			}
		}

		isPerCallBilling := row.ModelPrice > 0 || row.QuotaType == 1
		if isPerCallBilling {
			item.BillingType = "per_call"
			perCallPrice := row.ModelPrice * groupRatio
			item.PerCallPrice = &perCallPrice
		} else {
			item.BillingType = "per_token"
			promptPrice := row.ModelRatio * 2 * groupRatio
			completionRatio := row.CompletionRatio
			if completionRatio <= 0 {
				completionRatio = 1
			}
			completionPrice := promptPrice * completionRatio
			item.PromptPricePer1M = &promptPrice
			item.CompletionPricePer1M = &completionPrice
		}

		items = append(items, item)
	}

	tokenIds := make([]int, 0)
	tokenSeen := make(map[int]bool)
	modelNames := make([]string, 0)
	modelSeen := make(map[string]bool)
	for _, item := range items {
		if !tokenSeen[item.ProviderTokenId] {
			tokenSeen[item.ProviderTokenId] = true
			tokenIds = append(tokenIds, item.ProviderTokenId)
		}
		if !modelSeen[item.ModelName] {
			modelSeen[item.ModelName] = true
			modelNames = append(modelNames, item.ModelName)
		}
	}
	usageLookup, err := loadRecentUsageCostByTokenModel(tokenIds, modelNames, config.UsageWindowHours)
	if err != nil {
		return nil, err
	}
	healthLookup, err := loadRouteHealthStatsByTokenModel(tokenIds, modelNames)
	if err != nil {
		return nil, err
	}

	groupMaxScore := make(map[string]float64)
	routeContribution := make(map[int]float64)
	for _, item := range items {
		unitCostUSD := 0.0
		if item.BillingType == "per_call" && item.PerCallPrice != nil {
			unitCostUSD = *item.PerCallPrice
		} else if item.PromptPricePer1M != nil && item.CompletionPricePer1M != nil {
			unitCostUSD = *item.PromptPricePer1M + *item.CompletionPricePer1M
		}

		balanceUSD := parseBalanceUSD(item.ProviderBalance)
		recentUsage := usageLookup[routeUsageKey(item.ProviderTokenId, item.ModelName)]
		item.RecentUsageCostUSD = recentUsage

		score := computeRouteValueScore(unitCostUSD, balanceUSD, recentUsage)
		if score > 0 {
			scoreCopy := score
			item.ValueScore = &scoreCopy
		}
		key := item.ModelName
		if score > groupMaxScore[key] {
			groupMaxScore[key] = score
		}

		healthStat := finalizeRouteHealthStat(
			healthLookup[routeUsageKey(item.ProviderTokenId, item.ModelName)],
			config,
		)
		item.HealthValue = healthStat.HealthValue
		item.HealthSuccessCount = healthStat.SuccessCount
		item.HealthErrorCount = healthStat.ErrorCount
		item.HealthSampleCount = healthStat.SampleCount
	}

	shareSum := make(map[string]float64)
	for _, item := range items {
		if !item.Enabled {
			continue
		}
		key := item.ModelName
		score := 0.0
		if item.ValueScore != nil {
			score = *item.ValueScore
		}
		contribution := computeRouteContribution(
			item.Weight,
			score,
			groupMaxScore[key],
			config.BaseWeightFactor,
			config.ValueScoreFactor,
		)
		routeContribution[item.Id] = contribution
		shareSum[key] += contribution
	}

	for _, item := range items {
		if !item.Enabled {
			item.EffectiveSharePercent = nil
			continue
		}
		contribution := routeContribution[item.Id]
		key := item.ModelName
		total := shareSum[key]
		if total <= 0 || contribution <= 0 {
			item.EffectiveSharePercent = nil
			continue
		}
		percent := contribution / total * 100
		item.EffectiveSharePercent = &percent
	}

	// Fill cooldown status for each route
	for _, item := range items {
		cooldownStatus := common.GlobalRouteCooldown.GetRouteCooldownStatus(item.ProviderTokenId, item.ModelName)
		item.CooldownInCooldown = cooldownStatus.InCooldown
		item.CooldownReason = cooldownStatus.Reason
		item.CooldownRemainingSecs = cooldownStatus.RemainingSecs
		item.CooldownHalfOpen = cooldownStatus.HalfOpen
		item.CooldownHalfOpenInflight = cooldownStatus.HalfOpenInflight
		item.CooldownCauseHTTPStatus = cooldownStatus.CauseHTTPStatus
		item.CooldownCauseReasonCode = cooldownStatus.CauseReasonCode
		item.CooldownCauseMessage = cooldownStatus.CauseMessage
		item.CooldownCauseTriggeredAt = cooldownStatus.CauseTriggeredAt
		item.CooldownTriggerCount = cooldownStatus.TriggerCount
	}

	return items, nil
}

func parseGroupRatioMap(raw string) map[string]float64 {
	result := make(map[string]float64)
	if strings.TrimSpace(raw) == "" {
		return result
	}
	_ = json.Unmarshal([]byte(raw), &result)
	return result
}

func getGroupRatio(groupName string, groupRatioMap map[string]float64) float64 {
	if strings.TrimSpace(groupName) == "" {
		return 1
	}
	ratio, ok := groupRatioMap[groupName]
	if !ok || ratio <= 0 {
		return 1
	}
	return ratio
}

// RebuildRoutesForProvider rebuilds all model routes for a specific provider
func RebuildRoutesForProvider(providerId int, routes []ModelRoute) error {
	if err := ensureProviderModelStatusTable(DB); err != nil {
		return err
	}
	tx := DB.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	var promptSnapshots []ModelRouteSystemPromptSnapshot
	if err := tx.Where("provider_id = ?", providerId).Find(&promptSnapshots).Error; err != nil {
		tx.Rollback()
		return err
	}
	snapshotByRoute := make(map[string]ModelRouteSystemPromptSnapshot, len(promptSnapshots))
	for _, snapshot := range promptSnapshots {
		snapshotByRoute[routeModelTokenKey(snapshot.ModelName, snapshot.ProviderTokenId)] = snapshot
	}
	restoredSnapshotIDs := make([]int, 0)

	type routeInsert struct {
		ModelName                 string `gorm:"column:model_name"`
		UpstreamModelName         string `gorm:"column:upstream_model_name"`
		ProviderTokenId           int    `gorm:"column:provider_token_id"`
		ProviderId                int    `gorm:"column:provider_id"`
		Enabled                   *bool  `gorm:"column:enabled"`
		Priority                  int    `gorm:"column:priority"`
		Weight                    int    `gorm:"column:weight"`
		AllowCodex                bool   `gorm:"column:allow_codex"`
		AllowCC                   bool   `gorm:"column:allow_cc"`
		BlockClients              bool   `gorm:"column:block_clients"`
		SystemPromptId            *int   `gorm:"column:system_prompt_id"`
		NormalizeReasoningContent bool   `gorm:"column:normalize_reasoning_content"`
	}

	var existingRoutes []ModelRoute
	if err := tx.Where("provider_id = ?", providerId).Find(&existingRoutes).Error; err != nil {
		tx.Rollback()
		return err
	}
	existingMap := make(map[string]ModelRoute, len(existingRoutes))
	duplicateIDs := make([]int, 0)
	for _, route := range existingRoutes {
		key := routeModelTokenKey(route.ModelName, route.ProviderTokenId)
		if previous, ok := existingMap[key]; ok {
			if route.Id < previous.Id {
				duplicateIDs = append(duplicateIDs, previous.Id)
				existingMap[key] = route
			} else {
				duplicateIDs = append(duplicateIDs, route.Id)
			}
			continue
		}
		existingMap[key] = route
	}

	generatedKeys := make(map[string]struct{}, len(routes))
	var statuses []ProviderModelStatus
	if err := tx.Where("provider_id = ?", providerId).Find(&statuses).Error; err != nil {
		tx.Rollback()
		return err
	}
	statusByModel := make(map[string]ProviderModelStatus, len(statuses))
	for _, status := range statuses {
		statusByModel[status.ModelName] = status
	}
	newRoutes := make([]ModelRoute, 0, len(routes))
	generatedSeen := make(map[string]struct{}, len(routes))
	for _, route := range routes {
		if strings.TrimSpace(route.UpstreamModelName) == "" {
			route.UpstreamModelName = route.ModelName
		}
		key := routeModelTokenKey(route.ModelName, route.ProviderTokenId)
		if _, seen := generatedSeen[key]; seen {
			continue
		}
		generatedSeen[key] = struct{}{}
		generatedKeys[key] = struct{}{}
		status, exists := statusByModel[route.ModelName]
		if !exists {
			status = ProviderModelStatus{ProviderId: providerId, ModelName: route.ModelName, Enabled: false}
			if previous, ok := existingMap[key]; ok {
				status.Enabled = previous.Enabled
			}
			if err := tx.Create(&status).Error; err != nil {
				tx.Rollback()
				return err
			}
			statusByModel[route.ModelName] = status
		}
		route.Enabled = status.Enabled
		if previous, ok := existingMap[key]; ok {
			if err := tx.Model(&ModelRoute{}).Where("id = ?", previous.Id).Updates(map[string]interface{}{
				"enabled":             route.Enabled,
				"upstream_model_name": route.UpstreamModelName,
				"priority":            route.Priority,
				"weight":              route.Weight,
			}).Error; err != nil {
				tx.Rollback()
				return err
			}
			continue
		}
		if snapshot, ok := snapshotByRoute[key]; ok {
			promptId := snapshot.SystemPromptId
			route.SystemPromptId = &promptId
			restoredSnapshotIDs = append(restoredSnapshotIDs, snapshot.Id)
		}
		newRoutes = append(newRoutes, route)
	}

	// Insert new routes in batches
	batchSize := 50
	for i := 0; i < len(newRoutes); i += batchSize {
		end := i + batchSize
		if end > len(newRoutes) {
			end = len(newRoutes)
		}
		batch := make([]routeInsert, 0, end-i)
		for _, route := range newRoutes[i:end] {
			enabled := route.Enabled
			upstreamModelName := strings.TrimSpace(route.UpstreamModelName)
			if upstreamModelName == "" {
				upstreamModelName = route.ModelName
			}
			batch = append(batch, routeInsert{
				ModelName:                 route.ModelName,
				UpstreamModelName:         upstreamModelName,
				ProviderTokenId:           route.ProviderTokenId,
				ProviderId:                route.ProviderId,
				Enabled:                   &enabled,
				Priority:                  route.Priority,
				Weight:                    route.Weight,
				AllowCodex:                route.AllowCodex,
				AllowCC:                   route.AllowCC,
				BlockClients:              route.BlockClients,
				SystemPromptId:            route.SystemPromptId,
				NormalizeReasoningContent: route.NormalizeReasoningContent,
			})
		}
		if err := tx.Table("model_routes").Create(&batch).Error; err != nil {
			tx.Rollback()
			return err
		}
	}

	staleIDs := make([]int, 0)
	for key, route := range existingMap {
		if _, ok := generatedKeys[key]; ok || route.SystemPromptId == nil {
			continue
		}
		snapshot := ModelRouteSystemPromptSnapshot{
			ProviderId:      route.ProviderId,
			ModelName:       route.ModelName,
			ProviderTokenId: route.ProviderTokenId,
			SystemPromptId:  *route.SystemPromptId,
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&snapshot).Error; err != nil {
			tx.Rollback()
			return err
		}
	}
	for key, route := range existingMap {
		if _, ok := generatedKeys[key]; !ok {
			staleIDs = append(staleIDs, route.Id)
		}
	}
	for _, batch := range chunkInts(restoredSnapshotIDs, sqliteSingleInChunkSize) {
		if err := tx.Where("id IN ?", batch).Delete(&ModelRouteSystemPromptSnapshot{}).Error; err != nil {
			tx.Rollback()
			return err
		}
	}
	deleteIDs := append(duplicateIDs, staleIDs...)
	for _, batch := range chunkInts(deleteIDs, sqliteSingleInChunkSize) {
		if err := tx.Where("id IN ?", batch).Delete(&ModelRoute{}).Error; err != nil {
			tx.Rollback()
			return err
		}
	}

	return tx.Commit().Error
}

func CountModelRoutes() int64 {
	var count int64
	DB.Model(&ModelRoute{}).Count(&count)
	return count
}
