package service

import (
	"NewAPI-Gateway/common"
	"NewAPI-Gateway/model"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var providerRebuildLocks sync.Map

func providerRebuildLock(providerID int) *sync.Mutex {
	lock, _ := providerRebuildLocks.LoadOrStore(providerID, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

// SyncProvider synchronizes pricing, tokens, and balance from an upstream provider
func SyncProvider(provider *model.Provider) error {
	if provider.IsKeyOnly() {
		if err := syncKeyOnlyProvider(provider); err != nil {
			clearErr := clearProviderSyncState(provider)
			if clearErr != nil {
				return fmt.Errorf("sync key-only provider failed: %w; clear provider sync state failed: %v", err, clearErr)
			}
			return err
		}
		provider.UpdateLastSyncedTime()
		return nil
	}

	client := NewUpstreamClient(provider.BaseURL, provider.AccessToken, provider.UserID)
	failures := make([]string, 0, 4)

	// 1. Sync pricing
	if err := syncPricing(client, provider); err != nil {
		common.SysLog(fmt.Sprintf("sync pricing failed for provider %s: %v", provider.Name, err))
		failures = append(failures, fmt.Sprintf("定价同步失败: %v", err))
	}

	// 2. Sync tokens
	if err := syncTokens(client, provider); err != nil {
		common.SysLog(fmt.Sprintf("sync tokens failed for provider %s: %v", provider.Name, err))
		failures = append(failures, fmt.Sprintf("令牌同步失败: %v", err))
	}

	// 3. Sync balance
	if err := syncBalance(client, provider); err != nil {
		common.SysLog(fmt.Sprintf("sync balance failed for provider %s: %v", provider.Name, err))
		failures = append(failures, fmt.Sprintf("余额同步失败: %v", err))
	}

	// 4. Rebuild routes for this provider
	if err := RebuildProviderRoutes(provider.Id); err != nil {
		common.SysLog(fmt.Sprintf("rebuild routes failed for provider %s: %v", provider.Name, err))
		failures = append(failures, fmt.Sprintf("路由重建失败: %v", err))
	}

	if len(failures) > 0 {
		return fmt.Errorf("%s", strings.Join(failures, "；"))
	}

	provider.UpdateLastSyncedTime()
	return nil
}

// getModelTimeoutDays returns the number of days after which a model is considered stale
func getModelTimeoutDays() int {
	const defaultHours = 1 // 1 hour
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	if val := common.OptionMap["ModelSyncTimeoutHours"]; val != "" {
		if hours, err := strconv.Atoi(val); err == nil && hours > 0 {
			return hours
		}
	}
	return defaultHours
}

// cleanupStaleModels removes models that haven't been synced for a long time
func cleanupStaleModels(provider *model.Provider) {
	timeoutHours := getModelTimeoutDays()
	if timeoutHours <= 0 {
		return // disable cleanup
	}

	cutoffTime := time.Now().Add(-time.Duration(timeoutHours) * time.Hour).Unix()

	// Get all models for this provider
	pricingList, err := model.GetModelPricingByProvider(provider.Id)
	if err != nil {
		return
	}

	staleCount := 0
	for _, pricing := range pricingList {
		if pricing.LastSynced < cutoffTime {
			common.SysLog(fmt.Sprintf(
				"removing stale model %s for provider %s (last_synced: %s, timeout: %d hours)",
				pricing.ModelName,
				provider.Name,
				time.Unix(pricing.LastSynced, 0).Format("2006-01-02 15:04:05"),
				timeoutHours,
			))
			if err := model.DeleteModelPricing(pricing.Id); err == nil {
				staleCount++
			}
		}
	}

	if staleCount > 0 {
		common.SysLog(fmt.Sprintf(
			"cleaned up %d stale models for provider %s (timeout: %d hours)",
			staleCount,
			provider.Name,
			timeoutHours,
		))
	}
}

type openAIModelsResponse struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
}

func syncKeyOnlyProvider(provider *model.Provider) error {
	apiKey := strings.TrimSpace(provider.ApiKey)
	if apiKey == "" {
		return fmt.Errorf("api_key is empty")
	}

	models, err := fetchOpenAIModels(provider.BaseURL, apiKey)
	if err != nil {
		return err
	}

	if err := upsertKeyOnlyToken(provider, apiKey); err != nil {
		return err
	}

	if err := syncKeyOnlyPricing(provider, models); err != nil {
		return err
	}

	if err := RebuildProviderRoutes(provider.Id); err != nil {
		return err
	}

	return nil
}

func fetchOpenAIModels(baseURL string, apiKey string) ([]string, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	url := baseURL + "/v1/models"
	if strings.HasSuffix(baseURL, "/v1") {
		url = baseURL + "/models"
	}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{
		Timeout:   30 * time.Second,
		Transport: common.CloneTransportWithProxy(),
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("fetch models failed: status %d: %s", resp.StatusCode, string(body))
	}

	var payload openAIModelsResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}

	seen := make(map[string]bool)
	models := make([]string, 0, len(payload.Data))
	for _, item := range payload.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		models = append(models, id)
	}
	if len(models) == 0 {
		return nil, fmt.Errorf("no models returned")
	}
	return models, nil
}

func upsertKeyOnlyToken(provider *model.Provider, apiKey string) error {
	pt := &model.ProviderToken{
		ProviderId:      provider.Id,
		UpstreamTokenId: 0,
		SkKey:           apiKey,
		Name:            provider.Name,
		GroupName:       "default",
		Status:          1,
		Priority:        provider.Priority,
		Weight:          provider.Weight,
		UnlimitedQuota:  true,
		LastSynced:      time.Now().Unix(),
	}
	if err := model.UpsertProviderToken(pt); err != nil {
		return err
	}
	return model.DeleteProviderTokensNotInIds(provider.Id, []int{0})
}

func syncKeyOnlyPricing(provider *model.Provider, models []string) error {
	// Clean up stale models before syncing
	cleanupStaleModels(provider)

	if err := model.DeletePricingForProvider(provider.Id); err != nil {
		return err
	}

	enableGroupsJSON, _ := json.Marshal([]string{"default"})
	supportedEndpointTypesJSON, _ := json.Marshal([]string{})
	now := time.Now().Unix()
	aliasMapping := model.ParseProviderAliasMapping(provider.ModelAliasMapping)
	for _, modelName := range models {
		gatewayModelName := modelName
		if mappedName, ok := model.ResolveProviderGatewayModelName(aliasMapping, modelName); ok {
			gatewayModelName = mappedName
		}
		mp := &model.ModelPricing{
			ModelName:              gatewayModelName,
			UpstreamModelName:      modelName,
			ProviderId:             provider.Id,
			EnableGroups:           string(enableGroupsJSON),
			SupportedEndpointTypes: string(supportedEndpointTypesJSON),
			LastSynced:             now,
		}
		if err := model.UpsertModelPricingSilent(mp); err != nil {
			common.SysLog(fmt.Sprintf("upsert pricing failed for model %s: %v", modelName, err))
		}
	}

	provider.UpdatePricingGroupRatio("{}")
	provider.UpdatePricingSupportedEndpoint("{}")

	return nil
}

func syncPricing(client *UpstreamClient, provider *model.Provider) error {
	// Clean up stale models before syncing
	cleanupStaleModels(provider)

	pricingPayload, err := client.GetPricing()
	if err != nil {
		return err
	}
	pricingList := pricingPayload.Data
	usableGroupSet := buildUsableGroupSet(pricingPayload.UsableGroup)
	aliasMapping := model.ParseProviderAliasMapping(provider.ModelAliasMapping)

	// 1. Collect upstream model names
	upstreamModels := make(map[string]bool)
	for _, p := range pricingList {
		upstreamModels[p.ModelName] = true
	}

	// 2. Remove deprecated models (exist locally but not upstream)
	existing, err := model.GetModelPricingByProvider(provider.Id)
	if err == nil {
		for _, existingPricing := range existing {
			upstreamModelName := strings.TrimSpace(existingPricing.UpstreamModelName)
			if upstreamModelName == "" {
				upstreamModelName = existingPricing.ModelName
			}
			if !upstreamModels[upstreamModelName] {
				common.SysLog(fmt.Sprintf(
					"removing deprecated model %s for provider %s",
					upstreamModelName, provider.Name,
				))
				model.DeleteModelPricing(existingPricing.Id)
				continue
			}
			gatewayModelName := upstreamModelName
			if mappedName, ok := model.ResolveProviderGatewayModelName(aliasMapping, upstreamModelName); ok {
				gatewayModelName = mappedName
			}
			if gatewayModelName != existingPricing.ModelName {
				if err := model.DeleteModelPricing(existingPricing.Id); err != nil {
					common.SysLog(fmt.Sprintf("remove previous model name %s for provider %s failed: %v", existingPricing.ModelName, provider.Name, err))
				}
			}
		}
	}

	// 3. Always overwrite local pricing config from upstream, even for existing models.
	now := time.Now().Unix()
	for _, p := range pricingList {
		gatewayModelName := p.ModelName
		if mappedName, ok := model.ResolveProviderGatewayModelName(aliasMapping, p.ModelName); ok {
			gatewayModelName = mappedName
		}
		filteredEnableGroups := filterPricingEnableGroups(p.EnableGroups, usableGroupSet)
		enableGroupsJSON, _ := json.Marshal(filteredEnableGroups)
		supportedEndpointTypesJSON, _ := json.Marshal(p.SupportedEndpointTypes)
		mp := &model.ModelPricing{
			ModelName:              gatewayModelName,
			UpstreamModelName:      p.ModelName,
			ProviderId:             provider.Id,
			QuotaType:              p.QuotaType,
			ModelRatio:             p.ModelRatio,
			CompletionRatio:        p.CompletionRatio,
			ModelPrice:             p.ModelPrice,
			EnableGroups:           string(enableGroupsJSON),
			SupportedEndpointTypes: string(supportedEndpointTypesJSON),
			LastSynced:             now,
		}
		if err := model.UpsertModelPricing(mp); err != nil {
			common.SysLog(fmt.Sprintf("upsert pricing failed for model %s: %v", p.ModelName, err))
		}
	}

	filteredGroupRatio := filterGroupRatio(pricingPayload.GroupRatio, usableGroupSet)
	groupRatioJSON, _ := json.Marshal(filteredGroupRatio)
	provider.UpdatePricingGroupRatio(string(groupRatioJSON))
	supportedEndpointJSON, _ := json.Marshal(pricingPayload.SupportedEndpoint)
	provider.UpdatePricingSupportedEndpoint(string(supportedEndpointJSON))

	common.SysLog(fmt.Sprintf("synced %d pricing records for provider %s", len(pricingList), provider.Name))
	return nil
}

func fetchAllUpstreamTokens(client *UpstreamClient) ([]UpstreamToken, error) {
	var allTokens []UpstreamToken
	for page := 1; ; page++ {
		const pageSize = 100
		tokens, err := client.GetTokens(page, pageSize)
		if err != nil {
			return nil, err
		}
		allTokens = append(allTokens, tokens...)
		if len(tokens) < pageSize {
			break
		}
	}
	return allTokens, nil
}

func normalizeTokenGroupName(raw string) string {
	groupName := strings.TrimSpace(raw)
	if groupName == "" {
		return "default"
	}
	return groupName
}

func buildUsableGroupSet(usableGroups map[string]string) map[string]bool {
	if len(usableGroups) == 0 {
		return nil
	}
	groupSet := make(map[string]bool, len(usableGroups))
	for groupName := range usableGroups {
		groupSet[normalizeTokenGroupName(groupName)] = true
	}
	return groupSet
}

func filterPricingEnableGroups(groups []string, usableGroupSet map[string]bool) []string {
	if len(usableGroupSet) == 0 {
		filtered := make([]string, 0, len(groups))
		for _, groupName := range groups {
			filtered = append(filtered, normalizeTokenGroupName(groupName))
		}
		return filtered
	}

	filtered := make([]string, 0, len(groups))
	seen := make(map[string]bool)
	for _, groupName := range groups {
		normalized := normalizeTokenGroupName(groupName)
		if !usableGroupSet[normalized] || seen[normalized] {
			continue
		}
		seen[normalized] = true
		filtered = append(filtered, normalized)
	}
	return filtered
}

func filterGroupRatio(groupRatio map[string]float64, usableGroupSet map[string]bool) map[string]float64 {
	if len(groupRatio) == 0 {
		return map[string]float64{}
	}
	if len(usableGroupSet) == 0 {
		filtered := make(map[string]float64, len(groupRatio))
		for groupName, ratio := range groupRatio {
			filtered[normalizeTokenGroupName(groupName)] = ratio
		}
		return filtered
	}

	filtered := make(map[string]float64)
	for groupName, ratio := range groupRatio {
		normalized := normalizeTokenGroupName(groupName)
		if !usableGroupSet[normalized] {
			continue
		}
		filtered[normalized] = ratio
	}
	return filtered
}

func collectRequiredTokenGroups(pricingList []*model.ModelPricing) []string {
	groupSet := make(map[string]bool)
	for _, pricing := range pricingList {
		var groups []string
		if err := json.Unmarshal([]byte(pricing.EnableGroups), &groups); err != nil {
			continue
		}
		for _, groupName := range groups {
			groupSet[normalizeTokenGroupName(groupName)] = true
		}
	}

	requiredGroups := make([]string, 0, len(groupSet))
	for groupName := range groupSet {
		requiredGroups = append(requiredGroups, groupName)
	}
	sort.Strings(requiredGroups)
	return requiredGroups
}

func getRequiredTokenGroups(providerId int) ([]string, error) {
	pricingList, err := model.GetModelPricingByProvider(providerId)
	if err != nil {
		return nil, err
	}
	return collectRequiredTokenGroups(pricingList), nil
}

func getMissingTokenGroups(requiredGroups []string, tokens []UpstreamToken) []string {
	existingGroups := make(map[string]bool)
	for _, token := range tokens {
		existingGroups[normalizeTokenGroupName(token.Group)] = true
	}

	missingGroups := make([]string, 0)
	for _, groupName := range requiredGroups {
		if existingGroups[groupName] {
			continue
		}
		missingGroups = append(missingGroups, groupName)
	}
	sort.Strings(missingGroups)
	return missingGroups
}

func getUnusableTokens(requiredGroups []string, tokens []UpstreamToken) []UpstreamToken {
	requiredGroupSet := make(map[string]bool, len(requiredGroups))
	for _, groupName := range requiredGroups {
		requiredGroupSet[groupName] = true
	}

	unusableTokens := make([]UpstreamToken, 0)
	for _, token := range tokens {
		if requiredGroupSet[normalizeTokenGroupName(token.Group)] {
			continue
		}
		unusableTokens = append(unusableTokens, token)
	}
	return unusableTokens
}

func buildAutoGroupTokenName(groupName string) string {
	return fmt.Sprintf("auto-sync-%s", groupName)
}

func ensureRequiredGroupTokens(client *UpstreamClient, provider *model.Provider, tokens []UpstreamToken) ([]UpstreamToken, error) {
	requiredGroups, err := getRequiredTokenGroups(provider.Id)
	if err != nil {
		return tokens, err
	}

	unusableTokens := getUnusableTokens(requiredGroups, tokens)
	failedDeletes := make([]string, 0)
	deletedTokenIds := make(map[int]bool, len(unusableTokens))
	for _, token := range unusableTokens {
		if err := client.DeleteUpstreamToken(token.Id); err != nil {
			common.SysLog(fmt.Sprintf("delete unusable token failed for provider %s token %d group %s: %v", provider.Name, token.Id, normalizeTokenGroupName(token.Group), err))
			failedDeletes = append(failedDeletes, fmt.Sprintf("%d(%s)", token.Id, normalizeTokenGroupName(token.Group)))
			continue
		}
		deletedTokenIds[token.Id] = true
	}
	if len(deletedTokenIds) > 0 {
		filteredTokens := make([]UpstreamToken, 0, len(tokens)-len(deletedTokenIds))
		for _, token := range tokens {
			if deletedTokenIds[token.Id] {
				continue
			}
			filteredTokens = append(filteredTokens, token)
		}
		tokens = filteredTokens
		common.SysLog(fmt.Sprintf("deleted %d unusable upstream tokens for provider %s", len(deletedTokenIds), provider.Name))
	}

	missingGroups := getMissingTokenGroups(requiredGroups, tokens)
	if len(missingGroups) == 0 {
		if len(failedDeletes) > 0 {
			return tokens, fmt.Errorf("delete unusable upstream token failed for: %s", strings.Join(failedDeletes, ", "))
		}
		return tokens, nil
	}

	createdGroups := make([]string, 0, len(missingGroups))
	failedGroups := make([]string, 0)
	for _, groupName := range missingGroups {
		if err := client.CreateUpstreamToken(buildAutoGroupTokenName(groupName), groupName, true, 0, ""); err != nil {
			common.SysLog(fmt.Sprintf("auto create token failed for provider %s group %s: %v", provider.Name, groupName, err))
			failedGroups = append(failedGroups, groupName)
			continue
		}
		createdGroups = append(createdGroups, groupName)
	}

	if len(createdGroups) > 0 {
		common.SysLog(fmt.Sprintf("auto created %d missing group tokens for provider %s: %s", len(createdGroups), provider.Name, strings.Join(createdGroups, ", ")))
		refreshedTokens, err := fetchAllUpstreamTokens(client)
		if err != nil {
			if len(failedDeletes) > 0 || len(failedGroups) > 0 {
				parts := make([]string, 0, 2)
				if len(failedDeletes) > 0 {
					parts = append(parts, fmt.Sprintf("token deletion also failed for %s", strings.Join(failedDeletes, ", ")))
				}
				if len(failedGroups) > 0 {
					parts = append(parts, fmt.Sprintf("token creation also failed for groups %s", strings.Join(failedGroups, ", ")))
				}
				return tokens, fmt.Errorf("re-fetch tokens after syncing groups %s failed: %w; %s", strings.Join(createdGroups, ", "), err, strings.Join(parts, "; "))
			}
			return tokens, fmt.Errorf("re-fetch tokens after auto-creating groups %s failed: %w", strings.Join(createdGroups, ", "), err)
		}
		tokens = refreshedTokens
	}

	errorParts := make([]string, 0, 2)
	if len(failedDeletes) > 0 {
		errorParts = append(errorParts, fmt.Sprintf("delete unusable upstream token failed for: %s", strings.Join(failedDeletes, ", ")))
	}
	if len(failedGroups) > 0 {
		errorParts = append(errorParts, fmt.Sprintf("auto create upstream token failed for groups: %s", strings.Join(failedGroups, ", ")))
	}
	if len(errorParts) > 0 {
		return tokens, fmt.Errorf("%s", strings.Join(errorParts, "; "))
	}
	return tokens, nil
}

func syncTokens(client *UpstreamClient, provider *model.Provider) error {
	allTokens, err := fetchAllUpstreamTokens(client)
	if err != nil {
		return err
	}

	allTokens, ensureErr := ensureRequiredGroupTokens(client, provider, allTokens)

	var upstreamIds []int
	for _, t := range allTokens {
		upstreamIds = append(upstreamIds, t.Id)
		groupName := normalizeTokenGroupName(t.Group)
		rawKey := t.Key
		if model.IsMaskedKey(rawKey) {
			fullKey, err := client.GetTokenKey(t.Id)
			if err == nil && fullKey != "" && !model.IsMaskedKey(fullKey) {
				rawKey = fullKey
			} else {
				existing, _ := model.GetProviderTokenByUpstream(provider.Id, t.Id)
				if existing != nil && existing.SkKey != "" && !model.IsMaskedKey(existing.SkKey) {
					rawKey = strings.TrimPrefix(existing.SkKey, "sk-")
				} else {
					common.SysLog(fmt.Sprintf("warning: unable to resolve full key for upstream token %d of provider %s, storing masked value", t.Id, provider.Name))
				}
			}
		}
		modelLimits := strings.TrimSpace(t.ModelLimits)
		// Pricing is provider-wide, but model availability can differ per key.
		// Populate the token allow-list from the key-scoped models endpoint when
		// the upstream token does not provide an explicit model limit.
		if modelLimits == "" && rawKey != "" && !model.IsMaskedKey(rawKey) {
			if keyModels, modelErr := fetchOpenAIModels(provider.BaseURL, rawKey); modelErr == nil {
				modelLimits = strings.Join(keyModels, ",")
			} else {
				common.SysLog(fmt.Sprintf("warning: unable to fetch models for upstream token %d of provider %s: %v", t.Id, provider.Name, modelErr))
			}
		}
		pt := &model.ProviderToken{
			ProviderId:      provider.Id,
			UpstreamTokenId: t.Id,
			SkKey:           "sk-" + rawKey,
			RefreshToken:    t.RefreshToken,
			ExpiresAt:       t.ExpiresAt,
			Name:            t.Name,
			GroupName:       groupName,
			Status:          t.Status,
			Priority:        provider.Priority,
			Weight:          provider.Weight,
			RemainQuota:     t.RemainQuota,
			UnlimitedQuota:  t.UnlimitedQuota,
			UsedQuota:       t.UsedQuota,
			ModelLimits:     modelLimits,
			LastSynced:      time.Now().Unix(),
		}
		if err := model.UpsertProviderToken(pt); err != nil {
			common.SysLog(fmt.Sprintf("upsert token failed for upstream token %d: %v", t.Id, err))
		}
	}

	if err := model.DeleteProviderTokensNotInIds(provider.Id, upstreamIds); err != nil {
		common.SysLog(fmt.Sprintf("cleanup old tokens failed for provider %s: %v", provider.Name, err))
	}

	common.SysLog(fmt.Sprintf("synced %d tokens for provider %s", len(allTokens), provider.Name))
	if ensureErr != nil {
		return ensureErr
	}
	return nil
}

func syncBalance(client *UpstreamClient, provider *model.Provider) error {
	userSelf, err := client.GetUserSelf()
	if err != nil {
		return err
	}
	balanceUSD := float64(userSelf.Balance) / 500000.0
	provider.UpdateBalance(fmt.Sprintf("$%.2f", balanceUSD))
	return nil
}

func clearProviderSyncState(provider *model.Provider) error {
	if err := model.DeletePricingForProvider(provider.Id); err != nil {
		return err
	}
	if err := model.RebuildRoutesForProvider(provider.Id, nil); err != nil {
		return err
	}
	provider.UpdatePricingGroupRatio("{}")
	provider.UpdatePricingSupportedEndpoint("{}")
	common.SysLog(fmt.Sprintf("cleared pricing and route state for provider %s after sync failure", provider.Name))
	return nil
}

func loadModelBlocklist() []string {
	common.OptionMapRWMutex.RLock()
	raw := common.Interface2String(common.OptionMap["RouteModelBlocklist"])
	common.OptionMapRWMutex.RUnlock()
	return ParseModelBlocklist(raw)
}

// RebuildProviderRoutes rebuilds model routes for a specific provider
// Logic: for each provider_token, find its group_name, then find all models
// whose pricing.enable_groups contains that group_name → create route entries
// Models matching the RouteModelBlocklist option are skipped entirely, so
// blocked models never enter the route table.
func RebuildProviderRoutes(providerId int) error {
	lock := providerRebuildLock(providerId)
	lock.Lock()
	defer lock.Unlock()

	blocklist := loadModelBlocklist()

	// Load the provider's alias mapping once: blocking an alias source
	// also blocks the original model it resolves to.
	providerRow, _ := model.GetProviderById(providerId)
	aliasSources := make(map[string][]string)
	aliasMapping := make(map[string]string)
	if providerRow != nil {
		aliasMapping = model.ParseProviderAliasMapping(providerRow.ModelAliasMapping)
		aliasSources = BuildModelAliasSources(aliasMapping)
	}

	tokens, err := model.GetEnabledProviderTokensByProviderId(providerId)
	if err != nil {
		return err
	}

	pricing, err := model.GetModelPricingByProvider(providerId)
	if err != nil {
		return err
	}

	// Build group → models mapping from pricing
	type providerModelName struct {
		gateway  string
		upstream string
	}
	groupModels := make(map[string][]providerModelName)
	for _, p := range pricing {
		upstreamName := strings.TrimSpace(p.UpstreamModelName)
		if upstreamName == "" {
			upstreamName = p.ModelName
		}
		gatewayName := p.ModelName
		if mappedName, ok := model.ResolveProviderGatewayModelName(aliasMapping, upstreamName); ok {
			gatewayName = mappedName
		}
		if p.ModelName != gatewayName || p.UpstreamModelName != upstreamName {
			if err := model.UpdateModelPricingNames(p.Id, gatewayName, upstreamName); err != nil {
				return fmt.Errorf("update model names for provider %d model %s: %w", providerId, upstreamName, err)
			}
			p.ModelName = gatewayName
			p.UpstreamModelName = upstreamName
		}
		var groups []string
		if err := json.Unmarshal([]byte(p.EnableGroups), &groups); err != nil {
			continue
		}
		for _, g := range groups {
			groupName := normalizeTokenGroupName(g)
			groupModels[groupName] = append(groupModels[groupName], providerModelName{gateway: gatewayName, upstream: upstreamName})
		}
	}

	// Generate routes
	var routes []model.ModelRoute
	routeSet := make(map[string]bool) // deduplicate
	blockedModels := make(map[string]bool)
	for _, token := range tokens {
		models, ok := groupModels[normalizeTokenGroupName(token.GroupName)]
		if !ok {
			continue
		}
		// If token has model_limits, filter
		var allowedModels map[string]bool
		if token.ModelLimits != "" {
			allowedModels = make(map[string]bool)
			for _, m := range strings.Split(token.ModelLimits, ",") {
				allowedModels[strings.TrimSpace(m)] = true
			}
		}

		for _, modelName := range models {
			if allowedModels != nil && !allowedModels[modelName.gateway] && !allowedModels[modelName.upstream] {
				continue
			}
			if IsModelBlockedWithAliases(blocklist, modelName.gateway, aliasSources) {
				blockedModels[modelName.gateway] = true
				continue
			}
			key := fmt.Sprintf("%s|%d", modelName.gateway, token.Id)
			if routeSet[key] {
				continue
			}
			routeSet[key] = true
			routes = append(routes, model.ModelRoute{
				ModelName:         modelName.gateway,
				UpstreamModelName: modelName.upstream,
				ProviderTokenId:   token.Id,
				ProviderId:        providerId,
				Enabled:           true,
				Priority:          token.Priority,
				Weight:            token.Weight,
			})
		}
	}

	if err := model.RebuildRoutesForProvider(providerId, routes); err != nil {
		return err
	}

	providerLabel := fmt.Sprintf("%d", providerId)
	if providerRow != nil && providerRow.Name != "" {
		providerLabel = providerRow.Name
	}
	if len(blockedModels) > 0 {
		blockedList := make([]string, 0, len(blockedModels))
		for name := range blockedModels {
			blockedList = append(blockedList, name)
		}
		sort.Strings(blockedList)
		common.SysLog(fmt.Sprintf("skipped %d blocked models for provider %s: %s", len(blockedList), providerLabel, strings.Join(blockedList, ", ")))
	}
	common.SysLog(fmt.Sprintf("rebuilt %d routes for provider %s", len(routes), providerLabel))
	return nil
}

// RebuildAllRoutes rebuilds routes for all enabled providers
func RebuildAllRoutes() error {
	providers, err := model.GetEnabledProviders()
	if err != nil {
		return err
	}
	for _, p := range providers {
		if err := RebuildProviderRoutes(p.Id); err != nil {
			common.SysLog(fmt.Sprintf("rebuild routes failed for provider %s: %v", p.Name, err))
		}
	}
	return nil
}
