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
			Where("id = ? AND (visual_analysis_prompt IS NULL OR visual_analysis_prompt = '')", 1).
			Update("visual_analysis_prompt", model.DefaultVisualAnalysisPrompt).Error
		return nil
	}
	setting := model.AppSetting{
		ID:                     1,
		ArkBaseURL:             model.DefaultArkBaseURL,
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
		TitlePrompt:            model.DefaultTitlePrompt,
		SeedancePromptTemplate: model.DefaultSeedancePrompt,
	}
	return db.Create(&setting).Error
}
