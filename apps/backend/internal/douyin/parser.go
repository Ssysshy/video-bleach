package douyin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

var ErrVerificationRequired = errors.New("抖音要求完成滑块验证码或登录，请开启「可视化验证」后在弹出的浏览器中完成验证")

const desktopUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/136.0.0.0 Safari/537.36"

type Parser struct {
	ChromePath string
	ProfileDir string
	HTTP       *http.Client
	mu         sync.Mutex // 复用同一个 Chrome user-data-dir 时串行保护，防止锁冲突
}

func NewParser(chromePath, dataDir string) *Parser {
	return &Parser{
		ChromePath: strings.TrimSpace(chromePath),
		ProfileDir: filepath.Join(dataDir, "chrome-profile"),
		HTTP:       &http.Client{Timeout: 60 * time.Second},
	}
}

func (p *Parser) DetectChromePath() string {
	if p.ChromePath != "" {
		if _, err := os.Stat(p.ChromePath); err == nil {
			return p.ChromePath
		}
	}
	candidates := []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
		"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		"/usr/bin/google-chrome",
		"/usr/bin/chromium",
		"/usr/bin/chromium-browser",
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

// Resolve 通过真实 Chrome 内核打开抖音分享链接，采用「CDP 详情接口捕获 + 页面 SSR 状态树探测」双通道获取作品视频信息。
// 当 visible=true 时会弹出可见浏览器窗口，方便用户手动完成滑块验证或扫码登录，Cookie 会持久化到 ProfileDir。
func (p *Parser) Resolve(ctx context.Context, shareText string, visible bool) (*ParsedVideo, error) {
	shareURL := ExtractShareURL(shareText)
	if shareURL == "" {
		return nil, fmt.Errorf("未在输入内容中识别到有效的抖音链接（douyin.com / iesdouyin.com）")
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if err := os.MkdirAll(p.ProfileDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建浏览器配置目录失败: %w", err)
	}

	timeout := 35 * time.Second
	if visible {
		timeout = 120 * time.Second
	}
	runCtx, cancelRun := context.WithTimeout(ctx, timeout)
	defer cancelRun()

	allocOpts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.UserDataDir(p.ProfileDir),
		chromedp.UserAgent(desktopUA),
		chromedp.Flag("headless", !visible),
		chromedp.Flag("mute-audio", true),
		chromedp.Flag("disable-blink-features", "AutomationControlled"),
		chromedp.Flag("disable-gpu", true),
		chromedp.Flag("no-first-run", true),
		chromedp.Flag("no-default-browser-check", true),
		chromedp.WindowSize(1280, 860),
	)
	if chromeBin := p.DetectChromePath(); chromeBin != "" {
		allocOpts = append(allocOpts, chromedp.ExecPath(chromeBin))
	}

	allocCtx, cancelAlloc := chromedp.NewExecAllocator(runCtx, allocOpts...)
	defer cancelAlloc()

	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	defer cancelBrowser()

	type captureResult struct {
		video *ParsedVideo
		err   error
	}
	resultCh := make(chan captureResult, 2)
	var deliverOnce sync.Once
	deliver := func(v *ParsedVideo) {
		deliverOnce.Do(func() {
			resultCh <- captureResult{video: v}
		})
	}

	var detailReqMu sync.Mutex
	detailReqIDs := make(map[network.RequestID]string)

	// 通道 A：CDP 拦截 /aweme/v1/web/aweme/detail/ 接口响应
	chromedp.ListenTarget(browserCtx, func(ev any) {
		switch e := ev.(type) {
		case *network.EventResponseReceived:
			if e.Response != nil && strings.Contains(e.Response.URL, "/aweme/v1/web/aweme/detail/") {
				detailReqMu.Lock()
				detailReqIDs[e.RequestID] = e.Response.URL
				detailReqMu.Unlock()
			}
		case *network.EventLoadingFinished:
			detailReqMu.Lock()
			_, ok := detailReqIDs[e.RequestID]
			if ok {
				delete(detailReqIDs, e.RequestID)
			}
			detailReqMu.Unlock()
			if !ok {
				return
			}
			reqID := e.RequestID
			go func() {
				var body []byte
				if err := chromedp.Run(browserCtx, chromedp.ActionFunc(func(c context.Context) error {
					var err error
					body, err = network.GetResponseBody(reqID).Do(c)
					return err
				})); err != nil || len(body) == 0 {
					return
				}
				if parsed, err := ParseAwemeDetailJSON(body, "详情接口(CDP)"); err == nil {
					deliver(parsed)
				}
			}()
		}
	})

	if err := chromedp.Run(browserCtx,
		network.Enable(),
		chromedp.Navigate(shareURL),
	); err != nil {
		return nil, fmt.Errorf("浏览器打开抖音链接失败: %w", err)
	}

	// 静音页面音视频，防止后台自动播放
	_ = chromedp.Run(browserCtx, chromedp.Evaluate(silenceMediaJS, nil))

	// 通道 B：轮询当前 URL、检测验证码、并探测页面内存 SSR/Hydration 数据
	ticker := time.NewTicker(1200 * time.Millisecond)
	defer ticker.Stop()

	startedAt := time.Now()
	for {
		select {
		case res := <-resultCh:
			if res.err != nil {
				return nil, res.err
			}
			return res.video, nil
		case <-runCtx.Done():
			return nil, ErrVerificationRequired
		case <-ticker.C:
			var currentURL string
			if err := chromedp.Run(browserCtx, chromedp.Location(&currentURL)); err != nil {
				continue
			}
			_ = chromedp.Run(browserCtx, chromedp.Evaluate(silenceMediaJS, nil))

			lowerURL := strings.ToLower(currentURL)
			if !visible && (strings.Contains(lowerURL, "captcha") ||
				strings.Contains(lowerURL, "verify") ||
				strings.Contains(lowerURL, "/login") ||
				strings.Contains(lowerURL, "passport")) {
				return nil, ErrVerificationRequired
			}

			awemeID := ExtractAwemeID(currentURL)
			if awemeID == "" {
				awemeID = ExtractAwemeID(shareURL)
			}
			if awemeID != "" {
				var pageJSON string
				probeJS := buildPageProbeJS(awemeID)
				if err := chromedp.Run(browserCtx, chromedp.Evaluate(probeJS, &pageJSON)); err == nil && pageJSON != "" {
					if parsed, err := ParseAwemeDetailJSON([]byte(pageJSON), "作品页面(SSR)"); err == nil {
						deliver(parsed)
						continue
					}
				}
			}

			if !visible && time.Since(startedAt) > 15*time.Second {
				return nil, ErrVerificationRequired
			}
		}
	}
}

// ResolveViaBackup 调用用户可选配置的第三方备用解析服务。
func (p *Parser) ResolveViaBackup(ctx context.Context, backupEndpoint, apiKey, shareText string) (*ParsedVideo, error) {
	shareURL := ExtractShareURL(shareText)
	if shareURL == "" {
		return nil, fmt.Errorf("未识别到抖音链接")
	}
	u, err := url.Parse(strings.TrimSpace(backupEndpoint))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("备用解析服务地址无效")
	}
	q := u.Query()
	q.Set("url", shareURL)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := p.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("调用备用解析接口失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("备用解析接口返回 HTTP %d", resp.StatusCode)
	}

	// 兼容标准 aweme_detail 格式，以及常见精简 JSON 格式 {video_url, title, author, cover_url}
	if parsed, err := ParseAwemeDetailJSON(body, "备用接口"); err == nil {
		return parsed, nil
	}
	var flat struct {
		Data struct {
			AwemeID  string `json:"aweme_id"`
			Title    string `json:"title"`
			Desc     string `json:"desc"`
			Author   string `json:"author"`
			VideoURL string `json:"video_url"`
			PlayURL  string `json:"play_url"`
			CoverURL string `json:"cover_url"`
		} `json:"data"`
		VideoURL string `json:"video_url"`
		PlayURL  string `json:"play_url"`
		Title    string `json:"title"`
		Author   string `json:"author"`
		CoverURL string `json:"cover_url"`
	}
	if err := json.Unmarshal(body, &flat); err != nil {
		return nil, fmt.Errorf("无法解析备用接口返回数据")
	}
	playURL := firstNonEmpty(flat.Data.VideoURL, flat.Data.PlayURL, flat.VideoURL, flat.PlayURL)
	if playURL == "" {
		return nil, fmt.Errorf("备用解析接口未返回视频直链")
	}
	return &ParsedVideo{
		AwemeID:    firstNonEmpty(flat.Data.AwemeID, ExtractAwemeID(shareURL)),
		Title:      firstNonEmpty(flat.Data.Title, flat.Data.Desc, flat.Title, "抖音视频"),
		Author:     firstNonEmpty(flat.Data.Author, flat.Author, "未知作者"),
		CoverURL:   firstNonEmpty(flat.Data.CoverURL, flat.CoverURL),
		PlayURLs:   []string{playURL},
		CapturedBy: "备用接口",
	}, nil
}

// DownloadVideo 依次尝试多个 CDN 镜像下载 MP4，并校验文件魔数（防止下载到风控 HTML 页）。
func (p *Parser) DownloadVideo(ctx context.Context, mirrors []string, destPath string) error {
	if len(mirrors) == 0 {
		return fmt.Errorf("没有可用的视频下载地址")
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	var lastErr error
	for _, mirror := range mirrors {
		if err := p.downloadSingleMP4(ctx, mirror, destPath); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	return fmt.Errorf("所有视频镜像下载均失败: %w", lastErr)
}

func (p *Parser) downloadSingleMP4(ctx context.Context, rawURL, destPath string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", desktopUA)
	req.Header.Set("Referer", "https://www.douyin.com/")

	resp, err := p.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	prefix := make([]byte, 32)
	n, err := io.ReadFull(resp.Body, prefix)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("读取视频文件头失败: %w", err)
	}
	prefix = prefix[:n]
	if !looksLikeMP4(prefix) {
		return fmt.Errorf("响应内容不是合法 MP4 视频")
	}

	tmpPath := destPath + ".part"
	f, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	defer func() {
		f.Close()
		_ = os.Remove(tmpPath)
	}()

	if _, err := f.Write(prefix); err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(resp.Body, 512*1024*1024)); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, destPath)
}

func (p *Parser) DownloadImage(ctx context.Context, rawURL, destPath string) error {
	if strings.TrimSpace(rawURL) == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", desktopUA)
	req.Header.Set("Referer", "https://www.douyin.com/")
	resp, err := p.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("下载封面 HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 12*1024*1024))
	if err != nil {
		return err
	}
	return os.WriteFile(destPath, data, 0o644)
}

// DownloadAudio 依次尝试多个镜像下载独立音轨或原声配乐（自动拒收 HTML 风控错误页）。
func (p *Parser) DownloadAudio(ctx context.Context, mirrors []string, destPath string) error {
	if len(mirrors) == 0 {
		return fmt.Errorf("没有可用的音频下载地址")
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	var lastErr error
	for _, mirror := range mirrors {
		if err := p.downloadSingleAudio(ctx, mirror, destPath); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	return fmt.Errorf("所有音频镜像下载均失败: %w", lastErr)
}

func (p *Parser) downloadSingleAudio(ctx context.Context, rawURL, destPath string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", desktopUA)
	req.Header.Set("Referer", "https://www.douyin.com/")

	resp, err := p.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/html") || strings.Contains(ct, "application/json") {
		return fmt.Errorf("返回了非音频内容(%s)", ct)
	}

	prefix := make([]byte, 64)
	n, err := io.ReadFull(resp.Body, prefix)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("读取音频头失败: %w", err)
	}
	prefix = prefix[:n]
	trimmedLower := strings.ToLower(strings.TrimSpace(string(prefix)))
	if len(prefix) < 16 || strings.HasPrefix(trimmedLower, "<!doctype") || strings.HasPrefix(trimmedLower, "<html") {
		return fmt.Errorf("响应内容不是有效音频文件")
	}

	tmpPath := destPath + ".part"
	f, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	defer func() {
		f.Close()
		_ = os.Remove(tmpPath)
	}()

	if _, err := f.Write(prefix); err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(resp.Body, 128*1024*1024)); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, destPath)
}

func looksLikeMP4(prefix []byte) bool {
	if len(prefix) < 12 {
		return false
	}
	return bytes.Equal(prefix[4:8], []byte("ftyp"))
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

const silenceMediaJS = `(function(){
  var items = document.querySelectorAll('video,audio');
  for (var i = 0; i < items.length; i++) {
    try { items[i].muted = true; items[i].volume = 0; items[i].pause(); } catch(e) {}
  }
  return true;
})()`

func buildPageProbeJS(awemeID string) string {
	quoted, _ := json.Marshal(awemeID)
	return fmt.Sprintf(`(function(){
  var wanted = %s, seen = 0, limit = 100000;
  function scan(val, depth) {
    if (!val || depth > 22 || seen++ > limit) return null;
    if (typeof val === 'string') {
      if (val.indexOf(wanted) < 0 || val.length > 6000000) return null;
      var s = val.trim();
      var colon = s.indexOf(':');
      if (colon > 0 && /^\d+$/.test(s.slice(0, colon))) s = s.slice(colon + 1);
      try { return scan(JSON.parse(s), depth + 1); } catch(e) {}
      try {
        var dec = decodeURIComponent(s);
        if (dec !== s) return scan(JSON.parse(dec), depth + 1);
      } catch(e) {}
      return null;
    }
    if (typeof val !== 'object') return null;
    try {
      if (String(val.aweme_id || val.awemeId || '') === wanted && (val.video || val.images || val.music)) return val;
    } catch(e) {}
    if (Array.isArray(val)) {
      for (var i = 0; i < val.length; i++) {
        var found = scan(val[i], depth + 1);
        if (found) return found;
      }
      return null;
    }
    var priority = ['aweme_detail','awemeDetail','aweme','detail','aweme_list','item_list','data','loaderData'];
    for (var j = 0; j < priority.length; j++) {
      if (Object.prototype.hasOwnProperty.call(val, priority[j])) {
        var hit = scan(val[priority[j]], depth + 1);
        if (hit) return hit;
      }
    }
    var keys = Object.keys(val);
    for (var k = 0; k < keys.length; k++) {
      if (priority.indexOf(keys[k]) >= 0) continue;
      var sub = scan(val[keys[k]], depth + 1);
      if (sub) return sub;
    }
    return null;
  }
  var roots = [window.__pace_f, window._ROUTER_DATA, window.__INITIAL_STATE__, window.__NEXT_DATA__, window.SSR_RENDER_DATA];
  for (var r = 0; r < roots.length; r++) {
    seen = 0;
    var hit = scan(roots[r], 0);
    if (hit) return JSON.stringify({aweme_detail: hit});
  }
  var scripts = document.scripts || [];
  for (var s = 0; s < scripts.length; s++) {
    var txt = scripts[s].textContent || '';
    if (txt.indexOf(wanted) < 0 || txt.length > 6000000) continue;
    try {
      var trimmed = txt.trim();
      var marker = '__pace_f.push(';
      var idx = trimmed.indexOf(marker);
      var parsed = null;
      if (idx >= 0 && idx < 24) {
        var close = trimmed.lastIndexOf(')');
        if (close > idx + marker.length) {
          parsed = JSON.parse(trimmed.slice(idx + marker.length, close));
        }
      } else {
        if (scripts[s].id === 'RENDER_DATA') trimmed = decodeURIComponent(trimmed);
        parsed = JSON.parse(trimmed);
      }
      seen = 0;
      var fromScript = scan(parsed, 0);
      if (fromScript) return JSON.stringify({aweme_detail: fromScript});
    } catch(e) {}
  }
  return '';
})()`, string(quoted))
}
