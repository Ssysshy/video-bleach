package repository

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"video-bleach/apps/backend/internal/model"
)

func Open(sqlitePath string) (*gorm.DB, error) {
	if err := os.MkdirAll(filepath.Dir(sqlitePath), 0o755); err != nil {
		return nil, fmt.Errorf("创建数据库目录失败: %w", err)
	}
	db, err := gorm.Open(sqlite.Open(sqlitePath+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		return nil, fmt.Errorf("打开 SQLite 数据库失败: %w", err)
	}
	if err := db.AutoMigrate(
		&model.AppSetting{},
		&model.Avatar{},
		&model.VoiceProfile{},
		&model.Task{},
		&model.PromptRun{},
	); err != nil {
		return nil, fmt.Errorf("数据库表迁移失败: %w", err)
	}
	if err := ensureDefaultSetting(db); err != nil {
		return nil, err
	}
	return db, nil
}

func ensureDefaultSetting(db *gorm.DB) error {
	var count int64
	if err := db.Model(&model.AppSetting{}).Where("id = ?", 1).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		_ = db.Model(&model.AppSetting{}).
			Where("id = ? AND (visual_analysis_prompt IS NULL OR visual_analysis_prompt = '' OR visual_analysis_prompt = ?)", 1, model.LegacyDefaultVisualAnalysisPrompt).
			Update("visual_analysis_prompt", model.DefaultVisualAnalysisPrompt).Error
		_ = db.Model(&model.AppSetting{}).
			Where("id = ? AND (seedance_prompt_template IS NULL OR seedance_prompt_template = '' OR seedance_prompt_template = ?)", 1, model.LegacyDefaultSeedancePrompt).
			Update("seedance_prompt_template", model.DefaultSeedancePrompt).Error
		_ = db.Model(&model.AppSetting{}).
			Where("id = ? AND (swap_seedance_prompt_template IS NULL OR swap_seedance_prompt_template = '')", 1).
			Update("swap_seedance_prompt_template", model.DefaultSwapSeedancePrompt).Error
		_ = db.Model(&model.Task{}).
			Where("mode IS NULL OR mode = ''").
			Update("mode", model.TaskModeBleach).Error
		_ = db.Model(&model.AppSetting{}).
			Where("id = ? AND (ark_project_name IS NULL OR ark_project_name = '')", 1).
			Update("ark_project_name", model.DefaultArkProjectName).Error
		_ = db.Model(&model.AppSetting{}).
			Where("id = ? AND (tos_region IS NULL OR tos_region = '')", 1).
			Update("tos_region", model.DefaultTOSRegion).Error
		_ = db.Model(&model.Avatar{}).
			Where("asset_status IS NULL OR asset_status = ''").
			Update("asset_status", "local_only").Error
		return nil
	}
	setting := model.AppSetting{
		ID:                     1,
		ArkBaseURL:             model.DefaultArkBaseURL,
		ArkProjectName:         model.DefaultArkProjectName,
		TOSRegion:              model.DefaultTOSRegion,
		LLMModel:               model.DefaultLLMModel,
		VisionModel:            model.DefaultVisionModel,
		SeedanceModel:          model.DefaultSeedanceModel,
		SpeechBaseURL:          model.DefaultSpeechBaseURL,
		ASRResourceID:          model.DefaultASRResourceID,
		CloneResourceID:        model.DefaultCloneResID,
		TTSCluster:             model.DefaultTTSCluster,
		ToneAnalysisPrompt:     model.DefaultToneAnalysisPrompt,
		VisualAnalysisPrompt:   model.DefaultVisualAnalysisPrompt,
		RewritePrompt:          model.DefaultRewritePrompt,
		TitlePrompt:                model.DefaultTitlePrompt,
		SeedancePromptTemplate:     model.DefaultSeedancePrompt,
		SwapSeedancePromptTemplate: model.DefaultSwapSeedancePrompt,
	}
	return db.Create(&setting).Error
}
