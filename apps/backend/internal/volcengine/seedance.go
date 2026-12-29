package volcengine

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type SeedanceImageRef struct {
	Path      string // 本地路径（当 PublicURL 为空时自动编码为 data URI）
	PublicURL string // 公网 HTTPS URL
	Role      string // reference_image | first_frame | last_frame
}

type SeedanceVideoRef struct {
	PublicURL string // 公网 HTTPS URL
	Role      string // reference_video
}

type SeedanceAudioRef struct {
	Path      string // 本地音频路径（PublicURL 为空时可转 data:audio/mp3;base64,...）
	PublicURL string // 公网 HTTPS URL
	Role      string // reference_audio
}

type SeedanceRequest struct {
	Model         string
	Prompt        string
	Images        []SeedanceImageRef
	Videos        []SeedanceVideoRef
	Audios        []SeedanceAudioRef
	Ratio         string // 9:16 | 16:9 | 3:4 | 1:1
	Resolution    string // 为空时不传（兼容 mini/fast 等模型默认分辨率）
	DurationSec   int    // Seedance 2.0 系列 4 ~ 15；2.5/2.6 可至 30
	GenerateAudio bool
	Watermark     bool
}

type SeedanceTaskStatus struct {
	ID       string `json:"id"`
	Status   string `json:"status"` // queued | running | succeeded | failed | expired | cancelled
	VideoURL string `json:"video_url"`
	ErrorMsg string `json:"error_msg"`
}

func (c *ArkClient) SubmitSeedanceTask(ctx context.Context, req SeedanceRequest) (string, error) {
	if c.APIKey == "" {
		return "", fmt.Errorf("请先在系统配置中填写火山方舟 API Key")
	}
	if strings.TrimSpace(req.Model) == "" {
		return "", fmt.Errorf("未指定 Seedance 模型 ID")
	}

	content := make([]map[string]any, 0, 1+len(req.Images)+len(req.Videos)+len(req.Audios))
	if strings.TrimSpace(req.Prompt) != "" {
		content = append(content, map[string]any{
			"type": "text",
			"text": strings.TrimSpace(req.Prompt),
		})
	}

	for _, img := range req.Images {
		imgURL := strings.TrimSpace(img.PublicURL)
		if imgURL == "" && strings.TrimSpace(img.Path) != "" {
			dataURI, err := fileToDataURI(img.Path)
			if err != nil {
				return "", fmt.Errorf("编码参考图片失败: %w", err)
			}
			imgURL = dataURI
		}
		if imgURL == "" {
			continue
		}
		role := strings.TrimSpace(img.Role)
		if role == "" {
			role = "reference_image"
		}
		content = append(content, map[string]any{
			"type": "image_url",
			"image_url": map[string]string{
				"url": imgURL,
			},
			"role": role,
		})
	}

	for _, vid := range req.Videos {
		vidURL := strings.TrimSpace(vid.PublicURL)
		if vidURL == "" {
			continue
		}
		role := strings.TrimSpace(vid.Role)
		if role == "" {
			role = "reference_video"
		}
		content = append(content, map[string]any{
			"type": "video_url",
			"video_url": map[string]string{
				"url": vidURL,
			},
			"role": role,
		})
	}

	for _, aud := range req.Audios {
		audURL := strings.TrimSpace(aud.PublicURL)
		if audURL == "" && strings.TrimSpace(aud.Path) != "" {
			dataURI, err := fileToDataURI(aud.Path)
			if err != nil {
				return "", fmt.Errorf("编码参考音频失败: %w", err)
			}
			audURL = dataURI
		}
		if audURL == "" {
			continue
		}
		role := strings.TrimSpace(aud.Role)
		if role == "" {
			role = "reference_audio"
		}
		content = append(content, map[string]any{
			"type": "audio_url",
			"audio_url": map[string]string{
				"url": audURL,
			},
			"role": role,
		})
	}

	if len(content) == 0 {
		return "", fmt.Errorf("Seedance 请求内容为空")
	}

	payload := map[string]any{
		"model":          strings.TrimSpace(req.Model),
		"content":        content,
		"generate_audio": req.GenerateAudio,
		"watermark":      req.Watermark,
	}
	if strings.TrimSpace(req.Ratio) != "" {
		payload["ratio"] = strings.TrimSpace(req.Ratio)
	}
	res := strings.TrimSpace(req.Resolution)
	if res != "" && !strings.EqualFold(res, "auto") {
		payload["resolution"] = res
	}
	if req.DurationSec > 0 {
		payload["duration"] = req.DurationSec
	}

	raw, err := c.postJSON(ctx, "/contents/generations/tasks", payload)
	if err != nil {
		return "", err
	}

	var resp struct {
		ID    string `json:"id"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("解析 Seedance 提交响应失败: %w", err)
	}
	if resp.Error != nil && resp.Error.Message != "" {
		return "", fmt.Errorf("Seedance 提交错误(%s): %s", resp.Error.Code, resp.Error.Message)
	}
	if strings.TrimSpace(resp.ID) == "" {
		return "", fmt.Errorf("Seedance 未返回任务 ID: %s", truncateString(string(raw), 300))
	}
	return resp.ID, nil
}

func (c *ArkClient) GetSeedanceTask(ctx context.Context, taskID string) (SeedanceTaskStatus, error) {
	raw, err := c.getJSON(ctx, "/contents/generations/tasks/"+taskID)
	if err != nil {
		return SeedanceTaskStatus{}, err
	}
	var resp struct {
		ID      string `json:"id"`
		Status  string `json:"status"`
		Content struct {
			VideoURL string `json:"video_url"`
		} `json:"content"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return SeedanceTaskStatus{}, fmt.Errorf("解析 Seedance 任务状态失败: %w", err)
	}
	st := SeedanceTaskStatus{
		ID:       resp.ID,
		Status:   strings.ToLower(strings.TrimSpace(resp.Status)),
		VideoURL: strings.TrimSpace(resp.Content.VideoURL),
	}
	if resp.Error != nil {
		st.ErrorMsg = strings.TrimSpace(resp.Error.Message)
	}
	return st, nil
}

func (c *ArkClient) WaitSeedanceTask(ctx context.Context, taskID string, onProgress func(status string)) (SeedanceTaskStatus, error) {
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()

	for {
		st, err := c.GetSeedanceTask(ctx, taskID)
		if err != nil {
			return SeedanceTaskStatus{}, err
		}
		if onProgress != nil {
			onProgress(st.Status)
		}
		switch st.Status {
		case "succeeded":
			if st.VideoURL == "" {
				return st, fmt.Errorf("Seedance 任务已完成但未返回 video_url")
			}
			return st, nil
		case "failed", "expired", "cancelled":
			msg := st.ErrorMsg
			if msg == "" {
				msg = "任务状态为 " + st.Status
			}
			return st, fmt.Errorf("Seedance 生成失败: %s", msg)
		}

		select {
		case <-ctx.Done():
			return SeedanceTaskStatus{}, fmt.Errorf("等待 Seedance 生成超时或已取消")
		case <-ticker.C:
		}
	}
}

func (c *ArkClient) DownloadGeneratedVideo(ctx context.Context, videoURL, destPath string) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, videoURL, nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("下载 Seedance 成片失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("下载 Seedance 成片返回 HTTP %d", resp.StatusCode)
	}
	tmp := destPath + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	defer func() {
		f.Close()
		_ = os.Remove(tmp)
	}()
	if _, err := io.Copy(f, io.LimitReader(resp.Body, 512*1024*1024)); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, destPath)
}

func fileToDataURI(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var mimeType string
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp3":
		mimeType = "audio/mp3"
	case ".wav":
		mimeType = "audio/wav"
	case ".jpg", ".jpeg":
		mimeType = "image/jpeg"
	case ".png":
		mimeType = "image/png"
	case ".webp":
		mimeType = "image/webp"
	default:
		mimeType = mime.TypeByExtension(strings.ToLower(filepath.Ext(path)))
		if mimeType == "" {
			mimeType = http.DetectContentType(raw)
		}
	}
	return fmt.Sprintf("data:%s;base64,%s", mimeType, base64.StdEncoding.EncodeToString(raw)), nil
}
