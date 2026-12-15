package controller

import (
	"NewAPI-Gateway/common"
	"NewAPI-Gateway/model"
	"NewAPI-Gateway/service"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

func GetProviders(c *gin.Context) {
	p, _ := strconv.Atoi(c.Query("p"))
	if p < 0 {
		p = 0
	}
	keyword := strings.TrimSpace(c.Query("keyword"))
	var providers []*model.Provider
	var err error
	if keyword != "" {
		providers, err = model.SearchProviders(p*common.ProviderItemsPerPage, common.ProviderItemsPerPage, keyword)
	} else {
		providers, err = model.GetAllProviders(p*common.ProviderItemsPerPage, common.ProviderItemsPerPage)
	}
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	// Clean sensitive fields
	for _, provider := range providers {
		provider.CleanForResponse()
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": providers})
}

func GetProviderDetail(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的 ID"})
		return
	}
	provider, err := model.GetProviderById(id)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "供应商不存在"})
		return
	}
	provider.CleanForResponse()
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": provider})
}

func GetProviderModelAliasMapping(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的 ID"})
		return
	}
	provider, err := model.GetProviderById(id)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "供应商不存在"})
		return
	}
	mapping := model.ParseProviderAliasMapping(provider.ModelAliasMapping)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    mapping,
	})
}

func UpdateProviderModelAliasMapping(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的 ID"})
		return
	}
	provider, err := model.GetProviderById(id)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "供应商不存在"})
		return
	}

	var req struct {
		ModelAliasMapping map[string]string `json:"model_alias_mapping"`
	}
	if err := json.NewDecoder(c.Request.Body).Decode(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}

	payload, err := model.MarshalProviderAliasMapping(req.ModelAliasMapping)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "模型映射 JSON 无效"})
		return
	}
	if err := provider.UpdateModelAliasMapping(payload); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	pricing, err := model.GetModelPricingByProvider(id)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "映射已保存，读取渠道模型失败: " + err.Error()})
		return
	}
	if len(pricing) > 0 {
		if err := service.RebuildProviderRoutes(id); err != nil {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "映射已保存，路由重建失败: " + err.Error()})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    model.ParseProviderAliasMapping(payload),
	})
}

func ExportProviders(c *gin.Context) {
	providers, err := model.GetAllProviders(0, 1000)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	// Export format: include access_token for re-import
	type ExportItem struct {
		Id                int    `json:"id"`
		Name              string `json:"name"`
		BaseURL           string `json:"base_url"`
		AccessToken       string `json:"access_token"`
		ApiKey            string `json:"api_key"`
		ProviderType      string `json:"provider_type"`
		UserID            int    `json:"user_id,omitempty"`
		Status            int    `json:"status,omitempty"`
		Priority          int    `json:"priority,omitempty"`
		Weight            int    `json:"weight,omitempty"`
		CheckinEnabled    bool   `json:"checkin_enabled,omitempty"`
		LastCheckinAt     int64  `json:"last_checkin_at,omitempty"`
		LastSyncedAt      int64  `json:"last_synced_at,omitempty"`
		Balance           string `json:"balance,omitempty"`
		BalanceUpdated    int64  `json:"balance_updated,omitempty"`
		PricingGroupRatio string `json:"pricing_group_ratio,omitempty"`
		PricingSupported  string `json:"pricing_supported_endpoint,omitempty"`
		ModelAliasMapping string `json:"model_alias_mapping,omitempty"`
		Remark            string `json:"remark,omitempty"`
		CreatedAt         int64  `json:"created_at,omitempty"`
	}
	var items []ExportItem
	for _, p := range providers {
		items = append(items, ExportItem{
			Id:                p.Id,
			Name:              p.Name,
			BaseURL:           p.BaseURL,
			AccessToken:       p.AccessToken,
			ApiKey:            p.ApiKey,
			ProviderType:      model.NormalizeProviderType(p.ProviderType),
			UserID:            p.UserID,
			Status:            p.Status,
			Priority:          p.Priority,
			Weight:            p.Weight,
			CheckinEnabled:    p.CheckinEnabled,
			LastCheckinAt:     p.LastCheckinAt,
			LastSyncedAt:      p.LastSyncedAt,
			Balance:           p.Balance,
			BalanceUpdated:    p.BalanceUpdated,
			PricingGroupRatio: p.PricingGroupRatio,
			PricingSupported:  p.PricingSupportedEndpoint,
			ModelAliasMapping: p.ModelAliasMapping,
			Remark:            p.Remark,
			CreatedAt:         p.CreatedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": items})
}

func ImportProviders(c *gin.Context) {
	parseModelAliasMapping := func(raw json.RawMessage) (string, error) {
		if len(raw) == 0 || string(raw) == "null" {
			return "", nil
		}
		var asString string
		if err := json.Unmarshal(raw, &asString); err == nil {
			return strings.TrimSpace(asString), nil
		}
		var asMap map[string]string
		if err := json.Unmarshal(raw, &asMap); err == nil {
			return model.MarshalProviderAliasMapping(asMap)
		}
		return "", fmt.Errorf("invalid model_alias_mapping")
	}

	// Use a flexible import struct to accept user_id as string or int
	type ImportItem struct {
		Id                json.Number     `json:"id"`
		Name              string          `json:"name"`
		BaseURL           string          `json:"base_url"`
		AccessToken       string          `json:"access_token"`
		ApiKey            string          `json:"api_key"`
		ProviderType      string          `json:"provider_type"`
		UserID            json.Number     `json:"user_id"`
		Status            int             `json:"status"`
		Priority          int             `json:"priority"`
		Weight            int             `json:"weight"`
		CheckinEnabled    bool            `json:"checkin_enabled"`
		LastCheckinAt     int64           `json:"last_checkin_at"`
		LastSyncedAt      int64           `json:"last_synced_at"`
		Balance           string          `json:"balance"`
		BalanceUpdated    int64           `json:"balance_updated"`
		PricingGroupRatio string          `json:"pricing_group_ratio"`
		PricingSupported  string          `json:"pricing_supported_endpoint"`
		ModelAliasMapping json.RawMessage `json:"model_alias_mapping"`
		Remark            string          `json:"remark"`
		CreatedAt         int64           `json:"created_at"`
	}
	var items []ImportItem
	if err := json.NewDecoder(c.Request.Body).Decode(&items); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "JSON ??????: " + err.Error()})
		return
	}
	imported := 0
	skipped := 0
	for _, item := range items {
		if item.Name == "" || item.BaseURL == "" {
			skipped++
			continue
		}
		providerType := model.NormalizeProviderType(item.ProviderType)
		if providerType == model.ProviderTypeKeyOnly {
			if strings.TrimSpace(item.ApiKey) == "" {
				skipped++
				continue
			}
			item.CheckinEnabled = false
		} else if strings.TrimSpace(item.AccessToken) == "" {
			skipped++
			continue
		}
		id64, _ := item.Id.Int64()
		uid, _ := item.UserID.Int64()
		modelAliasMapping, err := parseModelAliasMapping(item.ModelAliasMapping)
		if err != nil {
			skipped++
			continue
		}
		p := model.Provider{
			Id:                       int(id64),
			Name:                     item.Name,
			BaseURL:                  item.BaseURL,
			AccessToken:              item.AccessToken,
			ApiKey:                   item.ApiKey,
			ProviderType:             providerType,
			UserID:                   int(uid),
			Status:                   item.Status,
			Priority:                 item.Priority,
			Weight:                   item.Weight,
			CheckinEnabled:           item.CheckinEnabled,
			LastCheckinAt:            item.LastCheckinAt,
			LastSyncedAt:             item.LastSyncedAt,
			Balance:                  item.Balance,
			BalanceUpdated:           item.BalanceUpdated,
			PricingGroupRatio:        item.PricingGroupRatio,
			PricingSupportedEndpoint: item.PricingSupported,
			ModelAliasMapping:        modelAliasMapping,
			Remark:                   item.Remark,
			CreatedAt:                item.CreatedAt,
		}
		if p.CreatedAt == 0 {
			p.CreatedAt = time.Now().Unix()
		}
		if p.Status == 0 {
			p.Status = 1
		}
		if p.Weight == 0 {
			p.Weight = 10
		}
		if err := p.Insert(); err != nil {
			skipped++
		} else {
			imported++
		}
	}
	msg := fmt.Sprintf("?????? %d ?????? %d ??", imported, skipped)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": msg})
}

func CreateProvider(c *gin.Context) {
	var provider model.Provider
	if err := json.NewDecoder(c.Request.Body).Decode(&provider); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if provider.Name == "" || provider.BaseURL == "" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "名称和地址不能为空"})
		return
	}
	provider.ProviderType = model.NormalizeProviderType(provider.ProviderType)
	if provider.IsKeyOnly() {
		if strings.TrimSpace(provider.ApiKey) == "" {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "API Key 不能为空"})
			return
		}
		provider.CheckinEnabled = false
	} else {
		if strings.TrimSpace(provider.AccessToken) == "" {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "AccessToken 不能为空"})
			return
		}
	}
	if err := provider.Insert(); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
}

func UpdateProvider(c *gin.Context) {
	var provider model.Provider
	if err := json.NewDecoder(c.Request.Body).Decode(&provider); err != nil || provider.Id == 0 {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	existing, err := model.GetProviderById(provider.Id)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "供应商不存在"})
		return
	}
	if strings.TrimSpace(provider.ProviderType) == "" {
		provider.ProviderType = existing.ProviderType
	}
	provider.ProviderType = model.NormalizeProviderType(provider.ProviderType)
	if provider.IsKeyOnly() {
		if strings.TrimSpace(provider.ApiKey) == "" && strings.TrimSpace(existing.ApiKey) == "" {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "API Key 不能为空"})
			return
		}
		provider.CheckinEnabled = false
	} else {
		if strings.TrimSpace(provider.AccessToken) == "" && strings.TrimSpace(existing.AccessToken) == "" {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "AccessToken 不能为空"})
			return
		}
	}
	if err := provider.Update(); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
}

func DeleteProvider(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的 ID"})
		return
	}
	provider := &model.Provider{Id: id}
	if err := provider.Delete(); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
}

// providerSyncJob tracks the async sync task of a single provider so the
// frontend can poll for the final result (including failures).
type providerSyncJob struct {
	ProviderId int    `json:"provider_id"`
	Status     string `json:"status"` // running | success | failed
	Message    string `json:"message"`
	StartedAt  int64  `json:"started_at"`
	FinishedAt int64  `json:"finished_at"`
}

var (
	providerSyncJobsMu sync.Mutex
	providerSyncJobs   = make(map[int]*providerSyncJob)
)

// startProviderSync marks a provider sync as running. It returns false when a
// sync for the same provider is already in flight.
func startProviderSync(providerId int) (*providerSyncJob, bool) {
	providerSyncJobsMu.Lock()
	defer providerSyncJobsMu.Unlock()
	if job, ok := providerSyncJobs[providerId]; ok && job.Status == "running" {
		return copyProviderSyncJob(job), false
	}
	job := &providerSyncJob{
		ProviderId: providerId,
		Status:     "running",
		Message:    "同步中",
		StartedAt:  time.Now().Unix(),
	}
	providerSyncJobs[providerId] = job
	return copyProviderSyncJob(job), true
}

func finishProviderSync(providerId int, err error) {
	providerSyncJobsMu.Lock()
	defer providerSyncJobsMu.Unlock()
	job, ok := providerSyncJobs[providerId]
	if !ok {
		job = &providerSyncJob{ProviderId: providerId}
		providerSyncJobs[providerId] = job
	}
	job.FinishedAt = time.Now().Unix()
	if err != nil {
		job.Status = "failed"
		job.Message = err.Error()
		return
	}
	job.Status = "success"
	job.Message = "同步成功"
}

func getProviderSyncJob(providerId int) *providerSyncJob {
	providerSyncJobsMu.Lock()
	defer providerSyncJobsMu.Unlock()
	job, ok := providerSyncJobs[providerId]
	if !ok {
		return nil
	}
	return copyProviderSyncJob(job)
}

func copyProviderSyncJob(job *providerSyncJob) *providerSyncJob {
	cloned := *job
	return &cloned
}

func SyncProviderHandler(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的 ID"})
		return
	}
	provider, err := model.GetProviderById(id)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "供应商不存在"})
		return
	}
	job, started := startProviderSync(provider.Id)
	if !started {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "该供应商正在同步中，请稍后查看结果",
			"data":    job,
		})
		return
	}
	go func() {
		syncErr := service.SyncProvider(provider)
		if syncErr != nil {
			common.SysLog("sync provider failed: " + syncErr.Error())
		}
		finishProviderSync(provider.Id, syncErr)
	}()
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "同步任务已启动", "data": job})
}

// GetProviderSyncStatus reports the result of the latest sync task so the
// frontend can surface failures instead of assuming success.
func GetProviderSyncStatus(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的 ID"})
		return
	}
	job := getProviderSyncJob(id)
	if job == nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"status": "idle"}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": job})
}

func CheckinProviderHandler(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的 ID"})
		return
	}
	provider, err := model.GetProviderById(id)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "供应商不存在"})
		return
	}
	if err := service.CheckinProvider(provider); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "签到失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "签到成功"})
}

func GetProviderTokens(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的 ID"})
		return
	}
	tokens, err := model.GetProviderTokensByProviderId(id)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	for _, t := range tokens {
		t.CleanForResponse()
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": tokens})
}

func GetProviderStatus(c *gin.Context) {
	baseURL := strings.TrimSpace(c.Query("base_url"))
	if baseURL == "" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "base_url 不能为空"})
		return
	}
	if !strings.HasPrefix(strings.ToLower(baseURL), "http://") && !strings.HasPrefix(strings.ToLower(baseURL), "https://") {
		baseURL = "https://" + baseURL
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "base_url 格式不正确"})
		return
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "仅支持 http/https 协议"})
		return
	}

	statusURL := strings.TrimRight(parsed.String(), "/") + "/api/status"
	client := http.Client{
		Timeout:   8 * time.Second,
		Transport: common.CloneTransportWithProxy(),
	}
	req, err := http.NewRequest("GET", statusURL, nil)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "创建请求失败"})
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "请求上游失败: " + err.Error()})
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		c.JSON(http.StatusOK, gin.H{"success": false, "message": fmt.Sprintf("上游状态码 %d: %s", resp.StatusCode, string(body))})
		return
	}

	var upstream struct {
		Success bool                   `json:"success"`
		Message string                 `json:"message"`
		Data    map[string]interface{} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&upstream); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "解析上游响应失败"})
		return
	}
	if !upstream.Success {
		msg := strings.TrimSpace(upstream.Message)
		if msg == "" {
			msg = "上游返回失败"
		}
		c.JSON(http.StatusOK, gin.H{"success": false, "message": msg})
		return
	}
	systemName, _ := upstream.Data["system_name"].(string)
	systemName = strings.TrimSpace(systemName)
	if systemName == "" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "未获取到 system_name"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"system_name": systemName}})
}

func GetProviderPricing(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的 ID"})
		return
	}
	provider, err := model.GetProviderById(id)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "供应商不存在"})
		return
	}
	pricing, err := model.GetModelPricingByProvider(id)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}

	groupRatio := map[string]float64{}
	if provider.PricingGroupRatio != "" {
		_ = json.Unmarshal([]byte(provider.PricingGroupRatio), &groupRatio)
	}

	supportedEndpoint := map[string]map[string]string{}
	if provider.PricingSupportedEndpoint != "" {
		_ = json.Unmarshal([]byte(provider.PricingSupportedEndpoint), &supportedEndpoint)
	}

	c.JSON(http.StatusOK, gin.H{
		"success":            true,
		"message":            "",
		"data":               pricing,
		"group_ratio":        groupRatio,
		"supported_endpoint": supportedEndpoint,
	})
}

func CreateProviderToken(c *gin.Context) {
	providerId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的供应商 ID"})
		return
	}
	provider, err := model.GetProviderById(providerId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "供应商不存在"})
		return
	}
	var req struct {
		Name           string `json:"name"`
		GroupName      string `json:"group_name"`
		UnlimitedQuota bool   `json:"unlimited_quota"`
		RemainQuota    int64  `json:"remain_quota"`
		ModelLimits    string `json:"model_limits"`
	}
	if err := json.NewDecoder(c.Request.Body).Decode(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	// Call upstream to create token (upstream generates SK key)
	client := service.NewUpstreamClient(provider.BaseURL, provider.AccessToken, provider.UserID)
	if err := client.CreateUpstreamToken(req.Name, req.GroupName, req.UnlimitedQuota, req.RemainQuota, req.ModelLimits); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "上游创建 Token 失败: " + err.Error()})
		return
	}
	// Sync tokens back to get the newly created token
	go func() {
		if err := service.SyncProvider(provider); err != nil {
			common.SysLog("sync after create token failed: " + err.Error())
		}
	}()
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Token 已在上游创建，正在同步回本地"})
}

func UpdateProviderToken(c *gin.Context) {
	tokenId, err := strconv.Atoi(c.Param("token_id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的 Token ID"})
		return
	}
	existingToken, err := model.GetProviderTokenById(tokenId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Token 不存在"})
		return
	}
	var payload map[string]json.RawMessage
	if err := json.NewDecoder(c.Request.Body).Decode(&payload); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	token := *existingToken
	decodeField := func(name string, target interface{}) error {
		raw, ok := payload[name]
		if !ok {
			return nil
		}
		return json.Unmarshal(raw, target)
	}
	if err := decodeField("provider_id", &token.ProviderId); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if err := decodeField("upstream_token_id", &token.UpstreamTokenId); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if err := decodeField("sk_key", &token.SkKey); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if err := decodeField("name", &token.Name); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if err := decodeField("group_name", &token.GroupName); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if err := decodeField("status", &token.Status); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if err := decodeField("priority", &token.Priority); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if err := decodeField("weight", &token.Weight); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if err := decodeField("remain_quota", &token.RemainQuota); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if err := decodeField("unlimited_quota", &token.UnlimitedQuota); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if err := decodeField("used_quota", &token.UsedQuota); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if err := decodeField("model_limits", &token.ModelLimits); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if err := decodeField("allow_codex", &token.AllowCodex); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if err := decodeField("allow_cc", &token.AllowCC); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if err := decodeField("block_clients", &token.BlockClients); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if err := decodeField("last_synced", &token.LastSynced); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	token.Id = tokenId
	if err := token.Update(); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	providerIds := []int{existingToken.ProviderId}
	if token.ProviderId > 0 && token.ProviderId != existingToken.ProviderId {
		providerIds = append(providerIds, token.ProviderId)
	}
	for _, providerId := range providerIds {
		if err := service.RebuildProviderRoutes(providerId); err != nil {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "Token 已更新，但重建路由失败: " + err.Error()})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
}

func DeleteProviderToken(c *gin.Context) {
	tokenId, err := strconv.Atoi(c.Param("token_id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的 Token ID"})
		return
	}
	token, err := model.GetProviderTokenById(tokenId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Token 不存在"})
		return
	}
	// If this token came from upstream, delete upstream first; otherwise it will be re-synced later.
	if token.UpstreamTokenId > 0 {
		provider, err := model.GetProviderById(token.ProviderId)
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "供应商不存在"})
			return
		}
		client := service.NewUpstreamClient(provider.BaseURL, provider.AccessToken, provider.UserID)
		if err := client.DeleteUpstreamToken(token.UpstreamTokenId); err != nil {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "上游删除 Token 失败: " + err.Error()})
			return
		}
	}
	if err := token.Delete(); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
}
