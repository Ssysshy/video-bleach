package volcengine

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"video-bleach/apps/backend/internal/model"
)

type SpeechClient struct {
	BaseURL         string
	AppID           string
	AccessToken     string
	APIKey          string
	ASRResourceID   string
	CloneResourceID string
	TTSCluster      string
	HTTP            *http.Client
}

func NewSpeechClient(baseURL, appID, accessToken, apiKey, asrResID, cloneResID, ttsCluster string) *SpeechClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = model.DefaultSpeechBaseURL
	}
	if strings.TrimSpace(asrResID) == "" {
		asrResID = model.DefaultASRResourceID
	}
	if strings.TrimSpace(cloneResID) == "" {
		cloneResID = model.DefaultCloneResID
	}
	if strings.TrimSpace(ttsCluster) == "" {
		ttsCluster = model.DefaultTTSCluster
	}
	return &SpeechClient{
		BaseURL:         strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		AppID:           strings.TrimSpace(appID),
		AccessToken:     strings.TrimSpace(accessToken),
		APIKey:          strings.TrimSpace(apiKey),
		ASRResourceID:   strings.TrimSpace(asrResID),
		CloneResourceID: strings.TrimSpace(cloneResID),
		TTSCluster:      strings.TrimSpace(ttsCluster),
		HTTP:            &http.Client{Timeout: 90 * time.Second},
	}
}

func (c *SpeechClient) HasASRCredentials() bool {
	return c.APIKey != "" || (c.AppID != "" && c.AccessToken != "")
}

func (c *SpeechClient) HasTTSCredentials() bool {
	return c.AppID != "" && c.AccessToken != ""
}

// TranscribeFile 调用火山引擎豆包录音文件识别大模型（支持极速版 Base64 直传 + 标准版 URL 异步识别）。
func (c *SpeechClient) TranscribeFile(ctx context.Context, localAudioPath, audioPublicURL string) (string, []model.Utterance, error) {
	if !c.HasASRCredentials() {
		return "", nil, fmt.Errorf("未配置火山语音服务凭证（Speech API Key 或 AppID + Access Token）")
	}

	isTurbo := strings.Contains(strings.ToLower(c.ASRResourceID), "turbo")
	isCloudflareTunnel := strings.Contains(strings.ToLower(audioPublicURL), "trycloudflare.com")

	// 1. 极速版（volc.bigasr.auc_turbo）或无稳定国内公网 URL 时，优先走 /recognize/flash 本地 Base64 直传
	if isTurbo || strings.TrimSpace(audioPublicURL) == "" || isCloudflareTunnel {
		text, utts, flashErr := c.transcribeFlashBase64(ctx, localAudioPath)
		if flashErr == nil {
			return text, utts, nil
		}
		// 如果本身就是极速版或没有公网 URL，直接返回明确提示
		if isTurbo || strings.TrimSpace(audioPublicURL) == "" {
			return "", nil, flashErr
		}
		// 标准版尝试 flash 失败后继续尝试 URL 异步模式（并在报错时给出清晰原因）
		text2, utts2, asyncErr := c.transcribeAsyncURL(ctx, localAudioPath, audioPublicURL)
		if asyncErr == nil {
			return text2, utts2, nil
		}
		return "", nil, fmt.Errorf("%v（提示：trycloudflare.com 跨境隧道常被国内语音机房拒绝下载；最稳方案是在「系统配置」将 ASR Resource ID 切为极速版 volc.bigasr.auc_turbo 走本地 Base64 直传，或换用国内公网地址）", asyncErr)
	}

	return c.transcribeAsyncURL(ctx, localAudioPath, audioPublicURL)
}

func (c *SpeechClient) transcribeFlashBase64(ctx context.Context, localAudioPath string) (string, []model.Utterance, error) {
	raw, err := os.ReadFile(localAudioPath)
	if err != nil {
		return "", nil, fmt.Errorf("读取音频文件失败: %w", err)
	}
	if len(raw) > 25*1024*1024 {
		return "", nil, fmt.Errorf("音频文件超过 25MB，请配置国内公网媒体基址后通过 URL 识别")
	}

	format := strings.TrimPrefix(strings.ToLower(filepath.Ext(localAudioPath)), ".")
	if format == "" {
		format = "mp3"
	}

	requestID := uuid.NewString()
	payload := map[string]any{
		"user": map[string]string{"uid": "video-bleach-local"},
		"audio": map[string]any{
			"format": format,
			"data":   base64.StdEncoding.EncodeToString(raw),
		},
		"request": map[string]any{
			"model_name":      "bigmodel",
			"enable_itn":      true,
			"enable_punc":     true,
			"show_utterances": true,
		},
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return "", nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v3/auc/bigmodel/recognize/flash", bytes.NewReader(bodyBytes))
	if err != nil {
		return "", nil, err
	}
	c.applyAUCHeaders(req, requestID)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", nil, fmt.Errorf("调用火山极速版 ASR 失败: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))

	statusCode := resp.Header.Get("X-Api-Status-Code")
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || (statusCode != "" && statusCode != "20000000") {
		return "", nil, fmt.Errorf("火山极速版 ASR 失败（HTTP %d, code=%s, msg=%s）: %s",
			resp.StatusCode, statusCode, resp.Header.Get("X-Api-Message"), truncateString(string(respBody), 300))
	}
	return parseAUCResult(respBody)
}

func (c *SpeechClient) transcribeAsyncURL(ctx context.Context, localAudioPath, audioPublicURL string) (string, []model.Utterance, error) {
	format := strings.TrimPrefix(strings.ToLower(filepath.Ext(localAudioPath)), ".")
	if format == "" {
		format = "mp3"
	}

	audioObj := map[string]any{
		"format": format,
		"url":    strings.TrimSpace(audioPublicURL),
	}

	requestID := uuid.NewString()
	submitPayload := map[string]any{
		"user":  map[string]string{"uid": "video-bleach-local"},
		"audio": audioObj,
		"request": map[string]any{
			"model_name":      "bigmodel",
			"enable_itn":      true,
			"enable_punc":     true,
			"show_utterances": true,
		},
	}

	bodyBytes, err := json.Marshal(submitPayload)
	if err != nil {
		return "", nil, err
	}

	submitReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v3/auc/bigmodel/submit", bytes.NewReader(bodyBytes))
	if err != nil {
		return "", nil, err
	}
	c.applyAUCHeaders(submitReq, requestID)

	submitResp, err := c.HTTP.Do(submitReq)
	if err != nil {
		return "", nil, fmt.Errorf("提交火山 ASR 任务失败: %w", err)
	}
	submitBody, _ := io.ReadAll(io.LimitReader(submitResp.Body, 1024*1024))
	submitResp.Body.Close()

	statusCode := submitResp.Header.Get("X-Api-Status-Code")
	if submitResp.StatusCode < 200 || submitResp.StatusCode >= 300 || (statusCode != "" && statusCode != "20000000") {
		return "", nil, fmt.Errorf("提交火山 ASR 失败（HTTP %d, code=%s, msg=%s）: %s",
			submitResp.StatusCode, statusCode, submitResp.Header.Get("X-Api-Message"), truncateString(string(submitBody), 300))
	}

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return "", nil, fmt.Errorf("等待火山 ASR 转写超时")
		case <-ticker.C:
			qReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v3/auc/bigmodel/query", strings.NewReader("{}"))
			if err != nil {
				return "", nil, err
			}
			c.applyAUCHeaders(qReq, requestID)
			qResp, err := c.HTTP.Do(qReq)
			if err != nil {
				return "", nil, fmt.Errorf("查询火山 ASR 结果失败: %w", err)
			}
			qBody, _ := io.ReadAll(io.LimitReader(qResp.Body, 4*1024*1024))
			qResp.Body.Close()

			qStatus := qResp.Header.Get("X-Api-Status-Code")
			if qStatus == "20000000" {
				return parseAUCResult(qBody)
			}
			if qStatus == "20000001" || qStatus == "20000002" {
				continue
			}
			return "", nil, fmt.Errorf("火山 ASR 识别失败（code=%s, msg=%s）: %s",
				qStatus, qResp.Header.Get("X-Api-Message"), truncateString(string(qBody), 300))
		}
	}
}

func (c *SpeechClient) applyAUCHeaders(req *http.Request, requestID string) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Api-Resource-Id", c.ASRResourceID)
	req.Header.Set("X-Api-Request-Id", requestID)
	req.Header.Set("X-Api-Sequence", "-1")
	if c.APIKey != "" {
		req.Header.Set("X-Api-Key", c.APIKey)
	} else {
		req.Header.Set("X-Api-App-Key", c.AppID)
		req.Header.Set("X-Api-Access-Key", c.AccessToken)
	}
}

func parseAUCResult(raw []byte) (string, []model.Utterance, error) {
	var resp struct {
		Result struct {
			Text       string `json:"text"`
			Utterances []struct {
				Text      string `json:"text"`
				StartTime int    `json:"start_time"`
				EndTime   int    `json:"end_time"`
			} `json:"utterances"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", nil, fmt.Errorf("解析 ASR 响应失败: %w", err)
	}
	utterances := make([]model.Utterance, 0, len(resp.Result.Utterances))
	var joined strings.Builder
	for _, u := range resp.Result.Utterances {
		t := strings.TrimSpace(u.Text)
		if t == "" {
			continue
		}
		utterances = append(utterances, model.Utterance{
			StartMs: u.StartTime,
			EndMs:   u.EndTime,
			Text:    t,
		})
		joined.WriteString(t)
	}
	text := strings.TrimSpace(resp.Result.Text)
	if text == "" {
		text = strings.TrimSpace(joined.String())
	}
	if text == "" {
		return "", utterances, fmt.Errorf("未识别到有效语音内容")
	}
	return text, utterances, nil
}

// UploadVoiceClone 将用户上传的干声音频提交给火山引擎声音复刻大模型（MegaTTS）。
func (c *SpeechClient) UploadVoiceClone(ctx context.Context, speakerID, localAudioPath string) error {
	if !c.HasTTSCredentials() {
		return fmt.Errorf("请先配置火山语音 AppID 与 Access Token")
	}
	if strings.TrimSpace(speakerID) == "" {
		return fmt.Errorf("请填写火山声音复刻控制台分配的 Speaker ID（如 S_xxxx）")
	}
	raw, err := os.ReadFile(localAudioPath)
	if err != nil {
		return fmt.Errorf("读取音色样本失败: %w", err)
	}
	format := strings.TrimPrefix(strings.ToLower(filepath.Ext(localAudioPath)), ".")
	if format == "" {
		format = "mp3"
	}

	payload := map[string]any{
		"appid":      c.AppID,
		"speaker_id": strings.TrimSpace(speakerID),
		"audios": []map[string]string{
			{
				"audio_bytes":  base64.StdEncoding.EncodeToString(raw),
				"audio_format": format,
			},
		},
		"source":     2,
		"language":   0,
		"model_type": 1,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v1/mega_tts/audio/upload", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer;"+c.AccessToken)
	req.Header.Set("Resource-Id", c.CloneResourceID)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("上传声音复刻样本失败: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("声音复刻上传返回 HTTP %d: %s", resp.StatusCode, truncateString(string(data), 300))
	}

	var result struct {
		BaseResp struct {
			StatusCode    int    `json:"StatusCode"`
			StatusMessage string `json:"StatusMessage"`
		} `json:"BaseResp"`
	}
	if err := json.Unmarshal(data, &result); err == nil && result.BaseResp.StatusCode != 0 {
		return fmt.Errorf("声音复刻失败(%d): %s", result.BaseResp.StatusCode, result.BaseResp.StatusMessage)
	}
	return nil
}

// SynthesizeTTS 使用复刻音色（或火山系统音色）将口播文案合成为 MP3 音频文件。
func (c *SpeechClient) SynthesizeTTS(ctx context.Context, speakerID, text string, speedRatio float64, destPath string) error {
	if !c.HasTTSCredentials() {
		return fmt.Errorf("请先配置火山语音 AppID 与 Access Token")
	}
	if strings.TrimSpace(speakerID) == "" {
		return fmt.Errorf("当前音色尚未配置火山 Speaker ID")
	}
	if speedRatio <= 0.2 || speedRatio > 3.0 {
		speedRatio = 1.0
	}

	payload := map[string]any{
		"app": map[string]string{
			"appid":   c.AppID,
			"token":   c.AccessToken,
			"cluster": c.TTSCluster,
		},
		"user": map[string]string{
			"uid": "video-bleach-local",
		},
		"audio": map[string]any{
			"voice_type":   strings.TrimSpace(speakerID),
			"encoding":     "mp3",
			"speed_ratio":  speedRatio,
			"volume_ratio": 1.0,
			"pitch_ratio":  1.0,
		},
		"request": map[string]any{
			"reqid":     uuid.NewString(),
			"text":      strings.TrimSpace(text),
			"text_type": "plain",
			"operation": "query",
		},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v1/tts", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer;"+c.AccessToken)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("调用火山 TTS 失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("火山 TTS 返回 HTTP %d: %s", resp.StatusCode, truncateString(string(raw), 300))
	}

	var result struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    string `json:"data"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return fmt.Errorf("解析火山 TTS 响应失败: %w", err)
	}
	if result.Code != 3000 {
		return fmt.Errorf("火山 TTS 合成失败(%d): %s", result.Code, result.Message)
	}
	audioBytes, err := base64.StdEncoding.DecodeString(result.Data)
	if err != nil {
		return fmt.Errorf("解码 TTS 音频数据失败: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(destPath, audioBytes, 0o644)
}
