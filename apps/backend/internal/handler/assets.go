package handler

import (
	"context"
	"fmt"
	"html"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"video-bleach/apps/backend/internal/model"
	"video-bleach/apps/backend/internal/service"
)

func (s *Server) listAvatars(c *gin.Context) {
	var items []model.Avatar
	if err := s.Pipe.DB.Order("id DESC").Find(&items).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range items {
		s.Pipe.DecorateAvatar(&items[i])
	}
	ok(c, items)
}

func (s *Server) uploadAvatar(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		fail(c, http.StatusBadRequest, "请上传形象图片文件")
		return
	}
	ext := strings.ToLower(filepath.Ext(file.Filename))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp":
	default:
		fail(c, http.StatusBadRequest, "形象图片仅支持 JPG / PNG / WEBP 格式")
		return
	}

	name := strings.TrimSpace(c.PostForm("name"))
	if name == "" {
		name = strings.TrimSuffix(file.Filename, ext)
	}
	desc := strings.TrimSpace(c.PostForm("description"))
	groupID := strings.TrimSpace(c.PostForm("volc_group_id"))
	groupName := strings.TrimSpace(c.PostForm("volc_group_name"))
	groupType := strings.TrimSpace(c.PostForm("volc_group_type"))
	manualAssetURI := strings.TrimSpace(c.PostForm("volc_asset_uri"))
	autoSyncStr := strings.ToLower(strings.TrimSpace(c.PostForm("auto_sync")))
	autoSync := autoSyncStr == "true" || autoSyncStr == "1"

	if _, err := service.EnsureSubdir(s.Pipe.Cfg.DataDir, "avatars"); err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	rel := filepath.Join("avatars", fmt.Sprintf("%d_%s%s", time.Now().Unix(), uuid.NewString()[:8], ext))
	abs := s.Pipe.AbsPath(rel)
	if err := c.SaveUploadedFile(file, abs); err != nil {
		fail(c, http.StatusInternalServerError, "保存形象图片失败: "+err.Error())
		return
	}

	info, _ := s.Pipe.Media.Probe(c.Request.Context(), abs)
	width, height := info.Width, info.Height
	if width <= 0 || height <= 0 {
		if f, openErr := os.Open(abs); openErr == nil {
			if cfg, _, decErr := image.DecodeConfig(f); decErr == nil {
				width, height = cfg.Width, cfg.Height
			}
			_ = f.Close()
		}
	}
	if width <= 0 || height <= 0 {
		_ = os.Remove(abs)
		fail(c, http.StatusBadRequest, "无法读取图片尺寸，请检查图片文件是否损坏")
		return
	}
	if width < 300 || height < 300 {
		_ = os.Remove(abs)
		fail(c, http.StatusBadRequest, fmt.Sprintf("图片尺寸过小（当前 %d×%d），要求宽和高都必须 ≥ 300px", width, height))
		return
	}
	ratio := float64(width) / float64(height)
	if ratio < 0.4 || ratio > 2.5 {
		_ = os.Remove(abs)
		fail(c, http.StatusBadRequest, fmt.Sprintf("图片宽高比不符合要求（当前 %d×%d，比例 %.2f），要求宽高比在 0.4 ～ 2.5 之间（推荐 9:16、3:4、1:1 或 16:9）", width, height, ratio))
		return
	}

	assetID, assetURI := service.NormalizeAssetURI(manualAssetURI)
	assetStatus := "local_only"
	if assetURI != "" {
		assetStatus = "active"
	}

	avatar := model.Avatar{
		Name:          name,
		Description:   desc,
		FilePath:      rel,
		Width:         width,
		Height:        height,
		FileSize:      file.Size,
		VolcGroupID:   groupID,
		VolcGroupName: groupName,
		VolcGroupType: groupType,
		VolcAssetID:   assetID,
		VolcAssetURI:  assetURI,
		AssetStatus:   assetStatus,
	}
	if err := s.Pipe.DB.Create(&avatar).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}

	if autoSync && groupID != "" && assetURI == "" {
		synced, syncErr := s.Pipe.StartAvatarArkSync(avatar.ID, groupID, groupName, groupType)
		if syncErr != nil {
			avatar.AssetStatus = "failed"
			avatar.AssetError = syncErr.Error()
			_ = s.Pipe.DB.Save(&avatar).Error
			s.Pipe.DecorateAvatar(&avatar)
			ok(c, avatar)
			return
		}
		ok(c, synced)
		return
	}

	s.Pipe.DecorateAvatar(&avatar)
	ok(c, avatar)
}

func (s *Server) updateAvatar(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var avatar model.Avatar
	if err := s.Pipe.DB.First(&avatar, id).Error; err != nil {
		fail(c, http.StatusNotFound, "形象不存在")
		return
	}
	var req struct {
		Name          *string `json:"name"`
		Description   *string `json:"description"`
		VolcGroupID   *string `json:"volc_group_id"`
		VolcGroupName *string `json:"volc_group_name"`
		VolcGroupType *string `json:"volc_group_type"`
		VolcAssetURI  *string `json:"volc_asset_uri"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		avatar.Name = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		avatar.Description = strings.TrimSpace(*req.Description)
	}
	if req.VolcGroupID != nil {
		avatar.VolcGroupID = strings.TrimSpace(*req.VolcGroupID)
	}
	if req.VolcGroupName != nil {
		avatar.VolcGroupName = strings.TrimSpace(*req.VolcGroupName)
	}
	if req.VolcGroupType != nil {
		avatar.VolcGroupType = strings.TrimSpace(*req.VolcGroupType)
	}
	if req.VolcAssetURI != nil {
		assetID, assetURI := service.NormalizeAssetURI(*req.VolcAssetURI)
		avatar.VolcAssetID = assetID
		avatar.VolcAssetURI = assetURI
		if assetURI != "" {
			avatar.AssetStatus = "active"
			avatar.AssetError = ""
		} else {
			avatar.AssetStatus = "local_only"
			avatar.AssetError = ""
		}
	}
	if err := s.Pipe.DB.Save(&avatar).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	s.Pipe.DecorateAvatar(&avatar)
	ok(c, avatar)
}

func (s *Server) syncAvatarArk(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var req struct {
		VolcGroupID   string `json:"volc_group_id"`
		VolcGroupName string `json:"volc_group_name"`
		VolcGroupType string `json:"volc_group_type"`
	}
	_ = c.ShouldBindJSON(&req)

	avatar, err := s.Pipe.StartAvatarArkSync(id, req.VolcGroupID, req.VolcGroupName, req.VolcGroupType)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, avatar)
}

func (s *Server) refreshAvatarArk(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	avatar, err := s.Pipe.RefreshAvatarAssetStatus(ctx, id)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, avatar)
}

func (s *Server) deleteAvatar(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var avatar model.Avatar
	if err := s.Pipe.DB.First(&avatar, id).Error; err != nil {
		fail(c, http.StatusNotFound, "形象不存在")
		return
	}

	deleteRemote := strings.EqualFold(c.Query("delete_remote"), "true") || c.Query("delete_remote") == "1"
	if setting, err := s.Pipe.GetSetting(); err == nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
		defer cancel()
		if avatar.TOSObjectKey != "" {
			if tosClient, tErr := s.Pipe.TOSClient(setting); tErr == nil {
				_ = tosClient.DeleteObject(ctx, avatar.TOSObjectKey)
			}
		}
		if deleteRemote && avatar.VolcAssetID != "" {
			if arkAsset, aErr := s.Pipe.ArkAssetClient(setting); aErr == nil {
				_ = arkAsset.DeleteAsset(ctx, avatar.VolcAssetID)
			}
		}
	}

	_ = os.Remove(s.Pipe.AbsPath(avatar.FilePath))
	if err := s.Pipe.DB.Delete(&avatar).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	ok(c, gin.H{"deleted": id})
}

func (s *Server) listArkAssetGroups(c *gin.Context) {
	setting, err := s.Pipe.GetSetting()
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	arkAsset, err := s.Pipe.ArkAssetClient(setting)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	groups, err := arkAsset.ListAssetGroups(ctx)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, groups)
}

func (s *Server) createArkAssetGroup(c *gin.Context) {
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		GroupType   string `json:"group_type"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	setting, err := s.Pipe.GetSetting()
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	arkAsset, err := s.Pipe.ArkAssetClient(setting)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	groupType := strings.TrimSpace(req.GroupType)
	if groupType == "" {
		groupType = "AIGC"
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	id, err := arkAsset.CreateAssetGroup(ctx, req.Name, req.Description, groupType)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, gin.H{
		"Id":          id,
		"Name":        strings.TrimSpace(req.Name),
		"Description": strings.TrimSpace(req.Description),
		"GroupType":   groupType,
		"ProjectName": arkAsset.ProjectName,
	})
}

func (s *Server) createVisualValidateSession(c *gin.Context) {
	var req struct {
		CallbackURL string `json:"callback_url"`
	}
	_ = c.ShouldBindJSON(&req)

	setting, err := s.Pipe.GetSetting()
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	arkAsset, err := s.Pipe.ArkAssetClient(setting)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}

	callbackURL := strings.TrimSpace(req.CallbackURL)
	if callbackURL == "" {
		if pub := strings.TrimRight(strings.TrimSpace(setting.PublicMediaBaseURL), "/"); strings.HasPrefix(pub, "https://") {
			callbackURL = pub + "/api/v1/ark-assets/validate-callback"
		} else {
			callbackURL = "https://www.volcengine.com"
		}
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	sess, err := arkAsset.CreateVisualValidateSession(ctx, callbackURL)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, gin.H{
		"byted_token":  sess.BytedToken,
		"h5_link":      sess.H5Link,
		"callback_url": sess.CallbackURL,
		"expires_in":   180,
	})
}

func (s *Server) visualValidateCallback(c *gin.Context) {
	token := strings.TrimSpace(c.Query("bytedToken"))
	resultCode := strings.TrimSpace(c.Query("resultCode"))
	if token != "" {
		service.RecordValidateCallback(token, resultCode)
	}
	passed := resultCode == "10000"
	title := "真人活体认证已完成"
	desc := "请返回电脑端「形象管理」页面，点击「我已完成刷脸认证，获取资产组」即可完成绑定。"
	color := "#1b8a7d"
	if resultCode != "" && !passed {
		title = "真人认证未通过"
		desc = fmt.Sprintf("返回状态码：%s。请返回电脑端重新生成认证二维码后再试。", html.EscapeString(resultCode))
		color = "#cf1322"
	}
	page := fmt.Sprintf(`<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s</title>
<style>body{font-family:-apple-system,BlinkMacSystemFont,"PingFang SC",sans-serif;background:#f2f6f6;margin:0;display:flex;align-items:center;justify-content:center;min-height:100vh;padding:24px;}
.box{background:#fff;border-radius:16px;padding:28px 24px;max-width:380px;width:100%%;text-align:center;box-shadow:0 8px 24px rgba(0,0,0,.08);}
h2{margin:0 0 12px;color:%s;font-size:20px;}p{margin:0;color:#4a5d5b;line-height:1.6;font-size:14px;}</style>
</head><body><div class="box"><h2>%s</h2><p>%s</p></div></body></html>`, title, color, title, desc)
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(page))
}

func (s *Server) getVisualValidateResult(c *gin.Context) {
	var req struct {
		BytedToken  string `json:"byted_token"`
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	token := strings.TrimSpace(req.BytedToken)
	if token == "" {
		fail(c, http.StatusBadRequest, "缺少 byted_token")
		return
	}
	if code, received := service.GetValidateCallback(token); received && code != "" && code != "10000" {
		fail(c, http.StatusBadRequest, fmt.Sprintf("手机端活体认证未通过（resultCode=%s），请重新生成二维码后再试", code))
		return
	}

	setting, err := s.Pipe.GetSetting()
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	arkAsset, err := s.Pipe.ArkAssetClient(setting)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	groupID, err := arkAsset.GetVisualValidateResult(ctx, token)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}

	groupName := strings.TrimSpace(req.Name)
	groupDesc := strings.TrimSpace(req.Description)
	if groupName != "" || groupDesc != "" {
		_ = arkAsset.UpdateAssetGroup(ctx, groupID, groupName, groupDesc)
	}

	ok(c, gin.H{
		"Id":          groupID,
		"Name":        groupName,
		"Description": groupDesc,
		"GroupType":   "LivenessFace",
		"ProjectName": arkAsset.ProjectName,
	})
}

func (s *Server) listVoices(c *gin.Context) {
	var items []model.VoiceProfile
	if err := s.Pipe.DB.Order("id DESC").Find(&items).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range items {
		s.Pipe.DecorateVoice(&items[i])
	}
	ok(c, items)
}

func (s *Server) uploadVoice(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		fail(c, http.StatusBadRequest, "请上传音频样本文件")
		return
	}
	ext := strings.ToLower(filepath.Ext(file.Filename))
	switch ext {
	case ".mp3", ".wav", ".m4a", ".ogg", ".flac", ".aac":
	default:
		fail(c, http.StatusBadRequest, "音色样本支持 MP3 / WAV / M4A / OGG / FLAC / AAC 格式")
		return
	}

	name := strings.TrimSpace(c.PostForm("name"))
	if name == "" {
		name = strings.TrimSuffix(file.Filename, ext)
	}
	desc := strings.TrimSpace(c.PostForm("description"))
	speakerID := strings.TrimSpace(c.PostForm("volc_speaker_id"))
	toneSummary := strings.TrimSpace(c.PostForm("tone_summary"))

	if _, err := service.EnsureSubdir(s.Pipe.Cfg.DataDir, "voices"); err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	baseID := fmt.Sprintf("%d_%s", time.Now().Unix(), uuid.NewString()[:8])
	rawRel := filepath.Join("voices", baseID+ext)
	rawAbs := s.Pipe.AbsPath(rawRel)
	if err := c.SaveUploadedFile(file, rawAbs); err != nil {
		fail(c, http.StatusInternalServerError, "保存音色文件失败: "+err.Error())
		return
	}

	// Seedance audio_url 仅支持标准 MP3 / WAV；如果用户上传的是 .m4a / .aac / .ogg 等格式，自动转码为标准 MP3
	rel := rawRel
	abs := rawAbs
	finalSize := file.Size
	if ext != ".mp3" && ext != ".wav" {
		mp3Rel := filepath.Join("voices", baseID+".mp3")
		mp3Abs := s.Pipe.AbsPath(mp3Rel)
		if convErr := s.Pipe.Media.ConvertToMP3(c.Request.Context(), rawAbs, mp3Abs, 0); convErr == nil {
			_ = os.Remove(rawAbs)
			rel = mp3Rel
			abs = mp3Abs
			if st, statErr := os.Stat(mp3Abs); statErr == nil {
				finalSize = st.Size()
			}
		}
	}

	info, _ := s.Pipe.Media.Probe(c.Request.Context(), abs)
	if toneSummary == "" {
		toneSummary = fmt.Sprintf("采样率 %dHz，时长 %.1f 秒；%s", info.SampleRate, info.DurationSec, desc)
	}

	status := "local_only"
	if speakerID != "" {
		status = "ready"
	}
	voice := model.VoiceProfile{
		Name:          name,
		Description:   desc,
		SamplePath:    rel,
		DurationSec:   math.Round(info.DurationSec*10) / 10,
		SampleRate:    info.SampleRate,
		Channels:      info.Channels,
		FileSize:      finalSize,
		ToneSummary:   strings.Trim(toneSummary, "； "),
		VolcSpeakerID: speakerID,
		CloneStatus:   status,
	}
	if err := s.Pipe.DB.Create(&voice).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	s.Pipe.DecorateVoice(&voice)
	ok(c, voice)
}

func (s *Server) updateVoice(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var vp model.VoiceProfile
	if err := s.Pipe.DB.First(&vp, id).Error; err != nil {
		fail(c, http.StatusNotFound, "音色不存在")
		return
	}
	var req struct {
		Name          *string `json:"name"`
		Description   *string `json:"description"`
		ToneSummary   *string `json:"tone_summary"`
		VolcSpeakerID *string `json:"volc_speaker_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if req.Name != nil {
		vp.Name = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		vp.Description = strings.TrimSpace(*req.Description)
	}
	if req.ToneSummary != nil {
		vp.ToneSummary = strings.TrimSpace(*req.ToneSummary)
	}
	if req.VolcSpeakerID != nil {
		vp.VolcSpeakerID = strings.TrimSpace(*req.VolcSpeakerID)
		if vp.VolcSpeakerID != "" && vp.CloneStatus == "local_only" {
			vp.CloneStatus = "ready"
		}
	}
	if err := s.Pipe.DB.Save(&vp).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	s.Pipe.DecorateVoice(&vp)
	ok(c, vp)
}

func (s *Server) cloneVoice(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var vp model.VoiceProfile
	if err := s.Pipe.DB.First(&vp, id).Error; err != nil {
		fail(c, http.StatusNotFound, "音色不存在")
		return
	}
	var req struct {
		SpeakerID string `json:"volc_speaker_id"`
	}
	_ = c.ShouldBindJSON(&req)
	if strings.TrimSpace(req.SpeakerID) != "" {
		vp.VolcSpeakerID = strings.TrimSpace(req.SpeakerID)
	}

	setting, err := s.Pipe.GetSetting()
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	speech, err := s.Pipe.SpeechClient(setting)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}

	vp.CloneStatus = "cloning"
	vp.CloneError = ""
	_ = s.Pipe.DB.Save(&vp).Error

	if err := speech.UploadVoiceClone(c.Request.Context(), vp.VolcSpeakerID, s.Pipe.AbsPath(vp.SamplePath)); err != nil {
		vp.CloneStatus = "failed"
		vp.CloneError = err.Error()
		_ = s.Pipe.DB.Save(&vp).Error
		fail(c, http.StatusBadRequest, err.Error())
		return
	}

	vp.CloneStatus = "ready"
	vp.CloneError = ""
	_ = s.Pipe.DB.Save(&vp).Error
	s.Pipe.DecorateVoice(&vp)
	ok(c, vp)
}

func (s *Server) deleteVoice(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var vp model.VoiceProfile
	if err := s.Pipe.DB.First(&vp, id).Error; err != nil {
		fail(c, http.StatusNotFound, "音色不存在")
		return
	}
	_ = os.Remove(s.Pipe.AbsPath(vp.SamplePath))
	if err := s.Pipe.DB.Delete(&vp).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	ok(c, gin.H{"deleted": id})
}
