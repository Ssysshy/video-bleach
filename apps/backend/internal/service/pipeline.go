package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"video-bleach/apps/backend/internal/config"
	"video-bleach/apps/backend/internal/douyin"
	"video-bleach/apps/backend/internal/media"
	"video-bleach/apps/backend/internal/model"
	"video-bleach/apps/backend/internal/volcengine"
)

type Pipeline struct {
	DB      *gorm.DB
	Cfg     config.Config
	Secrets *Secrets
	Douyin  *douyin.Parser
	Media   *media.Processor
}

func NewPipeline(db *gorm.DB, cfg config.Config, secrets *Secrets) *Pipeline {
	return &Pipeline{
		DB:      db,
		Cfg:     cfg,
		Secrets: secrets,
		Douyin:  douyin.NewParser(cfg.ChromePath, cfg.DataDir),
		Media:   &media.Processor{FFmpegPath: cfg.FFmpegPath, FFprobePath: cfg.FFprobePath},
	}
}

func (p *Pipeline) AbsPath(rel string) string {
	rel = filepath.Clean(strings.TrimPrefix(strings.TrimSpace(rel), "/"))
	return filepath.Join(p.Cfg.DataDir, rel)
}

func (p *Pipeline) FileURL(rel string) string {
	rel = strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(rel)), "/")
	if rel == "" {
		return ""
	}
	return "/api/v1/files/" + rel
}

func (p *Pipeline) PublicFileURL(setting model.AppSetting, rel string) string {
	base := strings.TrimRight(strings.TrimSpace(setting.PublicMediaBaseURL), "/")
	rel = strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(rel)), "/")
	if base == "" || rel == "" {
		return ""
	}
	return base + "/api/v1/files/" + rel
}

func (p *Pipeline) DecorateTask(t *model.Task) {
	t.SourceVideoURL = p.FileURL(t.SourceVideoPath)
	t.SourceAudioURL = p.FileURL(t.SourceAudioPath)
	t.SourceCoverURL = p.FileURL(t.SourceCoverPath)
	t.BackgroundImageURL = p.FileURL(t.BackgroundImagePath)
	t.GeneratedAudioURL = p.FileURL(t.GeneratedAudioPath)
	t.RawVideoURL = p.FileURL(t.RawVideoPath)
	t.FinalVideoURL = p.FileURL(t.FinalVideoPath)
}

func (p *Pipeline) DecorateAvatar(a *model.Avatar) {
	a.FileURL = p.FileURL(a.FilePath)
}

func (p *Pipeline) DecorateVoice(v *model.VoiceProfile) {
	v.SampleURL = p.FileURL(v.SamplePath)
}

func (p *Pipeline) DecoratePromptRun(r *model.PromptRun) {
	r.VideoURL = p.FileURL(r.VideoPath)
}

func (p *Pipeline) GetSetting() (model.AppSetting, error) {
	var s model.AppSetting
	if err := p.DB.First(&s, 1).Error; err != nil {
		return s, err
	}
	return s, nil
}

func (p *Pipeline) ArkClient(s model.AppSetting) (*volcengine.ArkClient, error) {
	apiKey, err := p.Secrets.Decrypt(s.ArkAPIKeyEnc)
	if err != nil {
		return nil, fmt.Errorf("解密火山方舟 API Key 失败: %w", err)
	}
	return volcengine.NewArkClient(s.ArkBaseURL, apiKey), nil
}

func (p *Pipeline) SpeechClient(s model.AppSetting) (*volcengine.SpeechClient, error) {
	accessToken, err := p.Secrets.Decrypt(s.SpeechAccessKeyEnc)
	if err != nil {
		return nil, fmt.Errorf("解密火山语音 Access Token 失败: %w", err)
	}
	apiKey, err := p.Secrets.Decrypt(s.SpeechAPIKeyEnc)
	if err != nil {
		return nil, fmt.Errorf("解密火山语音 API Key 失败: %w", err)
	}
	return volcengine.NewSpeechClient(
		s.SpeechBaseURL,
		s.SpeechAppID,
		accessToken,
		apiKey,
		s.ASRResourceID,
		s.CloneResourceID,
		s.TTSCluster,
	), nil
}

// ExtractDouyin 解析抖音链接、下载无水印视频、FFmpeg 抽离音轨，并自动尝试 ASR 与语气分析。
func (p *Pipeline) ExtractDouyin(ctx context.Context, taskID uint64, shareText string, visible, useBackup bool) (*model.Task, error) {
	var task model.Task
	if err := p.DB.First(&task, taskID).Error; err != nil {
		return nil, err
	}
	setting, err := p.GetSetting()
	if err != nil {
		return nil, err
	}

	task.SourceType = "douyin"
	task.ShareText = strings.TrimSpace(shareText)
	task.SourceURL = douyin.ExtractShareURL(shareText)
	task.Status = "extracting"
	task.ErrorMessage = ""
	task.StepMessage = "正在解析抖音链接并获取无水印视频..."
	_ = p.DB.Save(&task).Error

	var parsed *douyin.ParsedVideo
	if useBackup && strings.TrimSpace(setting.BackupParserURL) != "" {
		backupKey, _ := p.Secrets.Decrypt(setting.BackupParserKeyEnc)
		parsed, err = p.Douyin.ResolveViaBackup(ctx, setting.BackupParserURL, backupKey, shareText)
	} else {
		parsed, err = p.Douyin.Resolve(ctx, shareText, visible)
		if err != nil && !visible && strings.TrimSpace(setting.BackupParserURL) != "" {
			backupKey, _ := p.Secrets.Decrypt(setting.BackupParserKeyEnc)
			if fallback, fbErr := p.Douyin.ResolveViaBackup(ctx, setting.BackupParserURL, backupKey, shareText); fbErr == nil {
				parsed, err = fallback, nil
			}
		}
	}
	if err != nil {
		task.Status = "failed"
		task.ErrorMessage = err.Error()
		if errors.Is(err, douyin.ErrVerificationRequired) {
			task.StepMessage = "触发抖音验证，请开启「可视化验证」重试"
		} else {
			task.StepMessage = "抖音解析失败"
		}
		_ = p.DB.Save(&task).Error
		p.DecorateTask(&task)
		return &task, err
	}

	taskDirRel := fmt.Sprintf("tasks/%d", task.ID)
	videoRel := filepath.Join(taskDirRel, "source.mp4")
	audioRel := filepath.Join(taskDirRel, "source.mp3")
	coverRel := filepath.Join(taskDirRel, "cover.jpg")

	task.AwemeID = parsed.AwemeID
	task.SourceAuthor = parsed.Author
	task.SourceTitle = parsed.Title
	if task.Title == "" || strings.HasPrefix(task.Title, "新洗稿任务") {
		task.Title = truncateRunes(parsed.Title, 32)
	}
	if parsed.CoverURL != "" {
		if err := p.Douyin.DownloadImage(ctx, parsed.CoverURL, p.AbsPath(coverRel)); err == nil {
			task.SourceCoverPath = coverRel
		}
	}

	// 纯图集配音作品：直接拉取作品原声/独立音轨，跳过视频下载
	if parsed.IsAudioOnly {
		task.StepMessage = fmt.Sprintf("检测到配音图文作品（%s），正在下载原声音轨...", parsed.CapturedBy)
		_ = p.DB.Save(&task).Error
		rawAudioRel := filepath.Join(taskDirRel, "source_raw.audio")
		audioCandidates := append([]string{}, parsed.AudioURLs...)
		audioCandidates = append(audioCandidates, parsed.MusicURLs...)
		if err := p.Douyin.DownloadAudio(ctx, audioCandidates, p.AbsPath(rawAudioRel)); err != nil {
			task.Status = "failed"
			task.ErrorMessage = err.Error()
			task.StepMessage = "下载作品原声失败"
			_ = p.DB.Save(&task).Error
			p.DecorateTask(&task)
			return &task, err
		}
		defer os.Remove(p.AbsPath(rawAudioRel))
		if err := p.Media.ExtractAudio(ctx, p.AbsPath(rawAudioRel), p.AbsPath(audioRel)); err != nil {
			task.Status = "failed"
			task.ErrorMessage = err.Error()
			task.StepMessage = "转码作品原声失败"
			_ = p.DB.Save(&task).Error
			p.DecorateTask(&task)
			return &task, err
		}
		task.SourceAudioPath = audioRel
		if info, err := p.Media.Probe(ctx, p.AbsPath(audioRel)); err == nil && info.DurationSec > 0 {
			task.SourceDurationSec = math.Round(info.DurationSec*10) / 10
		}
		return p.finishAudioOnlyExtraction(ctx, &task, setting, audioRel)
	}

	task.StepMessage = fmt.Sprintf("已通过%s捕获作品，正在下载视频...", parsed.CapturedBy)
	_ = p.DB.Save(&task).Error

	if err := p.Douyin.DownloadVideo(ctx, parsed.PlayURLs, p.AbsPath(videoRel)); err != nil {
		task.Status = "failed"
		task.ErrorMessage = err.Error()
		task.StepMessage = "下载抖音视频失败"
		_ = p.DB.Save(&task).Error
		p.DecorateTask(&task)
		return &task, err
	}
	task.SourceVideoPath = videoRel

	// 4 级音画分离自动兜底：如果下载到的视频没有音轨，依次尝试 DASH 独立音轨 / play_addr 合并流 / music 原声并自动合流
	if !p.Media.HasAudioStream(ctx, p.AbsPath(videoRel)) {
		p.recoverSeparatedAudio(ctx, &task, parsed, taskDirRel, videoRel, audioRel)
	}

	return p.finishSourceMediaExtraction(ctx, &task, setting, videoRel, audioRel, coverRel)
}

func (p *Pipeline) recoverSeparatedAudio(ctx context.Context, task *model.Task, parsed *douyin.ParsedVideo, taskDirRel, videoRel, audioRel string) {
	rawAudioAbs := p.AbsPath(filepath.Join(taskDirRel, "separated_audio.raw"))
	defer os.Remove(rawAudioAbs)

	attachAudio := func(sourceLabel string) bool {
		if err := p.Media.ExtractAudio(ctx, rawAudioAbs, p.AbsPath(audioRel)); err != nil {
			return false
		}
		task.SourceAudioPath = audioRel
		// 顺带把画面与独立音轨无损合流回 source.mp4，保证右栏原视频播放也有声音
		_ = p.Media.MuxVideoAndAudio(ctx, p.AbsPath(videoRel), p.AbsPath(audioRel), p.AbsPath(videoRel))
		task.StepMessage = fmt.Sprintf("检测到音画分离，已通过%s自动补全并合并音轨", sourceLabel)
		_ = p.DB.Save(task).Error
		return true
	}

	// 兜底 1：DASH 独立音轨（video.bit_rate_audio）
	if len(parsed.AudioURLs) > 0 {
		task.StepMessage = "视频无内嵌音轨，正在拉取 DASH 独立音轨..."
		_ = p.DB.Save(task).Error
		if err := p.Douyin.DownloadAudio(ctx, parsed.AudioURLs, rawAudioAbs); err == nil && attachAudio("DASH 独立音轨") {
			return
		}
	}

	// 兜底 2：尝试 play_addr / play_addr_h264 合并流
	if len(parsed.FallbackPlayURLs) > 0 {
		task.StepMessage = "正在尝试切换至音画合并视频流..."
		_ = p.DB.Save(task).Error
		mergedTmp := p.AbsPath(filepath.Join(taskDirRel, "merged_fallback.mp4"))
		if err := p.Douyin.DownloadVideo(ctx, parsed.FallbackPlayURLs, mergedTmp); err == nil {
			if p.Media.HasAudioStream(ctx, mergedTmp) {
				_ = os.Rename(mergedTmp, p.AbsPath(videoRel))
				task.StepMessage = "已自动切换至带音轨的合并视频流"
				_ = p.DB.Save(task).Error
				return
			}
			_ = os.Remove(mergedTmp)
		}
	}

	// 兜底 3：作品原声/配乐（music.play_url）
	if len(parsed.MusicURLs) > 0 {
		task.StepMessage = "正在拉取作品原声/配乐（music.play_url）..."
		_ = p.DB.Save(task).Error
		if err := p.Douyin.DownloadAudio(ctx, parsed.MusicURLs, rawAudioAbs); err == nil && attachAudio("作品原声/配乐") {
			return
		}
	}
}

func (p *Pipeline) finishAudioOnlyExtraction(ctx context.Context, task *model.Task, setting model.AppSetting, audioRel string) (*model.Task, error) {
	p.runAutoASRAndTone(ctx, task, setting, audioRel)
	if task.Status != "failed" {
		task.Status = "extracted"
	}
	_ = p.DB.Save(task).Error
	p.DecorateTask(task)
	return task, nil
}

// ExtractUploadedVideo 从用户本地上传的参考视频中抽离音轨，并自动尝试 ASR 与语气分析。
func (p *Pipeline) ExtractUploadedVideo(ctx context.Context, taskID uint64, videoRel, originalName string) (*model.Task, error) {
	var task model.Task
	if err := p.DB.First(&task, taskID).Error; err != nil {
		return nil, err
	}
	setting, err := p.GetSetting()
	if err != nil {
		return nil, err
	}

	task.SourceType = "upload"
	task.SourceTitle = originalName
	if task.Title == "" || strings.HasPrefix(task.Title, "新洗稿任务") {
		task.Title = truncateRunes(strings.TrimSuffix(originalName, filepath.Ext(originalName)), 32)
	}
	task.SourceVideoPath = videoRel
	task.Status = "extracting"
	task.ErrorMessage = ""
	task.StepMessage = "正在从上传视频中抽离音轨..."
	_ = p.DB.Save(&task).Error

	taskDirRel := fmt.Sprintf("tasks/%d", task.ID)
	audioRel := filepath.Join(taskDirRel, "source.mp3")
	coverRel := filepath.Join(taskDirRel, "cover.jpg")
	return p.finishSourceMediaExtraction(ctx, &task, setting, videoRel, audioRel, coverRel)
}

// AttachWhiteModelVideo 绑定「换人物」模式上传的白模参考视频（不执行语音转文字/洗稿分析，直接作为 Seedance 视频1参考）。
func (p *Pipeline) AttachWhiteModelVideo(ctx context.Context, taskID uint64, videoRel, originalName string) (*model.Task, error) {
	var task model.Task
	if err := p.DB.First(&task, taskID).Error; err != nil {
		return nil, err
	}
	oldVideoPath := strings.TrimSpace(task.SourceVideoPath)

	task.Mode = model.TaskModeSwap
	task.SourceType = "white_model"
	task.SourceTitle = originalName
	if task.Title == "" || strings.HasPrefix(task.Title, "新换人物任务") || strings.HasPrefix(task.Title, "新洗稿任务") {
		task.Title = truncateRunes(strings.TrimSuffix(originalName, filepath.Ext(originalName)), 32)
	}
	task.SourceVideoPath = videoRel
	task.UseReferenceVideo = true
	task.UseSourceAudioRef = false
	task.ErrorMessage = ""

	if info, err := p.Media.Probe(ctx, p.AbsPath(videoRel)); err == nil && info.DurationSec > 0 {
		task.SourceDurationSec = math.Round(info.DurationSec*10) / 10
	}
	coverRel := fmt.Sprintf("tasks/%d/cover.jpg", task.ID)
	if err := p.Media.ExtractFrame(ctx, p.AbsPath(videoRel), p.AbsPath(coverRel), false); err == nil {
		task.SourceCoverPath = coverRel
	}

	task.Status = "extracted"
	if task.SourceDurationSec > 0 {
		task.StepMessage = fmt.Sprintf("白模参考视频已上传（时长 %.1fs），请手动填写剧本文案并选择人物形象", task.SourceDurationSec)
	} else {
		task.StepMessage = "白模参考视频已上传，请手动填写剧本文案并选择人物形象"
	}

	if setting, err := p.GetSetting(); err == nil {
		if strings.TrimSpace(task.SeedancePrompt) == "" && strings.TrimSpace(task.RewrittenText) != "" {
			task.SeedancePrompt = p.BuildSeedancePrompt(setting, task)
		}
	}

	if err := p.DB.Save(&task).Error; err != nil {
		return nil, err
	}
	if oldVideoPath != "" && oldVideoPath != videoRel {
		_ = os.Remove(p.AbsPath(oldVideoPath))
	}
	p.DecorateTask(&task)
	return &task, nil
}

func (p *Pipeline) finishSourceMediaExtraction(ctx context.Context, task *model.Task, setting model.AppSetting, videoRel, audioRel, coverRel string) (*model.Task, error) {
	if info, err := p.Media.Probe(ctx, p.AbsPath(videoRel)); err == nil && info.DurationSec > 0 {
		task.SourceDurationSec = math.Round(info.DurationSec*10) / 10
	}
	if task.SourceCoverPath == "" {
		if err := p.Media.ExtractFrame(ctx, p.AbsPath(videoRel), p.AbsPath(coverRel), false); err == nil {
			task.SourceCoverPath = coverRel
		}
	}

	// 如果前面音画分离兜底已经生成了 audioRel，直接复用；否则从视频抽离音轨（若原视频确实完全无声，不阻塞视觉拆解）
	hasAudio := task.SourceAudioPath != ""
	if !hasAudio && p.Media.HasAudioStream(ctx, p.AbsPath(videoRel)) {
		task.StepMessage = "正在通过 FFmpeg 抽离语音轨道..."
		_ = p.DB.Save(task).Error
		if err := p.Media.ExtractAudio(ctx, p.AbsPath(videoRel), p.AbsPath(audioRel)); err != nil {
			task.Status = "failed"
			task.ErrorMessage = err.Error()
			task.StepMessage = "抽离音频失败"
			_ = p.DB.Save(task).Error
			p.DecorateTask(task)
			return task, err
		}
		task.SourceAudioPath = audioRel
		hasAudio = true
	}

	if hasAudio {
		p.runAutoASRAndTone(ctx, task, setting, task.SourceAudioPath)
	} else {
		task.Status = "extracted"
		task.StepMessage = "视频已下载，但未检测到可用音轨（原视频可能无声），可直接粘贴逐字稿继续洗稿"
	}

	if task.Status != "failed" {
		task.Status = "extracted"
	}
	// 顺带自动尝试视觉动作分镜拆解（非阻塞容错：若未配视觉模型或失败不影响视频提取成功）
	_ = p.analyzeVisualIntoTask(ctx, task, setting)
	_ = p.DB.Save(task).Error
	p.DecorateTask(task)
	return task, nil
}

func (p *Pipeline) runAutoASRAndTone(ctx context.Context, task *model.Task, setting model.AppSetting, audioRel string) {
	speechClient, _ := p.SpeechClient(setting)
	if speechClient != nil && speechClient.HasASRCredentials() {
		task.StepMessage = "正在调用火山语音识别转写文案..."
		_ = p.DB.Save(task).Error
		transcript, utterances, asrErr := speechClient.TranscribeFile(ctx, p.AbsPath(audioRel), p.PublicFileURL(setting, audioRel))
		if asrErr != nil {
			task.Status = "extracted"
			task.StepMessage = "视频和音轨已提取，但语音转文字失败（可重试或手动修改）"
			task.ErrorMessage = asrErr.Error()
			return
		}
		task.Transcript = transcript
		if uBytes, err := json.Marshal(utterances); err == nil {
			task.UtterancesJSON = string(uBytes)
		}
		_ = p.analyzeToneIntoTask(ctx, task, setting, utterances)
	} else {
		task.Status = "extracted"
		task.StepMessage = "视频和音轨已提取（尚未配置火山语音密钥，请在配置页填入后点击「语音转文字」，或直接粘贴原逐字稿）"
	}
}

// TranscribeAndAnalyze 单独执行或重跑「语音转文字 + 语气节奏分析」。
func (p *Pipeline) TranscribeAndAnalyze(ctx context.Context, taskID uint64, skipASR bool) (*model.Task, error) {
	var task model.Task
	if err := p.DB.First(&task, taskID).Error; err != nil {
		return nil, err
	}
	setting, err := p.GetSetting()
	if err != nil {
		return nil, err
	}

	var utterances []model.Utterance
	if task.UtterancesJSON != "" {
		_ = json.Unmarshal([]byte(task.UtterancesJSON), &utterances)
	}

	if !skipASR {
		if task.SourceAudioPath == "" {
			return nil, fmt.Errorf("当前任务还没有源音频，请先解析抖音链接或上传原视频")
		}
		speechClient, err := p.SpeechClient(setting)
		if err != nil {
			return nil, err
		}
		task.StepMessage = "正在调用火山 ASR 语音转文字..."
		_ = p.DB.Save(&task).Error
		transcript, utts, err := speechClient.TranscribeFile(ctx, p.AbsPath(task.SourceAudioPath), p.PublicFileURL(setting, task.SourceAudioPath))
		if err != nil {
			task.ErrorMessage = err.Error()
			task.StepMessage = "语音转文字失败"
			_ = p.DB.Save(&task).Error
			return nil, err
		}
		task.Transcript = transcript
		utterances = utts
		if b, err := json.Marshal(utts); err == nil {
			task.UtterancesJSON = string(b)
		}
	}

	if strings.TrimSpace(task.Transcript) == "" {
		return nil, fmt.Errorf("文案为空，无法分析语气风格")
	}

	if err := p.analyzeToneIntoTask(ctx, &task, setting, utterances); err != nil {
		task.ErrorMessage = err.Error()
		_ = p.DB.Save(&task).Error
		return nil, err
	}

	task.ErrorMessage = ""
	task.Status = "extracted"
	task.StepMessage = "文案提取与语气分析已完成"
	_ = p.DB.Save(&task).Error
	p.DecorateTask(&task)
	return &task, nil
}

func (p *Pipeline) analyzeToneIntoTask(ctx context.Context, task *model.Task, setting model.AppSetting, utterances []model.Utterance) error {
	ark, err := p.ArkClient(setting)
	if err != nil || ark.APIKey == "" {
		return nil
	}
	task.StepMessage = "正在用豆包大模型分析原视频说话语气与节奏..."
	_ = p.DB.Save(task).Error

	analysis, err := ark.AnalyzeTone(ctx, setting.LLMModel, setting.ToneAnalysisPrompt, task.Transcript, task.SourceDurationSec, utterances)
	if err != nil {
		return err
	}
	if b, err := json.Marshal(analysis); err == nil {
		task.ToneAnalysisJSON = string(b)
	}
	task.ToneNotes = formatToneNotes(analysis)
	return nil
}

func formatToneNotes(a model.ToneAnalysis) string {
	parts := make([]string, 0, 5)
	if a.Emotion != "" {
		parts = append(parts, "情绪基调："+a.Emotion)
	}
	if a.ToneStyle != "" {
		parts = append(parts, "语气特点："+a.ToneStyle)
	}
	if a.Pacing != "" {
		parts = append(parts, "语速节奏："+a.Pacing)
	}
	if a.GestureCues != "" {
		parts = append(parts, "画面与动作："+a.GestureCues)
	}
	if a.SeedanceToneDirectives != "" {
		parts = append(parts, "导演指令："+a.SeedanceToneDirectives)
	}
	return strings.Join(parts, "\n")
}

// AnalyzeVisualStoryboard 使用 FFmpeg 抽原视频关键帧 + 豆包视觉大模型拆解秒级动作/运镜/表情分镜（替代上传真人原视频）。
func (p *Pipeline) AnalyzeVisualStoryboard(ctx context.Context, taskID uint64) (*model.Task, error) {
	var task model.Task
	if err := p.DB.First(&task, taskID).Error; err != nil {
		return nil, err
	}
	if strings.TrimSpace(task.SourceVideoPath) == "" {
		return nil, fmt.Errorf("当前任务还没有原视频，请先解析抖音链接或上传参考视频")
	}
	setting, err := p.GetSetting()
	if err != nil {
		return nil, err
	}
	if err := p.analyzeVisualIntoTask(ctx, &task, setting); err != nil {
		task.ErrorMessage = err.Error()
		task.StepMessage = "原视频画面动作拆解失败"
		_ = p.DB.Save(&task).Error
		return nil, err
	}
	task.ErrorMessage = ""
	task.StepMessage = "已完成原视频画面与秒级动作分镜拆解"
	_ = p.DB.Save(&task).Error
	p.DecorateTask(&task)
	return &task, nil
}

func (p *Pipeline) analyzeVisualIntoTask(ctx context.Context, task *model.Task, setting model.AppSetting) error {
	if strings.TrimSpace(task.SourceVideoPath) == "" {
		return nil
	}
	ark, err := p.ArkClient(setting)
	if err != nil || ark.APIKey == "" {
		return fmt.Errorf("请先在系统配置填写火山方舟 API Key")
	}
	visionModel := strings.TrimSpace(setting.VisionModel)
	if visionModel == "" {
		visionModel = strings.TrimSpace(setting.LLMModel)
	}
	if visionModel == "" {
		visionModel = model.DefaultVisionModel
	}

	task.StepMessage = "正在抽取原视频关键帧并用豆包视觉模型拆解动作分镜..."
	_ = p.DB.Save(task).Error

	kfDir := p.AbsPath(fmt.Sprintf("tasks/%d/keyframes", task.ID))
	frames, err := p.Media.ExtractKeyframes(ctx, p.AbsPath(task.SourceVideoPath), kfDir, 8)
	if err != nil {
		return err
	}
	inputs := make([]volcengine.VideoKeyframeInput, 0, len(frames))
	for _, f := range frames {
		inputs = append(inputs, volcengine.VideoKeyframeInput{
			TimeSec: f.TimeSec,
			Path:    f.Path,
		})
	}

	analysis, err := ark.AnalyzeVideoKeyframes(ctx, visionModel, setting.VisualAnalysisPrompt, inputs, task.SourceDurationSec, task.Transcript)
	if err != nil {
		return err
	}
	if b, err := json.Marshal(analysis); err == nil {
		task.VisualAnalysisJSON = string(b)
	}
	task.VisualNotes = formatVisualNotes(analysis)
	return nil
}

func formatVisualNotes(v model.VisualAnalysis) string {
	parts := make([]string, 0, 5)
	if v.SceneLighting != "" {
		parts = append(parts, "构图与光线："+v.SceneLighting)
	}
	if v.CameraMovement != "" {
		parts = append(parts, "景别与运镜："+v.CameraMovement)
	}
	if v.ExpressionStyle != "" {
		parts = append(parts, "微表情风格："+v.ExpressionStyle)
	}
	if v.GestureTimeline != "" {
		parts = append(parts, "秒级动作分镜："+v.GestureTimeline)
	}
	if v.VisualPromptSnippet != "" {
		parts = append(parts, "视觉导演指令："+v.VisualPromptSnippet)
	}
	return strings.Join(parts, "\n")
}

// RewriteCopy 基于原逐字稿 + 语气分析执行洗稿改写，并自动生成一版初始 Seedance 提示词。
func (p *Pipeline) RewriteCopy(ctx context.Context, taskID uint64, customPrompt string) (*model.Task, error) {
	var task model.Task
	if err := p.DB.First(&task, taskID).Error; err != nil {
		return nil, err
	}
	if strings.TrimSpace(task.Transcript) == "" {
		return nil, fmt.Errorf("请先提取或输入原视频文案")
	}
	setting, err := p.GetSetting()
	if err != nil {
		return nil, err
	}
	if task.Mode == model.TaskModeSwap {
		if strings.TrimSpace(task.SourceVideoPath) == "" {
			return nil, fmt.Errorf("换人物模式请先上传白模参考视频（作为视频1驱动动作与运镜）")
		}
		_, tosErr := p.TOSClient(setting)
		if tosErr != nil && strings.TrimSpace(setting.PublicMediaBaseURL) == "" {
			return nil, fmt.Errorf("换人物模式需要将白模视频作为视频1传给 Seedance，请先在「系统配置」填写火山 TOS 私有桶（推荐）或公网媒体基址")
		}
	}
	ark, err := p.ArkClient(setting)
	if err != nil {
		return nil, err
	}

	task.Status = "rewriting"
	task.StepMessage = "正在进行 AI 爆款洗稿改写..."
	task.ErrorMessage = ""
	_ = p.DB.Save(&task).Error

	rewritten, err := ark.RewriteScript(ctx, setting.LLMModel, setting.RewritePrompt, task.Transcript, task.ToneNotes, customPrompt)
	if err != nil {
		task.Status = "extracted"
		task.ErrorMessage = err.Error()
		task.StepMessage = "文案改写失败"
		_ = p.DB.Save(&task).Error
		return nil, err
	}

	task.RewritePromptUsed = strings.TrimSpace(customPrompt)
	task.RewrittenText = rewritten
	task.SeedancePrompt = p.BuildSeedancePrompt(setting, task)
	task.Status = "extracted"
	task.StepMessage = "文案改写完成，已同步更新 Seedance 提示词草稿"
	_ = p.DB.Save(&task).Error
	p.DecorateTask(&task)
	return &task, nil
}

// GenerateTitleAndHashtags 生成爆款标题与话题标签。
func (p *Pipeline) GenerateTitleAndHashtags(ctx context.Context, taskID uint64) (*model.Task, error) {
	var task model.Task
	if err := p.DB.First(&task, taskID).Error; err != nil {
		return nil, err
	}
	sourceText := strings.TrimSpace(task.RewrittenText)
	if sourceText == "" {
		sourceText = strings.TrimSpace(task.Transcript)
	}
	if sourceText == "" {
		return nil, fmt.Errorf("请先准备文案内容")
	}
	setting, err := p.GetSetting()
	if err != nil {
		return nil, err
	}
	if task.Mode == model.TaskModeSwap {
		if strings.TrimSpace(task.SourceVideoPath) == "" {
			return nil, fmt.Errorf("换人物模式请先上传白模参考视频（作为视频1驱动动作与运镜）")
		}
		_, tosErr := p.TOSClient(setting)
		if tosErr != nil && strings.TrimSpace(setting.PublicMediaBaseURL) == "" {
			return nil, fmt.Errorf("换人物模式需要将白模视频作为视频1传给 Seedance，请先在「系统配置」填写火山 TOS 私有桶（推荐）或公网媒体基址")
		}
	}
	ark, err := p.ArkClient(setting)
	if err != nil {
		return nil, err
	}

	title, tags, err := ark.GenerateTitleAndHashtags(ctx, setting.LLMModel, setting.TitlePrompt, sourceText)
	if err != nil {
		return nil, err
	}
	task.GeneratedTitle = title
	task.GeneratedHashtags = strings.Join(tags, " ")
	task.StepMessage = "已生成推荐标题和话题"
	_ = p.DB.Save(&task).Error
	p.DecorateTask(&task)
	return &task, nil
}

// BuildSeedancePrompt 根据系统模板、原视频语气分析、音色描述和改写文案组装最终 Seedance 提示词。
func (p *Pipeline) BuildSeedancePrompt(setting model.AppSetting, task model.Task) string {
	return p.buildPromptForScript(setting, task, "", "")
}

func (p *Pipeline) buildPromptForScript(setting model.AppSetting, task model.Task, scriptOverride, cameraOverride string) string {
	isSwap := task.Mode == model.TaskModeSwap
	var tpl string
	if isSwap {
		tpl = strings.TrimSpace(setting.SwapSeedancePromptTemplate)
		if tpl == "" {
			tpl = model.DefaultSwapSeedancePrompt
		}
	} else {
		tpl = strings.TrimSpace(setting.SeedancePromptTemplate)
		if tpl == "" {
			tpl = model.DefaultSeedancePrompt
		}
	}

	var analysis model.ToneAnalysis
	if task.ToneAnalysisJSON != "" {
		_ = json.Unmarshal([]byte(task.ToneAnalysisJSON), &analysis)
	}

	toneDirectives := analysis.SeedanceToneDirectives
	if toneDirectives == "" {
		toneDirectives = strings.TrimSpace(task.ToneNotes)
	}
	if toneDirectives == "" {
		if isSwap {
			toneDirectives = "语气自然流畅、情绪贴合台词内容，语速与视频1的肢体动作节奏同步"
		} else {
			toneDirectives = "语气温和自然、像朋友面对面聊天，重音清晰有感染力"
		}
	}

	emotion := analysis.Emotion
	if emotion == "" {
		emotion = "真诚自然"
	}
	pacing := analysis.Pacing
	if pacing == "" {
		pacing = "节奏紧凑有气口，不急不缓"
	}
	gestures := analysis.GestureCues
	if gestures == "" {
		gestures = "眼神直视镜头，配合语义有轻微点头和自然手势"
	}
	cameraStyle := strings.TrimSpace(cameraOverride)
	if cameraStyle == "" {
		cameraStyle = strings.TrimSpace(task.CameraStyle)
	}
	if cameraStyle == "" {
		if isSwap {
			cameraStyle = "跟随视频1的景别与运镜节奏，写实自然电影感画质"
		} else {
			cameraStyle = "固定中近景口播镜头，人物居中构图"
		}
	}
	script := strings.TrimSpace(scriptOverride)
	if script == "" {
		script = strings.TrimSpace(task.RewrittenText)
	}
	if script == "" {
		script = strings.TrimSpace(task.Transcript)
	}

	voiceDesc := "清晰自然的人声"
	if task.VoiceID > 0 {
		var vp model.VoiceProfile
		if err := p.DB.First(&vp, task.VoiceID).Error; err == nil {
			if strings.TrimSpace(vp.ToneSummary) != "" {
				voiceDesc = vp.ToneSummary
			} else if strings.TrimSpace(vp.Description) != "" {
				voiceDesc = vp.Description
			}
		}
	}

	visualStoryboard := strings.TrimSpace(task.VisualNotes)
	if visualStoryboard == "" && task.VisualAnalysisJSON != "" {
		var va model.VisualAnalysis
		if json.Unmarshal([]byte(task.VisualAnalysisJSON), &va) == nil {
			if va.VisualPromptSnippet != "" {
				visualStoryboard = va.VisualPromptSnippet
			} else {
				visualStoryboard = formatVisualNotes(va)
			}
		}
	}
	if visualStoryboard == "" {
		visualStoryboard = "人物正对镜头自然讲述，配合语义适时点头与轻幅手势强调重点"
	}

	hasBackground := strings.TrimSpace(task.BackgroundImagePath) != ""
	var backgroundDirective string
	if isSwap {
		if hasBackground {
			backgroundDirective = "拍摄场景、背景环境布局、空间景深与整体光影氛围严格参考图片2，替换视频1原有的白模/纯色背景，将图片1的人物自然置身于图片2的场景中，人物边缘与环境光影、色温和谐融合"
		} else {
			backgroundDirective = "场景背景与空间结构自然承接视频1的环境氛围（若视频1为纯色白模棚拍底，则生成干净自然的实景环境），保持人物与环境光影统一"
		}
	} else {
		if hasBackground {
			backgroundDirective = "拍摄场景、背景环境布局、空间景深与整体光影氛围严格参考图片2，忽略图片1原有背景，将图片1的人物自然置身于图片2的场景中，人物边缘与环境光影、色温和谐融合"
		} else {
			backgroundDirective = "环境背景与光影风格延续图片1的画面基调，保持背景干净自然"
		}
	}

	replacer := strings.NewReplacer(
		"{{background_directive}}", backgroundDirective,
		"{{tone_directives}}", toneDirectives,
		"{{emotion}}", emotion,
		"{{pacing}}", pacing,
		"{{gesture_cues}}", gestures,
		"{{camera_style}}", cameraStyle,
		"{{script}}", script,
		"{{voice_description}}", voiceDesc,
		"{{visual_storyboard}}", visualStoryboard,
	)
	rendered := replacer.Replace(tpl)
	// 兼容老数据库中未包含 {{background_directive}} 且未显式提及图片2的自定义模板
	if hasBackground && !strings.Contains(tpl, "{{background_directive}}") && !strings.Contains(rendered, "图片2") {
		legacyLead := "人物外貌、服装与环境光影严格保持图片1的一致性"
		if strings.Contains(rendered, legacyLead) {
			rendered = strings.Replace(
				rendered,
				legacyLead,
				"出镜人物的外貌、五官、发型与服装严格保持图片1的一致性；"+backgroundDirective,
				1,
			)
		} else {
			rendered = rendered + "\n【背景场景参考】" + backgroundDirective + "。"
		}
	}
	// 兼容老数据库中未包含 {{visual_storyboard}} 占位符的已保存模板：洗稿模式下若有视觉分镜结果则自动附带
	if !isSwap && !strings.Contains(tpl, "{{visual_storyboard}}") && strings.TrimSpace(task.VisualNotes) != "" {
		rendered = rendered + "\n【画面与秒级动作分镜】\n" + strings.TrimSpace(task.VisualNotes)
	}
	return rendered
}

// PlanSegments 按原视频语速和自然标点将长口播文案智能拆分为若干 ≤15 秒的片段，供预览微调与逐段生成。
func (p *Pipeline) PlanSegments(taskID uint64) ([]model.ScriptSegment, error) {
	var task model.Task
	if err := p.DB.First(&task, taskID).Error; err != nil {
		return nil, err
	}
	setting, err := p.GetSetting()
	if err != nil {
		return nil, err
	}
	segs := p.computeSegments(setting, task)
	if b, err := json.Marshal(segs); err == nil {
		task.SegmentsJSON = string(b)
		_ = p.DB.Save(&task).Error
	}
	return segs, nil
}

func (p *Pipeline) computeSegments(setting model.AppSetting, task model.Task) []model.ScriptSegment {
	script := strings.TrimSpace(task.RewrittenText)
	if script == "" {
		script = strings.TrimSpace(task.Transcript)
	}
	if script == "" {
		return nil
	}

	cps := 4.0
	var analysis model.ToneAnalysis
	if task.ToneAnalysisJSON != "" && json.Unmarshal([]byte(task.ToneAnalysisJSON), &analysis) == nil && analysis.SpeechRateCPS >= 2.2 && analysis.SpeechRateCPS <= 6.5 {
		cps = analysis.SpeechRateCPS
	}

	maxAllowed := maxModelDurationSec(task.SeedanceModel, setting.SeedanceModel)
	targetSec := task.SegmentDurationSec
	if targetSec < 5 {
		targetSec = 11
	}
	if targetSec > maxAllowed-2 {
		targetSec = maxAllowed - 2
	}
	if targetSec < 5 {
		targetSec = 5
	}

	chunks := SplitScriptByCadence(script, cps, targetSec, maxAllowed-1)
	baseCam := strings.TrimSpace(task.CameraStyle)
	if baseCam == "" {
		baseCam = "固定中近景口播镜头，人物居中构图"
	}

	out := make([]model.ScriptSegment, 0, len(chunks))
	for i, text := range chunks {
		dur := estimateSegmentDuration(text, cps, 4, maxAllowed)
		camHint := baseCam
		if task.StitchStrategy != "dual_anchor" && len(chunks) > 1 {
			if i%2 == 1 {
				camHint = baseCam + "（略微推进的中近景景别，模拟爆款口播自然跳切）"
			} else {
				camHint = baseCam + "（标准中景构图）"
			}
		}
		out = append(out, model.ScriptSegment{
			Index:       i + 1,
			Text:        text,
			DurationSec: dur,
			CameraHint:  camHint,
			Prompt:      p.buildPromptForScript(setting, task, text, camHint),
		})
	}
	return out
}

func maxModelDurationSec(taskModel, settingModel string) int {
	m := strings.ToLower(strings.TrimSpace(taskModel))
	if m == "" {
		m = strings.ToLower(strings.TrimSpace(settingModel))
	}
	if strings.Contains(m, "2-5") || strings.Contains(m, "2-6") || strings.Contains(m, "2.5") || strings.Contains(m, "2.6") {
		return 30
	}
	return 15
}

func estimateSegmentDuration(text string, cps float64, minSec, maxSec int) int {
	if cps <= 0 {
		cps = 4.0
	}
	n := countSpokenRunes(text)
	// 预留 1.5 秒呼吸气口与起止自然过渡
	est := int(math.Ceil(float64(n)/cps + 1.5))
	if est < minSec {
		return minSec
	}
	if est > maxSec {
		return maxSec
	}
	return est
}

func countSpokenRunes(s string) int {
	n := 0
	for _, r := range s {
		if r == ' ' || r == '\n' || r == '\t' || r == '\r' {
			continue
		}
		n++
	}
	return n
}

// SplitScriptByCadence 按自然标点和目标语速把长文案切分为多段（尽量不在句子中间硬切）。
func SplitScriptByCadence(script string, cps float64, targetSec, hardMaxSec int) []string {
	script = strings.TrimSpace(script)
	if script == "" {
		return nil
	}
	if cps <= 0 {
		cps = 4.0
	}
	targetChars := int(math.Round(cps * float64(targetSec)))
	hardMaxChars := int(math.Round(cps * float64(hardMaxSec)))
	if targetChars < 16 {
		targetChars = 16
	}
	if hardMaxChars < targetChars+6 {
		hardMaxChars = targetChars + 6
	}

	if countSpokenRunes(script) <= hardMaxChars {
		return []string{script}
	}

	sentences := splitIntoClauses(script, "。！？!?\n；;")
	var expanded []string
	for _, s := range sentences {
		if countSpokenRunes(s) <= hardMaxChars {
			expanded = append(expanded, s)
			continue
		}
		// 单句过长时按逗号二次切分
		subClauses := splitIntoClauses(s, "，,、")
		for _, sub := range subClauses {
			if countSpokenRunes(sub) <= hardMaxChars {
				expanded = append(expanded, sub)
			} else {
				runes := []rune(sub)
				for len(runes) > 0 {
					end := hardMaxChars
					if end > len(runes) {
						end = len(runes)
					}
					expanded = append(expanded, string(runes[:end]))
					runes = runes[end:]
				}
			}
		}
	}

	var result []string
	var cur strings.Builder
	curLen := 0
	for _, clause := range expanded {
		cLen := countSpokenRunes(clause)
		if curLen > 0 && curLen+cLen > hardMaxChars {
			result = append(result, strings.TrimSpace(cur.String()))
			cur.Reset()
			curLen = 0
		}
		cur.WriteString(clause)
		curLen += cLen
		if curLen >= targetChars {
			result = append(result, strings.TrimSpace(cur.String()))
			cur.Reset()
			curLen = 0
		}
	}
	if cur.Len() > 0 {
		rem := strings.TrimSpace(cur.String())
		// 如果最后尾巴太短（少于 12 字）且合并后不超硬上限，并入前一段更自然
		if len(result) > 0 && countSpokenRunes(rem) < 12 && countSpokenRunes(result[len(result)-1])+countSpokenRunes(rem) <= hardMaxChars+4 {
			result[len(result)-1] += rem
		} else {
			result = append(result, rem)
		}
	}
	return result
}

func splitIntoClauses(s, delims string) []string {
	var out []string
	var cur strings.Builder
	for _, r := range s {
		cur.WriteRune(r)
		if strings.ContainsRune(delims, r) {
			if seg := strings.TrimSpace(cur.String()); seg != "" {
				out = append(out, seg)
			}
			cur.Reset()
		}
	}
	if seg := strings.TrimSpace(cur.String()); seg != "" {
		out = append(out, seg)
	}
	return out
}

// SynthesizeAudio 生成口播音频（当 audio_mode=tts_synth 时调用火山 MegaTTS；否则使用音色样本直连参考）。
func (p *Pipeline) SynthesizeAudio(ctx context.Context, taskID uint64) (*model.Task, error) {
	var task model.Task
	if err := p.DB.First(&task, taskID).Error; err != nil {
		return nil, err
	}
	if task.VoiceID == 0 {
		return nil, fmt.Errorf("请先选择一个音色")
	}
	var vp model.VoiceProfile
	if err := p.DB.First(&vp, task.VoiceID).Error; err != nil {
		return nil, fmt.Errorf("所选音色不存在")
	}
	script := strings.TrimSpace(task.RewrittenText)
	if script == "" {
		script = strings.TrimSpace(task.Transcript)
	}
	if script == "" {
		return nil, fmt.Errorf("请先准备口播文案")
	}

	setting, err := p.GetSetting()
	if err != nil {
		return nil, err
	}
	speech, err := p.SpeechClient(setting)
	if err != nil {
		return nil, err
	}

	outRel := fmt.Sprintf("tasks/%d/tts_%d.mp3", task.ID, time.Now().Unix())
	task.Status = "synthesizing_audio"
	task.StepMessage = "正在调用火山声音复刻 TTS 合成口播音频..."
	task.ErrorMessage = ""
	_ = p.DB.Save(&task).Error

	if err := speech.SynthesizeTTS(ctx, vp.VolcSpeakerID, script, task.SpeechRate, p.AbsPath(outRel)); err != nil {
		task.Status = "extracted"
		task.ErrorMessage = err.Error()
		task.StepMessage = "TTS 音频合成失败"
		_ = p.DB.Save(&task).Error
		return nil, err
	}

	task.GeneratedAudioPath = outRel
	if info, err := p.Media.Probe(ctx, p.AbsPath(outRel)); err == nil {
		task.GeneratedAudioDurationSec = math.Round(info.DurationSec*10) / 10
	}
	task.Status = "extracted"
	task.StepMessage = "口播音频合成完成"
	_ = p.DB.Save(&task).Error
	p.DecorateTask(&task)
	return &task, nil
}

// StartSeedanceGeneration 异步启动 Seedance 视频生成，并保存一份 PromptRun 版本快照用于持续对比调优。
func (p *Pipeline) StartSeedanceGeneration(taskID uint64, overridePrompt, overrideModel string) (*model.PromptRun, error) {
	var task model.Task
	if err := p.DB.First(&task, taskID).Error; err != nil {
		return nil, err
	}
	if task.AvatarID == 0 {
		return nil, fmt.Errorf("请先选择一位数字人/形象图片")
	}
	var avatar model.Avatar
	if err := p.DB.First(&avatar, task.AvatarID).Error; err != nil {
		return nil, fmt.Errorf("所选形象图片不存在")
	}
	if avatar.AssetStatus == "uploading" || avatar.AssetStatus == "processing" {
		return nil, fmt.Errorf("所选形象正在上传/审核入库火山方舟人像库，请稍候片刻待状态变为「已入库」后再发起生成")
	}

	setting, err := p.GetSetting()
	if err != nil {
		return nil, err
	}
	if task.Mode == model.TaskModeSwap {
		if strings.TrimSpace(task.SourceVideoPath) == "" {
			return nil, fmt.Errorf("换人物模式请先上传白模参考视频（作为视频1驱动动作与运镜）")
		}
		_, tosErr := p.TOSClient(setting)
		if tosErr != nil && strings.TrimSpace(setting.PublicMediaBaseURL) == "" {
			return nil, fmt.Errorf("换人物模式需要将白模视频作为视频1传给 Seedance，请先在「系统配置」填写火山 TOS 私有桶（推荐）或公网媒体基址")
		}
	}
	ark, err := p.ArkClient(setting)
	if err != nil {
		return nil, err
	}
	if ark.APIKey == "" {
		return nil, fmt.Errorf("请先在「系统配置」中填写火山方舟 API Key")
	}

	prompt := strings.TrimSpace(overridePrompt)
	if prompt == "" {
		prompt = strings.TrimSpace(task.SeedancePrompt)
	}
	if prompt == "" {
		prompt = p.BuildSeedancePrompt(setting, task)
	}
	modelID := strings.TrimSpace(overrideModel)
	if modelID == "" {
		modelID = strings.TrimSpace(task.SeedanceModel)
	}
	if modelID == "" {
		modelID = strings.TrimSpace(setting.SeedanceModel)
	}
	if modelID == "" {
		modelID = model.DefaultSeedanceModel
	}
	ratio := strings.TrimSpace(task.VideoRatio)
	if ratio == "" {
		ratio = "9:16"
	}
	resolution := strings.TrimSpace(task.VideoResolution)
	if resolution == "" {
		resolution = "720p"
	}
	segDur := task.SegmentDurationSec
	if segDur < 4 || segDur > 30 {
		segDur = 10
	}

	var maxVer int
	p.DB.Model(&model.PromptRun{}).Where("task_id = ?", task.ID).Select("COALESCE(MAX(version), 0)").Scan(&maxVer)

	run := model.PromptRun{
		TaskID:              task.ID,
		Version:             maxVer + 1,
		Model:               modelID,
		Prompt:              prompt,
		ToneNotes:           task.ToneNotes,
		AudioMode:           task.AudioMode,
		AvatarID:            task.AvatarID,
		BackgroundImagePath: task.BackgroundImagePath,
		VoiceID:             task.VoiceID,
		Ratio:               ratio,
		DurationSec:         segDur,
		Status:              "running",
	}
	if err := p.DB.Create(&run).Error; err != nil {
		return nil, err
	}

	task.SeedancePrompt = prompt
	task.SeedanceModel = modelID
	task.Status = "generating_video"
	task.ErrorMessage = ""
	task.StepMessage = fmt.Sprintf("正在提交 Seedance 视频生成任务（Prompt v%d）...", run.Version)
	_ = p.DB.Save(&task).Error

	go p.executeSeedanceRun(task.ID, run.ID, setting, avatar, ark)
	p.DecoratePromptRun(&run)
	return &run, nil
}

func (p *Pipeline) executeSeedanceRun(taskID, runID uint64, setting model.AppSetting, avatar model.Avatar, ark *volcengine.ArkClient) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()

	var task model.Task
	var run model.PromptRun
	if err := p.DB.First(&task, taskID).Error; err != nil {
		return
	}
	if err := p.DB.First(&run, runID).Error; err != nil {
		return
	}

	failRun := func(err error) {
		slog.Error("Seedance 生成失败", "task_id", taskID, "run_id", runID, "error", err)
		run.Status = "failed"
		run.ErrorMessage = err.Error()
		_ = p.DB.Save(&run).Error
		task.Status = "failed"
		task.ErrorMessage = err.Error()
		task.StepMessage = fmt.Sprintf("Seedance 生成失败（Prompt v%d）", run.Version)
		_ = p.DB.Save(&task).Error
	}

	hasPublicBase := strings.TrimSpace(setting.PublicMediaBaseURL) != ""
	// 临时 trycloudflare 隧道跨境拉取极易超时/断流；对于本地小体积图片和音频（≤6MB），优先走 Base64 Data URI 直传北京方舟
	preferInlineMedia := !hasPublicBase || strings.Contains(strings.ToLower(setting.PublicMediaBaseURL), "trycloudflare.com")
	maxAllowed := maxModelDurationSec(run.Model, setting.SeedanceModel)

	// 换人物模式需要把白模视频片段传给 Seedance（video_url）：优先使用 TOS 私有桶临时预签名中转，任务结束自动清理
	var tosClient *volcengine.TOSClient
	if strings.TrimSpace(setting.TOSBucket) != "" {
		if tc, tErr := p.TOSClient(setting); tErr == nil {
			tosClient = tc
		}
	}
	var tempTOSKeys []string
	defer func() {
		if tosClient == nil || len(tempTOSKeys) == 0 {
			return
		}
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cleanCancel()
		for _, k := range tempTOSKeys {
			if err := tosClient.DeleteObject(cleanCtx, k); err != nil {
				slog.Warn("清理 Seedance 临时参考视频 TOS 对象失败", "key", k, "error", err)
			}
		}
	}()

	resolveInlineOrPublic := func(rel string) (localPath, pubURL string) {
		if rel == "" {
			return "", ""
		}
		abs := p.AbsPath(rel)
		if preferInlineMedia {
			if st, err := os.Stat(abs); err == nil && st.Size() <= 6*1024*1024 {
				return abs, ""
			}
		}
		return abs, p.PublicFileURL(setting, rel)
	}

	// 1. 准备全局音色参考音频（确保为 Seedance 兼容的标准 MP3/WAV 且 ≤14s）
	var voiceSampleRel string
	if task.VoiceID > 0 {
		var vp model.VoiceProfile
		if err := p.DB.First(&vp, task.VoiceID).Error; err == nil && vp.SamplePath != "" {
			sampleRel := vp.SamplePath
			ext := strings.ToLower(filepath.Ext(sampleRel))
			if (ext != ".mp3" && ext != ".wav") || vp.DurationSec > 14.5 {
				normRel := fmt.Sprintf("tasks/%d/runs/v%d_voice_ref.mp3", task.ID, run.Version)
				if err := p.Media.ConvertToMP3(ctx, p.AbsPath(sampleRel), p.AbsPath(normRel), 14.0); err == nil {
					sampleRel = normRel
				}
			}
			voiceSampleRel = sampleRel
		}
	}

	// 2. 准备每段执行计划（兼容：TTS 气口切分 / 全模态文案智能拆段 / 单段自定义 Prompt 调试）
	type segmentPlan struct {
		prompt        string
		durationSec   int
		audioRel      string
		refVideoStart float64
	}
	var plans []segmentPlan

	if task.AudioMode == "tts_synth" && task.GeneratedAudioPath != "" {
		segDirRel := fmt.Sprintf("tasks/%d/runs/v%d_audio_segs", task.ID, run.Version)
		target := run.DurationSec
		if target > maxAllowed-2 {
			target = maxAllowed - 2
		}
		audioSegs, err := p.Media.SplitAudioBySilence(ctx, p.AbsPath(task.GeneratedAudioPath), p.AbsPath(segDirRel), target, maxAllowed-1)
		if err != nil {
			failRun(fmt.Errorf("按静音气口切分口播音频失败: %w", err))
			return
		}
		for _, aseg := range audioSegs {
			rel, err := filepath.Rel(p.Cfg.DataDir, aseg.Path)
			if err != nil {
				continue
			}
			dur := int(math.Ceil(aseg.DurationSec))
			if dur < 4 {
				dur = 4
			}
			if dur > maxAllowed {
				dur = maxAllowed
			}
			plans = append(plans, segmentPlan{
				prompt:        run.Prompt,
				durationSec:   dur,
				audioRel:      rel,
				refVideoStart: aseg.StartSec,
			})
		}
	} else {
		// 优先使用用户已预览/微调的 SegmentsJSON；若为空且文案超出单段时长上限则自动按标点拆段
		var scriptSegs []model.ScriptSegment
		if strings.TrimSpace(task.SegmentsJSON) != "" {
			_ = json.Unmarshal([]byte(task.SegmentsJSON), &scriptSegs)
		}
		if len(scriptSegs) == 0 {
			scriptSegs = p.computeSegments(setting, task)
		}

		if len(scriptSegs) <= 1 {
			dur := run.DurationSec
			if dur < 4 {
				dur = 4
			}
			if dur > maxAllowed {
				dur = maxAllowed
			}
			plans = append(plans, segmentPlan{
				prompt:        run.Prompt,
				durationSec:   dur,
				audioRel:      voiceSampleRel,
				refVideoStart: 0,
			})
		} else {
			offsetSec := 0.0
			for _, seg := range scriptSegs {
				segPrompt := strings.TrimSpace(seg.Prompt)
				if segPrompt == "" {
					segPrompt = p.buildPromptForScript(setting, task, seg.Text, seg.CameraHint)
				}
				dur := seg.DurationSec
				if dur < 4 {
					dur = 4
				}
				if dur > maxAllowed {
					dur = maxAllowed
				}
				plans = append(plans, segmentPlan{
					prompt:        segPrompt,
					durationSec:   dur,
					audioRel:      voiceSampleRel,
					refVideoStart: offsetSec,
				})
				offsetSec += float64(dur)
			}
		}
	}

	if len(plans) == 0 {
		failRun(fmt.Errorf("未能构造有效的视频生成分段"))
		return
	}

	// 3. 准备原始高清形象图（图片1，始终锁定人物外貌与服装）
	// 优先使用已入库火山方舟人像库的 asset://asset-xxxxxx 协议，绕过真人明文图片隐私/肖像拦截
	var baseImageRef volcengine.SeedanceImageRef
	if _, assetURI := NormalizeAssetURI(avatar.VolcAssetURI); assetURI != "" && (avatar.AssetStatus == "active" || avatar.AssetStatus == "") {
		baseImageRef = volcengine.SeedanceImageRef{
			PublicURL: assetURI,
			Role:      "reference_image",
		}
	} else {
		baseImgPath, baseImgPub := resolveInlineOrPublic(avatar.FilePath)
		baseImageRef = volcengine.SeedanceImageRef{
			Path:      baseImgPath,
			PublicURL: baseImgPub,
			Role:      "reference_image",
		}
	}

	// 3.5 准备场景背景参考图（图片2，可选，用于替代原视频场景背景）
	var bgImageRef *volcengine.SeedanceImageRef
	if bgRel := strings.TrimSpace(task.BackgroundImagePath); bgRel != "" {
		if _, statErr := os.Stat(p.AbsPath(bgRel)); statErr == nil {
			bgPath, bgPub := resolveInlineOrPublic(bgRel)
			bgImageRef = &volcengine.SeedanceImageRef{
				Path:      bgPath,
				PublicURL: bgPub,
				Role:      "reference_image",
			}
		}
	}

	totalSegs := len(plans)
	clipRelPaths := make([]string, 0, totalSegs)
	remoteIDs := make([]string, 0, totalSegs)
	var prevLastFrameRef *volcengine.SeedanceImageRef

	for idx, plan := range plans {
		images := []volcengine.SeedanceImageRef{baseImageRef}
		segPrompt := plan.prompt

		// 有场景背景参考图时，固定挂载为 图片2
		if bgImageRef != nil {
			images = append(images, *bgImageRef)
			if !strings.Contains(segPrompt, "图片2") {
				segPrompt = "拍摄场景、背景环境布局与整体光影氛围严格参考图片2，忽略图片1原有背景，将图片1的人物自然置身于图片2的场景中，光影融合自然无抠图感。\n" + segPrompt
			}
		}

		// 末帧锚定连续续接：第 2 段起追加上一段末帧作为姿势/景别锚点
		// 无背景图时末帧为 图片2；有背景图时末帧为 图片3
		if task.StitchStrategy == "dual_anchor" && prevLastFrameRef != nil {
			images = append(images, *prevLastFrameRef)
			if bgImageRef != nil {
				segPrompt = fmt.Sprintf("首帧自然承接图片3的姿势与景别，人物外貌服装严格锁定图片1，拍摄背景与环境光影严格保持图片2的一致性。\n%s", segPrompt)
			} else {
				segPrompt = fmt.Sprintf("首帧自然承接图片2的姿势与景别，人物外貌服装严格锁定图片1。\n%s", segPrompt)
			}
		}

		// 全模态视频参考（视频1）：
		// - 洗稿模式（bleach）：因真人版权合规，不传入原视频画面，动作以文字分镜驱动、背景通过图片2参考；
		// - 换人物模式（swap）：传入本地上传的白模参考视频对应片段（≤14s）作为 视频1(reference_video)，优先经 TOS 私有桶预签名中转，未配 TOS 时回退公网媒体基址。
		var videos []volcengine.SeedanceVideoRef
		if task.Mode == model.TaskModeSwap && strings.TrimSpace(task.SourceVideoPath) != "" {
			refDur := float64(plan.durationSec)
			if refDur > 14 {
				refDur = 14
			}
			if refDur < 2 {
				refDur = 2
			}
			refStart := plan.refVideoStart
			if task.SourceDurationSec > 0 && refStart+2.5 >= task.SourceDurationSec {
				refStart = 0
			}
			refClipRel := fmt.Sprintf("tasks/%d/runs/v%d_ref_%02d.mp4", task.ID, run.Version, idx+1)
			refClipAbs := p.AbsPath(refClipRel)
			if err := p.Media.TrimVideoClip(ctx, p.AbsPath(task.SourceVideoPath), refClipAbs, refStart, refDur); err != nil {
				failRun(fmt.Errorf("裁剪白模参考视频片段失败: %w", err))
				return
			}

			var refVideoURL string
			if tosClient != nil {
				tempKey := fmt.Sprintf("video-bleach/ref-videos/task_%d_v%d_%02d_%s.mp4", task.ID, run.Version, idx+1, uuid.NewString()[:8])
				task.StepMessage = fmt.Sprintf("正在将白模参考视频（第 %d/%d 段）中转至 TOS...", idx+1, totalSegs)
				_ = p.DB.Save(&task).Error
				if err := tosClient.PutFile(ctx, tempKey, refClipAbs); err != nil {
					failRun(fmt.Errorf("上传白模参考视频到 TOS 失败: %w", err))
					return
				}
				tempTOSKeys = append(tempTOSKeys, tempKey)
				presigned, err := tosClient.PresignGetURL(tempKey, 60*time.Minute, false)
				if err != nil {
					failRun(fmt.Errorf("生成白模参考视频预签名链接失败: %w", err))
					return
				}
				refVideoURL = presigned
			} else if hasPublicBase {
				refVideoURL = p.PublicFileURL(setting, refClipRel)
			} else {
				failRun(fmt.Errorf("换人物模式缺少白模视频中转地址：请先在「系统配置」配置火山 TOS 存储桶或公网媒体基址"))
				return
			}

			videos = append(videos, volcengine.SeedanceVideoRef{
				PublicURL: refVideoURL,
				Role:      "reference_video",
			})
			if !strings.Contains(segPrompt, "视频1") {
				segPrompt = "将视频1中的白模主体精准替换为图片1的人物形象，人物的动作姿态、手势节奏与镜头运镜轨迹严格参考视频1。\n" + segPrompt
			}
		}

		// 全模态音频参考：
		// - 音频1：用户音色干声 / TTS 合成片段（锁死音色）
		// - 音频2（洗稿模式可选）：从抖音原视频分离的 MP3 片段（模仿原视频语气、节奏与背景音乐）
		// 注意：Seedance 2.0 要求所有 reference_audio 合计总时长 ≤ 15 秒（每段 2~15 秒），这里自动分配总预算 ≤ 14.0 秒！
		var audios []volcengine.SeedanceAudioRef
		wantSourceAudio := task.Mode != model.TaskModeSwap && task.UseSourceAudioRef && task.SourceAudioPath != ""
		usedAudioSec := 0.0

		if plan.audioRel != "" {
			aud1Rel := plan.audioRel
			aud1Info, _ := p.Media.Probe(ctx, p.AbsPath(aud1Rel))
			aud1Dur := aud1Info.DurationSec
			maxAud1 := 14.0
			if wantSourceAudio && task.AudioMode != "tts_synth" {
				// 双音频全参考模式：音色样本最多占 5.0 秒，把剩余 ~8.5-9.0 秒留给原视频音轨（语气 + BGM）
				maxAud1 = 5.0
			} else if wantSourceAudio {
				maxAud1 = 10.0
			}
			ext1 := strings.ToLower(filepath.Ext(aud1Rel))
			if (ext1 != ".mp3" && ext1 != ".wav") || aud1Dur > maxAud1+0.1 {
				trimmedRel := fmt.Sprintf("tasks/%d/runs/v%d_aud1_%02d.mp3", task.ID, run.Version, idx+1)
				if err := p.Media.TrimAudioToMP3(ctx, p.AbsPath(aud1Rel), p.AbsPath(trimmedRel), 0, maxAud1); err == nil {
					aud1Rel = trimmedRel
					if info, err := p.Media.Probe(ctx, p.AbsPath(trimmedRel)); err == nil && info.DurationSec > 0 {
						aud1Dur = info.DurationSec
					} else {
						aud1Dur = maxAud1
					}
				}
			}
			if aud1Dur <= 0 {
				aud1Dur = math.Min(maxAud1, 5.0)
			}
			usedAudioSec += aud1Dur
			audPath, audPub := resolveInlineOrPublic(aud1Rel)
			audios = append(audios, volcengine.SeedanceAudioRef{
				Path:      audPath,
				PublicURL: audPub,
				Role:      "reference_audio",
			})
		}

		if wantSourceAudio {
			budget := 14.0 - usedAudioSec
			if budget >= 2.2 {
				if budget > 13.5 {
					budget = 13.5
				}
				srcStart := plan.refVideoStart
				srcInfo, _ := p.Media.Probe(ctx, p.AbsPath(task.SourceAudioPath))
				if srcInfo.DurationSec > 0 && srcStart+2.5 >= srcInfo.DurationSec {
					srcStart = 0
				}
				aud2Rel := fmt.Sprintf("tasks/%d/runs/v%d_src_aud_%02d.mp3", task.ID, run.Version, idx+1)
				if err := p.Media.TrimAudioToMP3(ctx, p.AbsPath(task.SourceAudioPath), p.AbsPath(aud2Rel), srcStart, budget); err == nil {
					aud2Info, _ := p.Media.Probe(ctx, p.AbsPath(aud2Rel))
					if aud2Info.DurationSec >= 2.0 {
						aud2Path, aud2Pub := resolveInlineOrPublic(aud2Rel)
						audios = append(audios, volcengine.SeedanceAudioRef{
							Path:      aud2Path,
							PublicURL: aud2Pub,
							Role:      "reference_audio",
						})
					}
				}
			}
		}

		task.StepMessage = fmt.Sprintf("正在提交 Seedance（v%d · 第 %d/%d 段 · %ds）...", run.Version, idx+1, totalSegs, plan.durationSec)
		_ = p.DB.Save(&task).Error

		remoteID, err := ark.SubmitSeedanceTask(ctx, volcengine.SeedanceRequest{
			Model:         run.Model,
			Prompt:        segPrompt,
			Images:        images,
			Videos:        videos,
			Audios:        audios,
			Ratio:         run.Ratio,
			Resolution:    task.VideoResolution,
			DurationSec:   plan.durationSec,
			GenerateAudio: task.GenerateAudio,
			Watermark:     false,
		})
		if err != nil {
			failRun(err)
			return
		}
		remoteIDs = append(remoteIDs, remoteID)
		run.RemoteTaskID = strings.Join(remoteIDs, ",")
		_ = p.DB.Save(&run).Error

		st, err := ark.WaitSeedanceTask(ctx, remoteID, func(status string) {
			task.StepMessage = fmt.Sprintf("Seedance 生成中（v%d · 第 %d/%d 段 · 状态: %s）...", run.Version, idx+1, totalSegs, status)
			_ = p.DB.Save(&task).Error
		})
		if err != nil {
			failRun(err)
			return
		}

		clipRel := fmt.Sprintf("tasks/%d/runs/v%d_clip_%02d.mp4", task.ID, run.Version, idx+1)
		task.StepMessage = fmt.Sprintf("正在下载 Seedance 生成片段（%d/%d）...", idx+1, totalSegs)
		_ = p.DB.Save(&task).Error
		if err := ark.DownloadGeneratedVideo(ctx, st.VideoURL, p.AbsPath(clipRel)); err != nil {
			failRun(err)
			return
		}
		clipRelPaths = append(clipRelPaths, clipRel)
		run.RemoteVideoURL = st.VideoURL

		// 提取本段末帧供双图锚定策略使用
		if task.StitchStrategy == "dual_anchor" && idx+1 < totalSegs {
			lastFrameRel := fmt.Sprintf("tasks/%d/runs/v%d_frame_%02d.jpg", task.ID, run.Version, idx+1)
			if err := p.Media.ExtractFrame(ctx, p.AbsPath(clipRel), p.AbsPath(lastFrameRel), true); err == nil {
				framePath, framePub := resolveInlineOrPublic(lastFrameRel)
				prevLastFrameRef = &volcengine.SeedanceImageRef{
					Path:      framePath,
					PublicURL: framePub,
					Role:      "reference_image",
				}
			}
		}
	}

	finalRunRel := fmt.Sprintf("tasks/%d/runs/v%d_merged.mp4", task.ID, run.Version)
	absClips := make([]string, 0, len(clipRelPaths))
	for _, rel := range clipRelPaths {
		absClips = append(absClips, p.AbsPath(rel))
	}
	if totalSegs > 1 {
		task.StepMessage = fmt.Sprintf("正在用 FFmpeg 拼接 %d 个分段视频...", totalSegs)
		_ = p.DB.Save(&task).Error
	}
	if err := p.Media.ConcatVideos(ctx, absClips, p.AbsPath(finalRunRel)); err != nil {
		failRun(fmt.Errorf("拼接分段视频失败: %w", err))
		return
	}

	run.Status = "succeeded"
	run.VideoPath = finalRunRel
	_ = p.DB.Save(&run).Error

	if b, err := json.Marshal(remoteIDs); err == nil {
		task.SeedanceTaskIDsJSON = string(b)
	}
	if b, err := json.Marshal(clipRelPaths); err == nil {
		task.ClipPathsJSON = string(b)
	}
	task.RawVideoPath = finalRunRel
	task.FinalVideoPath = finalRunRel
	task.Status = "completed"
	task.StepMessage = fmt.Sprintf("Seedance 全模态视频生成完成（Prompt v%d · 共 %d 段）", run.Version, totalSegs)
	_ = p.DB.Save(&task).Error
}

// PostEditTask 使用 FFmpeg 对已生成的视频进行字幕烧录与可选 BGM 混音。
func (p *Pipeline) PostEditTask(ctx context.Context, taskID uint64) (*model.Task, error) {
	var task model.Task
	if err := p.DB.First(&task, taskID).Error; err != nil {
		return nil, err
	}
	if strings.TrimSpace(task.RawVideoPath) == "" {
		return nil, fmt.Errorf("请先调用 Seedance 生成基础视频")
	}

	task.Status = "editing"
	task.StepMessage = "正在通过 FFmpeg 合成字幕与后期画面..."
	task.ErrorMessage = ""
	_ = p.DB.Save(&task).Error

	var utterances []model.Utterance
	if task.UtterancesJSON != "" {
		_ = json.Unmarshal([]byte(task.UtterancesJSON), &utterances)
	}
	subText := strings.TrimSpace(task.RewrittenText)
	if subText == "" {
		subText = strings.TrimSpace(task.Transcript)
	}

	outRel := fmt.Sprintf("tasks/%d/final_%d.mp4", task.ID, time.Now().Unix())
	var bgmAbs string
	if strings.TrimSpace(task.BGMPath) != "" {
		bgmAbs = p.AbsPath(task.BGMPath)
	}

	err := p.Media.PostEdit(ctx, media.PostEditOptions{
		VideoPath:        p.AbsPath(task.RawVideoPath),
		OutPath:          p.AbsPath(outRel),
		EnableSubtitle:   task.EnableSubtitle,
		SubtitleText:     subText,
		Utterances:       utterances,
		SubtitleColor:    task.SubtitleColor,
		SubtitleFontSize: task.SubtitleFontSize,
		BGMPath:          bgmAbs,
		BGMVolume:        task.BGMVolume,
	})
	if err != nil {
		task.Status = "completed"
		task.ErrorMessage = err.Error()
		task.StepMessage = "后期剪辑失败"
		_ = p.DB.Save(&task).Error
		return nil, err
	}

	task.FinalVideoPath = outRel
	task.Status = "completed"
	task.StepMessage = "后期字幕与音频合成完成"
	_ = p.DB.Save(&task).Error
	p.DecorateTask(&task)
	return &task, nil
}

func truncateRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max]) + "..."
}

func EnsureSubdir(base, sub string) (string, error) {
	dir := filepath.Join(base, sub)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}
