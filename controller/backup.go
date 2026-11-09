package controller

import (
	"NewAPI-Gateway/common"
	"NewAPI-Gateway/model"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// BackupFormatVersion 是备份文件格式版本。导入时会严格校验，不兼容的文件直接拒绝。
const BackupFormatVersion = 1

// backupMaxBodyBytes 限制导入请求体大小，避免超大文件打爆内存。
const backupMaxBodyBytes = 64 << 20 // 64 MiB

// backupMu 串行化导出与导入，避免恢复过程中读到半套配置。
var backupMu sync.Mutex

// BackupSections 是全量备份覆盖的 8 张配置表。
// 不包含 usage_logs / llm_traces（运行数据），也不包含任何磁盘文件
// （cpa/config.yaml、CPA 认证文件、TLS 私钥、SESSION_SECRET、upload/ 等）。
// 敏感凭据按要求以明文导出：users.password 为 bcrypt hash、users.token、
// providers.access_token/api_key、provider_tokens.sk_key/refresh_token、
// aggregated_tokens.key，以及 options 中含 Token/Secret 的配置项。
type BackupSections struct {
	Users            []*model.User            `json:"users"`
	Options          []*model.Option          `json:"options"`
	Providers        []*model.Provider        `json:"providers"`
	ProviderTokens   []*model.ProviderToken   `json:"provider_tokens"`
	AggregatedTokens []*model.AggregatedToken `json:"aggregated_tokens"`
	ModelRoutes      []*model.ModelRoute      `json:"model_routes"`
	SystemPrompts    []*model.SystemPrompt    `json:"system_prompts"`
	ModelPricings    []*model.ModelPricing    `json:"model_pricings"`
}

// BackupEnvelope 是导出文件的顶层结构。带版本号，避免把 providers.json
// 之类的裸数组误当全量备份导入。
type BackupEnvelope struct {
	FormatVersion int            `json:"format_version"`
	AppVersion    string         `json:"app_version"`
	ExportedAt    int64          `json:"exported_at"`
	Sections      BackupSections `json:"sections"`
	Counts        map[string]int `json:"counts"`
}

// sectionCounts 以实际数据长度为准，不信任文件里的 counts 字段。
func (b *BackupEnvelope) sectionCounts() map[string]int {
	s := &b.Sections
	return map[string]int{
		"users":             len(s.Users),
		"options":           len(s.Options),
		"providers":         len(s.Providers),
		"provider_tokens":   len(s.ProviderTokens),
		"aggregated_tokens": len(s.AggregatedTokens),
		"model_routes":      len(s.ModelRoutes),
		"system_prompts":    len(s.SystemPrompts),
		"model_pricings":    len(s.ModelPricings),
	}
}

// ExportBackup 导出全量配置。走只读事务取一致性快照，不分页、不过滤敏感字段。
// GET /api/backup/export
func ExportBackup(c *gin.Context) {
	backupMu.Lock()
	defer backupMu.Unlock()

	var payload BackupEnvelope
	err := model.DB.Transaction(func(tx *gorm.DB) error {
		s := &payload.Sections
		reads := []struct {
			name  string
			value interface{}
		}{
			{"users", &s.Users},
			{"options", &s.Options},
			{"providers", &s.Providers},
			{"provider_tokens", &s.ProviderTokens},
			{"aggregated_tokens", &s.AggregatedTokens},
			{"model_routes", &s.ModelRoutes},
			{"system_prompts", &s.SystemPrompts},
			{"model_pricings", &s.ModelPricings},
		}
		for _, read := range reads {
			if err := tx.Find(read.value).Error; err != nil {
				return fmt.Errorf("读取 %s 失败: %w", read.name, err)
			}
		}
		return nil
	})
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}

	payload.FormatVersion = BackupFormatVersion
	payload.AppVersion = common.Version
	payload.ExportedAt = time.Now().Unix()
	payload.Counts = payload.sectionCounts()
	common.SysLog(fmt.Sprintf("full config backup exported: %v", payload.Counts))
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": payload})
}

// ImportBackup 全量恢复配置：在一个事务里清空 8 张配置表，再按备份原样写回。
// 原 ID 全部保留（model_routes 通过 provider_id / provider_token_id /
// system_prompt_id 引用其它表，且这些引用没有数据库外键，重分配 ID 会静默丢绑定）。
// 任一步失败整体回滚。POST /api/backup/import
func ImportBackup(c *gin.Context) {
	backupMu.Lock()
	defer backupMu.Unlock()

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, backupMaxBodyBytes)
	var payload BackupEnvelope
	if err := json.NewDecoder(c.Request.Body).Decode(&payload); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "无效的备份文件，请使用「导出全量备份」生成的 JSON：" + err.Error(),
		})
		return
	}
	if payload.FormatVersion != BackupFormatVersion {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": fmt.Sprintf("备份格式版本不兼容（文件 %d，当前支持 %d）", payload.FormatVersion, BackupFormatVersion),
		})
		return
	}
	// 防止把系统锁死：users 表会被整体替换，备份里必须至少有一个 root 用户。
	if len(payload.Sections.Users) == 0 {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "备份中没有用户数据，恢复后将无法登录，已拒绝导入"})
		return
	}
	hasRoot := false
	for _, u := range payload.Sections.Users {
		if u != nil && u.Role == common.RoleRootUser {
			hasRoot = true
			break
		}
	}
	if !hasRoot {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "备份中没有 root 用户，恢复后将无法登录，已拒绝导入"})
		return
	}

	counts := payload.sectionCounts()
	s := &payload.Sections
	err := model.DB.Transaction(func(tx *gorm.DB) error {
		// 先清空（无外键约束，但按依赖倒序更直观）。
		clearTargets := []struct {
			name  string
			value interface{}
		}{
			{"model_routes", &model.ModelRoute{}},
			{"model_pricings", &model.ModelPricing{}},
			{"provider_tokens", &model.ProviderToken{}},
			{"aggregated_tokens", &model.AggregatedToken{}},
			{"system_prompts", &model.SystemPrompt{}},
			{"providers", &model.Provider{}},
			{"options", &model.Option{}},
			{"users", &model.User{}},
		}
		for _, target := range clearTargets {
			if err := tx.Where("1 = 1").Delete(target.value).Error; err != nil {
				return fmt.Errorf("清空 %s 失败: %w", target.name, err)
			}
		}

		// 再按依赖顺序写回，保留原始 ID 与所有明文凭据。
		writes := []struct {
			name  string
			value interface{}
			count int
		}{
			{"users", s.Users, len(s.Users)},
			{"options", s.Options, len(s.Options)},
			{"providers", s.Providers, len(s.Providers)},
			{"provider_tokens", s.ProviderTokens, len(s.ProviderTokens)},
			{"aggregated_tokens", s.AggregatedTokens, len(s.AggregatedTokens)},
			{"system_prompts", s.SystemPrompts, len(s.SystemPrompts)},
			{"model_pricings", s.ModelPricings, len(s.ModelPricings)},
			{"model_routes", s.ModelRoutes, len(s.ModelRoutes)},
		}
		for _, write := range writes {
			if write.count == 0 {
				continue
			}
			if err := tx.CreateInBatches(write.value, 200).Error; err != nil {
				return fmt.Errorf("恢复 %s 失败: %w", write.name, err)
			}
		}
		return nil
	})
	if err != nil {
		common.SysLog("full config backup import failed: " + err.Error())
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error() + "（已回滚，原配置未改动）"})
		return
	}

	// options 是 DB + common.OptionMap 双态，直接写表不会刷新内存缓存。
	model.InitOptionMap()
	common.SysLog(fmt.Sprintf("full config backup restored: %v", counts))
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": formatBackupSummary(counts),
		"data":    counts,
	})
}

func formatBackupSummary(counts map[string]int) string {
	keys := []string{
		"users", "options", "providers", "provider_tokens",
		"aggregated_tokens", "model_routes", "system_prompts", "model_pricings",
	}
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s %d 条", key, counts[key]))
	}
	return "恢复完成：" + strings.Join(parts, "、") + "。建议刷新页面，必要时重新登录。"
}
