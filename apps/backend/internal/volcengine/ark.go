package volcengine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"video-bleach/apps/backend/internal/model"
)

type ArkClient struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

func NewArkClient(baseURL, apiKey string) *ArkClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = model.DefaultArkBaseURL
	}
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   20 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     false,
		DisableKeepAlives:     true,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 120 * time.Second,
		ExpectContinueTimeout: 2 * time.Second,
	}
	return &ArkClient{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		APIKey:  strings.TrimSpace(apiKey),
		HTTP:    &http.Client{Timeout: 180 * time.Second, Transport: transport},
	}
}

type ArkModelItem struct {
	ID      string `json:"id"`
	OwnedBy string `json:"owned_by,omitempty"`
}

func (c *ArkClient) ListModels(ctx context.Context) ([]ArkModelItem, error) {
	if c.APIKey == "" {
		return nil, fmt.Errorf("未配置火山方舟 API Key")
	}
	raw, err := c.getJSON(ctx, "/models")
	if err != nil {
		return nil, err
	}
	var resp struct {
		Data []ArkModelItem `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("解析方舟模型列表失败: %w", err)
	}
	return resp.Data, nil
}

func (c *ArkClient) CheckConnection(ctx context.Context, modelID string) error {
	if c.APIKey == "" {
		return fmt.Errorf("未配置火山方舟 API Key")
	}
	if strings.TrimSpace(modelID) == "" {
		modelID = model.DefaultLLMModel
	}
	_, err := c.Chat(ctx, modelID, "你是一个连通性测试助手。", "请仅回复 OK", 16, 0.1)
	return err
}

func (c *ArkClient) Chat(ctx context.Context, modelID, systemPrompt, userPrompt string, maxTokens int, temperature float64) (string, error) {
	if c.APIKey == "" {
		return "", fmt.Errorf("请先在系统配置中填写火山方舟 API Key")
	}
	if strings.TrimSpace(modelID) == "" {
		modelID = model.DefaultLLMModel
	}
	if maxTokens <= 0 {
		maxTokens = 2048
	}

	payload := map[string]any{
		"model": modelID,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
		"max_tokens":  maxTokens,
		"temperature": temperature,
	}
	raw, err := c.postJSON(ctx, "/chat/completions", payload)
	if err != nil {
		return "", err
	}

	var resp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("解析方舟对话响应失败: %w", err)
	}
	if resp.Error != nil && resp.Error.Message != "" {
		return "", fmt.Errorf("火山方舟返回错误(%s): %s", resp.Error.Code, resp.Error.Message)
	}
	if len(resp.Choices) == 0 || strings.TrimSpace(resp.Choices[0].Message.Content) == "" {
		return "", fmt.Errorf("模型未返回有效文本内容")
	}
	return strings.TrimSpace(resp.Choices[0].Message.Content), nil
}

func (c *ArkClient) AnalyzeTone(ctx context.Context, modelID, systemPrompt, transcript string, durationSec float64, utterances []model.Utterance) (model.ToneAnalysis, error) {
	if strings.TrimSpace(systemPrompt) == "" {
		systemPrompt = model.DefaultToneAnalysisPrompt
	}
	charCount := utf8.RuneCountInString(strings.ReplaceAll(strings.TrimSpace(transcript), " ", ""))
	cps := 0.0
	if durationSec > 0.5 && charCount > 0 {
		cps = float64(charCount) / durationSec
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("原视频时长：%.1f 秒\n总字数：%d 字\n平均语速：%.2f 字/秒\n", durationSec, charCount, cps))
	if len(utterances) > 0 {
		sb.WriteString("分句时间戳（毫秒）：\n")
		maxLines := len(utterances)
		if maxLines > 30 {
			maxLines = 30
		}
		for i := 0; i < maxLines; i++ {
			u := utterances[i]
			sb.WriteString(fmt.Sprintf("[%d-%dms] %s\n", u.StartMs, u.EndMs, u.Text))
		}
	}
	sb.WriteString("\n完整逐字稿：\n")
	sb.WriteString(transcript)

	text, err := c.Chat(ctx, modelID, systemPrompt, sb.String(), 1200, 0.3)
	if err != nil {
		return model.ToneAnalysis{}, err
	}

	var parsed model.ToneAnalysis
	jsonBlock := extractJSONBlock(text)
	if err := json.Unmarshal([]byte(jsonBlock), &parsed); err != nil {
		// 容错回退：模型未严格按 JSON 返回时保留原始文本作为语气指令
		parsed = model.ToneAnalysis{
			SpeechRateCPS:          round2(cps),
			Emotion:                "自然真诚",
			ToneStyle:              "口语化交流",
			Pacing:                 fmt.Sprintf("平均语速约 %.1f 字/秒", cps),
			SeedanceToneDirectives: text,
		}
		return parsed, nil
	}
	if parsed.SpeechRateCPS == 0 {
		parsed.SpeechRateCPS = round2(cps)
	}
	return parsed, nil
}

type VideoKeyframeInput struct {
	TimeSec float64
	Path    string
}

func (c *ArkClient) AnalyzeVideoKeyframes(ctx context.Context, modelID, systemPrompt string, frames []VideoKeyframeInput, durationSec float64, transcript string) (model.VisualAnalysis, error) {
	if c.APIKey == "" {
		return model.VisualAnalysis{}, fmt.Errorf("请先在系统配置中填写火山方舟 API Key")
	}
	if strings.TrimSpace(modelID) == "" {
		modelID = model.DefaultVisionModel
	}
	if strings.TrimSpace(systemPrompt) == "" {
		systemPrompt = model.DefaultVisualAnalysisPrompt
	}
	if len(frames) == 0 {
		return model.VisualAnalysis{}, fmt.Errorf("缺少可供视觉分析的关键帧")
	}

	var desc strings.Builder
	desc.WriteString(fmt.Sprintf("原参考视频总时长约 %.1f 秒，以下按时间顺序提供 %d 张关键帧截图，请拆解其构图光线、景别运镜、表情变化和秒级肢体动作分镜：\n", durationSec, len(frames)))
	for i, f := range frames {
		desc.WriteString(fmt.Sprintf("- 图%d：第 %.1f 秒\n", i+1, f.TimeSec))
	}
	if strings.TrimSpace(transcript) != "" {
		desc.WriteString("\n参考口播逐字稿（便于结合语义理解停顿与强调动作）：\n")
		desc.WriteString(truncateString(transcript, 800))
	}

	userContent := make([]map[string]any, 0, len(frames)+1)
	userContent = append(userContent, map[string]any{
		"type": "text",
		"text": desc.String(),
	})
	for _, f := range frames {
		dataURI, err := fileToDataURI(f.Path)
		if err != nil {
			continue
		}
		userContent = append(userContent, map[string]any{
			"type": "image_url",
			"image_url": map[string]string{
				"url": dataURI,
			},
		})
	}
	if len(userContent) <= 1 {
		return model.VisualAnalysis{}, fmt.Errorf("编码原视频关键帧失败")
	}

	payload := map[string]any{
		"model": strings.TrimSpace(modelID),
		"messages": []map[string]any{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userContent},
		},
		"max_tokens":  1500,
		"temperature": 0.35,
	}
	raw, err := c.postJSON(ctx, "/chat/completions", payload)
	if err != nil {
		return model.VisualAnalysis{}, err
	}

	var resp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return model.VisualAnalysis{}, fmt.Errorf("解析视觉分析响应失败: %w", err)
	}
	if resp.Error != nil && resp.Error.Message != "" {
		return model.VisualAnalysis{}, fmt.Errorf("火山方舟视觉理解报错(%s): %s", resp.Error.Code, resp.Error.Message)
	}
	if len(resp.Choices) == 0 || strings.TrimSpace(resp.Choices[0].Message.Content) == "" {
		return model.VisualAnalysis{}, fmt.Errorf("视觉模型未返回有效分析内容")
	}

	text := strings.TrimSpace(resp.Choices[0].Message.Content)
	var parsed model.VisualAnalysis
	if err := json.Unmarshal([]byte(extractJSONBlock(text)), &parsed); err != nil {
		return model.VisualAnalysis{
			GestureTimeline:     text,
			VisualPromptSnippet: text,
		}, nil
	}
	return parsed, nil
}

func (c *ArkClient) RewriteScript(ctx context.Context, modelID, systemPrompt, transcript, toneNotes, extraInstruction string) (string, error) {
	if strings.TrimSpace(systemPrompt) == "" {
		systemPrompt = model.DefaultRewritePrompt
	}
	var sb strings.Builder
	sb.WriteString("【原视频逐字稿】\n")
	sb.WriteString(transcript)
	if strings.TrimSpace(toneNotes) != "" {
		sb.WriteString("\n\n【原视频语气与节奏分析】\n")
		sb.WriteString(toneNotes)
	}
	if strings.TrimSpace(extraInstruction) != "" {
		sb.WriteString("\n\n【本次改写补充要求】\n")
		sb.WriteString(extraInstruction)
	}
	return c.Chat(ctx, modelID, systemPrompt, sb.String(), 2048, 0.75)
}

func (c *ArkClient) GenerateTitleAndHashtags(ctx context.Context, modelID, systemPrompt, script string) (string, []string, error) {
	if strings.TrimSpace(systemPrompt) == "" {
		systemPrompt = model.DefaultTitlePrompt
	}
	text, err := c.Chat(ctx, modelID, systemPrompt, "口播文案：\n"+script, 512, 0.7)
	if err != nil {
		return "", nil, err
	}
	var out struct {
		Title    string   `json:"title"`
		Hashtags []string `json:"hashtags"`
	}
	if err := json.Unmarshal([]byte(extractJSONBlock(text)), &out); err != nil {
		return strings.TrimSpace(text), nil, nil
	}
	return strings.TrimSpace(out.Title), out.Hashtags, nil
}

func (c *ArkClient) postJSON(ctx context.Context, path string, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Connection", "close")

		resp, err := c.HTTP.Do(req)
		if err != nil {
			lastErr = err
			if attempt < 3 && isRetryableNetErr(err) && ctx.Err() == nil {
				time.Sleep(time.Duration(attempt) * 1500 * time.Millisecond)
				continue
			}
			return nil, fmt.Errorf("请求火山方舟失败: %w", err)
		}

		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			if attempt < 3 && isRetryableNetErr(readErr) && ctx.Err() == nil {
				time.Sleep(time.Duration(attempt) * 1500 * time.Millisecond)
				continue
			}
			return nil, fmt.Errorf("读取火山方舟响应失败: %w", readErr)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("火山方舟返回 HTTP %d: %s", resp.StatusCode, truncateString(string(data), 400))
		}
		return data, nil
	}
	return nil, fmt.Errorf("请求火山方舟失败: %w", lastErr)
}

func (c *ArkClient) getJSON(ctx context.Context, path string) ([]byte, error) {
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
		req.Header.Set("Connection", "close")

		resp, err := c.HTTP.Do(req)
		if err != nil {
			lastErr = err
			if attempt < 3 && isRetryableNetErr(err) && ctx.Err() == nil {
				time.Sleep(time.Duration(attempt) * 1200 * time.Millisecond)
				continue
			}
			return nil, fmt.Errorf("查询火山方舟任务失败: %w", err)
		}

		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			if attempt < 3 && isRetryableNetErr(readErr) && ctx.Err() == nil {
				time.Sleep(time.Duration(attempt) * 1200 * time.Millisecond)
				continue
			}
			return nil, fmt.Errorf("读取火山方舟查询响应失败: %w", readErr)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("火山方舟查询返回 HTTP %d: %s", resp.StatusCode, truncateString(string(data), 400))
		}
		return data, nil
	}
	return nil, fmt.Errorf("查询火山方舟任务失败: %w", lastErr)
}

func isRetryableNetErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "eof") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "timeout")
}

func extractJSONBlock(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.Index(s, "```json"); idx >= 0 {
		s = s[idx+7:]
		if end := strings.Index(s, "```"); end >= 0 {
			s = s[:end]
		}
	} else if idx := strings.Index(s, "```"); idx >= 0 {
		s = s[idx+3:]
		if end := strings.Index(s, "```"); end >= 0 {
			s = s[:end]
		}
	}
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start >= 0 && end > start {
		return strings.TrimSpace(s[start : end+1])
	}
	return strings.TrimSpace(s)
}

func truncateString(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

func round2(v float64) float64 {
	return float64(int(v*100+0.5)) / 100.0
}
