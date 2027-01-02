package model

import "time"

const (
	DefaultArkBaseURL     = "https://ark.cn-beijing.volces.com/api/v3"
	DefaultArkProjectName = "default"
	DefaultTOSRegion      = "cn-beijing"
	DefaultSpeechBaseURL  = "https://openspeech.bytedance.com"
	DefaultLLMModel      = "doubao-1-5-pro-32k-250115"
	DefaultVisionModel   = "doubao-seed-1-6-250615"
	DefaultSeedanceModel = "doubao-seedance-2-0-mini-260615"
	DefaultASRResourceID = "volc.seedasr.auc"
	DefaultCloneResID    = "volc.megatts.voiceclone"
	DefaultTTSCluster    = "volc_icl"

	TaskModeBleach = "bleach" // 洗稿模式：抖音链接/原视频 -> 语音转文字 -> 洗稿 -> 文字描述动作 + 背景图
	TaskModeSwap   = "swap"   // 换人物模式：本地上传白模视频(视频1) + 手动编写剧本 + 可选背景图(图片2)

	DefaultToneAnalysisPrompt = `你是资深短视频口播导演兼语音语气分析师。请根据提供的原视频逐字稿与语速节奏数据，精准拆解原博主的说话风格，只输出合法 JSON，字段包括：
{
  "emotion": "核心情绪基调（例如：真诚共情、犀利反问、轻松幽默、紧迫干货）",
  "tone_style": "说话语气特点（例如：像朋友聊天娓娓道来、重音落点明确、尾音略微上扬）",
  "pacing": "节奏与停顿特征（例如：前3秒快节奏抛钩子，中段每句留0.4秒气口，结尾放缓强调）",
  "hook_pattern": "开头钩子结构",
  "gesture_cues": "适合搭配的镜头与肢体微动作描述（用于指导视频生成模型）",
  "seedance_tone_directives": "直接可直接嵌入视频生成提示词的1-2句导演语气指令"
}`

	DefaultRewritePrompt = `你是爆款抖音口播洗稿专家。请基于原视频文案和语气分析，完成高质量二次创作（洗稿）：
1. 保留原视频的爆款开头钩子、情绪推进节奏和口语化表达；
2. 彻底重构句式、案例与措辞，避免字面重复，让表达更自然抓耳；
3. 严格控制字数与原视频接近，确保朗读时长相当；
4. 只输出可直接用于口播朗读的正文，不要加“文案如下：”或括号舞台指示。`

	DefaultTitlePrompt = `请根据口播文案生成 1 个高点击率抖音标题（20字以内，有情绪或悬念钩子）和 4-6 个精准热门话题标签。只输出合法 JSON：{"title":"...","hashtags":["#标签1","#标签2"]}`

	// LegacyDefaultVisualAnalysisPrompt 与 LegacyDefaultSeedancePrompt 用于平滑迁移旧版默认模板。
	LegacyDefaultVisualAnalysisPrompt = `你是资深短视频口播视觉导演。我会提供原参考视频按时间顺序抽取的关键帧图片（带时间戳）以及参考文案。
请忽略原出镜人物的具体身份与长相，专注于提取可复用到新形象上的“镜头语言、动作表演与微表情节奏”，只输出合法 JSON：
{
  "scene_lighting": "光线氛围与构图特征（例如：室内自然侧光、人物居中偏上、浅景深暖调背景）",
  "camera_movement": "景别与运镜/切镜节奏（例如：中近景固定机位，中段微推近景突出重点）",
  "expression_style": "面部微表情变化特点（例如：开场挑眉发问、中段真诚微皱眉、结尾微笑肯定）",
  "gesture_timeline": "按秒级时间轴拆解的动作表演脚本（例如：0-3秒：身体略微前倾，右手举起食指强调观点；3-6秒：微微摇头并自然摊手；6-10秒：身体回正，眼神直视镜头坚定点头收尾）",
  "visual_prompt_snippet": "浓缩成一段可直接写入 Seedance 提示词的秒级画面与动作导演指令（80~150字）"
}`

	LegacyDefaultSeedancePrompt = `竖屏写实口播视频。人物外貌、服装与环境光影严格保持图片1的一致性；人声的音色声线严格采用音频1的音色质感；说话时的语气起伏、情绪张力、语速停顿节奏以及背景音乐氛围高度参考音频2。
【语气与节奏】{{tone_directives}}；情绪基调：{{emotion}}；节奏停顿：{{pacing}}；肢体动作：{{gesture_cues}}。
【画面与秒级动作分镜】{{visual_storyboard}}
【口播台词】“{{script}}”
【镜头与画质】{{camera_style}}，人物正对镜头自然讲述，口型与语音精准同步，自然室内光，真实皮肤纹理，画面稳定无文字水印。`

	DefaultVisualAnalysisPrompt = `你是资深短视频口播视觉导演。我会提供原参考视频按时间顺序抽取的关键帧图片（带时间戳）以及参考文案。
因真人肖像与场景版权要求，请严格忽略原出镜人物的具体身份、长相、服装以及原视频的具体背景环境（新视频的人物形象由图片1提供，背景场景由图片2提供），仅专注于以纯文字方式提取可复用的“构图景别、运镜节奏、肢体手势动作与面部微表情变化”，只输出合法 JSON：
{
  "scene_lighting": "人物构图位置与打光氛围建议（请勿描述原视频的具体背景物体，例如：人物居中偏上半身构图、面部柔和侧光与环境光自然融合）",
  "camera_movement": "景别与运镜/切镜节奏（例如：中近景固定机位，中段微推近景突出重点）",
  "expression_style": "面部微表情变化特点（例如：开场挑眉发问、中段真诚微皱眉、结尾微笑肯定）",
  "gesture_timeline": "按秒级时间轴拆解的动作表演脚本（例如：0-3秒：身体略微前倾，右手举起食指强调观点；3-6秒：微微摇头并自然摊手；6-10秒：身体回正，眼神直视镜头坚定点头收尾）",
  "visual_prompt_snippet": "浓缩成一段可直接写入 Seedance 提示词的纯文字秒级动作、表情与运镜导演指令（80~150字，不含原人物外貌与原场景背景描述）"
}`

	DefaultSeedancePrompt = `竖屏写实口播视频。出镜人物的外貌、五官、发型与服装严格保持图片1的一致性；{{background_directive}}；人声的音色声线严格采用音频1的音色质感；说话时的语气起伏、情绪张力、语速停顿节奏以及背景音乐氛围高度参考音频2。
【人物与动作表演】全程仅依据下方文字动作分镜与情绪指令自然演绎表情、手势与肢体语言，动作松弛真实、贴合口播语义。
【语气与节奏】{{tone_directives}}；情绪基调：{{emotion}}；节奏停顿：{{pacing}}；肢体动作：{{gesture_cues}}。
【画面与秒级动作分镜】{{visual_storyboard}}
【口播台词】“{{script}}”
【镜头与画质】{{camera_style}}，人物正对镜头自然讲述，口型与语音精准同步，人物受光与背景环境光影自然融合无抠图感，真实皮肤纹理，画面稳定无文字水印。`

	DefaultSwapSeedancePrompt = `竖屏写实视频。将视频1中的白模主体精准替换为图片1的人物形象，人物的外貌、五官、发型与服装严格保持图片1的一致性；人物的动作姿态、手势节奏、身体走位、景别变化与镜头运镜轨迹严格参考视频1；{{background_directive}}；人声的音色声线严格采用音频1的音色质感。
【情绪与语气】{{tone_directives}}
【口播台词】“{{script}}”
【镜头与画质】{{camera_style}}，人物口型与语音精准同步，真实皮肤与衣料质感，人物受光与场景环境光影自然融合无抠图感，画面稳定流畅无文字水印。`
)

type AppSetting struct {
	ID uint64 `gorm:"primaryKey" json:"id"`

	// 火山方舟（Ark）：LLM、多模态理解、Seedance 视频生成
	ArkBaseURL    string `gorm:"size:255" json:"ark_base_url"`
	ArkAPIKeyEnc  string `gorm:"type:text" json:"-"`
	LLMModel      string `gorm:"size:128" json:"llm_model"`
	VisionModel   string `gorm:"size:128" json:"vision_model"`
	SeedanceModel string `gorm:"size:128" json:"seedance_model"`

	// 火山引擎 IAM AK/SK & TOS 对象存储（用于火山方舟真人/虚拟人像资产库控制面 API 及免域名图片中转）
	VolcAccessKeyEnc string `gorm:"type:text" json:"-"`
	VolcSecretKeyEnc string `gorm:"type:text" json:"-"`
	ArkProjectName   string `gorm:"size:128" json:"ark_project_name"`
	TOSBucket        string `gorm:"size:128" json:"tos_bucket"`
	TOSRegion        string `gorm:"size:64" json:"tos_region"`
	TOSEndpoint      string `gorm:"size:255" json:"tos_endpoint"`

	// 火山语音开放平台（OpenSpeech）：ASR 录音识别、MegaTTS 声音复刻/合成
	SpeechBaseURL      string `gorm:"size:255" json:"speech_base_url"`
	SpeechAppID        string `gorm:"size:128" json:"speech_app_id"`
	SpeechAccessKeyEnc string `gorm:"type:text" json:"-"`
	SpeechAPIKeyEnc    string `gorm:"type:text" json:"-"`
	ASRResourceID      string `gorm:"size:128" json:"asr_resource_id"`
	CloneResourceID    string `gorm:"size:128" json:"clone_resource_id"`
	TTSCluster         string `gorm:"size:128" json:"tts_cluster"`

	// 媒体公网访问基址（Seedance 接收音频/图片链接时使用；如本地可通过内网穿透或对象存储域名）
	PublicMediaBaseURL string `gorm:"size:255" json:"public_media_base_url"`

	// 抖音备用解析服务（可选）
	BackupParserURL    string `gorm:"size:255" json:"backup_parser_url"`
	BackupParserKeyEnc string `gorm:"type:text" json:"-"`

	// 默认提示词模板（支持不断优化保存）
	ToneAnalysisPrompt         string `gorm:"type:text" json:"tone_analysis_prompt"`
	VisualAnalysisPrompt       string `gorm:"type:text" json:"visual_analysis_prompt"`
	RewritePrompt              string `gorm:"type:text" json:"rewrite_prompt"`
	TitlePrompt                string `gorm:"type:text" json:"title_prompt"`
	SeedancePromptTemplate     string `gorm:"type:text" json:"seedance_prompt_template"`
	SwapSeedancePromptTemplate string `gorm:"type:text" json:"swap_seedance_prompt_template"`

	UpdatedAt time.Time `json:"updated_at"`
}

type Avatar struct {
	ID            uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	Name          string    `gorm:"size:128;not null" json:"name"`
	Description   string    `gorm:"size:512" json:"description"`
	FilePath      string    `gorm:"size:512;not null" json:"file_path"`
	FileURL       string    `gorm:"-" json:"file_url"`
	Width         int       `json:"width"`
	Height        int       `json:"height"`
	FileSize      int64     `json:"file_size"`
	VolcGroupID   string    `gorm:"size:128" json:"volc_group_id"`
	VolcGroupName string    `gorm:"size:128" json:"volc_group_name"`
	VolcGroupType string    `gorm:"size:32" json:"volc_group_type"`
	VolcAssetID   string    `gorm:"size:128" json:"volc_asset_id"`
	VolcAssetURI  string    `gorm:"size:192" json:"volc_asset_uri"`
	AssetStatus   string    `gorm:"size:32;default:local_only" json:"asset_status"` // local_only | uploading | processing | active | failed
	AssetError    string    `gorm:"type:text" json:"asset_error"`
	TOSObjectKey  string    `gorm:"size:512" json:"-"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type VoiceProfile struct {
	ID            uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	Name          string    `gorm:"size:128;not null" json:"name"`
	Description   string    `gorm:"size:512" json:"description"`
	SamplePath    string    `gorm:"size:512;not null" json:"sample_path"`
	SampleURL     string    `gorm:"-" json:"sample_url"`
	DurationSec   float64   `json:"duration_sec"`
	SampleRate    int       `json:"sample_rate"`
	Channels      int       `json:"channels"`
	FileSize      int64     `json:"file_size"`
	ToneSummary   string    `gorm:"type:text" json:"tone_summary"`
	VolcSpeakerID string    `gorm:"size:128" json:"volc_speaker_id"`
	CloneStatus   string    `gorm:"size:32;default:local_only" json:"clone_status"`
	CloneError    string    `gorm:"type:text" json:"clone_error"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type Task struct {
	ID           uint64 `gorm:"primaryKey;autoIncrement" json:"id"`
	Mode         string `gorm:"size:32;default:bleach;index" json:"mode"` // bleach | swap
	Title        string `gorm:"size:255" json:"title"`
	Status       string `gorm:"size:32;default:draft;index" json:"status"`
	StepMessage  string `gorm:"size:512" json:"step_message"`
	ErrorMessage string `gorm:"type:text" json:"error_message"`

	// 1. 来源视频
	SourceType        string  `gorm:"size:32;default:douyin" json:"source_type"`
	ShareText         string  `gorm:"type:text" json:"share_text"`
	SourceURL         string  `gorm:"size:1024" json:"source_url"`
	AwemeID           string  `gorm:"size:64;index" json:"aweme_id"`
	SourceAuthor      string  `gorm:"size:128" json:"source_author"`
	SourceTitle       string  `gorm:"type:text" json:"source_title"`
	SourceDurationSec float64 `json:"source_duration_sec"`
	SourceVideoPath   string  `gorm:"size:512" json:"source_video_path"`
	SourceAudioPath   string  `gorm:"size:512" json:"source_audio_path"`
	SourceCoverPath   string  `gorm:"size:512" json:"source_cover_path"`

	// 2. 转写、语气分析与视觉动作分镜拆解
	Transcript         string `gorm:"type:text" json:"transcript"`
	UtterancesJSON     string `gorm:"type:text" json:"utterances_json"`
	ToneAnalysisJSON   string `gorm:"type:text" json:"tone_analysis_json"`
	ToneNotes          string `gorm:"type:text" json:"tone_notes"`
	VisualAnalysisJSON string `gorm:"type:text" json:"visual_analysis_json"`
	VisualNotes        string `gorm:"type:text" json:"visual_notes"`

	// 3. 洗稿与标题
	RewritePromptUsed string `gorm:"type:text" json:"rewrite_prompt_used"`
	RewrittenText     string `gorm:"type:text" json:"rewritten_text"`
	GeneratedTitle    string `gorm:"size:255" json:"generated_title"`
	GeneratedHashtags string `gorm:"size:512" json:"generated_hashtags"`

	// 4. 音色与音频
	VoiceID                   uint64  `json:"voice_id"`
	AudioMode                 string  `gorm:"size:32;default:reference_audio" json:"audio_mode"` // reference_audio | tts_synth
	SpeechRate                float64 `gorm:"default:1.0" json:"speech_rate"`
	GeneratedAudioPath        string  `gorm:"size:512" json:"generated_audio_path"`
	GeneratedAudioDurationSec float64 `json:"generated_audio_duration_sec"`

	// 5. 形象、背景参考图与 Seedance 视频生成
	AvatarID            uint64 `json:"avatar_id"`
	BackgroundImagePath string `gorm:"size:512" json:"background_image_path"`
	SeedanceModel       string `gorm:"size:128" json:"seedance_model"`
	SeedancePrompt      string `gorm:"type:text" json:"seedance_prompt"`
	CameraStyle         string `gorm:"size:255" json:"camera_style"`
	VideoRatio          string `gorm:"size:16;default:9:16" json:"video_ratio"`
	VideoResolution     string `gorm:"size:16;default:" json:"video_resolution"`
	SegmentDurationSec  int    `gorm:"default:11" json:"segment_duration_sec"`
	GenerateAudio       bool   `gorm:"default:true" json:"generate_audio"`
	UseReferenceVideo   bool   `gorm:"default:false" json:"use_reference_video"`
	UseSourceAudioRef   bool   `gorm:"default:true" json:"use_source_audio_ref"`
	StitchStrategy      string `gorm:"size:32;default:jump_cut" json:"stitch_strategy"` // jump_cut | dual_anchor
	SegmentsJSON        string `gorm:"type:text" json:"segments_json"`
	SeedanceTaskIDsJSON string `gorm:"type:text" json:"seedance_task_ids_json"`
	ClipPathsJSON       string `gorm:"type:text" json:"clip_paths_json"`
	RawVideoPath        string `gorm:"size:512" json:"raw_video_path"`

	// 6. 后期剪辑
	EnableSubtitle   bool    `gorm:"default:true" json:"enable_subtitle"`
	SubtitleColor    string  `gorm:"size:32;default:#FFE047" json:"subtitle_color"`
	SubtitleFontSize int     `gorm:"default:18" json:"subtitle_font_size"`
	BGMPath          string  `gorm:"size:512" json:"bgm_path"`
	BGMVolume        float64 `gorm:"default:0.18" json:"bgm_volume"`
	FinalVideoPath   string  `gorm:"size:512" json:"final_video_path"`

	// 动态拼接的访问 URL
	SourceVideoURL     string `gorm:"-" json:"source_video_url"`
	SourceAudioURL     string `gorm:"-" json:"source_audio_url"`
	SourceCoverURL     string `gorm:"-" json:"source_cover_url"`
	BackgroundImageURL string `gorm:"-" json:"background_image_url"`
	GeneratedAudioURL  string `gorm:"-" json:"generated_audio_url"`
	RawVideoURL        string `gorm:"-" json:"raw_video_url"`
	FinalVideoURL      string `gorm:"-" json:"final_video_url"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type PromptRun struct {
	ID             uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	TaskID         uint64    `gorm:"index;not null" json:"task_id"`
	Version        int       `json:"version"`
	Model          string    `gorm:"size:128" json:"model"`
	Prompt         string    `gorm:"type:text" json:"prompt"`
	ToneNotes      string    `gorm:"type:text" json:"tone_notes"`
	AudioMode      string    `gorm:"size:32" json:"audio_mode"`
	AvatarID            uint64    `json:"avatar_id"`
	BackgroundImagePath string    `gorm:"size:512" json:"background_image_path"`
	VoiceID             uint64    `json:"voice_id"`
	Ratio          string    `gorm:"size:16" json:"ratio"`
	DurationSec    int       `json:"duration_sec"`
	Status         string    `gorm:"size:32" json:"status"`
	RemoteTaskID   string    `gorm:"size:128" json:"remote_task_id"`
	VideoPath      string    `gorm:"size:512" json:"video_path"`
	VideoURL       string    `gorm:"-" json:"video_url"`
	RemoteVideoURL string    `gorm:"type:text" json:"remote_video_url"`
	ErrorMessage   string    `gorm:"type:text" json:"error_message"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type ToneAnalysis struct {
	SpeechRateCPS          float64 `json:"speech_rate_cps"`
	Emotion                string  `json:"emotion"`
	ToneStyle              string  `json:"tone_style"`
	Pacing                 string  `json:"pacing"`
	HookPattern            string  `json:"hook_pattern"`
	GestureCues            string  `json:"gesture_cues"`
	SeedanceToneDirectives string  `json:"seedance_tone_directives"`
}

type VisualAnalysis struct {
	SceneLighting       string `json:"scene_lighting"`
	CameraMovement      string `json:"camera_movement"`
	ExpressionStyle     string `json:"expression_style"`
	GestureTimeline     string `json:"gesture_timeline"`
	VisualPromptSnippet string `json:"visual_prompt_snippet"`
}

type Utterance struct {
	StartMs int    `json:"start_ms"`
	EndMs   int    `json:"end_ms"`
	Text    string `json:"text"`
}

type ScriptSegment struct {
	Index       int    `json:"index"`
	Text        string `json:"text"`
	DurationSec int    `json:"duration_sec"`
	CameraHint  string `json:"camera_hint"`
	Prompt      string `json:"prompt"`
}
