package media

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"video-bleach/apps/backend/internal/model"
)

type Processor struct {
	FFmpegPath  string
	FFprobePath string
}

type ProbeInfo struct {
	DurationSec float64
	Width       int
	Height      int
	SampleRate  int
	Channels    int
	BitRate     int64
}

func (p *Processor) CheckAvailable(ctx context.Context) (string, error) {
	cmd := exec.CommandContext(ctx, p.ffmpeg(), "-version")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	firstLine := strings.Split(strings.TrimSpace(string(out)), "\n")[0]
	return firstLine, nil
}

func (p *Processor) ffmpeg() string {
	if strings.TrimSpace(p.FFmpegPath) == "" {
		return "ffmpeg"
	}
	return p.FFmpegPath
}

func (p *Processor) ffprobe() string {
	if strings.TrimSpace(p.FFprobePath) == "" {
		return "ffprobe"
	}
	return p.FFprobePath
}

func (p *Processor) Probe(ctx context.Context, path string) (ProbeInfo, error) {
	cmd := exec.CommandContext(ctx, p.ffprobe(),
		"-v", "error",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		return ProbeInfo{}, fmt.Errorf("ffprobe 解析媒体失败: %w", err)
	}
	var parsed struct {
		Format struct {
			Duration string `json:"duration"`
			BitRate  string `json:"bit_rate"`
		} `json:"format"`
		Streams []struct {
			CodecType  string `json:"codec_type"`
			Width      int    `json:"width"`
			Height     int    `json:"height"`
			SampleRate string `json:"sample_rate"`
			Channels   int    `json:"channels"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return ProbeInfo{}, err
	}
	info := ProbeInfo{}
	if parsed.Format.Duration != "" {
		info.DurationSec, _ = strconv.ParseFloat(parsed.Format.Duration, 64)
	}
	if parsed.Format.BitRate != "" {
		info.BitRate, _ = strconv.ParseInt(parsed.Format.BitRate, 10, 64)
	}
	for _, s := range parsed.Streams {
		if s.CodecType == "video" && info.Width == 0 {
			info.Width = s.Width
			info.Height = s.Height
		}
		if s.CodecType == "audio" && info.SampleRate == 0 {
			info.SampleRate, _ = strconv.Atoi(s.SampleRate)
			info.Channels = s.Channels
		}
	}
	return info, nil
}

// HasAudioStream 检测媒体文件是否包含有效音频轨。
func (p *Processor) HasAudioStream(ctx context.Context, path string) bool {
	info, err := p.Probe(ctx, path)
	if err != nil {
		return false
	}
	return info.Channels > 0 || info.SampleRate > 0
}

// MuxVideoAndAudio 将无声视频与独立音轨无损合并为带声音的完整 MP4（原地替换或写入新文件）。
func (p *Processor) MuxVideoAndAudio(ctx context.Context, videoPath, audioPath, outPath string) error {
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	tmpOut := outPath + ".mux.mp4"
	if err := p.runFFmpeg(ctx,
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", videoPath,
		"-i", audioPath,
		"-map", "0:v:0",
		"-map", "1:a:0",
		"-c:v", "copy",
		"-c:a", "aac", "-b:a", "128k",
		"-shortest",
		"-movflags", "+faststart",
		tmpOut,
	); err != nil {
		_ = os.Remove(tmpOut)
		return err
	}
	return os.Rename(tmpOut, outPath)
}

// ExtractAudio 从视频中抽取 16kHz 单声道 MP3 音频，便于 ASR 与语气分析。
func (p *Processor) ExtractAudio(ctx context.Context, videoPath, audioOutPath string) error {
	if err := os.MkdirAll(filepath.Dir(audioOutPath), 0o755); err != nil {
		return err
	}
	return p.runFFmpeg(ctx,
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", videoPath,
		"-vn",
		"-ac", "1",
		"-ar", "16000",
		"-b:a", "64k",
		audioOutPath,
	)
}

// ConvertToMP3 将任意音频（如 macOS/iPhone 录音的 .m4a）转码为标准 MP3，兼容 Seedance audio_url（仅支持 mp3/wav）。
func (p *Processor) ConvertToMP3(ctx context.Context, srcPath, outMP3Path string, maxSec float64) error {
	return p.TrimAudioToMP3(ctx, srcPath, outMP3Path, 0, maxSec)
}

// TrimAudioToMP3 从指定起始秒截取并转码为标准 44.1kHz MP3（用于控制 Seedance 多参考音频总时长 ≤15s）。
func (p *Processor) TrimAudioToMP3(ctx context.Context, srcPath, outMP3Path string, startSec, maxSec float64) error {
	if err := os.MkdirAll(filepath.Dir(outMP3Path), 0o755); err != nil {
		return err
	}
	args := []string{"-y", "-hide_banner", "-loglevel", "error"}
	if startSec > 0 {
		args = append(args, "-ss", fmt.Sprintf("%.2f", startSec))
	}
	args = append(args, "-i", srcPath, "-vn")
	if maxSec > 0 {
		args = append(args, "-t", fmt.Sprintf("%.2f", maxSec))
	}
	args = append(args,
		"-ac", "2",
		"-ar", "44100",
		"-c:a", "libmp3lame",
		"-b:a", "128k",
		outMP3Path,
	)
	return p.runFFmpeg(ctx, args...)
}

// ExtractFrame 截取视频指定时间点的一帧（如封面或末帧续接）。
func (p *Processor) ExtractFrame(ctx context.Context, videoPath, imageOutPath string, atEnd bool) error {
	if err := os.MkdirAll(filepath.Dir(imageOutPath), 0o755); err != nil {
		return err
	}
	if atEnd {
		return p.runFFmpeg(ctx,
			"-y", "-hide_banner", "-loglevel", "error",
			"-sseof", "-0.2",
			"-i", videoPath,
			"-frames:v", "1",
			"-q:v", "2",
			imageOutPath,
		)
	}
	return p.runFFmpeg(ctx,
		"-y", "-hide_banner", "-loglevel", "error",
		"-ss", "0.5",
		"-i", videoPath,
		"-frames:v", "1",
		"-q:v", "2",
		imageOutPath,
	)
}

type Keyframe struct {
	TimeSec float64
	Path    string
}

// ExtractKeyframes 按等距时间点从原视频抽取关键帧（缩小至最大宽 480px JPEG，供多模态视觉大模型分析动作与分镜）。
func (p *Processor) ExtractKeyframes(ctx context.Context, videoPath, outDir string, maxFrames int) ([]Keyframe, error) {
	if maxFrames <= 0 {
		maxFrames = 8
	}
	info, err := p.Probe(ctx, videoPath)
	if err != nil {
		return nil, err
	}
	dur := info.DurationSec
	if dur <= 0.5 {
		dur = 3.0
	}
	count := maxFrames
	if dur < float64(count)*1.2 {
		count = int(math.Max(3, math.Floor(dur/1.2)))
	}
	if count > maxFrames {
		count = maxFrames
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}

	frames := make([]Keyframe, 0, count)
	start := math.Min(0.3, dur*0.05)
	end := math.Max(start+0.2, dur-0.3)
	step := 0.0
	if count > 1 {
		step = (end - start) / float64(count-1)
	}
	for i := 0; i < count; i++ {
		ts := start + float64(i)*step
		outPath := filepath.Join(outDir, fmt.Sprintf("kf_%02d.jpg", i+1))
		if err := p.runFFmpeg(ctx,
			"-y", "-hide_banner", "-loglevel", "error",
			"-ss", fmt.Sprintf("%.2f", ts),
			"-i", videoPath,
			"-frames:v", "1",
			"-vf", "scale='min(480,iw)':-2",
			"-q:v", "4",
			outPath,
		); err != nil {
			continue
		}
		frames = append(frames, Keyframe{
			TimeSec: math.Round(ts*10) / 10,
			Path:    outPath,
		})
	}
	if len(frames) == 0 {
		return nil, fmt.Errorf("未能从原视频抽取到有效关键帧")
	}
	return frames, nil
}

type AudioSegment struct {
	Path        string
	StartSec    float64
	DurationSec float64
}

var silenceEndRegex = regexp.MustCompile(`silence_end:\s*([0-9.]+)\s*\|\s*silence_duration:\s*([0-9.]+)`)

// SplitAudioBySilence 利用 FFmpeg silencedetect 在自然气口处切分长音频，避免切在字中间。
func (p *Processor) SplitAudioBySilence(ctx context.Context, audioPath, outDir string, targetSec, maxSec int) ([]AudioSegment, error) {
	if targetSec < 5 {
		targetSec = 10
	}
	if maxSec < targetSec {
		maxSec = 13
	}
	info, err := p.Probe(ctx, audioPath)
	if err != nil {
		return nil, err
	}
	if info.DurationSec <= float64(maxSec)+0.5 {
		return []AudioSegment{{Path: audioPath, StartSec: 0, DurationSec: info.DurationSec}}, nil
	}

	pauses := p.detectSilenceMidpoints(ctx, audioPath)
	cutPoints := chooseCutPoints(info.DurationSec, float64(targetSec), float64(maxSec), pauses)

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	segments := make([]AudioSegment, 0, len(cutPoints)-1)
	for i := 0; i < len(cutPoints)-1; i++ {
		start := cutPoints[i]
		dur := cutPoints[i+1] - start
		if dur < 0.4 {
			continue
		}
		outPath := filepath.Join(outDir, fmt.Sprintf("seg_%02d.mp3", i+1))
		if err := p.runFFmpeg(ctx,
			"-y", "-hide_banner", "-loglevel", "error",
			"-ss", fmt.Sprintf("%.3f", start),
			"-t", fmt.Sprintf("%.3f", dur),
			"-i", audioPath,
			"-ac", "1", "-ar", "16000", "-b:a", "96k",
			outPath,
		); err != nil {
			return nil, err
		}
		segments = append(segments, AudioSegment{
			Path:        outPath,
			StartSec:    start,
			DurationSec: dur,
		})
	}
	return segments, nil
}

func (p *Processor) detectSilenceMidpoints(ctx context.Context, audioPath string) []float64 {
	cmd := exec.CommandContext(ctx, p.ffmpeg(),
		"-hide_banner", "-i", audioPath,
		"-af", "silencedetect=noise=-32dB:d=0.22",
		"-f", "null", "-",
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	_ = cmd.Run()

	matches := silenceEndRegex.FindAllStringSubmatch(stderr.String(), -1)
	points := make([]float64, 0, len(matches))
	for _, m := range matches {
		if len(m) != 3 {
			continue
		}
		endSec, err1 := strconv.ParseFloat(m[1], 64)
		durSec, err2 := strconv.ParseFloat(m[2], 64)
		if err1 == nil && err2 == nil {
			mid := endSec - durSec/2.0
			if mid > 0 {
				points = append(points, mid)
			}
		}
	}
	return points
}

func chooseCutPoints(totalSec, targetSec, maxSec float64, pauses []float64) []float64 {
	points := []float64{0}
	cur := 0.0
	minSeg := math.Max(4.5, targetSec-3.5)
	for cur+maxSec < totalSec-1.0 {
		ideal := cur + targetSec
		best := -1.0
		bestDist := math.MaxFloat64
		for _, pt := range pauses {
			if pt >= cur+minSeg && pt <= cur+maxSec {
				d := math.Abs(pt - ideal)
				if d < bestDist {
					bestDist = d
					best = pt
				}
			}
		}
		if best < 0 {
			best = cur + targetSec
		}
		points = append(points, best)
		cur = best
	}
	points = append(points, totalSec)
	return points
}

// TrimVideoClip 从参考视频中截取指定时间段的片段（作为 Seedance reference_video 使用）。
func (p *Processor) TrimVideoClip(ctx context.Context, videoPath, outPath string, startSec, durationSec float64) error {
	if durationSec <= 0 {
		durationSec = 10
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	return p.runFFmpeg(ctx,
		"-y", "-hide_banner", "-loglevel", "error",
		"-ss", fmt.Sprintf("%.2f", math.Max(0, startSec)),
		"-t", fmt.Sprintf("%.2f", durationSec),
		"-i", videoPath,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23",
		"-c:a", "aac", "-b:a", "96k",
		"-movflags", "+faststart",
		outPath,
	)
}

// SplitAudioSegments 按指定时长把长音频切分为多段（兼容旧调用）。
func (p *Processor) SplitAudioSegments(ctx context.Context, audioPath, outDir string, segmentSec int) ([]string, error) {
	segs, err := p.SplitAudioBySilence(ctx, audioPath, outDir, segmentSec, segmentSec+2)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(segs))
	for _, s := range segs {
		out = append(out, s.Path)
	}
	return out, nil
}

// ConcatVideos 将多个分段生成的视频统一规格后平滑拼接（避免各段编码/采样率微小差异导致拼接失败）。
func (p *Processor) ConcatVideos(ctx context.Context, clipPaths []string, outPath string) error {
	if len(clipPaths) == 0 {
		return fmt.Errorf("没有可拼接的视频片段")
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	if len(clipPaths) == 1 {
		raw, err := os.ReadFile(clipPaths[0])
		if err != nil {
			return err
		}
		return os.WriteFile(outPath, raw, 0o644)
	}

	firstInfo, _ := p.Probe(ctx, clipPaths[0])
	targetW := firstInfo.Width
	targetH := firstInfo.Height
	if targetW <= 0 || targetH <= 0 {
		targetW, targetH = 720, 1280
	}

	args := []string{"-y", "-hide_banner", "-loglevel", "error"}
	var filterParts []string
	var concatInputs []string
	for i, clip := range clipPaths {
		args = append(args, "-i", clip)
		filterParts = append(filterParts,
			fmt.Sprintf("[%d:v]scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,fps=30,setsar=1,format=yuv420p[v%d]", i, targetW, targetH, targetW, targetH, i),
			fmt.Sprintf("[%d:a]aresample=44100,aformat=channel_layouts=stereo[a%d]", i, i),
		)
		concatInputs = append(concatInputs, fmt.Sprintf("[v%d][a%d]", i, i))
	}
	filterParts = append(filterParts,
		fmt.Sprintf("%sconcat=n=%d:v=1:a=1[vout][aout]", strings.Join(concatInputs, ""), len(clipPaths)),
	)

	args = append(args,
		"-filter_complex", strings.Join(filterParts, ";"),
		"-map", "[vout]",
		"-map", "[aout]",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "20",
		"-c:a", "aac", "-b:a", "128k",
		"-movflags", "+faststart",
		outPath,
	)

	if err := p.runFFmpeg(ctx, args...); err != nil {
		// 容错回退：若某片段无音轨，改用纯视频流拼接
		return p.concatVideosSimple(ctx, clipPaths, outPath)
	}
	return nil
}

func (p *Processor) concatVideosSimple(ctx context.Context, clipPaths []string, outPath string) error {
	listPath := outPath + ".concat.txt"
	var buf strings.Builder
	for _, clip := range clipPaths {
		absClip, err := filepath.Abs(clip)
		if err != nil {
			return err
		}
		escaped := strings.ReplaceAll(absClip, "'", "'\\''")
		buf.WriteString("file '")
		buf.WriteString(escaped)
		buf.WriteString("'\n")
	}
	if err := os.WriteFile(listPath, []byte(buf.String()), 0o644); err != nil {
		return err
	}
	defer os.Remove(listPath)

	return p.runFFmpeg(ctx,
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "concat", "-safe", "0",
		"-i", listPath,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "20",
		"-c:a", "aac", "-b:a", "128k",
		"-movflags", "+faststart",
		outPath,
	)
}

type PostEditOptions struct {
	VideoPath        string
	OutPath          string
	EnableSubtitle   bool
	SubtitleText     string
	Utterances       []model.Utterance
	SubtitleColor    string
	SubtitleFontSize int
	BGMPath          string
	BGMVolume        float64
}

// PostEdit 对生成视频进行后期合成：烧录字幕、叠加可选 BGM。
func (p *Processor) PostEdit(ctx context.Context, opts PostEditOptions) error {
	if err := os.MkdirAll(filepath.Dir(opts.OutPath), 0o755); err != nil {
		return err
	}
	info, err := p.Probe(ctx, opts.VideoPath)
	if err != nil {
		return err
	}

	var assPath string
	if opts.EnableSubtitle && strings.TrimSpace(opts.SubtitleText) != "" {
		assPath = opts.OutPath + ".sub.ass"
		ass := buildASS(opts.SubtitleText, opts.Utterances, info.DurationSec, info.Width, info.Height, opts.SubtitleColor, opts.SubtitleFontSize)
		if err := os.WriteFile(assPath, []byte(ass), 0o644); err != nil {
			return err
		}
		defer os.Remove(assPath)
	}

	hasBGM := strings.TrimSpace(opts.BGMPath) != ""
	if hasBGM {
		if _, err := os.Stat(opts.BGMPath); err != nil {
			hasBGM = false
		}
	}

	if assPath == "" && !hasBGM {
		raw, err := os.ReadFile(opts.VideoPath)
		if err != nil {
			return err
		}
		return os.WriteFile(opts.OutPath, raw, 0o644)
	}

	args := []string{"-y", "-hide_banner", "-loglevel", "error", "-i", opts.VideoPath}
	if hasBGM {
		args = append(args, "-stream_loop", "-1", "-i", opts.BGMPath)
	}

	if assPath != "" {
		escapedAss := escapeFFmpegFilterPath(assPath)
		args = append(args, "-vf", "ass='"+escapedAss+"'")
	}

	if hasBGM {
		vol := opts.BGMVolume
		if vol <= 0 || vol > 1 {
			vol = 0.18
		}
		args = append(args,
			"-filter_complex", fmt.Sprintf("[1:a]volume=%.2f[bgm];[0:a][bgm]amix=inputs=2:duration=first:dropout_transition=2[aout]", vol),
			"-map", "0:v:0",
			"-map", "[aout]",
		)
	} else {
		args = append(args, "-map", "0:v:0", "-map", "0:a?")
	}

	args = append(args,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "20",
		"-c:a", "aac", "-b:a", "128k",
		"-shortest",
		"-movflags", "+faststart",
		opts.OutPath,
	)

	return p.runFFmpeg(ctx, args...)
}

func (p *Processor) runFFmpeg(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, p.ffmpeg(), args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return fmt.Errorf("FFmpeg 执行失败: %s", msg)
		}
		return fmt.Errorf("FFmpeg 执行失败: %w", err)
	}
	return nil
}

func escapeFFmpegFilterPath(p string) string {
	s := strings.ReplaceAll(p, "\\", "/")
	s = strings.ReplaceAll(s, ":", "\\:")
	s = strings.ReplaceAll(s, "'", "\\'")
	return s
}

func buildASS(text string, utterances []model.Utterance, totalDurationSec float64, width, height int, hexColor string, fontSize int) string {
	if width <= 0 {
		width = 720
	}
	if height <= 0 {
		height = 1280
	}
	if fontSize <= 0 {
		fontSize = 18
	}
	scaledFont := int(float64(fontSize) * float64(height) / 420.0)
	if scaledFont < 24 {
		scaledFont = 24
	}
	assColor := hexToASSColor(hexColor)
	marginV := int(float64(height) * 0.14)

	var b strings.Builder
	b.WriteString("[Script Info]\n")
	b.WriteString("ScriptType: v4.00+\n")
	b.WriteString(fmt.Sprintf("PlayResX: %d\n", width))
	b.WriteString(fmt.Sprintf("PlayResY: %d\n\n", height))
	b.WriteString("[V4+ Styles]\n")
	b.WriteString("Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	b.WriteString(fmt.Sprintf("Style: Default,PingFang SC,%d,%s,&H000000FF,&H00000000,&H64000000,-1,0,0,0,100,100,1,0,1,3,1,2,40,40,%d,1\n\n", scaledFont, assColor, marginV))
	b.WriteString("[Events]\n")
	b.WriteString("Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")

	lines := splitSubtitleLines(text)
	if len(lines) == 0 {
		return b.String()
	}
	if totalDurationSec <= 0 {
		totalDurationSec = float64(len([]rune(text))) / 4.2
	}
	totalRunes := 0
	for _, l := range lines {
		totalRunes += len([]rune(l))
	}
	if totalRunes == 0 {
		totalRunes = 1
	}

	cur := 0.0
	for _, line := range lines {
		dur := totalDurationSec * float64(len([]rune(line))) / float64(totalRunes)
		if dur < 0.8 {
			dur = 0.8
		}
		end := math.Min(cur+dur, totalDurationSec)
		b.WriteString(fmt.Sprintf("Dialogue: 0,%s,%s,Default,,0,0,0,,%s\n", formatASSTime(cur), formatASSTime(end), sanitizeASSText(line)))
		cur = end
	}
	return b.String()
}

func splitSubtitleLines(text string) []string {
	replacer := strings.NewReplacer("\r\n", "\n", "。", "。\n", "！", "！\n", "？", "？\n", "；", "；\n", "，", "，\n", ",", ",\n")
	rawLines := strings.Split(replacer.Replace(strings.TrimSpace(text)), "\n")
	var out []string
	for _, line := range rawLines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		runes := []rune(line)
		for len(runes) > 16 {
			out = append(out, string(runes[:16]))
			runes = runes[16:]
		}
		if len(runes) > 0 {
			out = append(out, string(runes))
		}
	}
	return out
}

func sanitizeASSText(s string) string {
	s = strings.ReplaceAll(s, "{", "(")
	s = strings.ReplaceAll(s, "}", ")")
	return strings.ReplaceAll(s, "\n", "\\N")
}

func formatASSTime(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	h := int(sec) / 3600
	m := (int(sec) % 3600) / 60
	s := int(sec) % 60
	cs := int((sec - math.Floor(sec)) * 100)
	return fmt.Sprintf("%d:%02d:%02d.%02d", h, m, s, cs)
}

func hexToASSColor(hex string) string {
	hex = strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(hex) != 6 {
		return "&H0047E0FF"
	}
	r := hex[0:2]
	g := hex[2:4]
	b := hex[4:6]
	return fmt.Sprintf("&H00%s%s%s", strings.ToUpper(b), strings.ToUpper(g), strings.ToUpper(r))
}
