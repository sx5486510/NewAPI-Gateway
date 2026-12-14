package model

import "gorm.io/gorm"

// ProviderModelStatus stores the operator's enabled state for a model exposed
// by a provider. Pricing/model discovery is intentionally separate from this
// table so a temporary upstream failure does not reset the operator's choice.
type ProviderModelStatus struct {
	Id         int    `json:"id"`
	ProviderId int    `json:"provider_id" gorm:"not null;index:idx_provider_model_status_provider_model,unique"`
	ModelName  string `json:"model_name" gorm:"type:varchar(255);not null;index:idx_provider_model_status_provider_model,unique"`
	Enabled    bool   `json:"enabled" gorm:"not null;default:false"`
}

func ensureProviderModelStatusTable(db *gorm.DB) error {
	return db.AutoMigrate(&ProviderModelStatus{})
}

func getProviderModelStatusWithDB(db *gorm.DB, providerID int, modelName string) (*ProviderModelStatus, error) {
	var status ProviderModelStatus
	result := db.Where("provider_id = ? AND model_name = ?", providerID, modelName).First(&status)
	if result.Error == nil {
		return &status, nil
	}
	if result.Error != gorm.ErrRecordNotFound {
		return nil, result.Error
	}
	return nil, nil
}

func upsertProviderModelStatusWithDB(db *gorm.DB, providerID int, modelName string, enabled bool) error {
	var status ProviderModelStatus
	result := db.Where("provider_id = ? AND model_name = ?", providerID, modelName).First(&status)
	if result.Error == nil {
		return db.Model(&status).Update("enabled", enabled).Error
	}
	if result.Error != gorm.ErrRecordNotFound {
		return result.Error
	}
	return db.Create(&ProviderModelStatus{ProviderId: providerID, ModelName: modelName, Enabled: enabled}).Error
}

// GetProviderModelStatus returns nil when this model has not been seen before.
func GetProviderModelStatus(providerID int, modelName string) (*ProviderModelStatus, error) {
	if err := ensureProviderModelStatusTable(DB); err != nil {
		return nil, err
	}
	return getProviderModelStatusWithDB(DB, providerID, modelName)
}
