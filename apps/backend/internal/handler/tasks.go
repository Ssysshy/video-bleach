package handler

import (
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"video-bleach/apps/backend/internal/model"
	"video-bleach/apps/backend/internal/service"
)

func (s *Server) listTasks(c *gin.Context) {
	var items []model.Task
	q := s.Pipe.DB.Order("id DESC").Limit(100)
	if mode := strings.TrimSpace(c.Query("mode")); mode == model.TaskModeBleach || mode == model.TaskModeSwap {
		q = q.Where("mode = ?", mode)
	}
	if err := q.Find(&items).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range items {
		s.Pipe.DecorateTask(&items[i])
	}
	ok(c, items)
}

func (s *Server) createTask(c *gin.Context) {
	var req struct {
		Mode      string `json:"mode"`
		Title     string `json:"title"`
		ShareText string `json:"share_text"`
	}
	_ = c.ShouldBindJSON(&req)
	setting, _ := s.Pipe.GetSetting()

	mode := strings.TrimSpace(req.Mode)
	if mode != model.TaskModeSwap {
		mode = model.TaskModeBleach
	}

	title := strings.TrimSpace(req.Title)
	if title == "" {
		if mode == model.TaskModeSwap {
			title = "新换人物任务 " + time.Now().Format("01-02 15:04")
		} else {
			title = "新洗稿任务 " + time.Now().Format("01-02 15:04")
		}
	}

	sourceType := "douyin"
	cameraStyle := "固定中近景口播镜头，人物居中构图"
	useRefVideo := false
	useSourceAudio := true
	if mode == model.TaskModeSwap {
		sourceType = "white_model"
		cameraStyle = "跟随视频1的景别与运镜节奏，写实自然画质"
		useRefVideo = true
		useSourceAudio = false
	}

	task := model.Task{
		Mode:               mode,
		Title:              title,
		Status:             "draft",
		SourceType:         sourceType,
		ShareText:          strings.TrimSpace(req.ShareText),
		AudioMode:          "reference_audio",
		SpeechRate:         1.0,
		SeedanceModel:      setting.SeedanceModel,
		CameraStyle:        cameraStyle,
		VideoRatio:         "9:16",
		VideoResolution:    "",
		SegmentDurationSec: 11,
		GenerateAudio:      true,
		UseReferenceVideo:  useRefVideo,
		UseSourceAudioRef:  useSourceAudio,
		StitchStrategy:     "jump_cut",
		EnableSubtitle:     true,
		SubtitleColor:      "#FFE047",
		SubtitleFontSize:   18,
		BGMVolume:          0.18,
	}
	if err := s.Pipe.DB.Create(&task).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	s.Pipe.DecorateTask(&task)
	ok(c, task)
}

func (s *Server) getTask(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var task model.Task
	if err := s.Pipe.DB.First(&task, id).Error; err != nil {
		fail(c, http.StatusNotFound, "任务不存在")
		return
	}
	s.Pipe.DecorateTask(&task)
	ok(c, task)
}

func (s *Server) updateTask(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var task model.Task
	if err := s.Pipe.DB.First(&task, id).Error; err != nil {
		fail(c, http.StatusNotFound, "任务不存在")
		return
	}

	var req struct {
		Title              *string  `json:"title"`
		ShareText          *string  `json:"share_text"`
		Transcript         *string  `json:"transcript"`
		ToneNotes          *string  `json:"tone_notes"`
		VisualNotes        *string  `json:"visual_notes"`
		RewrittenText      *string  `json:"rewritten_text"`
		GeneratedTitle     *string  `json:"generated_title"`
		GeneratedHashtags  *string  `json:"generated_hashtags"`
		VoiceID            *uint64  `json:"voice_id"`
		AudioMode          *string  `json:"audio_mode"`
		SpeechRate         *float64 `json:"speech_rate"`
		AvatarID           *uint64  `json:"avatar_id"`
		SeedanceModel      *string  `json:"seedance_model"`
		SeedancePrompt     *string  `json:"seedance_prompt"`
		CameraStyle        *string  `json:"camera_style"`
		VideoRatio         *string  `json:"video_ratio"`
		VideoResolution    *string  `json:"video_resolution"`
		SegmentDurationSec *int     `json:"segment_duration_sec"`
		GenerateAudio      *bool    `json:"generate_audio"`
		UseReferenceVideo  *bool    `json:"use_reference_video"`
		UseSourceAudioRef  *bool    `json:"use_source_audio_ref"`
		StitchStrategy     *string  `json:"stitch_strategy"`
		SegmentsJSON       *string  `json:"segments_json"`
		EnableSubtitle     *bool    `json:"enable_subtitle"`
		SubtitleColor      *string  `json:"subtitle_color"`
		SubtitleFontSize   *int     `json:"subtitle_font_size"`
		BGMVolume          *float64 `json:"bgm_volume"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}

	if req.Title != nil {
		task.Title = strings.TrimSpace(*req.Title)
	}
	if req.ShareText != nil {
		task.ShareText = strings.TrimSpace(*req.ShareText)
	}
	if req.Transcript != nil {
		task.Transcript = *req.Transcript
	}
	if req.ToneNotes != nil {
		task.ToneNotes = *req.ToneNotes
	}
	if req.VisualNotes != nil {
		task.VisualNotes = *req.VisualNotes
	}
	if req.RewrittenText != nil {
		task.RewrittenText = *req.RewrittenText
	}
	if req.GeneratedTitle != nil {
		task.GeneratedTitle = *req.GeneratedTitle
	}
	if req.GeneratedHashtags != nil {
		task.GeneratedHashtags = *req.GeneratedHashtags
	}
	if req.VoiceID != nil {
		task.VoiceID = *req.VoiceID
	}
	if req.AudioMode != nil {
		task.AudioMode = *req.AudioMode
	}
	if req.SpeechRate != nil {
		task.SpeechRate = *req.SpeechRate
	}
	if req.AvatarID != nil {
		task.AvatarID = *req.AvatarID
	}
	if req.SeedanceModel != nil {
		task.SeedanceModel = strings.TrimSpace(*req.SeedanceModel)
	}
	if req.SeedancePrompt != nil {
		task.SeedancePrompt = *req.SeedancePrompt
	}
	if req.CameraStyle != nil {
		task.CameraStyle = strings.TrimSpace(*req.CameraStyle)
	}
	if req.VideoRatio != nil {
		task.VideoRatio = *req.VideoRatio
	}
	if req.VideoResolution != nil {
		task.VideoResolution = *req.VideoResolution
	}
	if req.SegmentDurationSec != nil {
		task.SegmentDurationSec = *req.SegmentDurationSec
	}
	if req.GenerateAudio != nil {
		task.GenerateAudio = *req.GenerateAudio
	}
	if req.UseReferenceVideo != nil {
		task.UseReferenceVideo = *req.UseReferenceVideo
	}
	if req.UseSourceAudioRef != nil {
		task.UseSourceAudioRef = *req.UseSourceAudioRef
	}
	if req.StitchStrategy != nil {
		task.StitchStrategy = strings.TrimSpace(*req.StitchStrategy)
	}
	if req.SegmentsJSON != nil {
		task.SegmentsJSON = *req.SegmentsJSON
	}
	if req.EnableSubtitle != nil {
		task.EnableSubtitle = *req.EnableSubtitle
	}
	if req.SubtitleColor != nil {
		task.SubtitleColor = *req.SubtitleColor
	}
	if req.SubtitleFontSize != nil {
		task.SubtitleFontSize = *req.SubtitleFontSize
	}
	if req.BGMVolume != nil {
		task.BGMVolume = *req.BGMVolume
	}

	if err := s.Pipe.DB.Save(&task).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	s.Pipe.DecorateTask(&task)
	ok(c, task)
}

func (s *Server) deleteTask(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	_ = s.Pipe.DB.Where("task_id = ?", id).Delete(&model.PromptRun{}).Error
	_ = s.Pipe.DB.Delete(&model.Task{}, id).Error
	_ = os.RemoveAll(s.Pipe.AbsPath(fmt.Sprintf("tasks/%d", id)))
	ok(c, gin.H{"deleted": id})
}

func (s *Server) extractDouyin(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var req struct {
		ShareText string `json:"share_text"`
		Visible   bool   `json:"visible"`
		UseBackup bool   `json:"use_backup"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	task, err := s.Pipe.ExtractDouyin(c.Request.Context(), id, req.ShareText, req.Visible, req.UseBackup)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, task)
}

func (s *Server) uploadSourceVideo(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var existing model.Task
	if err := s.Pipe.DB.First(&existing, id).Error; err != nil {
		fail(c, http.StatusNotFound, "任务不存在")
		return
	}
	file, err := c.FormFile("file")
	if err != nil {
		fail(c, http.StatusBadRequest, "请上传参考视频文件")
		return
	}
	ext := strings.ToLower(filepath.Ext(file.Filename))
	switch ext {
	case ".mp4", ".mov", ".mkv", ".webm":
	default:
		fail(c, http.StatusBadRequest, "参考视频支持 MP4 / MOV / MKV / WEBM 格式")
		return
	}
	subDir := fmt.Sprintf("tasks/%d", id)
	if _, err := service.EnsureSubdir(s.Pipe.Cfg.DataDir, subDir); err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	rel := filepath.Join(subDir, fmt.Sprintf("source_%d%s", time.Now().Unix(), ext))
	if err := c.SaveUploadedFile(file, s.Pipe.AbsPath(rel)); err != nil {
		fail(c, http.StatusInternalServerError, "保存视频失败: "+err.Error())
		return
	}
	var task *model.Task
	if existing.Mode == model.TaskModeSwap {
		task, err = s.Pipe.AttachWhiteModelVideo(c.Request.Context(), id, rel, file.Filename)
	} else {
		task, err = s.Pipe.ExtractUploadedVideo(c.Request.Context(), id, rel, file.Filename)
	}
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, task)
}

func (s *Server) transcribeTask(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var req struct {
		SkipASR bool `json:"skip_asr"`
	}
	_ = c.ShouldBindJSON(&req)
	task, err := s.Pipe.TranscribeAndAnalyze(c.Request.Context(), id, req.SkipASR)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, task)
}

func (s *Server) analyzeVisualTask(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	task, err := s.Pipe.AnalyzeVisualStoryboard(c.Request.Context(), id)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, task)
}

func (s *Server) rewriteTask(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var req struct {
		CustomPrompt string `json:"custom_prompt"`
	}
	_ = c.ShouldBindJSON(&req)
	task, err := s.Pipe.RewriteCopy(c.Request.Context(), id, req.CustomPrompt)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, task)
}

func (s *Server) titleHashtagsTask(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	task, err := s.Pipe.GenerateTitleAndHashtags(c.Request.Context(), id)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, task)
}

func (s *Server) buildSeedancePrompt(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var task model.Task
	if err := s.Pipe.DB.First(&task, id).Error; err != nil {
		fail(c, http.StatusNotFound, "任务不存在")
		return
	}
	setting, err := s.Pipe.GetSetting()
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	prompt := s.Pipe.BuildSeedancePrompt(setting, task)
	task.SeedancePrompt = prompt
	_ = s.Pipe.DB.Save(&task).Error
	ok(c, gin.H{"seedance_prompt": prompt})
}

func (s *Server) planSegments(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	segs, err := s.Pipe.PlanSegments(id)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, segs)
}

func (s *Server) synthesizeAudio(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	task, err := s.Pipe.SynthesizeAudio(c.Request.Context(), id)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, task)
}

func (s *Server) generateVideo(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var req struct {
		Prompt string `json:"prompt"`
		Model  string `json:"model"`
	}
	_ = c.ShouldBindJSON(&req)
	run, err := s.Pipe.StartSeedanceGeneration(id, req.Prompt, req.Model)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, run)
}

func (s *Server) postEditTask(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	task, err := s.Pipe.PostEditTask(c.Request.Context(), id)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	ok(c, task)
}

func (s *Server) uploadBGM(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var task model.Task
	if err := s.Pipe.DB.First(&task, id).Error; err != nil {
		fail(c, http.StatusNotFound, "任务不存在")
		return
	}
	file, err := c.FormFile("file")
	if err != nil {
		fail(c, http.StatusBadRequest, "请上传背景音乐文件")
		return
	}
	ext := strings.ToLower(filepath.Ext(file.Filename))
	subDir := fmt.Sprintf("tasks/%d", id)
	if _, err := service.EnsureSubdir(s.Pipe.Cfg.DataDir, subDir); err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	rel := filepath.Join(subDir, "bgm"+ext)
	if err := c.SaveUploadedFile(file, s.Pipe.AbsPath(rel)); err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	task.BGMPath = rel
	_ = s.Pipe.DB.Save(&task).Error
	s.Pipe.DecorateTask(&task)
	ok(c, task)
}

func (s *Server) uploadBackgroundImage(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var task model.Task
	if err := s.Pipe.DB.First(&task, id).Error; err != nil {
		fail(c, http.StatusNotFound, "任务不存在")
		return
	}
	file, err := c.FormFile("file")
	if err != nil {
		fail(c, http.StatusBadRequest, "请上传背景参考图片")
		return
	}
	ext := strings.ToLower(filepath.Ext(file.Filename))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp":
	default:
		fail(c, http.StatusBadRequest, "背景参考图仅支持 JPG / PNG / WEBP 格式")
		return
	}

	subDir := fmt.Sprintf("tasks/%d", id)
	if _, err := service.EnsureSubdir(s.Pipe.Cfg.DataDir, subDir); err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	rel := filepath.Join(subDir, fmt.Sprintf("bg_%d_%s%s", time.Now().Unix(), uuid.NewString()[:8], ext))
	abs := s.Pipe.AbsPath(rel)
	if err := c.SaveUploadedFile(file, abs); err != nil {
		fail(c, http.StatusInternalServerError, "保存背景图失败: "+err.Error())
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
		fail(c, http.StatusBadRequest, "无法读取背景图尺寸，请检查图片文件是否损坏")
		return
	}
	if width < 300 || height < 300 {
		_ = os.Remove(abs)
		fail(c, http.StatusBadRequest, fmt.Sprintf("背景图尺寸过小（当前 %d×%d），要求宽和高都必须 ≥ 300px", width, height))
		return
	}
	ratio := float64(width) / float64(height)
	if ratio < 0.4 || ratio > 2.5 {
		_ = os.Remove(abs)
		fail(c, http.StatusBadRequest, fmt.Sprintf("背景图宽高比不符合要求（当前 %d×%d，比例 %.2f），要求宽高比在 0.4 ～ 2.5 之间", width, height, ratio))
		return
	}

	setting, _ := s.Pipe.GetSetting()
	prevAutoPrompt := strings.TrimSpace(s.Pipe.BuildSeedancePrompt(setting, task))
	oldBgPath := strings.TrimSpace(task.BackgroundImagePath)

	task.BackgroundImagePath = rel
	s.refreshTaskPromptsAfterBgChange(setting, &task, prevAutoPrompt)

	if err := s.Pipe.DB.Save(&task).Error; err != nil {
		_ = os.Remove(abs)
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	if oldBgPath != "" && oldBgPath != rel {
		_ = os.Remove(s.Pipe.AbsPath(oldBgPath))
	}
	s.Pipe.DecorateTask(&task)
	ok(c, task)
}

func (s *Server) deleteBackgroundImage(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var task model.Task
	if err := s.Pipe.DB.First(&task, id).Error; err != nil {
		fail(c, http.StatusNotFound, "任务不存在")
		return
	}
	setting, _ := s.Pipe.GetSetting()
	prevAutoPrompt := strings.TrimSpace(s.Pipe.BuildSeedancePrompt(setting, task))
	oldBgPath := strings.TrimSpace(task.BackgroundImagePath)

	task.BackgroundImagePath = ""
	s.refreshTaskPromptsAfterBgChange(setting, &task, prevAutoPrompt)

	if err := s.Pipe.DB.Save(&task).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	if oldBgPath != "" {
		_ = os.Remove(s.Pipe.AbsPath(oldBgPath))
	}
	s.Pipe.DecorateTask(&task)
	ok(c, task)
}

// refreshTaskPromptsAfterBgChange 在背景图上传或移除后，如果提示词未被手动改写（为空或与模板自动渲染一致），自动同步更新 Seedance 提示词及已拆段缓存。
func (s *Server) refreshTaskPromptsAfterBgChange(setting model.AppSetting, task *model.Task, prevAutoPrompt string) {
	cur := strings.TrimSpace(task.SeedancePrompt)
	hasScript := strings.TrimSpace(task.RewrittenText) != "" || strings.TrimSpace(task.Transcript) != ""
	if (cur == "" && hasScript) || (cur != "" && cur == prevAutoPrompt) {
		task.SeedancePrompt = s.Pipe.BuildSeedancePrompt(setting, *task)
	}
	if strings.TrimSpace(task.SegmentsJSON) != "" {
		var segs []model.ScriptSegment
		if json.Unmarshal([]byte(task.SegmentsJSON), &segs) == nil && len(segs) > 0 {
			for i := range segs {
				segs[i].Prompt = ""
			}
			if b, err := json.Marshal(segs); err == nil {
				task.SegmentsJSON = string(b)
			}
		}
	}
}

func (s *Server) listPromptRuns(c *gin.Context) {
	id, valid := parseID(c)
	if !valid {
		return
	}
	var runs []model.PromptRun
	if err := s.Pipe.DB.Where("task_id = ?", id).Order("version DESC").Find(&runs).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range runs {
		s.Pipe.DecoratePromptRun(&runs[i])
	}
	ok(c, runs)
}

func (s *Server) deletePromptRun(c *gin.Context) {
	taskID, valid := parseID(c)
	if !valid {
		return
	}
	runID, err := strconv.ParseUint(c.Param("runId"), 10, 64)
	if err != nil || runID == 0 {
		fail(c, http.StatusBadRequest, "记录编号无效")
		return
	}
	var run model.PromptRun
	if err := s.Pipe.DB.Where("id = ? AND task_id = ?", runID, taskID).First(&run).Error; err != nil {
		fail(c, http.StatusNotFound, "生成记录不存在")
		return
	}
	if strings.TrimSpace(run.VideoPath) != "" {
		_ = os.Remove(s.Pipe.AbsPath(run.VideoPath))
	}
	if err := s.Pipe.DB.Delete(&run).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	ok(c, gin.H{"deleted": runID})
}

func (s *Server) clearPromptRuns(c *gin.Context) {
	taskID, valid := parseID(c)
	if !valid {
		return
	}
	status := strings.TrimSpace(c.Query("status"))
	if status == "" {
		status = "failed"
	}
	var runs []model.PromptRun
	if err := s.Pipe.DB.Where("task_id = ? AND status = ?", taskID, status).Find(&runs).Error; err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	for _, r := range runs {
		if strings.TrimSpace(r.VideoPath) != "" {
			_ = os.Remove(s.Pipe.AbsPath(r.VideoPath))
		}
	}
	res := s.Pipe.DB.Where("task_id = ? AND status = ?", taskID, status).Delete(&model.PromptRun{})
	if res.Error != nil {
		fail(c, http.StatusInternalServerError, res.Error.Error())
		return
	}
	ok(c, gin.H{"deleted_count": res.RowsAffected})
}
