export interface ModelPreset {
  value: string;
  label: string;
  hint: string;
}

export const LLM_MODEL_PRESETS: ModelPreset[] = [
  {
    value: "doubao-seed-1-6-250615",
    label: "豆包 Seed 1.6（推荐 · 文案与多模态理解）",
    hint: "通用旗舰",
  },
  {
    value: "doubao-1-5-pro-32k-250115",
    label: "豆包 1.5 Pro 32K（稳定高性价比）",
    hint: "文本洗稿",
  },
  {
    value: "doubao-1-5-lite-32k-250115",
    label: "豆包 1.5 Lite 32K（极速低成本）",
    hint: "轻量快速",
  },
  {
    value: "deepseek-v3-250324",
    label: "DeepSeek-V3（方舟托管 · 爆款改写文风强）",
    hint: "文案创作",
  },
  {
    value: "deepseek-r1-250528",
    label: "DeepSeek-R1（深度推理拆解结构）",
    hint: "深度分析",
  },
];

export const VISION_MODEL_PRESETS: ModelPreset[] = [
  {
    value: "doubao-seed-1-6-250615",
    label: "豆包 Seed 1.6（原生多模态 · 推荐抽帧拆动作）",
    hint: "多模态推荐",
  },
  {
    value: "doubao-1-5-vision-pro-32k-250115",
    label: "豆包 1.5 Vision Pro 32K（专业视觉理解）",
    hint: "视觉旗舰",
  },
  {
    value: "doubao-1-5-thinking-vision-pro-250428",
    label: "豆包 1.5 Thinking Vision Pro（深度视觉推理）",
    hint: "深度拆镜",
  },
  {
    value: "doubao-seed-2-1-lite",
    label: "豆包 Seed 2.1 Lite（轻量多模态）",
    hint: "轻量高速",
  },
];

export const SEEDANCE_MODEL_PRESETS: ModelPreset[] = [
  {
    value: "doubao-seedance-2-0-mini-260615",
    label: "Seedance 2.0 Mini (260615 · 全模态参考推荐)",
    hint: "官方最新",
  },
  {
    value: "doubao-seedance-2-6-261215",
    label: "Seedance 2.6（全模态参考 · 最长 30s）",
    hint: "旗舰30s",
  },
  {
    value: "doubao-seedance-2-5-260628",
    label: "Seedance 2.5（全模态参考 · 最长 30s）",
    hint: "长视频30s",
  },
  {
    value: "doubao-seedance-2-0-260128",
    label: "Seedance 2.0 标准版（4~15s）",
    hint: "均衡稳定",
  },
  {
    value: "doubao-seedance-2-0-fast",
    label: "Seedance 2.0 Fast（快速调试提示词）",
    hint: "快速试跑",
  },
  {
    value: "doubao-seedance-1-5-pro-251215",
    label: "Seedance 1.5 Pro（经典音视频同生成）",
    hint: "经典版",
  },
];

export const ASR_RESOURCE_PRESETS: ModelPreset[] = [
  {
    value: "volc.bigasr.auc_turbo",
    label: "录音文件识别极速版（本地 Base64 直传，免公网隧道！）",
    hint: "本机首选",
  },
  {
    value: "volc.seedasr.auc",
    label: "豆包录音文件识别 2.0（Seed-ASR 标准版，需国内公网 URL）",
    hint: "高精度异步",
  },
  {
    value: "volc.bigasr.auc",
    label: "豆包录音文件识别 1.0（BigASR，需国内公网 URL）",
    hint: "兼容旧版",
  },
];

export const CLONE_RESOURCE_PRESETS: ModelPreset[] = [
  {
    value: "volc.megatts.voiceclone",
    label: "火山声音复刻大模型（MegaTTS VoiceClone）",
    hint: "默认推荐",
  },
  {
    value: "volc.megatts.default",
    label: "火山声音复刻标准资源（MegaTTS Default）",
    hint: "标准版",
  },
];

export const TTS_CLUSTER_PRESETS: ModelPreset[] = [
  {
    value: "volc_icl",
    label: "volc_icl（声音复刻大模型 ICL 集群）",
    hint: "复刻音色",
  },
  {
    value: "volc_megatts",
    label: "volc_megatts（MegaTTS 语音集群）",
    hint: "MegaTTS",
  },
  {
    value: "volcano_tts",
    label: "volcano_tts（火山通用音色库）",
    hint: "系统音色",
  },
];
