package controller

import (
	"NewAPI-Gateway/common"
	"NewAPI-Gateway/model"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupBackupTestDB(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql db: %v", err)
	}
	// :memory: 是每个连接独立的，事务与后续查询必须复用同一连接。
	sqlDB.SetMaxOpenConns(1)
	model.DB = db
	if err := model.DB.AutoMigrate(
		&model.User{}, &model.Option{}, &model.Provider{}, &model.ProviderToken{},
		&model.AggregatedToken{}, &model.ModelRoute{}, &model.SystemPrompt{}, &model.ModelPricing{},
	); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
}

func seedBackupFixture(t *testing.T) {
	t.Helper()
	promptID := 7
	fixtures := []interface{}{
		&model.User{Id: 1, Username: "root", Password: "bcrypt-hash", Role: common.RoleRootUser, Status: 1, Token: "user-token-plain"},
		&model.User{Id: 2, Username: "alice", Password: "bcrypt-hash-2", Role: 1, Status: 1},
		&model.Option{Key: "SMTPToken", Value: "smtp-secret-plain"},
		&model.Option{Key: "GitHubClientSecret", Value: "oauth-secret-plain"},
		&model.Option{Key: "SystemName", Value: "backup-test"},
		&model.Provider{Id: 11, Name: "upstream", BaseURL: "https://example.test", AccessToken: "at-plain", ApiKey: "ak-plain", ModelAliasMapping: `{"gpt-4o":"gpt-4o-2024"}`},
		&model.ProviderToken{Id: 21, ProviderId: 11, SkKey: "sk-plain", RefreshToken: "refresh-plain", GroupName: "default", Status: 1},
		&model.AggregatedToken{Id: 31, UserId: 2, Key: "ag-plain-key", Name: "client", Status: 1},
		&model.SystemPrompt{Id: 7, Name: "default", ModelName: "gpt-4o", Content: "you are helpful"},
		&model.ModelPricing{Id: 41, ModelName: "gpt-4o", ProviderId: 11, EnableGroups: "default"},
		&model.ModelRoute{Id: 51, ModelName: "gpt-4o", ProviderId: 11, ProviderTokenId: 21, SystemPromptId: &promptID, Enabled: true},
	}
	for _, fixture := range fixtures {
		if err := model.DB.Create(fixture).Error; err != nil {
			t.Fatalf("seed fixture %T: %v", fixture, err)
		}
	}
}

func backupTestRouter() *gin.Engine {
	router := gin.New()
	router.GET("/api/backup/export", ExportBackup)
	router.POST("/api/backup/import", ImportBackup)
	return router
}

func callExportBackup(t *testing.T) BackupEnvelope {
	t.Helper()
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/backup/export", nil)
	backupTestRouter().ServeHTTP(recorder, req)

	var resp struct {
		Success bool           `json:"success"`
		Message string         `json:"message"`
		Data    BackupEnvelope `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode export response: %v", err)
	}
	if !resp.Success {
		t.Fatalf("export failed: %s", resp.Message)
	}
	return resp.Data
}

func callImportBackup(t *testing.T, body interface{}) (bool, string) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal import body: %v", err)
	}
	return callImportBackupRaw(t, string(raw))
}

func callImportBackupRaw(t *testing.T, body string) (bool, string) {
	t.Helper()
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/backup/import", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	backupTestRouter().ServeHTTP(recorder, req)

	var resp struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode import response: %v", err)
	}
	return resp.Success, resp.Message
}

func TestExportBackupIncludesAllSectionsAndPlainCredentials(t *testing.T) {
	setupBackupTestDB(t)
	seedBackupFixture(t)

	payload := callExportBackup(t)
	if payload.FormatVersion != BackupFormatVersion {
		t.Fatalf("unexpected format version %d", payload.FormatVersion)
	}
	if payload.ExportedAt == 0 {
		t.Fatal("exported_at is empty")
	}
	expected := map[string]int{
		"users": 2, "options": 3, "providers": 1, "provider_tokens": 1,
		"aggregated_tokens": 1, "model_routes": 1, "system_prompts": 1, "model_pricings": 1,
	}
	for key, want := range expected {
		if got := payload.Counts[key]; got != want {
			t.Errorf("counts[%s] = %d, want %d", key, got, want)
		}
	}

	// 敏感凭据必须明文导出，且不能走 GetOptions 的 Token/Secret 过滤。
	if payload.Sections.Providers[0].AccessToken != "at-plain" || payload.Sections.Providers[0].ApiKey != "ak-plain" {
		t.Errorf("provider credentials were not exported in plain text: %+v", payload.Sections.Providers[0])
	}
	if payload.Sections.ProviderTokens[0].SkKey != "sk-plain" || payload.Sections.ProviderTokens[0].RefreshToken != "refresh-plain" {
		t.Errorf("upstream token credentials were not exported in plain text: %+v", payload.Sections.ProviderTokens[0])
	}
	if payload.Sections.AggregatedTokens[0].Key != "ag-plain-key" {
		t.Errorf("aggregated token key was not exported: %+v", payload.Sections.AggregatedTokens[0])
	}
	secretFound := false
	for _, option := range payload.Sections.Options {
		if option.Key == "SMTPToken" && option.Value == "smtp-secret-plain" {
			secretFound = true
		}
	}
	if !secretFound {
		t.Error("options containing Token/Secret were filtered out of the backup")
	}
	if payload.Sections.ModelRoutes[0].SystemPromptId == nil || *payload.Sections.ModelRoutes[0].SystemPromptId != 7 {
		t.Error("system prompt binding was lost in the exported route")
	}
}

func TestImportBackupRestoresAllSectionsAndKeepsIDs(t *testing.T) {
	setupBackupTestDB(t)
	seedBackupFixture(t)
	payload := callExportBackup(t)

	// 破坏现有数据：清空并塞入干扰记录。
	for _, target := range []interface{}{
		&model.ModelRoute{}, &model.ModelPricing{}, &model.ProviderToken{},
		&model.AggregatedToken{}, &model.SystemPrompt{}, &model.Provider{},
		&model.Option{}, &model.User{},
	} {
		if err := model.DB.Where("1 = 1").Delete(target).Error; err != nil {
			t.Fatalf("clear table: %v", err)
		}
	}
	if err := model.DB.Create(&model.User{Id: 999, Username: "intruder", Password: "x", Role: common.RoleRootUser}).Error; err != nil {
		t.Fatalf("insert intruder: %v", err)
	}
	if err := model.DB.Create(&model.Option{Key: "SMTPToken", Value: "changed"}).Error; err != nil {
		t.Fatalf("insert changed option: %v", err)
	}

	success, message := callImportBackup(t, payload)
	if !success {
		t.Fatalf("import failed: %s", message)
	}

	var users []model.User
	if err := model.DB.Find(&users).Error; err != nil {
		t.Fatalf("load users: %v", err)
	}
	if len(users) != 2 || users[0].Id != 1 || users[0].Token != "user-token-plain" {
		t.Fatalf("users were not restored with original IDs: %+v", users)
	}
	for _, u := range users {
		if u.Id == 999 {
			t.Fatal("intruder record survived a full restore")
		}
	}

	var provider model.Provider
	if err := model.DB.First(&provider, 11).Error; err != nil {
		t.Fatalf("provider id 11 was not preserved: %v", err)
	}
	if provider.AccessToken != "at-plain" || provider.ModelAliasMapping != `{"gpt-4o":"gpt-4o-2024"}` {
		t.Errorf("provider fields were not restored: %+v", provider)
	}
	var route model.ModelRoute
	if err := model.DB.First(&route, 51).Error; err != nil {
		t.Fatalf("route id 51 was not preserved: %v", err)
	}
	if route.ProviderId != 11 || route.ProviderTokenId != 21 || route.SystemPromptId == nil || *route.SystemPromptId != 7 {
		t.Errorf("route references were not preserved: %+v", route)
	}
	var aggToken model.AggregatedToken
	if err := model.DB.First(&aggToken, 31).Error; err != nil {
		t.Fatalf("aggregated token id 31 was not preserved: %v", err)
	}
	if aggToken.Key != "ag-plain-key" || aggToken.UserId != 2 {
		t.Errorf("aggregated token was not restored: %+v", aggToken)
	}

	// options 的内存缓存必须跟着刷新。
	common.OptionMapRWMutex.RLock()
	smtpToken := common.OptionMap["SMTPToken"]
	common.OptionMapRWMutex.RUnlock()
	if smtpToken != "smtp-secret-plain" {
		t.Errorf("OptionMap was not refreshed after restore, SMTPToken = %q", smtpToken)
	}
}

func TestImportBackupRejectsInvalidPayloadWithoutTouchingDB(t *testing.T) {
	setupBackupTestDB(t)
	seedBackupFixture(t)

	invalidBodies := []string{
		`[{"id":1,"name":"providers.json 不是全量备份"}]`,
		`{"format_version":999,"sections":{"users":[{"id":1,"role":100}]}}`,
		`{"format_version":1,"sections":{"users":[]}}`,
		`{"format_version":1,"sections":{"users":[{"id":1,"role":1}]}}`,
	}
	for _, body := range invalidBodies {
		success, _ := callImportBackupRaw(t, body)
		if success {
			t.Errorf("invalid payload was accepted: %s", body)
		}
	}

	var users []model.User
	if err := model.DB.Find(&users).Error; err != nil {
		t.Fatalf("load users: %v", err)
	}
	if len(users) != 2 || users[0].Username != "root" {
		t.Fatalf("rejected imports modified the database: %+v", users)
	}
}

func TestImportBackupRollsBackOnInsertFailure(t *testing.T) {
	setupBackupTestDB(t)
	seedBackupFixture(t)
	payload := callExportBackup(t)

	// 制造唯一索引冲突：追加一条与已有聚合令牌 key 相同、id 不同的记录。
	duplicate := *payload.Sections.AggregatedTokens[0]
	duplicate.Id = 32
	payload.Sections.AggregatedTokens = append(payload.Sections.AggregatedTokens, &duplicate)

	success, message := callImportBackup(t, payload)
	if success {
		t.Fatal("import with duplicate aggregated token key unexpectedly succeeded")
	}
	if message == "" {
		t.Error("failure message is empty")
	}

	// 事务必须整体回滚：原数据一条不少。
	var users []model.User
	if err := model.DB.Find(&users).Error; err != nil {
		t.Fatalf("load users: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("transaction did not roll back, users = %+v", users)
	}
	var aggTokens []model.AggregatedToken
	if err := model.DB.Find(&aggTokens).Error; err != nil {
		t.Fatalf("load aggregated tokens: %v", err)
	}
	if len(aggTokens) != 1 || aggTokens[0].Key != "ag-plain-key" {
		t.Fatalf("transaction did not roll back, tokens = %+v", aggTokens)
	}
}
