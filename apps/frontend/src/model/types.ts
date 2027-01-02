export type TaskMode = "bleach" | "swap";

export interface AppSetting {
  id: number;
  ark_base_url: string;
  ark_project_name: string;
  tos_bucket: string;
  tos_region: string;
  tos_endpoint: string;
  llm_model: string;
  vision_model: string;
  seedance_model: string;
  speech_base_url: string;
  speech_app_id: string;
  asr_resource_id: string;
  clone_resource_id: string;
  tts_cluster: string;
  public_media_base_url: string;
  backup_parser_url: string;
  tone_analysis_prompt: string;
  visual_analysis_prompt: string;
  rewrite_prompt: string;
  title_prompt: string;
  seedance_prompt_template: string;
  swap_seedance_prompt_template: string;
  has_ark_api_key: boolean;
  ark_api_key_mask: string;
  has_volc_access_key: boolean;
  volc_access_key_mask: string;
  has_volc_secret_key: boolean;
  volc_secret_key_mask: string;
  has_speech_access_key: boolean;
  speech_access_key_mask: string;
  has_speech_api_key: boolean;
  speech_api_key_mask: string;
  has_backup_parser_key: boolean;
  backup_parser_key_mask: string;
  updated_at: string;
}

export interface Diagnostics {
  ffmpeg_ok: boolean;
  ffmpeg_version: string;
  chrome_ok: boolean;
  chrome_path: string;
  data_dir: string;
  has_ark_api_key: boolean;
  has_volc_ak_sk: boolean;
  tos_ready: boolean;
  has_speech_creds: boolean;
  public_media_ready: boolean;
}

export interface ArkAssetGroup {
  Id: string;
  Name: string;
  Description: string;
  GroupType: string; // LivenessFace | AIGC | Public
  ProjectName: string;
  CreateTime?: string;
  UpdateTime?: string;
}

export interface VisualValidateSession {
  byted_token: string;
  h5_link: string;
  callback_url: string;
  expires_in: number;
}

export interface AvatarItem {
  id: number;
  name: string;
  description: string;
  file_path: string;
  file_url: string;
  width: number;
  height: number;
  file_size: number;
  volc_group_id: string;
  volc_group_name: string;
  volc_group_type: string;
  volc_asset_id: string;
  volc_asset_uri: string;
  asset_status: "local_only" | "uploading" | "processing" | "active" | "failed";
  asset_error: string;
  created_at: string;
}

export interface VoiceItem {
  id: number;
  name: string;
  description: string;
  sample_path: string;
  sample_url: string;
  duration_sec: number;
  sample_rate: number;
  channels: number;
  file_size: number;
  tone_summary: string;
  volc_speaker_id: string;
  clone_status: "local_only" | "cloning" | "ready" | "failed";
  clone_error: string;
  created_at: string;
}

export interface TaskItem {
  id: number;
  mode: TaskMode;
  title: string;
  status: string;
  step_message: string;
  error_message: string;

  source_type: string;
  share_text: string;
  source_url: string;
  aweme_id: string;
  source_author: string;
  source_title: string;
  source_duration_sec: number;
  source_video_url: string;
  source_audio_url: string;
  source_cover_url: string;

  transcript: string;
  utterances_json: string;
  tone_analysis_json: string;
  tone_notes: string;
  visual_analysis_json: string;
  visual_notes: string;

  rewrite_prompt_used: string;
  rewritten_text: string;
  generated_title: string;
  generated_hashtags: string;

  voice_id: number;
  audio_mode: "reference_audio" | "tts_synth";
  speech_rate: number;
  generated_audio_url: string;
  generated_audio_duration_sec: number;

  avatar_id: number;
  background_image_path: string;
  background_image_url: string;
  seedance_model: string;
  seedance_prompt: string;
  camera_style: string;
  video_ratio: string;
  video_resolution: string;
  segment_duration_sec: number;
  generate_audio: boolean;
  use_reference_video: boolean;
  use_source_audio_ref: boolean;
  stitch_strategy: "jump_cut" | "dual_anchor";
  segments_json: string;
  raw_video_url: string;
  final_video_url: string;

  enable_subtitle: boolean;
  subtitle_color: string;
  subtitle_font_size: number;
  bgm_path: string;
  bgm_volume: number;

  created_at: string;
  updated_at: string;
}

export interface ScriptSegment {
  index: number;
  text: string;
  duration_sec: number;
  camera_hint: string;
  prompt: string;
}

export interface PromptRun {
  id: number;
  task_id: number;
  version: number;
  model: string;
  prompt: string;
  tone_notes: string;
  audio_mode: string;
  avatar_id: number;
  background_image_path?: string;
  voice_id: number;
  ratio: string;
  duration_sec: number;
  status: string;
  remote_task_id: string;
  video_url: string;
  remote_video_url: string;
  error_message: string;
  created_at: string;
}
