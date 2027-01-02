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
	HasVolcAccessKey   bool   `json:"has_volc_access_key"`
	VolcAccessKeyMask  string `json:"volc_access_key_mask"`
	HasVolcSecretKey   bool   `json:"has_volc_secret_key"`
	VolcSecretKeyMask  string `json:"volc_secret_key_mask"`
	HasSpeechAccessKey bool   `json:"has_speech_access_key"`
	SpeechAccessMask   string `json:"speech_access_key_mask"`
	HasSpeechAPIKey    bool   `json:"has_speech_api_key"`
	SpeechAPIKeyMask   string `json:"speech_api_key_mask"`
	HasBackupParserKey bool   `json:"has_backup_parser_key"`
	BackupParserMask   string `json:"backup_parser_key_mask"`
}

func (s *Server) buildSettingView(m model.AppSetting) settingView {
	arkPlain, _ := s.Pipe.Secrets.Decrypt(m.ArkAPIKeyEnc)
	volcAK, _ := s.Pipe.Secrets.Decrypt(m.VolcAccessKeyEnc)
	volcSK, _ := s.Pipe.Secrets.Decrypt(m.VolcSecretKeyEnc)
	speechTok, _ := s.Pipe.Secrets.Decrypt(m.SpeechAccessKeyEnc)
	speechKey, _ := s.Pipe.Secrets.Decrypt(m.SpeechAPIKeyEnc)
	backupKey, _ := s.Pipe.Secrets.Decrypt(m.BackupParserKeyEnc)
	return settingView{
		AppSetting:         m,
		HasArkAPIKey:       arkPlain != "",
		ArkAPIKeyMask:      service.MaskSecret(arkPlain),
		HasVolcAccessKey:   volcAK != "",
		VolcAccessKeyMask:  service.MaskSecret(volcAK),
		HasVolcSecretKey:   volcSK != "",
		VolcSecretKeyMask:  service.MaskSecret(volcSK),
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
		VolcAccessKey          *string `json:"volc_access_key"`
		VolcSecretKey          *string `json:"volc_secret_key"`
		ArkProjectName         *string `json:"ark_project_name"`
		TOSBucket              *string `json:"tos_bucket"`
		TOSRegion              *string `json:"tos_region"`
		TOSEndpoint            *string `json:"tos_endpoint"`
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
		ToneAnalysisPrompt         *string `json:"tone_analysis_prompt"`
		VisualAnalysisPrompt       *string `json:"visual_analysis_prompt"`
		RewritePrompt              *string `json:"rewrite_prompt"`
		TitlePrompt                *string `json:"title_prompt"`
		SeedancePromptTemplate     *string `json:"seedance_prompt_template"`
		SwapSeedancePromptTemplate *string `json:"swap_seedance_prompt_template"`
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
	assignStr(&m.ArkProjectName, req.ArkProjectName)
	assignStr(&m.TOSBucket, req.TOSBucket)
	assignStr(&m.TOSRegion, req.TOSRegion)
	assignStr(&m.TOSEndpoint, req.TOSEndpoint)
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
	assignStr(&m.SwapSeedancePromptTemplate, req.SwapSeedancePromptTemplate)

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
	if req.VolcAccessKey != nil && strings.TrimSpace(*req.VolcAccessKey) != "__CLEAR__" {
		cleaned := volcengine.SanitizeVolcCredential(*req.VolcAccessKey)
		req.VolcAccessKey = &cleaned
	}
	if req.VolcSecretKey != nil && strings.TrimSpace(*req.VolcSecretKey) != "__CLEAR__" {
		cleaned := volcengine.SanitizeVolcCredential(*req.VolcSecretKey)
		req.VolcSecretKey = &cleaned
	}
	if err := updateSecret(&m.VolcAccessKeyEnc, req.VolcAccessKey); err != nil {
		fail(c, http.StatusInternalServerError, "加密火山引擎 Access Key 失败")
		return
	}
	if err := updateSecret(&m.VolcSecretKeyEnc, req.VolcSecretKey); err != nil {
		fail(c, http.StatusInternalServerError, "加密火山引擎 Secret Key 失败")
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

func (s *Server) resetDefaultPrompts(c *gin.Context) {
	m, err := s.Pipe.GetSetting()
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	m.ToneAnalysisPrompt = model.DefaultToneAnalysisPrompt
	m.VisualAnalysisPrompt = model.DefaultVisualAnalysisPrompt
	m.RewritePrompt = model.DefaultRewritePrompt
	m.TitlePrompt = model.DefaultTitlePrompt
	m.SeedancePromptTemplate = model.DefaultSeedancePrompt
	m.SwapSeedancePromptTemplate = model.DefaultSwapSeedancePrompt
	if err := s.Pipe.DB.Save(&m).Error; err != nil {
		fail(c, http.StatusInternalServerError, "恢复默认提示词失败: "+err.Error())
		return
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

func (s *Server) testTOS(c *gin.Context) {
	var req struct {
		VolcAccessKey string `json:"volc_access_key"`
		VolcSecretKey string `json:"volc_secret_key"`
		TOSBucket     string `json:"tos_bucket"`
		TOSRegion     string `json:"tos_region"`
		TOSEndpoint   string `json:"tos_endpoint"`
	}
	_ = c.ShouldBindJSON(&req)

	m, err := s.Pipe.GetSetting()
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	ak := strings.TrimSpace(req.VolcAccessKey)
	if ak == "" {
		ak, _ = s.Pipe.Secrets.Decrypt(m.VolcAccessKeyEnc)
	}
	sk := strings.TrimSpace(req.VolcSecretKey)
	if sk == "" {
		sk, _ = s.Pipe.Secrets.Decrypt(m.VolcSecretKeyEnc)
	}
	bucket := strings.TrimSpace(req.TOSBucket)
	if bucket == "" {
		bucket = m.TOSBucket
	}
	region := strings.TrimSpace(req.TOSRegion)
	if region == "" {
		region = m.TOSRegion
	}
	endpoint := strings.TrimSpace(req.TOSEndpoint)
	if endpoint == "" {
		endpoint = m.TOSEndpoint
	}

	client := volcengine.NewTOSClient(ak, sk, bucket, region, endpoint)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	if err := client.CheckBucket(ctx); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, gin.H{
		"connected":         true,
		"bucket":            client.Bucket,
		"region":            client.Region,
		"endpoint":          client.Endpoint,
		"internal_endpoint": client.InternalEndpoint,
	})
}

func (s *Server) testArkAsset(c *gin.Context) {
	var req struct {
		VolcAccessKey  string `json:"volc_access_key"`
		VolcSecretKey  string `json:"volc_secret_key"`
		ArkProjectName string `json:"ark_project_name"`
	}
	_ = c.ShouldBindJSON(&req)

	m, err := s.Pipe.GetSetting()
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	ak := strings.TrimSpace(req.VolcAccessKey)
	if ak == "" {
		ak, _ = s.Pipe.Secrets.Decrypt(m.VolcAccessKeyEnc)
	}
	sk := strings.TrimSpace(req.VolcSecretKey)
	if sk == "" {
		sk, _ = s.Pipe.Secrets.Decrypt(m.VolcSecretKeyEnc)
	}
	project := strings.TrimSpace(req.ArkProjectName)
	if project == "" {
		project = m.ArkProjectName
	}

	client := volcengine.NewArkAssetClient(ak, sk, project)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	groups, err := client.ListAssetGroups(ctx)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, gin.H{
		"connected":   true,
		"project":     client.ProjectName,
		"group_count": len(groups),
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
		"has_volc_ak_sk":     v.HasVolcAccessKey && v.HasVolcSecretKey,
		"tos_ready":          v.HasVolcAccessKey && v.HasVolcSecretKey && strings.TrimSpace(m.TOSBucket) != "",
		"has_speech_creds":   v.HasSpeechAPIKey || (m.SpeechAppID != "" && v.HasSpeechAccessKey),
		"public_media_ready": strings.TrimSpace(m.PublicMediaBaseURL) != "",
	})
}
