package handler

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"video-bleach/apps/backend/internal/model"
	"video-bleach/apps/backend/internal/service"
	"video-bleach/apps/backend/internal/volcengine"
)

type settingView struct {
	model.AppSetting
	HasArkAPIKey       bool   `json:"has_ark_api_key"`
	ArkAPIKeyMask      string `json:"ark_api_key_mask"`
	HasSpeechAccessKey bool   `json:"has_speech_access_key"`
	SpeechAccessMask   string `json:"speech_access_key_mask"`
	HasSpeechAPIKey    bool   `json:"has_speech_api_key"`
	SpeechAPIKeyMask   string `json:"speech_api_key_mask"`
	HasBackupParserKey bool   `json:"has_backup_parser_key"`
	BackupParserMask   string `json:"backup_parser_key_mask"`
}

func (s *Server) buildSettingView(m model.AppSetting) settingView {
	arkPlain, _ := s.Pipe.Secrets.Decrypt(m.ArkAPIKeyEnc)
	speechTok, _ := s.Pipe.Secrets.Decrypt(m.SpeechAccessKeyEnc)
	speechKey, _ := s.Pipe.Secrets.Decrypt(m.SpeechAPIKeyEnc)
	backupKey, _ := s.Pipe.Secrets.Decrypt(m.BackupParserKeyEnc)
	return settingView{
		AppSetting:         m,
		HasArkAPIKey:       arkPlain != "",
		ArkAPIKeyMask:      service.MaskSecret(arkPlain),
		HasSpeechAccessKey: speechTok != "",
		SpeechAccessMask:   service.MaskSecret(speechTok),
		HasSpeechAPIKey:    speechKey != "",
		SpeechAPIKeyMask:   service.MaskSecret(speechKey),
		HasBackupParserKey: backupKey != "",
		BackupParserMask:   service.MaskSecret(backupKey),
	}
}

func (s *Server) getSettings(c *gin.Context) {
	m, err := s.Pipe.GetSetting()
	if err != nil {
		fail(c, http.StatusInternalServerError, "读取配置失败: "+err.Error())
		return
	}
	ok(c, s.buildSettingView(m))
}

func (s *Server) updateSettings(c *gin.Context) {
	var req struct {
		ArkBaseURL             *string `json:"ark_base_url"`
		ArkAPIKey              *string `json:"ark_api_key"`
		LLMModel               *string `json:"llm_model"`
		VisionModel            *string `json:"vision_model"`
		SeedanceModel          *string `json:"seedance_model"`
		SpeechBaseURL          *string `json:"speech_base_url"`
		SpeechAppID            *string `json:"speech_app_id"`
		SpeechAccessKey        *string `json:"speech_access_key"`
		SpeechAPIKey           *string `json:"speech_api_key"`
		ASRResourceID          *string `json:"asr_resource_id"`
		CloneResourceID        *string `json:"clone_resource_id"`
		TTSCluster             *string `json:"tts_cluster"`
		PublicMediaBaseURL     *string `json:"public_media_base_url"`
		BackupParserURL        *string `json:"backup_parser_url"`
		BackupParserKey        *string `json:"backup_parser_key"`
		ToneAnalysisPrompt     *string `json:"tone_analysis_prompt"`
		VisualAnalysisPrompt   *string `json:"visual_analysis_prompt"`
		RewritePrompt          *string `json:"rewrite_prompt"`
		TitlePrompt            *string `json:"title_prompt"`
		SeedancePromptTemplate *string `json:"seedance_prompt_template"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "请求参数无效: "+err.Error())
		return
	}

	m, err := s.Pipe.GetSetting()
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	prevSeedanceModel := m.SeedanceModel

	assignStr := func(dst *string, src *string) {
		if src != nil {
			*dst = strings.TrimSpace(*src)
		}
	}
	assignStr(&m.ArkBaseURL, req.ArkBaseURL)
	assignStr(&m.LLMModel, req.LLMModel)
	assignStr(&m.VisionModel, req.VisionModel)
	assignStr(&m.SeedanceModel, req.SeedanceModel)
	assignStr(&m.SpeechBaseURL, req.SpeechBaseURL)
	assignStr(&m.SpeechAppID, req.SpeechAppID)
	assignStr(&m.ASRResourceID, req.ASRResourceID)
	assignStr(&m.CloneResourceID, req.CloneResourceID)
	assignStr(&m.TTSCluster, req.TTSCluster)
	assignStr(&m.PublicMediaBaseURL, req.PublicMediaBaseURL)
	assignStr(&m.BackupParserURL, req.BackupParserURL)
	assignStr(&m.ToneAnalysisPrompt, req.ToneAnalysisPrompt)
	assignStr(&m.VisualAnalysisPrompt, req.VisualAnalysisPrompt)
	assignStr(&m.RewritePrompt, req.RewritePrompt)
	assignStr(&m.TitlePrompt, req.TitlePrompt)
	assignStr(&m.SeedancePromptTemplate, req.SeedancePromptTemplate)

	// 密钥字段：仅当传入非空新值时覆盖，传空字符串不误删已有密钥（传 "__CLEAR__" 可显式清空）
	updateSecret := func(encDst *string, src *string) error {
		if src == nil {
			return nil
		}
		v := strings.TrimSpace(*src)
		if v == "" {
			return nil
		}
		if v == "__CLEAR__" {
			*encDst = ""
			return nil
		}
		enc, err := s.Pipe.Secrets.Encrypt(v)
		if err != nil {
			return err
		}
		*encDst = enc
		return nil
	}
	if err := updateSecret(&m.ArkAPIKeyEnc, req.ArkAPIKey); err != nil {
		fail(c, http.StatusInternalServerError, "加密 Ark API Key 失败")
		return
	}
	if err := updateSecret(&m.SpeechAccessKeyEnc, req.SpeechAccessKey); err != nil {
		fail(c, http.StatusInternalServerError, "加密语音 Access Token 失败")
		return
	}
	if err := updateSecret(&m.SpeechAPIKeyEnc, req.SpeechAPIKey); err != nil {
		fail(c, http.StatusInternalServerError, "加密语音 API Key 失败")
		return
	}
	if err := updateSecret(&m.BackupParserKeyEnc, req.BackupParserKey); err != nil {
		fail(c, http.StatusInternalServerError, "加密备用解析密钥失败")
		return
	}

	if err := s.Pipe.DB.Save(&m).Error; err != nil {
		fail(c, http.StatusInternalServerError, "保存配置失败: "+err.Error())
		return
	}
	// 当用户在系统配置修改默认 Seedance 模型时，同步更新仍停留在旧默认模型上的未完成任务，避免继续误用旧模型
	if m.SeedanceModel != "" && m.SeedanceModel != prevSeedanceModel {
		_ = s.Pipe.DB.Model(&model.Task{}).
			Where("status <> ? AND (seedance_model = ? OR seedance_model = ?)", "completed", prevSeedanceModel, "").
			Update("seedance_model", m.SeedanceModel).Error
	}
	ok(c, s.buildSettingView(m))
}

func (s *Server) testArk(c *gin.Context) {
	m, err := s.Pipe.GetSetting()
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	ark, err := s.Pipe.ArkClient(m)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	if err := ark.CheckConnection(ctx, m.LLMModel); err != nil {
		fail(c, http.StatusBadRequest, "火山方舟连通性测试失败: "+err.Error())
		return
	}
	ok(c, gin.H{"connected": true, "model": m.LLMModel})
}

func (s *Server) listArkModels(c *gin.Context) {
	var req struct {
		ArkBaseURL string `json:"ark_base_url"`
		ArkAPIKey  string `json:"ark_api_key"`
	}
	_ = c.ShouldBindJSON(&req)

	m, err := s.Pipe.GetSetting()
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}

	baseURL := strings.TrimSpace(req.ArkBaseURL)
	if baseURL == "" {
		baseURL = m.ArkBaseURL
	}
	apiKey := strings.TrimSpace(req.ArkAPIKey)
	if apiKey == "" {
		apiKey, err = s.Pipe.Secrets.Decrypt(m.ArkAPIKeyEnc)
		if err != nil {
			fail(c, http.StatusInternalServerError, "解密火山方舟 API Key 失败")
			return
		}
	}
	if apiKey == "" {
		fail(c, http.StatusBadRequest, "请先输入或保存火山方舟 API Key")
		return
	}

	client := volcengine.NewArkClient(baseURL, apiKey)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	items, err := client.ListModels(ctx)
	if err != nil {
		fail(c, http.StatusBadRequest, "拉取方舟模型列表失败: "+err.Error())
		return
	}

	llmModels := make([]string, 0, len(items))
	seedanceModels := make([]string, 0, len(items))
	allModels := make([]string, 0, len(items))
	for _, it := range items {
		id := strings.TrimSpace(it.ID)
		if id == "" {
			continue
		}
		allModels = append(allModels, id)
		lower := strings.ToLower(id)
		if strings.Contains(lower, "seedance") || strings.Contains(lower, "video") || strings.Contains(lower, "t2v") || strings.Contains(lower, "i2v") {
			seedanceModels = append(seedanceModels, id)
		} else {
			llmModels = append(llmModels, id)
		}
	}
	ok(c, gin.H{
		"all_models":      allModels,
		"llm_models":      llmModels,
		"seedance_models": seedanceModels,
	})
}

func (s *Server) diagnostics(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	ffmpegVer, ffmpegErr := s.Pipe.Media.CheckAvailable(ctx)
	chromePath := s.Pipe.Douyin.DetectChromePath()
	m, _ := s.Pipe.GetSetting()
	v := s.buildSettingView(m)
	ok(c, gin.H{
		"ffmpeg_ok":          ffmpegErr == nil,
		"ffmpeg_version":     ffmpegVer,
		"chrome_ok":          chromePath != "",
		"chrome_path":        chromePath,
		"data_dir":           s.Pipe.Cfg.DataDir,
		"has_ark_api_key":    v.HasArkAPIKey,
		"has_speech_creds":   v.HasSpeechAPIKey || (m.SpeechAppID != "" && v.HasSpeechAccessKey),
		"public_media_ready": strings.TrimSpace(m.PublicMediaBaseURL) != "",
	})
}
