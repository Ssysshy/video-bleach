import { useCallback, useEffect, useMemo, useRef, useState, type ReactElement } from "react";
import {
  Alert,
  App as AntApp,
  Button,
  ColorPicker,
  Divider,
  Empty,
  Input,
  InputNumber,
  Popconfirm,
  Segmented,
  Select,
  Slider,
  Space,
  Switch,
  Tabs,
  Tag,
  Tooltip,
  Upload,
} from "antd";
import {
  AudioOutlined,
  CheckCircleOutlined,
  CopyOutlined,
  DeleteOutlined,
  DownloadOutlined,
  ExperimentOutlined,
  FileTextOutlined,
  PictureOutlined,
  PlayCircleOutlined,
  PlusOutlined,
  ReloadOutlined,
  SafetyCertificateOutlined,
  ScissorOutlined,
  SoundOutlined,
  SwapOutlined,
  ThunderboltOutlined,
  UploadOutlined,
  VideoCameraOutlined,
} from "@ant-design/icons";
import dayjs from "dayjs";
import { errorText, request, upload, write } from "../api/client";
import { ModelComboBox } from "../components/ModelComboBox";
import { SEEDANCE_MODEL_PRESETS } from "../model/presets";
import type {
  AvatarItem,
  Diagnostics,
  PromptRun,
  ScriptSegment,
  TaskItem,
  TaskMode,
  VoiceItem,
} from "../model/types";

const { TextArea } = Input;

function readImageDimensions(file: File): Promise<{ width: number; height: number }> {
  return new Promise((resolve, reject) => {
    const objectUrl = URL.createObjectURL(file);
    const img = new Image();
    img.onload = () => {
      URL.revokeObjectURL(objectUrl);
      resolve({ width: img.naturalWidth, height: img.naturalHeight });
    };
    img.onerror = () => {
      URL.revokeObjectURL(objectUrl);
      reject(new Error("无法读取背景图尺寸，请检查图片文件是否有效"));
    };
    img.src = objectUrl;
  });
}

const STATUS_META: Record<string, { label: string; color: string }> = {
  draft: { label: "草稿", color: "default" },
  extracting: { label: "提取中", color: "processing" },
  extracted: { label: "已提取", color: "cyan" },
  rewriting: { label: "改写中", color: "processing" },
  synthesizing_audio: { label: "合成音频中", color: "processing" },
  generating_video: { label: "Seedance 生成中", color: "orange" },
  editing: { label: "后期剪辑中", color: "processing" },
  completed: { label: "已完成", color: "success" },
  failed: { label: "失败", color: "error" },
};

export function Workbench(): ReactElement {
  const { message } = AntApp.useApp();

  const [activeMode, setActiveMode] = useState<TaskMode>("bleach");
  const [tasks, setTasks] = useState<TaskItem[]>([]);
  const [task, setTask] = useState<TaskItem | null>(null);
  const [avatars, setAvatars] = useState<AvatarItem[]>([]);
  const [voices, setVoices] = useState<VoiceItem[]>([]);
  const [runs, setRuns] = useState<PromptRun[]>([]);
  const [diag, setDiag] = useState<Diagnostics | null>(null);
  const [remoteSeedanceModels, setRemoteSeedanceModels] = useState<string[]>([]);

  const [busyAction, setBusyAction] = useState<string>("");
  const [rewriteExtra, setRewriteExtra] = useState<string>("");
  const [previewTab, setPreviewTab] = useState<string>("final");
  const [activeRunVideoUrl, setActiveRunVideoUrl] = useState<string>("");
  const [segments, setSegments] = useState<ScriptSegment[]>([]);

  const pollTimerRef = useRef<number | null>(null);

  const loadAssets = useCallback(async () => {
    try {
      const [avList, voList, diagData] = await Promise.all([
        request<AvatarItem[]>("/avatars"),
        request<VoiceItem[]>("/voices"),
        request<Diagnostics>("/system/diagnostics"),
      ]);
      setAvatars(avList);
      setVoices(voList);
      setDiag(diagData);
      if (diagData.has_ark_api_key) {
        void write<{ seedance_models: string[] }>("/settings/ark-models", {})
          .then((res) => setRemoteSeedanceModels(res.seedance_models || []))
          .catch(() => {});
      }
    } catch (err) {
      void message.error(errorText(err));
    }
  }, [message]);

  const loadRuns = useCallback(async (taskId: number) => {
    try {
      const list = await request<PromptRun[]>(`/tasks/${taskId}/runs`);
      setRuns(list);
    } catch {
      setRuns([]);
    }
  }, []);

  const loadTasks = useCallback(
    async (selectId?: number, modeOverride?: TaskMode) => {
      const targetMode = modeOverride ?? activeMode;
      try {
        const list = await request<TaskItem[]>(`/tasks?mode=${targetMode}`);
        setTasks(list);
        if (list.length === 0) {
          const created = await write<TaskItem>("/tasks", { mode: targetMode });
          setTasks([created]);
          setTask(created);
          setRuns([]);
          return;
        }
        const target =
          (selectId ? list.find((item) => item.id === selectId) : undefined) ?? list[0];
        setTask(target);
        void loadRuns(target.id);
      } catch (err) {
        void message.error(errorText(err));
      }
    },
    [activeMode, loadRuns, message],
  );

  useEffect(() => {
    void loadAssets();
  }, [loadAssets]);

  useEffect(() => {
    void loadTasks(undefined, activeMode);
  }, [activeMode, loadTasks]);

  useEffect(() => {
    if (!task?.segments_json) {
      setSegments([]);
      return;
    }
    try {
      const parsed = JSON.parse(task.segments_json) as ScriptSegment[];
      setSegments(Array.isArray(parsed) ? parsed : []);
    } catch {
      setSegments([]);
    }
  }, [task?.id, task?.segments_json]);

  // Seedance 生成中时自动轮询任务状态与版本记录
  useEffect(() => {
    if (pollTimerRef.current) {
      window.clearInterval(pollTimerRef.current);
      pollTimerRef.current = null;
    }
    if (!task) return;
    const isPolling =
      task.status === "generating_video" ||
      task.status === "extracting" ||
      task.status === "editing";
    if (!isPolling) return;

    pollTimerRef.current = window.setInterval(() => {
      void (async () => {
        try {
          const latest = await request<TaskItem>(`/tasks/${task.id}`);
          setTask(latest);
          setTasks((prev) => prev.map((it) => (it.id === latest.id ? latest : it)));
          await loadRuns(latest.id);
        } catch {
          // 忽略单次轮询抖动
        }
      })();
    }, 3000);

    return () => {
      if (pollTimerRef.current) {
        window.clearInterval(pollTimerRef.current);
      }
    };
  }, [task?.id, task?.status, loadRuns]);

  const patchTaskLocal = (patch: Partial<TaskItem>) => {
    setTask((prev) => (prev ? { ...prev, ...patch } : prev));
  };

  const saveTaskFields = async (patch: Partial<TaskItem>, silent = true): Promise<TaskItem | null> => {
    if (!task) return null;
    patchTaskLocal(patch);
    try {
      const updated = await write<TaskItem>(`/tasks/${task.id}`, patch, "PUT");
      setTask(updated);
      setTasks((prev) => prev.map((it) => (it.id === updated.id ? updated : it)));
      if (!silent) void message.success("已保存");
      return updated;
    } catch (err) {
      void message.error(errorText(err));
      return null;
    }
  };

  const handleCreateTask = async () => {
    try {
      const created = await write<TaskItem>("/tasks", { mode: activeMode });
      setTasks((prev) => [created, ...prev]);
      setTask(created);
      setRuns([]);
      setActiveRunVideoUrl("");
      void message.success(activeMode === "swap" ? "已新建换人物任务" : "已新建洗稿任务");
    } catch (err) {
      void message.error(errorText(err));
    }
  };

  const handleDeleteTask = async () => {
    if (!task) return;
    try {
      await write(`/tasks/${task.id}`, undefined, "DELETE");
      void message.success("任务已删除");
      await loadTasks(undefined, activeMode);
    } catch (err) {
      void message.error(errorText(err));
    }
  };

  const handleExtractDouyin = async (visible = false, useBackup = false) => {
    if (!task) return;
    if (!task.share_text.trim()) {
      void message.warning("请先粘贴抖音分享链接或口令");
      return;
    }
    setBusyAction(visible ? "extract_visible" : useBackup ? "extract_backup" : "extract");
    try {
      const updated = await write<TaskItem>(`/tasks/${task.id}/extract-douyin`, {
        share_text: task.share_text,
        visible,
        use_backup: useBackup,
      });
      setTask(updated);
      setTasks((prev) => prev.map((it) => (it.id === updated.id ? updated : it)));
      setPreviewTab("source");
      void message.success(updated.step_message || "抖音视频提取完成");
    } catch (err) {
      void message.error(errorText(err));
      const latest = await request<TaskItem>(`/tasks/${task.id}`).catch(() => null);
      if (latest) setTask(latest);
    } finally {
      setBusyAction("");
    }
  };

  const handleUploadSourceVideo = async (file: File) => {
    if (!task) return false;
    setBusyAction("upload_source");
    try {
      const fd = new FormData();
      fd.append("file", file);
      const updated = await upload<TaskItem>(`/tasks/${task.id}/upload-source`, fd);
      setTask(updated);
      setTasks((prev) => prev.map((it) => (it.id === updated.id ? updated : it)));
      setPreviewTab("source");
      void message.success(
        activeMode === "swap"
          ? "白模参考视频已上传，将作为视频1传给 Seedance 驱动动作与运镜"
          : "参考视频已上传并抽离音轨",
      );
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setBusyAction("");
    }
    return false;
  };

  const handleTranscribe = async (skipASR: boolean) => {
    if (!task) return;
    await saveTaskFields({ transcript: task.transcript });
    setBusyAction(skipASR ? "analyze_tone" : "asr");
    try {
      const updated = await write<TaskItem>(`/tasks/${task.id}/transcribe`, {
        skip_asr: skipASR,
      });
      setTask(updated);
      setTasks((prev) => prev.map((it) => (it.id === updated.id ? updated : it)));
      void message.success(skipASR ? "原视频语气与节奏分析已完成" : "语音转文字与语气分析完成");
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setBusyAction("");
    }
  };

  const handleAnalyzeVisual = async () => {
    if (!task) return;
    setBusyAction("analyze_visual");
    try {
      const updated = await write<TaskItem>(`/tasks/${task.id}/analyze-visual`, {});
      setTask(updated);
      setTasks((prev) => prev.map((it) => (it.id === updated.id ? updated : it)));
      void message.success("原视频抽帧与秒级动作分镜拆解完成，点击「按模板重组」即可注入 Seedance 提示词");
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setBusyAction("");
    }
  };

  const handleRewrite = async () => {
    if (!task) return;
    await saveTaskFields({ transcript: task.transcript, tone_notes: task.tone_notes });
    setBusyAction("rewrite");
    try {
      const updated = await write<TaskItem>(`/tasks/${task.id}/rewrite`, {
        custom_prompt: rewriteExtra,
      });
      setTask(updated);
      setTasks((prev) => prev.map((it) => (it.id === updated.id ? updated : it)));
      void message.success("文案洗稿完成，已同步生成 Seedance 提示词草稿");
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setBusyAction("");
    }
  };

  const handleTitleHashtags = async () => {
    if (!task) return;
    await saveTaskFields({ rewritten_text: task.rewritten_text });
    setBusyAction("title");
    try {
      const updated = await write<TaskItem>(`/tasks/${task.id}/title-hashtags`, {});
      setTask(updated);
      void message.success("已生成标题和话题");
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setBusyAction("");
    }
  };

  const handleRebuildPrompt = async () => {
    if (!task) return;
    await saveTaskFields({
      tone_notes: task.tone_notes,
      visual_notes: task.visual_notes,
      rewritten_text: task.rewritten_text,
      camera_style: task.camera_style,
      voice_id: task.voice_id,
    });
    setBusyAction("build_prompt");
    try {
      const res = await write<{ seedance_prompt: string }>(`/tasks/${task.id}/build-prompt`, {});
      patchTaskLocal({ seedance_prompt: res.seedance_prompt });
      void message.success("已按模板与最新语气/视觉动作分镜重新组装 Seedance 提示词");
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setBusyAction("");
    }
  };

  const handlePlanSegments = async () => {
    if (!task) return;
    await saveTaskFields({
      rewritten_text: task.rewritten_text,
      transcript: task.transcript,
      tone_notes: task.tone_notes,
      visual_notes: task.visual_notes,
      camera_style: task.camera_style,
      seedance_model: task.seedance_model,
      segment_duration_sec: task.segment_duration_sec,
      stitch_strategy: task.stitch_strategy,
      voice_id: task.voice_id,
    });
    setBusyAction("plan_segments");
    try {
      const list = await write<ScriptSegment[]>(`/tasks/${task.id}/plan-segments`, {});
      setSegments(list);
      patchTaskLocal({ segments_json: JSON.stringify(list) });
      void message.success(`已按语速与标点自动拆分为 ${list.length} 段（每段均 ≤ 模型单次上限）`);
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setBusyAction("");
    }
  };

  const handleUpdateSegment = (idx: number, patch: Partial<ScriptSegment>) => {
    const next = segments.map((s, i) => (i === idx ? { ...s, ...patch } : s));
    setSegments(next);
    patchTaskLocal({ segments_json: JSON.stringify(next) });
  };

  const handleSynthesizeAudio = async () => {
    if (!task) return;
    await saveTaskFields({
      voice_id: task.voice_id,
      speech_rate: task.speech_rate,
      rewritten_text: task.rewritten_text,
      audio_mode: task.audio_mode,
    });
    setBusyAction("tts");
    try {
      const updated = await write<TaskItem>(`/tasks/${task.id}/synthesize-audio`, {});
      setTask(updated);
      void message.success("口播音频合成完成");
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setBusyAction("");
    }
  };

  const handleGenerateVideo = async () => {
    if (!task) return;
    await saveTaskFields({
      rewritten_text: task.rewritten_text,
      tone_notes: task.tone_notes,
      avatar_id: task.avatar_id,
      voice_id: task.voice_id,
      audio_mode: task.audio_mode,
      seedance_model: task.seedance_model,
      seedance_prompt: task.seedance_prompt,
      camera_style: task.camera_style,
      video_ratio: task.video_ratio,
      video_resolution: task.video_resolution,
      segment_duration_sec: task.segment_duration_sec,
      generate_audio: task.generate_audio,
      use_reference_video: activeMode === "swap",
      use_source_audio_ref: activeMode === "swap" ? false : task.use_source_audio_ref,
      stitch_strategy: task.stitch_strategy,
      segments_json: segments.length > 0 ? JSON.stringify(segments) : task.segments_json,
    });
    setBusyAction("generate_video");
    try {
      const run = await write<PromptRun>(`/tasks/${task.id}/generate-video`, {
        prompt: task.seedance_prompt,
        model: task.seedance_model,
      });
      setRuns((prev) => [run, ...prev]);
      patchTaskLocal({
        status: "generating_video",
        step_message: `已提交 Seedance 任务（Prompt v${run.version}），正在后台生成...`,
        error_message: "",
      });
      setPreviewTab("final");
      setActiveRunVideoUrl("");
      void message.success(`已提交 Seedance 生成任务（Prompt v${run.version}）`);
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setBusyAction("");
    }
  };

  const handlePostEdit = async () => {
    if (!task) return;
    await saveTaskFields({
      enable_subtitle: task.enable_subtitle,
      subtitle_color: task.subtitle_color,
      subtitle_font_size: task.subtitle_font_size,
      bgm_volume: task.bgm_volume,
      rewritten_text: task.rewritten_text,
    });
    setBusyAction("post_edit");
    try {
      const updated = await write<TaskItem>(`/tasks/${task.id}/post-edit`, {});
      setTask(updated);
      setPreviewTab("final");
      setActiveRunVideoUrl("");
      void message.success("后期字幕与音频合成完成");
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setBusyAction("");
    }
  };

  const handleUploadBGM = async (file: File) => {
    if (!task) return false;
    try {
      const fd = new FormData();
      fd.append("file", file);
      const updated = await upload<TaskItem>(`/tasks/${task.id}/upload-bgm`, fd);
      setTask(updated);
      void message.success("背景音乐已上传");
    } catch (err) {
      void message.error(errorText(err));
    }
    return false;
  };

  const handleUploadBackground = async (file: File) => {
    if (!task) return false;
    setBusyAction("upload_bg");
    try {
      const { width, height } = await readImageDimensions(file);
      if (width < 300 || height < 300) {
        void message.error(`背景图尺寸过小（${width}×${height}），要求宽和高均须 ≥ 300px`);
        return false;
      }
      const ratio = width / height;
      if (ratio < 0.4 || ratio > 2.5) {
        void message.error(
          `背景图宽高比不合规（${width}×${height}，比例 ${ratio.toFixed(2)}），要求在 0.4 ～ 2.5 之间`,
        );
        return false;
      }
      const fd = new FormData();
      fd.append("file", file);
      const updated = await upload<TaskItem>(`/tasks/${task.id}/upload-background`, fd);
      setTask(updated);
      setTasks((prev) => prev.map((it) => (it.id === updated.id ? updated : it)));
      if (updated.seedance_prompt && updated.seedance_prompt.includes("图片2")) {
        void message.success(`背景参考图已上传（${width}×${height}），已同步更新 Seedance 提示词`);
      } else {
        void message.success(
          `背景参考图已上传（${width}×${height}），将作为图片2传给 Seedance（可点击「按模板重组」更新提示词）`,
        );
      }
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setBusyAction("");
    }
    return false;
  };

  const handleDeleteBackground = async () => {
    if (!task) return;
    setBusyAction("delete_bg");
    try {
      const updated = await write<TaskItem>(`/tasks/${task.id}/background`, undefined, "DELETE");
      setTask(updated);
      setTasks((prev) => prev.map((it) => (it.id === updated.id ? updated : it)));
      void message.success("已移除场景背景参考图");
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setBusyAction("");
    }
  };

  const handleDeleteRun = async (run: PromptRun) => {
    if (!task) return;
    try {
      await write(`/tasks/${task.id}/runs/${run.id}`, undefined, "DELETE");
      setRuns((prev) => prev.filter((item) => item.id !== run.id));
      if (run.video_url && activeRunVideoUrl === run.video_url) {
        setActiveRunVideoUrl("");
      }
      void message.success(`已删除 v${run.version} 记录`);
    } catch (err) {
      void message.error(errorText(err));
    }
  };

  const handleClearFailedRuns = async () => {
    if (!task) return;
    try {
      const res = await write<{ deleted_count: number }>(
        `/tasks/${task.id}/runs?status=failed`,
        undefined,
        "DELETE",
      );
      setRuns((prev) => prev.filter((item) => item.status !== "failed"));
      void message.success(`已清理 ${res.deleted_count} 条失败记录`);
    } catch (err) {
      void message.error(errorText(err));
    }
  };

  const selectedAvatar = useMemo(
    () => avatars.find((a) => a.id === task?.avatar_id) ?? null,
    [avatars, task?.avatar_id],
  );
  const selectedVoice = useMemo(
    () => voices.find((v) => v.id === task?.voice_id) ?? null,
    [voices, task?.voice_id],
  );

  if (!task) {
    return <Empty description="正在初始化工作台..." style={{ marginTop: 80 }} />;
  }

  const statusMeta = STATUS_META[task.status] ?? { label: task.status, color: "default" };
  const displayedFinalUrl = activeRunVideoUrl || task.final_video_url || task.raw_video_url;
  const isSwapMode = activeMode === "swap";
  const videoRelayReady = Boolean(diag?.tos_ready || diag?.public_media_ready);

  return (
    <div>
      {diag && !diag.has_ark_api_key && (
        <Alert
          type="warning"
          showIcon
          style={{ marginBottom: 12 }}
          message="尚未配置火山方舟 API Key：前往顶部「系统配置」填入火山引擎 API Key 后，即可启用豆包洗稿与 Seedance 视频生成。"
        />
      )}

      {/* 工作台模式切换 Tab：洗稿 / 换人物 */}
      <div className="mode-tab-bar">
        <Tabs
          activeKey={activeMode}
          onChange={(key) => {
            const nextMode = key as TaskMode;
            setActiveMode(nextMode);
            setActiveRunVideoUrl("");
            setPreviewTab("final");
          }}
          items={[
            {
              key: "bleach",
              label: (
                <Space size={6}>
                  <FileTextOutlined />
                  <span>洗稿</span>
                  <span className="mode-tab-sub">抖音链接 · 文字动作分镜 + 背景图</span>
                </Space>
              ),
            },
            {
              key: "swap",
              label: (
                <Space size={6}>
                  <SwapOutlined />
                  <span>换人物</span>
                  <span className="mode-tab-sub">上传白模视频(视频1) + 手动剧本 + 可选背景图</span>
                </Space>
              ),
            },
          ]}
        />
      </div>

      {/* 顶部任务栏 */}
      <div className="workbench-toolbar">
        <Space wrap size={10}>
          <Select
            style={{ width: 280 }}
            value={task.id}
            onChange={(val) => {
              const found = tasks.find((t) => t.id === val);
              if (found) {
                setTask(found);
                setActiveRunVideoUrl("");
                void loadRuns(found.id);
              }
            }}
            options={tasks.map((t) => ({
              value: t.id,
              label: `#${t.id} ${t.title || "未命名任务"}`,
            }))}
          />
          <Button icon={<PlusOutlined />} onClick={() => void handleCreateTask()}>
            {isSwapMode ? "新建换人物任务" : "新建洗稿任务"}
          </Button>
          <Popconfirm
            title="确认删除当前任务及其所有本地产物？"
            onConfirm={() => void handleDeleteTask()}
          >
            <Button danger icon={<DeleteOutlined />} />
          </Popconfirm>
          <Tag color={statusMeta.color}>{statusMeta.label}</Tag>
          {task.step_message && <span className="muted-tip">{task.step_message}</span>}
        </Space>

        <Space size={8}>
          <Button
            size="small"
            icon={<ReloadOutlined />}
            onClick={() => {
              void loadAssets();
              void loadTasks(task.id, activeMode);
            }}
          >
            刷新状态
          </Button>
        </Space>
      </div>

      {task.error_message && (
        <Alert
          type="error"
          showIcon
          closable
          style={{ marginBottom: 12 }}
          message="执行提示"
          description={task.error_message}
          action={
            task.error_message.includes("验证") ? (
              <Button
                size="small"
                type="primary"
                icon={<SafetyCertificateOutlined />}
                loading={busyAction === "extract_visible"}
                onClick={() => void handleExtractDouyin(true, false)}
              >
                打开浏览器完成验证
              </Button>
            ) : undefined
          }
        />
      )}

      {/* 三栏主工作台 */}
      <div className="workbench-grid">
        {/* 左栏：洗稿模式（制作文案） / 换人物模式（白模参考与剧本编写） */}
        {isSwapMode ? (
          <section className="panel-card">
            <div className="panel-title">
              <h3>
                <SwapOutlined /> 白模参考与剧本编写
              </h3>
              <Tag color="geekblue">视频1动作参考</Tag>
            </div>

            {diag && !videoRelayReady && (
              <Alert
                type="warning"
                showIcon
                style={{ marginBottom: 14 }}
                message="尚未配置火山 TOS 私有桶或公网媒体基址"
                description="Seedance 读取视频1（白模视频）需要可访问的视频链接。推荐前往「系统配置」填好火山 TOS 私有桶，生成时会自动临时中转并在完成后清理。"
              />
            )}

            <div className="section-block white-model-box">
              <div className="section-label">
                <span>1. 本地上传白模参考视频（视频1）</span>
                {task.source_duration_sec > 0 && (
                  <Tag color="cyan" style={{ marginRight: 0 }}>
                    {task.source_duration_sec}s
                  </Tag>
                )}
              </div>

              <Upload
                accept=".mp4,.mov,.mkv,.webm"
                showUploadList={false}
                beforeUpload={(f) => handleUploadSourceVideo(f)}
              >
                <Button
                  type="primary"
                  block
                  icon={<UploadOutlined />}
                  loading={busyAction === "upload_source"}
                >
                  {task.source_video_url
                    ? "更换白模参考视频（MP4 / MOV / MKV / WEBM）"
                    : "上传本地白模参考视频（MP4 / MOV / MKV / WEBM）"}
                </Button>
              </Upload>

              {task.source_video_url ? (
                <div style={{ marginTop: 10 }}>
                  <Space wrap size={6}>
                    <Tag color="success">已上传：{task.source_title || "白模视频"}</Tag>
                    <Tag color={videoRelayReady ? "cyan" : "warning"}>
                      {diag?.tos_ready
                        ? "TOS 私有桶中转就绪"
                        : diag?.public_media_ready
                          ? "公网媒体基址就绪"
                          : "需配置 TOS 或公网基址"}
                    </Tag>
                    <Button
                      size="small"
                      type="link"
                      onClick={() => setPreviewTab("source")}
                    >
                      右侧播放白模视频
                    </Button>
                  </Space>
                </div>
              ) : (
                <div className="muted-tip" style={{ marginTop: 8 }}>
                  上传无真人的 3D 白模/动作参考视频，生成时将作为「视频1」传给 Seedance，用于精准复刻动作、手势、走位与运镜节奏。
                </div>
              )}
            </div>

            <div className="section-block">
              <div className="section-label">
                <span>2. 手动编写剧本文案（口播台词）</span>
                <span className="muted-tip">
                  {task.rewritten_text.length} 字 · 约{" "}
                  {Math.max(1, Math.round(task.rewritten_text.replace(/\s+/g, "").length / 4))}s
                </span>
              </div>
              <TextArea
                rows={9}
                placeholder="在这里直接输入你编写的剧本文案 / 口播台词（例如：各位老板注意了，今天带你 10 秒看懂这套新流程...）"
                value={task.rewritten_text}
                onChange={(e) => patchTaskLocal({ rewritten_text: e.target.value })}
                onBlur={() => void saveTaskFields({ rewritten_text: task.rewritten_text })}
              />
              <div className="step-btn-row">
                <Button
                  type="primary"
                  ghost
                  block
                  loading={busyAction === "build_prompt"}
                  onClick={() => void handleRebuildPrompt()}
                >
                  同步剧本文案到 Seedance 提示词
                </Button>
              </div>
            </div>

            <div className="section-block tone-box">
              <div className="section-label">
                <span>3. 表演情绪与语气说明（可选）</span>
              </div>
              <TextArea
                rows={3}
                placeholder="例如：语气真诚自然、像朋友聊天，开头语速略快抛钩子，重点句放缓加重语气（留空将使用默认自然口播语气）"
                value={task.tone_notes}
                onChange={(e) => patchTaskLocal({ tone_notes: e.target.value })}
                onBlur={() => void saveTaskFields({ tone_notes: task.tone_notes })}
              />
            </div>

            <div className="section-block">
              <div className="step-btn-row" style={{ marginBottom: 8 }}>
                <Button
                  block
                  loading={busyAction === "title"}
                  onClick={() => void handleTitleHashtags()}
                >
                  生成抖音标题和话题（可选）
                </Button>
              </div>
              <Space direction="vertical" style={{ width: "100%" }} size={8}>
                <Input
                  addonBefore="标题"
                  value={task.generated_title}
                  onChange={(e) => patchTaskLocal({ generated_title: e.target.value })}
                  onBlur={() => void saveTaskFields({ generated_title: task.generated_title })}
                  suffix={
                    <CopyOutlined
                      style={{ cursor: "pointer" }}
                      onClick={() => {
                        void navigator.clipboard.writeText(
                          `${task.generated_title}\n${task.generated_hashtags}`,
                        );
                        void message.success("已复制标题与话题");
                      }}
                    />
                  }
                />
                <Input
                  addonBefore="话题"
                  value={task.generated_hashtags}
                  onChange={(e) => patchTaskLocal({ generated_hashtags: e.target.value })}
                  onBlur={() => void saveTaskFields({ generated_hashtags: task.generated_hashtags })}
                />
              </Space>
            </div>
          </section>
        ) : (
        <section className="panel-card">
          <div className="panel-title">
            <h3>
              <FileTextOutlined /> 制作文案
            </h3>
            {task.source_author && <Tag color="geekblue">@{task.source_author}</Tag>}
          </div>

          <div className="section-block">
            <div className="section-label">
              <span>抖音分享链接 / 口令</span>
              {task.source_duration_sec > 0 && (
                <span className="muted-tip">原视频 {task.source_duration_sec}s</span>
              )}
            </div>
            <Input
              placeholder="粘贴抖音分享口令或 https://v.douyin.com/..."
              value={task.share_text}
              onChange={(e) => patchTaskLocal({ share_text: e.target.value })}
              onBlur={() => void saveTaskFields({ share_text: task.share_text })}
            />
            <div className="step-btn-row">
              <Button
                type="primary"
                icon={<ThunderboltOutlined />}
                loading={busyAction === "extract"}
                onClick={() => void handleExtractDouyin(false, false)}
              >
                1. 提取视频文案
              </Button>
              <Tooltip title="遇到抖音滑块验证码或登录拦截时，弹出可见 Chrome 窗口完成验证，Cookie 会自动留存">
                <Button
                  icon={<SafetyCertificateOutlined />}
                  loading={busyAction === "extract_visible"}
                  onClick={() => void handleExtractDouyin(true, false)}
                >
                  可视化验证
                </Button>
              </Tooltip>
              <Button
                loading={busyAction === "extract_backup"}
                onClick={() => void handleExtractDouyin(false, true)}
              >
                备用
              </Button>
              <Upload
                accept=".mp4,.mov,.mkv,.webm"
                showUploadList={false}
                beforeUpload={(f) => handleUploadSourceVideo(f)}
              >
                <Button icon={<UploadOutlined />} loading={busyAction === "upload_source"}>
                  传本地视频
                </Button>
              </Upload>
            </div>
          </div>

          {task.source_audio_url && (
            <div className="section-block">
              <div className="section-label">
                <span>原视频音轨</span>
                <Space size={6}>
                  <Button
                    size="small"
                    loading={busyAction === "asr"}
                    onClick={() => void handleTranscribe(false)}
                  >
                    重跑 ASR 转文字
                  </Button>
                </Space>
              </div>
              <audio controls src={task.source_audio_url} style={{ width: "100%", height: 34 }} />
            </div>
          )}

          <div className="section-block">
            <div className="section-label">
              <span>原视频逐字稿（可手动编辑）</span>
              <span className="muted-tip">{task.transcript.length} 字</span>
            </div>
            <TextArea
              rows={5}
              placeholder="提取完成后自动填充原视频语音文案，也可直接粘贴任意爆款逐字稿..."
              value={task.transcript}
              onChange={(e) => patchTaskLocal({ transcript: e.target.value })}
              onBlur={() => void saveTaskFields({ transcript: task.transcript })}
            />
          </div>

          <div className="section-block tone-box">
            <div className="section-label">
              <span>原视频语气与节奏分析（喂给 Seedance 模仿）</span>
              <Button
                size="small"
                type="link"
                loading={busyAction === "analyze_tone"}
                onClick={() => void handleTranscribe(true)}
              >
                AI 分析语气
              </Button>
            </div>
            <TextArea
              rows={4}
              placeholder="情绪基调、说话节奏、停顿气口、手势微表情等（可手动修改以精调 Seedance 语气模仿）"
              value={task.tone_notes}
              onChange={(e) => patchTaskLocal({ tone_notes: e.target.value })}
              onBlur={() => void saveTaskFields({ tone_notes: task.tone_notes })}
            />
          </div>

          <div className="section-block tone-box">
            <div className="section-label">
              <span>原视频动作与镜头文字分镜（仅文字描述，不含原人像/背景）</span>
              <Button
                size="small"
                type="link"
                disabled={!task.source_video_url}
                loading={busyAction === "analyze_visual"}
                onClick={() => void handleAnalyzeVisual()}
              >
                AI 抽帧拆解动作
              </Button>
            </div>
            <TextArea
              rows={4}
              placeholder="用 FFmpeg 抽原视频关键帧 + 豆包视觉大模型拆解纯文字动作表演、微表情与景别运镜（不引用原视频画面与原背景，规避真人版权风险，可手动修改）"
              value={task.visual_notes}
              onChange={(e) => patchTaskLocal({ visual_notes: e.target.value })}
              onBlur={() => void saveTaskFields({ visual_notes: task.visual_notes })}
            />
          </div>

          <div className="section-block">
            <div className="section-label">
              <span>洗稿补充要求（可选）</span>
            </div>
            <Input
              placeholder="例如：改成更犀利的干货风格 / 偏向宝妈群体 / 控制在 120 字内"
              value={rewriteExtra}
              onChange={(e) => setRewriteExtra(e.target.value)}
            />
            <div className="step-btn-row">
              <Button
                type="primary"
                block
                loading={busyAction === "rewrite"}
                onClick={() => void handleRewrite()}
              >
                2. 文案改写（保留原语气结构）
              </Button>
            </div>
          </div>

          <div className="section-block">
            <div className="section-label">
              <span>洗稿后口播文案（可手动微调）</span>
              <span className="muted-tip">{task.rewritten_text.length} 字</span>
            </div>
            <TextArea
              rows={6}
              placeholder="改写后的新口播文案将显示在这里..."
              value={task.rewritten_text}
              onChange={(e) => patchTaskLocal({ rewritten_text: e.target.value })}
              onBlur={() => void saveTaskFields({ rewritten_text: task.rewritten_text })}
            />
          </div>

          <div className="section-block">
            <div className="step-btn-row" style={{ marginBottom: 8 }}>
              <Button
                block
                loading={busyAction === "title"}
                onClick={() => void handleTitleHashtags()}
              >
                3. 生成标题和话题
              </Button>
            </div>
            <Space direction="vertical" style={{ width: "100%" }} size={8}>
              <Input
                addonBefore="标题"
                value={task.generated_title}
                onChange={(e) => patchTaskLocal({ generated_title: e.target.value })}
                onBlur={() => void saveTaskFields({ generated_title: task.generated_title })}
                suffix={
                  <CopyOutlined
                    style={{ cursor: "pointer" }}
                    onClick={() => {
                      void navigator.clipboard.writeText(
                        `${task.generated_title}\n${task.generated_hashtags}`,
                      );
                      void message.success("已复制标题与话题");
                    }}
                  />
                }
              />
              <Input
                addonBefore="话题"
                value={task.generated_hashtags}
                onChange={(e) => patchTaskLocal({ generated_hashtags: e.target.value })}
                onBlur={() => void saveTaskFields({ generated_hashtags: task.generated_hashtags })}
              />
            </Space>
          </div>
        </section>
        )}

        {/* 中栏：制作音频 · 形象与 Seedance 提示词调优 · 后期剪辑 */}
        <section className="panel-card">
          <div className="panel-title">
            <h3>
              <AudioOutlined /> 音色、形象与 Seedance 生成
            </h3>
            <Tag color="teal">Prompt 实验室</Tag>
          </div>

          {/* 音频与音色模块 */}
          <div className="section-block">
            <div className="section-label">
              <span>音频驱动模式</span>
            </div>
            <Segmented
              block
              value={task.audio_mode}
              onChange={(val) =>
                void saveTaskFields({ audio_mode: val as "reference_audio" | "tts_synth" })
              }
              options={[
                { label: "Seedance 音色直连参考（原生口型+语气）", value: "reference_audio" },
                { label: "火山 MegaTTS 先合成语音再驱动", value: "tts_synth" },
              ]}
            />
          </div>

          <div className="section-block">
            <div className="section-label">
              <span>选择音色（来自「音色管理」）</span>
              <span className="muted-tip">
                {selectedVoice ? `${selectedVoice.duration_sec}s · ${selectedVoice.clone_status}` : "未选择"}
              </span>
            </div>
            <Select
              style={{ width: "100%" }}
              placeholder="请先在顶部「音色管理」上传干声样本"
              value={task.voice_id || undefined}
              onChange={(val) => void saveTaskFields({ voice_id: val })}
              options={voices.map((v) => ({
                value: v.id,
                label: `${v.name} (${v.duration_sec}s${v.volc_speaker_id ? ` · ${v.volc_speaker_id}` : ""})`,
              }))}
            />
            {selectedVoice && (
              <div style={{ marginTop: 8 }}>
                <audio controls src={selectedVoice.sample_url} style={{ width: "100%", height: 32 }} />
              </div>
            )}
          </div>

          {task.audio_mode === "tts_synth" && (
            <div className="section-block">
              <div className="section-label">
                <span>语速（{task.speech_rate.toFixed(1)}x）</span>
                <Button
                  type="primary"
                  size="small"
                  icon={<SoundOutlined />}
                  loading={busyAction === "tts"}
                  onClick={() => void handleSynthesizeAudio()}
                >
                  4. 音频生成
                </Button>
              </div>
              <Slider
                min={0.6}
                max={1.6}
                step={0.1}
                value={task.speech_rate}
                onChange={(v) => patchTaskLocal({ speech_rate: v })}
                onChangeComplete={(v) => void saveTaskFields({ speech_rate: v })}
              />
              {task.generated_audio_url && (
                <audio
                  controls
                  src={task.generated_audio_url}
                  style={{ width: "100%", height: 34 }}
                />
              )}
            </div>
          )}

          <Divider style={{ margin: "12px 0" }} />

          {/* 形象与 Seedance 参数 */}
          <div className="section-block">
            <div className="section-label">
              <span>选择形象参考图（来自「形象管理」）</span>
              {selectedAvatar?.volc_asset_uri && selectedAvatar.asset_status === "active" && (
                <Tag color="success" style={{ marginRight: 0 }}>
                  已入库方舟 · {selectedAvatar.volc_asset_uri}
                </Tag>
              )}
              {selectedAvatar &&
                (selectedAvatar.asset_status === "uploading" ||
                  selectedAvatar.asset_status === "processing") && (
                  <Tag color="processing" style={{ marginRight: 0 }}>
                    资产入库审核中...
                  </Tag>
                )}
            </div>
            <div style={{ display: "flex", gap: 10, alignItems: "center" }}>
              <Select
                style={{ flex: 1 }}
                placeholder="请先在顶部「形象管理」上传人物照片"
                value={task.avatar_id || undefined}
                onChange={(val) => void saveTaskFields({ avatar_id: val })}
                options={avatars.map((a) => ({
                  value: a.id,
                  label:
                    a.asset_status === "active" && a.volc_asset_uri
                      ? `${a.name} (${a.width}×${a.height}) [已入库方舟]`
                      : `${a.name} (${a.width}×${a.height})`,
                }))}
              />
              {selectedAvatar && (
                <img
                  src={selectedAvatar.file_url}
                  alt={selectedAvatar.name}
                  className="mini-avatar-preview"
                />
              )}
            </div>
          </div>

          {/* 场景背景参考图（图片2） */}
          <div className="section-block">
            <div className="section-label">
              <span>
                <PictureOutlined /> 场景背景参考图（图片2 · 传给 Seedance）
              </span>
              {task.background_image_url ? (
                <Tag color="success" style={{ marginRight: 0 }}>
                  已上传 · 图片2参考
                </Tag>
              ) : (
                <span className="muted-tip">未上传（可选）</span>
              )}
            </div>

            {task.background_image_url ? (
              <div className="bg-ref-card">
                <img
                  src={task.background_image_url}
                  alt="场景背景参考图"
                  className="mini-avatar-preview"
                />
                <div className="bg-ref-body">
                  <div style={{ fontSize: 13, fontWeight: 500, color: "#1e2d2c" }}>
                    已绑定背景图（作为图片2参考场景与环境光影）
                  </div>
                  <div className="muted-tip" style={{ marginTop: 2 }}>
                    Seedance 将锁定图片1的人物外貌服装，并将其自然融入图片2的场景背景中。
                  </div>
                  <Space size={8} style={{ marginTop: 8 }} wrap>
                    <Upload
                      accept=".jpg,.jpeg,.png,.webp"
                      showUploadList={false}
                      beforeUpload={(f) => handleUploadBackground(f)}
                    >
                      <Button
                        size="small"
                        icon={<UploadOutlined />}
                        loading={busyAction === "upload_bg"}
                      >
                        更换背景图
                      </Button>
                    </Upload>
                    <Popconfirm
                      title="确认移除当前场景背景参考图？"
                      onConfirm={() => void handleDeleteBackground()}
                    >
                      <Button
                        size="small"
                        danger
                        type="text"
                        icon={<DeleteOutlined />}
                        loading={busyAction === "delete_bg"}
                      >
                        移除
                      </Button>
                    </Popconfirm>
                    {task.seedance_prompt && !task.seedance_prompt.includes("图片2") && (
                      <Button
                        size="small"
                        type="link"
                        loading={busyAction === "build_prompt"}
                        onClick={() => void handleRebuildPrompt()}
                      >
                        同步写入提示词
                      </Button>
                    )}
                  </Space>
                </div>
              </div>
            ) : (
              <div>
                <Upload
                  accept=".jpg,.jpeg,.png,.webp"
                  showUploadList={false}
                  beforeUpload={(f) => handleUploadBackground(f)}
                >
                  <Button
                    block
                    icon={<PictureOutlined />}
                    loading={busyAction === "upload_bg"}
                  >
                    上传背景参考图（JPG / PNG / WEBP，作为图片2）
                  </Button>
                </Upload>
                <div className="muted-tip" style={{ marginTop: 6 }}>
                  {isSwapMode
                    ? "可选：若白模视频本身为纯白/纯灰棚拍底，上传场景图作为「图片2」可同步替换真实背景；若白模已带完整场景可不上传（宽和高 ≥ 300px，比例 0.4~2.5）。"
                    : "因真人版权仅通过文字描述动作，无法直接参考原视频画面；上传纯场景背景图后可作为「图片2」传给 Seedance 控制背景与光影（宽和高 ≥ 300px，比例 0.4~2.5）。"}
                </div>
              </div>
            )}
          </div>

          <div className="section-block">
            <div className="section-label">
              <span>Seedance 模型（调试提示词可用 Fast/Mini，正式成片切 2.5/2.6，支持手填 ep-xxx）</span>
            </div>
            <ModelComboBox
              presets={SEEDANCE_MODEL_PRESETS}
              remoteModels={remoteSeedanceModels}
              value={task.seedance_model}
              onChange={(val) => patchTaskLocal({ seedance_model: val })}
              onSelect={(val) => void saveTaskFields({ seedance_model: val })}
              onBlur={() => void saveTaskFields({ seedance_model: task.seedance_model })}
              placeholder="下拉选择或手填 Seedance 模型 ID"
              style={{ marginBottom: 10 }}
            />
            <Space wrap size={10} style={{ width: "100%" }}>
              <Select
                style={{ width: 92 }}
                value={task.video_ratio}
                onChange={(val) => void saveTaskFields({ video_ratio: val })}
                options={[
                  { value: "9:16", label: "9:16" },
                  { value: "16:9", label: "16:9" },
                  { value: "3:4", label: "3:4" },
                  { value: "1:1", label: "1:1" },
                ]}
              />
              <Select
                style={{ width: 112 }}
                value={task.video_resolution || ""}
                onChange={(val) => void saveTaskFields({ video_resolution: val })}
                options={[
                  { value: "", label: "分辨率:自动" },
                  { value: "480p", label: "480p" },
                  { value: "720p", label: "720p" },
                  { value: "1080p", label: "1080p" },
                ]}
              />
              <InputNumber
                style={{ width: 122 }}
                min={4}
                max={30}
                addonBefore="单段"
                addonAfter="s"
                value={task.segment_duration_sec}
                onChange={(val) => void saveTaskFields({ segment_duration_sec: Number(val || 11) })}
              />
              <Space size={4}>
                <span className="muted-tip">原生音频</span>
                <Switch
                  size="small"
                  checked={task.generate_audio}
                  onChange={(checked) => void saveTaskFields({ generate_audio: checked })}
                />
              </Space>
              {!isSwapMode && (
                <Tooltip title="推荐开启：自动把原视频分离出的 MP3（语气+原BGM）作为 音频2(reference_audio) 直传给 Seedance，且后端自动控 音频1+音频2 总时长 ≤ 14 秒">
                  <Space size={4}>
                    <span className="muted-tip">原视频音轨(音频2·语气+BGM)</span>
                    <Switch
                      size="small"
                      checked={task.use_source_audio_ref}
                      onChange={(checked) => void saveTaskFields({ use_source_audio_ref: checked })}
                    />
                  </Space>
                </Tooltip>
              )}
            </Space>
          </div>

          <div className="section-block">
            <div className="section-label">
              <span>长视频（&gt;15s）拼接防漂移策略</span>
            </div>
            <Segmented
              block
              size="small"
              value={task.stitch_strategy || "jump_cut"}
              onChange={(val) =>
                void saveTaskFields({ stitch_strategy: val as "jump_cut" | "dual_anchor" })
              }
              options={[
                { label: "爆款口播跳切（全程锁原图+景别交替，零人脸漂移）", value: "jump_cut" },
                { label: "末帧锚定续接（图片1锁脸 + 上段末帧锁姿势）", value: "dual_anchor" },
              ]}
            />
            <div style={{ marginTop: 8 }}>
              <Space wrap size={6}>
                <Tag color={selectedAvatar ? "success" : "default"}>
                  图片1(形象):{" "}
                  {!selectedAvatar
                    ? "未选"
                    : selectedAvatar.asset_status === "active" && selectedAvatar.volc_asset_uri
                      ? "已入库方舟"
                      : "已就绪(直传)"}
                </Tag>
                {isSwapMode && (
                  <Tag
                    color={
                      task.source_video_url
                        ? videoRelayReady
                          ? "success"
                          : "warning"
                        : "default"
                    }
                  >
                    视频1(白模动作):{" "}
                    {!task.source_video_url
                      ? "未上传白模视频"
                      : diag?.tos_ready
                        ? "已就绪(TOS中转)"
                        : diag?.public_media_ready
                          ? "已就绪(公网直连)"
                          : "需配TOS/公网基址"}
                  </Tag>
                )}
                <Tag color={task.background_image_url ? "success" : "default"}>
                  图片2(背景):{" "}
                  {task.background_image_url
                    ? "已就绪(直传)"
                    : isSwapMode
                      ? "未上传(沿用视频1场景)"
                      : "未上传(沿用图片1背景)"}
                </Tag>
                <Tag
                  color={selectedVoice || task.generated_audio_url ? "success" : "default"}
                >
                  音频1(你的音色):{" "}
                  {!selectedVoice && !task.generated_audio_url
                    ? "未选音色"
                    : !isSwapMode && task.use_source_audio_ref
                      ? "已就绪(自动≤5s)"
                      : "已就绪(直传)"}
                </Tag>
                {!isSwapMode && (
                  <Tag
                    color={
                      task.use_source_audio_ref && task.source_audio_url ? "success" : "default"
                    }
                  >
                    音频2(原视频语气+BGM):{" "}
                    {!task.use_source_audio_ref
                      ? "已关闭"
                      : task.source_audio_url
                        ? "已就绪(自动控总长≤14s)"
                        : "未提取原视频"}
                  </Tag>
                )}
              </Space>
            </div>
          </div>

          <div className="section-block">
            <Input
              addonBefore="镜头风格"
              value={task.camera_style}
              onChange={(e) => patchTaskLocal({ camera_style: e.target.value })}
              onBlur={() => void saveTaskFields({ camera_style: task.camera_style })}
            />
          </div>

          {/* Seedance 语气模仿提示词调优区 */}
          <div className="section-block prompt-lab-box">
            <div className="section-label">
              <span>
                <ExperimentOutlined /> Seedance 全模态提示词（支持单段调试或自动拆段）
              </span>
              <Space size={4}>
                <Button
                  size="small"
                  type="link"
                  loading={busyAction === "plan_segments"}
                  onClick={() => void handlePlanSegments()}
                >
                  一键拆段(&gt;15s)
                </Button>
                <Button
                  size="small"
                  type="link"
                  loading={busyAction === "build_prompt"}
                  onClick={() => void handleRebuildPrompt()}
                >
                  按模板重组
                </Button>
              </Space>
            </div>
            <TextArea
              rows={6}
              placeholder={
                isSwapMode
                  ? "点击上方「按模板重组」将图片1(目标人物)/视频1(白模动作)/图片2(背景)/音频1(音色)与手写剧本合成为换人物 Seedance 提示词..."
                  : "点击上方「按模板重组」将图片1(形象)/图片2(背景)/音频1(音色)/音频2(语气)引用、动作文字分镜与台词合成为 Seedance 提示词..."
              }
              value={task.seedance_prompt}
              onChange={(e) => patchTaskLocal({ seedance_prompt: e.target.value })}
              onBlur={() => void saveTaskFields({ seedance_prompt: task.seedance_prompt })}
            />

            {segments.length > 1 && (
              <div style={{ marginTop: 10 }}>
                <div className="section-label">
                  <span>长视频自动分镜计划（共 {segments.length} 段，生成时将逐段调用 Seedance 并自动拼接）</span>
                  <Button
                    size="small"
                    type="link"
                    danger
                    onClick={() => {
                      setSegments([]);
                      void saveTaskFields({ segments_json: "" });
                    }}
                  >
                    清空切回单段
                  </Button>
                </div>
                <div style={{ maxHeight: 220, overflowY: "auto", paddingRight: 4 }}>
                  {segments.map((seg, idx) => (
                    <div
                      key={seg.index}
                      style={{
                        border: "1px solid #d5e8e5",
                        borderRadius: 8,
                        padding: 8,
                        marginBottom: 8,
                        background: "#fff",
                      }}
                    >
                      <div
                        style={{
                          display: "flex",
                          justifyContent: "space-between",
                          alignItems: "center",
                          marginBottom: 4,
                        }}
                      >
                        <Tag color="teal">第 {idx + 1} 段</Tag>
                        <Space size={6}>
                          <span className="muted-tip">时长(s)</span>
                          <InputNumber
                            size="small"
                            min={4}
                            max={15}
                            style={{ width: 64 }}
                            value={seg.duration_sec}
                            onChange={(v) =>
                              handleUpdateSegment(idx, { duration_sec: Number(v || 10) })
                            }
                            onBlur={() =>
                              void saveTaskFields({ segments_json: JSON.stringify(segments) })
                            }
                          />
                        </Space>
                      </div>
                      <TextArea
                        rows={2}
                        size="small"
                        value={seg.text}
                        onChange={(e) =>
                          handleUpdateSegment(idx, { text: e.target.value, prompt: "" })
                        }
                        onBlur={() =>
                          void saveTaskFields({ segments_json: JSON.stringify(segments) })
                        }
                      />
                    </div>
                  ))}
                </div>
              </div>
            )}

            <div className="step-btn-row">
              <Button
                type="primary"
                size="large"
                block
                icon={<VideoCameraOutlined />}
                loading={busyAction === "generate_video" || task.status === "generating_video"}
                onClick={() => void handleGenerateVideo()}
              >
                {task.status === "generating_video"
                  ? "Seedance 正在分段生成视频..."
                  : segments.length > 1
                    ? `5. 调用 Seedance 逐段生成（共 ${segments.length} 段）并自动拼接`
                    : "5. 调用 Seedance 生成视频（保存新 Prompt 版本）"}
              </Button>
            </div>
          </div>

          <Divider style={{ margin: "12px 0" }} />

          {/* 后期剪辑模块 */}
          <div className="section-block">
            <div className="section-label">
              <span>
                <ScissorOutlined /> 后期剪辑（FFmpeg 字幕 & BGM）
              </span>
              <Space size={6}>
                <span className="muted-tip">烧录字幕</span>
                <Switch
                  size="small"
                  checked={task.enable_subtitle}
                  onChange={(checked) => void saveTaskFields({ enable_subtitle: checked })}
                />
              </Space>
            </div>
            <Space wrap size={10} style={{ width: "100%", marginBottom: 8 }}>
              <Space size={4}>
                <span className="muted-tip">字幕色</span>
                <ColorPicker
                  size="small"
                  value={task.subtitle_color}
                  onChangeComplete={(c) =>
                    void saveTaskFields({ subtitle_color: c.toHexString() })
                  }
                />
              </Space>
              <InputNumber
                size="small"
                min={12}
                max={36}
                addonBefore="字号"
                value={task.subtitle_font_size}
                onChange={(v) => void saveTaskFields({ subtitle_font_size: Number(v || 18) })}
              />
              <Upload
                accept=".mp3,.wav,.m4a,.aac"
                showUploadList={false}
                beforeUpload={(f) => handleUploadBGM(f)}
              >
                <Button size="small" icon={<UploadOutlined />}>
                  {task.bgm_path ? "更换 BGM" : "上传 BGM"}
                </Button>
              </Upload>
              {task.bgm_path && (
                <Space size={4}>
                  <span className="muted-tip">BGM音量 {Math.round(task.bgm_volume * 100)}%</span>
                </Space>
              )}
            </Space>
            <Button
              block
              icon={<ScissorOutlined />}
              disabled={!task.raw_video_url}
              loading={busyAction === "post_edit"}
              onClick={() => void handlePostEdit()}
            >
              6. 执行后期字幕与音频合成
            </Button>
          </div>
        </section>

        {/* 右栏：视频对比预览 & Prompt 版本调优历史 */}
        <section className="panel-card">
          <div className="panel-title">
            <h3>
              <PlayCircleOutlined /> 视频预览与版本对比
            </h3>
            {displayedFinalUrl && (
              <Button
                size="small"
                type="primary"
                icon={<DownloadOutlined />}
                href={displayedFinalUrl}
                download
              >
                下载成片
              </Button>
            )}
          </div>

          <Tabs
            size="small"
            activeKey={previewTab}
            onChange={setPreviewTab}
            items={[
              {
                key: "final",
                label: activeRunVideoUrl ? "选中版本预览" : "成片预览",
                children: (
                  <div className="video-stage">
                    {displayedFinalUrl ? (
                      <video key={displayedFinalUrl} controls src={displayedFinalUrl} />
                    ) : (
                      <div className="video-empty">
                        <VideoCameraOutlined />
                        <div>尚未生成视频</div>
                        <div className="muted-tip" style={{ marginTop: 4 }}>
                          配置好火山方舟 API Key、形象图与提示词后点击「5. 生成视频」
                        </div>
                      </div>
                    )}
                  </div>
                ),
              },
              {
                key: "source",
                label: isSwapMode ? "白模参考视频" : "原视频对照",
                children: (
                  <div className="video-stage">
                    {task.source_video_url ? (
                      <video key={task.source_video_url} controls src={task.source_video_url} />
                    ) : (
                      <div className="video-empty">
                        <PlayCircleOutlined />
                        <div>{isSwapMode ? "尚未上传白模参考视频" : "尚未提取原视频"}</div>
                      </div>
                    )}
                  </div>
                ),
              },
            ]}
          />

          <Divider style={{ margin: "14px 0 10px" }} />

          <div className="section-label">
            <span>Seedance Prompt 迭代记录（{runs.length} 次）</span>
            <Space size={6}>
              {runs.some((r) => r.status === "failed") && (
                <Popconfirm
                  title="确认一键清理当前任务的所有失败记录？"
                  onConfirm={() => void handleClearFailedRuns()}
                >
                  <Button size="small" type="link" danger>
                    清理失败记录 ({runs.filter((r) => r.status === "failed").length})
                  </Button>
                </Popconfirm>
              )}
              {!runs.some((r) => r.status === "failed") && (
                <span className="muted-tip">点击可回填提示词对比效果</span>
              )}
            </Space>
          </div>

          {runs.length === 0 ? (
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description="暂无生成记录，每次点击「生成视频」都会自动保存提示词快照"
            />
          ) : (
            <div style={{ maxHeight: 360, overflowY: "auto", paddingRight: 4 }}>
              {runs.map((run) => (
                <div className="run-card" key={run.id}>
                  <div
                    style={{
                      display: "flex",
                      justifyContent: "space-between",
                      alignItems: "center",
                    }}
                  >
                    <Space size={6}>
                      <Tag color="teal">v{run.version}</Tag>
                      <Tag
                        color={
                          run.status === "succeeded"
                            ? "success"
                            : run.status === "failed"
                              ? "error"
                              : "processing"
                        }
                      >
                        {run.status}
                      </Tag>
                      <span className="muted-tip">{run.duration_sec}s · {run.ratio}</span>
                    </Space>
                    <span className="muted-tip">{dayjs(run.created_at).format("MM-DD HH:mm")}</span>
                  </div>

                  <div className="run-prompt-preview">{run.prompt}</div>

                  {run.error_message && (
                    <div style={{ fontSize: 12, color: "#cf1322", marginBottom: 6 }}>
                      {run.error_message}
                    </div>
                  )}

                  <Space size={8}>
                    <Button
                      size="small"
                      onClick={() => {
                        patchTaskLocal({ seedance_prompt: run.prompt });
                        void message.info(`已回填 v${run.version} 的提示词，可在此基础上继续调优`);
                      }}
                    >
                      回填提示词
                    </Button>
                    {run.video_url && (
                      <Button
                        size="small"
                        type="primary"
                        ghost
                        icon={<CheckCircleOutlined />}
                        onClick={() => {
                          setActiveRunVideoUrl(run.video_url);
                          setPreviewTab("final");
                        }}
                      >
                        播放此版
                      </Button>
                    )}
                    <Popconfirm
                      title={`确认删除 v${run.version} 这条记录？`}
                      onConfirm={() => void handleDeleteRun(run)}
                    >
                      <Button size="small" type="text" danger icon={<DeleteOutlined />}>
                        删除
                      </Button>
                    </Popconfirm>
                  </Space>
                </div>
              ))}
            </div>
          )}
        </section>
      </div>
    </div>
  );
}
