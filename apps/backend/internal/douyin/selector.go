package douyin

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

var (
	urlRegex       = regexp.MustCompile(`https?://[^\s\x00-\x1f<>"']+`)
	pathAwemeRegex = regexp.MustCompile(`(?i)/(?:video|note|slides)/(\d{8,})`)
	jsonAwemeRegex = regexp.MustCompile(`(?i)["']aweme_id["']\s*[:=]\s*["']?(\d{8,})`)
	digitsRegex    = regexp.MustCompile(`^\d{8,}$`)
)

var watermarkHints = []string{
	"tplv-dy-water",
	"dy-water",
	"owner_watermark",
	"watermark_image",
	"watermark=1",
	"playwm",
}

type VideoCandidate struct {
	URLs       []string `json:"urls"`
	Width      int      `json:"width"`
	Height     int      `json:"height"`
	BitRate    int      `json:"bit_rate"`
	DurationMs int64    `json:"duration_ms"`
	Source     string   `json:"source"`
}

type ParsedVideo struct {
	AwemeID          string           `json:"aweme_id"`
	Title            string           `json:"title"`
	Author           string           `json:"author"`
	DurationSec      float64          `json:"duration_sec"`
	CoverURL         string           `json:"cover_url"`
	PlayURLs         []string         `json:"play_urls"`
	FallbackPlayURLs []string         `json:"fallback_play_urls"`
	AudioURLs        []string         `json:"audio_urls"`
	MusicURLs        []string         `json:"music_urls"`
	IsAudioOnly      bool             `json:"is_audio_only"`
	Candidates       []VideoCandidate `json:"candidates"`
	CapturedBy       string           `json:"captured_by"`
}

func ExtractShareURL(text string) string {
	matches := urlRegex.FindAllString(text, -1)
	for _, m := range matches {
		candidate := trimTrailingPunctuation(m)
		u, err := url.Parse(candidate)
		if err != nil {
			continue
		}
		if (strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) && IsDouyinHost(u.Hostname()) {
			if strings.EqualFold(u.Scheme, "http") {
				return "https" + candidate[4:]
			}
			return candidate
		}
	}
	return ""
}

func IsDouyinHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "douyin.com" ||
		strings.HasSuffix(h, ".douyin.com") ||
		h == "iesdouyin.com" ||
		strings.HasSuffix(h, ".iesdouyin.com")
}

func ExtractAwemeID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if u, err := url.Parse(raw); err == nil {
		if qid := u.Query().Get("aweme_id"); digitsRegex.MatchString(qid) {
			return qid
		}
		if m := pathAwemeRegex.FindStringSubmatch(u.Path); len(m) == 2 {
			return m[1]
		}
	}
	if m := jsonAwemeRegex.FindStringSubmatch(raw); len(m) == 2 {
		return m[1]
	}
	return ""
}

func IsWatermarkedURL(raw string) bool {
	lower := strings.ToLower(raw)
	for _, hint := range watermarkHints {
		if strings.Contains(lower, hint) {
			return true
		}
	}
	return false
}

func ParseAwemeDetailJSON(rawJSON []byte, capturedBy string) (*ParsedVideo, error) {
	var root map[string]any
	if err := json.Unmarshal(rawJSON, &root); err != nil {
		return nil, fmt.Errorf("解析作品 JSON 失败: %w", err)
	}

	detail := findDetailMap(root)
	if detail == nil {
		return nil, fmt.Errorf("响应中缺少 aweme_detail 字段")
	}

	awemeID := firstString(detail, "aweme_id", "awemeId")
	if awemeID == "" {
		return nil, fmt.Errorf("作品 JSON 缺少 aweme_id")
	}

	title := strings.TrimSpace(firstString(detail, "desc"))
	if title == "" {
		title = "未命名抖音视频"
	}

	author := "未知作者"
	if authorObj := asMap(firstAny(detail, "author", "authorInfo")); authorObj != nil {
		if nick := strings.TrimSpace(firstString(authorObj, "nickname", "name")); nick != "" {
			author = nick
		}
	}

	musicURLs := extractMusicURLs(detail)
	videoObj := asMap(detail["video"])
	if videoObj == nil {
		if len(musicURLs) > 0 {
			durMs := firstInt64(detail, "duration")
			if mObj := asMap(detail["music"]); mObj != nil && durMs <= 0 {
				if sec := firstInt64(mObj, "duration"); sec > 0 {
					durMs = sec * 1000
				}
			}
			return &ParsedVideo{
				AwemeID:     awemeID,
				Title:       title,
				Author:      author,
				DurationSec: float64(durMs) / 1000.0,
				CoverURL:    extractGalleryOrMusicCover(detail),
				MusicURLs:   musicURLs,
				IsAudioOnly: true,
				CapturedBy:  capturedBy,
			}, nil
		}
		return nil, fmt.Errorf("该链接可能是纯图集，未找到视频流或配音信息")
	}

	durationMs := firstInt64(videoObj, "duration")
	if durationMs <= 0 {
		durationMs = firstInt64(detail, "duration")
	}
	coverURL := extractCoverURL(videoObj)
	candidates := collectVideoCandidates(videoObj)
	audioURLs := collectSeparateAudioURLs(videoObj)
	fallbackPlayURLs := collectMergedPlayAddrURLs(videoObj)

	if len(candidates) == 0 && len(audioURLs) == 0 && len(musicURLs) == 0 {
		return nil, fmt.Errorf("未从作品数据中提取到可用视频或音频地址")
	}

	// 按清晰度/码率综合排序，同时过滤水印地址
	sort.SliceStable(candidates, func(i, j int) bool {
		pi := int64(candidates[i].Width) * int64(candidates[i].Height)
		pj := int64(candidates[j].Width) * int64(candidates[j].Height)
		if pi != pj {
			return pi > pj
		}
		return candidates[i].BitRate > candidates[j].BitRate
	})

	// 洗稿场景优先选择 720p~1080p 中等码率的无水印流，兼顾清晰度和下载速度
	playURLs := pickBestCleanURLs(candidates)
	if len(playURLs) == 0 && len(audioURLs) == 0 && len(musicURLs) == 0 {
		return nil, fmt.Errorf("未找到可用的无水印视频地址")
	}

	return &ParsedVideo{
		AwemeID:          awemeID,
		Title:            title,
		Author:           author,
		DurationSec:      float64(durationMs) / 1000.0,
		CoverURL:         coverURL,
		PlayURLs:         playURLs,
		FallbackPlayURLs: fallbackPlayURLs,
		AudioURLs:        audioURLs,
		MusicURLs:        musicURLs,
		IsAudioOnly:      len(playURLs) == 0,
		Candidates:       candidates,
		CapturedBy:       capturedBy,
	}, nil
}

func pickBestCleanURLs(candidates []VideoCandidate) []string {
	var preferred []string
	var fallback []string
	for _, c := range candidates {
		clean := filterCleanURLs(c.URLs)
		if len(clean) == 0 {
			continue
		}
		if len(fallback) == 0 {
			fallback = clean
		}
		shortEdge := c.Width
		if c.Height > 0 && (shortEdge == 0 || c.Height < shortEdge) {
			shortEdge = c.Height
		}
		if shortEdge >= 540 && shortEdge <= 1080 {
			preferred = clean
		}
	}
	if len(preferred) > 0 {
		return preferred
	}
	return fallback
}

func filterCleanURLs(urls []string) []string {
	seen := make(map[string]struct{}, len(urls))
	out := make([]string, 0, len(urls))
	for _, u := range urls {
		u = strings.TrimSpace(u)
		if u == "" || IsWatermarkedURL(u) {
			continue
		}
		if strings.HasPrefix(u, "http://") {
			u = "https://" + strings.TrimPrefix(u, "http://")
		}
		if !strings.HasPrefix(u, "https://") {
			continue
		}
		if _, ok := seen[u]; ok {
			continue
		}
		seen[u] = struct{}{}
		out = append(out, u)
	}
	return out
}

func collectVideoCandidates(videoObj map[string]any) []VideoCandidate {
	var out []VideoCandidate
	globalDur := firstInt64(videoObj, "duration")

	if bitRates := asSlice(firstAny(videoObj, "bit_rate", "bitRateList")); len(bitRates) > 0 {
		for idx, item := range bitRates {
			entry := asMap(item)
			if entry == nil {
				continue
			}
			playAddr := firstAny(entry, "play_addr", "playAddr")
			urls := extractURLList(playAddr)
			if len(urls) == 0 {
				continue
			}
			w, h := extractDimensions(playAddr, entry)
			out = append(out, VideoCandidate{
				URLs:       urls,
				Width:      w,
				Height:     h,
				BitRate:    int(firstInt64(entry, "bit_rate", "bitRate")),
				DurationMs: globalDur,
				Source:     fmt.Sprintf("bit_rate[%d]", idx),
			})
		}
	}

	playKeys := []string{
		"play_addr_h264", "playAddrH264",
		"play_addr_265", "playAddrH265",
		"play_addr", "playAddr",
	}
	for _, key := range playKeys {
		playAddr := videoObj[key]
		urls := extractURLList(playAddr)
		if len(urls) == 0 {
			continue
		}
		w, h := extractDimensions(playAddr, videoObj)
		out = append(out, VideoCandidate{
			URLs:       urls,
			Width:      w,
			Height:     h,
			DurationMs: globalDur,
			Source:     key,
		})
	}
	return out
}

// collectMergedPlayAddrURLs 专门收集更可能是音画合并流（非 DASH 纯视频轨）的 play_addr 候选。
func collectMergedPlayAddrURLs(videoObj map[string]any) []string {
	var raw []string
	for _, key := range []string{"play_addr", "playAddr", "play_addr_h264", "playAddrH264", "download_addr", "downloadAddr"} {
		raw = append(raw, extractURLList(videoObj[key])...)
	}
	return filterCleanURLs(raw)
}

// collectSeparateAudioURLs 提取抖音 DASH 音画分离场景下的独立音轨（bit_rate_audio / audio_addr）。
func collectSeparateAudioURLs(videoObj map[string]any) []string {
	var raw []string
	if audioList := asSlice(firstAny(videoObj, "bit_rate_audio", "bitRateAudio", "audio_list", "audioList")); len(audioList) > 0 {
		for _, item := range audioList {
			entry := asMap(item)
			if entry == nil {
				continue
			}
			if meta := asMap(firstAny(entry, "audio_meta", "audioMeta")); meta != nil {
				raw = append(raw, extractURLList(firstAny(meta, "url_list", "urlList"))...)
				if ul := asMap(firstAny(meta, "url_list", "urlList")); ul != nil {
					for _, k := range []string{"main_url", "mainUrl", "backup_url", "backupUrl", "fallback_url", "fallbackUrl"} {
						if u := firstString(ul, k); u != "" {
							raw = append(raw, u)
						}
					}
				}
			}
			raw = append(raw, extractURLList(firstAny(entry, "play_addr", "playAddr", "url_list", "urlList"))...)
			if u := firstString(entry, "main_url", "backup_url", "url", "src"); u != "" {
				raw = append(raw, u)
			}
		}
	}
	for _, key := range []string{"audio_addr", "audioAddr", "audio"} {
		raw = append(raw, extractURLList(videoObj[key])...)
	}
	return normalizeHTTPSURLs(raw)
}

// extractMusicURLs 提取作品自带原声/配乐直链（music.play_url），兜底静音视频和图集配音。
func extractMusicURLs(detail map[string]any) []string {
	musicObj := asMap(firstAny(detail, "music", "musicInfo"))
	if musicObj == nil {
		return nil
	}
	var raw []string
	for _, key := range []string{"play_url", "playUrl", "play_addr", "playAddr"} {
		raw = append(raw, extractURLList(musicObj[key])...)
	}
	if u := firstString(musicObj, "url", "playUrl"); strings.HasPrefix(u, "http") {
		raw = append(raw, u)
	}
	return normalizeHTTPSURLs(raw)
}

func extractGalleryOrMusicCover(detail map[string]any) string {
	if imgs := asSlice(firstAny(detail, "images", "image_list", "imageList")); len(imgs) > 0 {
		if firstImg := asMap(imgs[0]); firstImg != nil {
			urls := extractURLList(firstImg)
			if len(urls) > 0 {
				return normalizeHTTPSURLs(urls)[0]
			}
		}
	}
	if mObj := asMap(firstAny(detail, "music", "musicInfo")); mObj != nil {
		for _, k := range []string{"cover_large", "coverLarge", "cover_medium", "coverMedium"} {
			if urls := normalizeHTTPSURLs(extractURLList(mObj[k])); len(urls) > 0 {
				return urls[0]
			}
		}
	}
	return ""
}

func normalizeHTTPSURLs(urls []string) []string {
	seen := make(map[string]struct{}, len(urls))
	out := make([]string, 0, len(urls))
	for _, u := range urls {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		if strings.HasPrefix(u, "http://") {
			u = "https://" + strings.TrimPrefix(u, "http://")
		}
		if !strings.HasPrefix(u, "https://") {
			continue
		}
		if _, ok := seen[u]; ok {
			continue
		}
		seen[u] = struct{}{}
		out = append(out, u)
	}
	return out
}

func extractCoverURL(videoObj map[string]any) string {
	for _, key := range []string{"origin_cover", "originCover", "cover", "dynamic_cover", "dynamicCover"} {
		urls := extractURLList(videoObj[key])
		for _, u := range urls {
			if strings.HasPrefix(u, "http://") {
				return "https://" + strings.TrimPrefix(u, "http://")
			}
			if strings.HasPrefix(u, "https://") {
				return u
			}
		}
	}
	return ""
}

func extractURLList(v any) []string {
	if v == nil {
		return nil
	}
	switch x := v.(type) {
	case string:
		if strings.HasPrefix(x, "http") {
			return []string{x}
		}
	case []any:
		var out []string
		for _, item := range x {
			switch elem := item.(type) {
			case string:
				if strings.HasPrefix(elem, "http") {
					out = append(out, elem)
				}
			case map[string]any:
				if src := firstString(elem, "src", "url"); strings.HasPrefix(src, "http") {
					out = append(out, src)
				}
			}
		}
		return out
	case map[string]any:
		if list := extractURLList(firstAny(x, "url_list", "urlList")); len(list) > 0 {
			return list
		}
		if src := firstString(x, "src", "url"); strings.HasPrefix(src, "http") {
			return []string{src}
		}
	}
	return nil
}

func extractDimensions(primary any, fallback map[string]any) (int, int) {
	var w, h int
	if m := asMap(primary); m != nil {
		w = int(firstInt64(m, "width", "w"))
		h = int(firstInt64(m, "height", "h"))
	}
	if w == 0 && fallback != nil {
		w = int(firstInt64(fallback, "width", "w"))
	}
	if h == 0 && fallback != nil {
		h = int(firstInt64(fallback, "height", "h"))
	}
	return w, h
}

func findDetailMap(root map[string]any) map[string]any {
	if d := asMap(firstAny(root, "aweme_detail", "awemeDetail")); d != nil {
		return d
	}
	if firstString(root, "aweme_id", "awemeId") != "" && root["video"] != nil {
		return root
	}
	return nil
}

func firstAny(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			return v
		}
	}
	return nil
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch s := v.(type) {
			case string:
				if s != "" {
					return s
				}
			case json.Number:
				return s.String()
			case float64:
				return fmt.Sprintf("%.0f", s)
			}
		}
	}
	return ""
}

func firstInt64(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch n := v.(type) {
			case float64:
				return int64(n)
			case int64:
				return n
			case int:
				return int64(n)
			case json.Number:
				if parsed, err := n.Int64(); err == nil {
					return parsed
				}
			}
		}
	}
	return 0
}

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func asSlice(v any) []any {
	if s, ok := v.([]any); ok {
		return s
	}
	return nil
}

func trimTrailingPunctuation(s string) string {
	return strings.TrimRight(s, ".,;:!?)]}，。；：！？）】》")
}
