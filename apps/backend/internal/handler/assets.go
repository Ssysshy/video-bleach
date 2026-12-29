package handler

import (
	"fmt"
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

	avatar := model.Avatar{
		Name:        name,
		Description: desc,
		FilePath:    rel,
		Width:       width,
		Height:      height,
		FileSize:    file.Size,
	}
	if err := s.Pipe.DB.Create(&avatar).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	s.Pipe.DecorateAvatar(&avatar)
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
	_ = os.Remove(s.Pipe.AbsPath(avatar.FilePath))
	if err := s.Pipe.DB.Delete(&avatar).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	ok(c, gin.H{"deleted": id})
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
