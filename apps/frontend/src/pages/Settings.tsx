import { useCallback, useEffect, useState, type ReactElement } from "react";
import {
  Alert,
  App as AntApp,
  Button,
  Card,
  Col,
  Form,
  Input,
  Popconfirm,
  Row,
  Space,
  Tag,
} from "antd";
import {
  ApiOutlined,
  CheckCircleOutlined,
  CloseCircleOutlined,
  CloudServerOutlined,
  CloudSyncOutlined,
  ExperimentOutlined,
  ReloadOutlined,
  SaveOutlined,
  SoundOutlined,
} from "@ant-design/icons";
import { errorText, request, write } from "../api/client";
import { ModelComboBox } from "../components/ModelComboBox";
import {
  ASR_RESOURCE_PRESETS,
  CLONE_RESOURCE_PRESETS,
  LLM_MODEL_PRESETS,
  SEEDANCE_MODEL_PRESETS,
  TTS_CLUSTER_PRESETS,
  VISION_MODEL_PRESETS,
} from "../model/presets";
import type { AppSetting, Diagnostics } from "../model/types";

export function Settings(): ReactElement {
  const { message } = AntApp.useApp();
  const [form] = Form.useForm();
  const [setting, setSetting] = useState<AppSetting | null>(null);
  const [diag, setDiag] = useState<Diagnostics | null>(null);
  const [saving, setSaving] = useState<boolean>(false);
  const [testing, setTesting] = useState<boolean>(false);
  const [testingTOS, setTestingTOS] = useState<boolean>(false);
  const [testingAsset, setTestingAsset] = useState<boolean>(false);
  const [syncingModels, setSyncingModels] = useState<boolean>(false);
  const [resettingPrompts, setResettingPrompts] = useState<boolean>(false);
  const [remoteLLMModels, setRemoteLLMModels] = useState<string[]>([]);
  const [remoteSeedanceModels, setRemoteSeedanceModels] = useState<string[]>([]);

  const load = useCallback(async () => {
    try {
      const [s, d] = await Promise.all([
        request<AppSetting>("/settings"),
        request<Diagnostics>("/system/diagnostics"),
      ]);
      setSetting(s);
      setDiag(d);
      form.setFieldsValue({
        ...s,
        ark_api_key: "",
        volc_access_key: "",
        volc_secret_key: "",
        speech_access_key: "",
        speech_api_key: "",
        backup_parser_key: "",
      });
    } catch (err) {
      void message.error(errorText(err));
    }
  }, [form, message]);

  useEffect(() => {
    void load();
  }, [load]);

  const handleSave = async (values: Record<string, string>) => {
    setSaving(true);
    try {
      const updated = await write<AppSetting>("/settings", values, "PUT");
      setSetting(updated);
      form.setFieldsValue({
        ark_api_key: "",
        volc_access_key: "",
        volc_secret_key: "",
        speech_access_key: "",
        speech_api_key: "",
        backup_parser_key: "",
      });
      const d = await request<Diagnostics>("/system/diagnostics");
      setDiag(d);
      void message.success("系统配置已保存（密钥已加密存入本地 SQLite）");
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setSaving(false);
    }
  };

  const handleTestArk = async () => {
    setTesting(true);
    try {
      const res = await write<{ connected: boolean; model: string }>("/settings/test-ark", {});
      void message.success(`火山方舟连接成功！当前文本模型：${res.model}`);
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setTesting(false);
    }
  };

  const handleTestTOS = async () => {
    setTestingTOS(true);
    try {
      const res = await write<{
        connected: boolean;
        bucket: string;
        region: string;
        internal_endpoint: string;
      }>("/settings/test-tos", {
        volc_access_key: form.getFieldValue("volc_access_key") || "",
        volc_secret_key: form.getFieldValue("volc_secret_key") || "",
        tos_bucket: form.getFieldValue("tos_bucket") || "",
        tos_region: form.getFieldValue("tos_region") || "",
        tos_endpoint: form.getFieldValue("tos_endpoint") || "",
      });
      void message.success(
        `TOS 私有桶「${res.bucket}」(${res.region}) 连通成功！方舟将通过 ${res.internal_endpoint} 拉取入库`,
      );
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setTestingTOS(false);
    }
  };

  const handleTestArkAsset = async () => {
    setTestingAsset(true);
    try {
      const res = await write<{
        connected: boolean;
        project: string;
        group_count: number;
      }>("/settings/test-ark-asset", {
        volc_access_key: form.getFieldValue("volc_access_key") || "",
        volc_secret_key: form.getFieldValue("volc_secret_key") || "",
        ark_project_name: form.getFieldValue("ark_project_name") || "",
      });
      void message.success(
        `火山方舟资产库鉴权成功（项目 ${res.project}），当前共发现 ${res.group_count} 个人像资产组`,
      );
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setTestingAsset(false);
    }
  };

  const handleFetchArkModels = async () => {
    setSyncingModels(true);
    try {
      const res = await write<{
        all_models: string[];
        llm_models: string[];
        seedance_models: string[];
      }>("/settings/ark-models", {
        ark_base_url: form.getFieldValue("ark_base_url") || "",
        ark_api_key: form.getFieldValue("ark_api_key") || "",
      });
      setRemoteLLMModels(res.llm_models || []);
      setRemoteSeedanceModels(res.seedance_models || []);
      void message.success(
        `已拉取 ${res.all_models.length} 个方舟模型（文本 ${res.llm_models.length} / 视频 ${res.seedance_models.length}），可直接从下拉框选择`,
      );
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setSyncingModels(false);
    }
  };

  const handleResetPrompts = async () => {
    setResettingPrompts(true);
    try {
      const updated = await write<AppSetting>("/settings/reset-prompts", {});
      setSetting(updated);
      form.setFieldsValue({
        tone_analysis_prompt: updated.tone_analysis_prompt,
        visual_analysis_prompt: updated.visual_analysis_prompt,
        rewrite_prompt: updated.rewrite_prompt,
        title_prompt: updated.title_prompt,
        seedance_prompt_template: updated.seedance_prompt_template,
        swap_seedance_prompt_template: updated.swap_seedance_prompt_template,
      });
      void message.success("已恢复为最新默认提示词模板（含洗稿与换人物双模板）");
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setResettingPrompts(false);
    }
  };

  return (
    <Space direction="vertical" size={16} style={{ width: "100%" }}>
      {/* 本地运行环境诊断 */}
      {diag && (
        <Card size="small" title="本地运行环境诊断">
          <Space wrap size={12}>
            <Tag
              icon={diag.ffmpeg_ok ? <CheckCircleOutlined /> : <CloseCircleOutlined />}
              color={diag.ffmpeg_ok ? "success" : "error"}
            >
              FFmpeg: {diag.ffmpeg_ok ? "已就绪" : "未检测到"}
            </Tag>
            <Tag
              icon={diag.chrome_ok ? <CheckCircleOutlined /> : <CloseCircleOutlined />}
              color={diag.chrome_ok ? "success" : "warning"}
            >
              Chrome 内核（抖音解析）: {diag.chrome_ok ? "已就绪" : "未找到"}
            </Tag>
            <Tag
              icon={diag.has_ark_api_key ? <CheckCircleOutlined /> : <CloseCircleOutlined />}
              color={diag.has_ark_api_key ? "success" : "warning"}
            >
              火山方舟 API Key: {diag.has_ark_api_key ? "已配置" : "待填写"}
            </Tag>
            <Tag
              icon={diag.has_volc_ak_sk ? <CheckCircleOutlined /> : <CloseCircleOutlined />}
              color={diag.has_volc_ak_sk ? "success" : "default"}
            >
              火山 IAM AK/SK（人像库）: {diag.has_volc_ak_sk ? "已配置" : "待填写"}
            </Tag>
            <Tag
              icon={diag.tos_ready ? <CheckCircleOutlined /> : <CloseCircleOutlined />}
              color={diag.tos_ready ? "success" : "default"}
            >
              火山 TOS 中转桶: {diag.tos_ready ? "已就绪" : "待配置"}
            </Tag>
            <Tag
              icon={diag.has_speech_creds ? <CheckCircleOutlined /> : <CloseCircleOutlined />}
              color={diag.has_speech_creds ? "success" : "default"}
            >
              火山语音（ASR/复刻）: {diag.has_speech_creds ? "已配置" : "待填写"}
            </Tag>
            <Tag color={diag.public_media_ready ? "cyan" : "default"}>
              公网媒体基址（Seedance 音频参考）:{" "}
              {diag.public_media_ready ? "已配置" : "未配置（仅使用 Base64 图像 + 提示词）"}
            </Tag>
          </Space>
          <div className="muted-tip" style={{ marginTop: 8 }}>
            本地数据目录：<code>{diag.data_dir}</code>
            {diag.chrome_path ? ` ｜ Chrome: ${diag.chrome_path}` : ""}
          </div>
        </Card>
      )}

      <Form
        form={form}
        layout="vertical"
        onFinish={(values) => void handleSave(values as Record<string, string>)}
      >
        <Row gutter={16}>
          <Col xs={24} lg={12}>
            <Card
              title={
                <Space>
                  <ApiOutlined /> 火山方舟（ModelArk · 豆包洗稿 & Seedance 视频）
                </Space>
              }
              extra={
                <Space size={8}>
                  <Button
                    size="small"
                    icon={<CloudSyncOutlined />}
                    loading={syncingModels}
                    onClick={() => void handleFetchArkModels()}
                  >
                    拉取方舟可用模型
                  </Button>
                  <Button size="small" loading={testing} onClick={() => void handleTestArk()}>
                    测试方舟连通性
                  </Button>
                </Space>
              }
              style={{ marginBottom: 16 }}
            >
              <Form.Item name="ark_base_url" label="方舟 API Base URL">
                <Input placeholder="https://ark.cn-beijing.volces.com/api/v3" />
              </Form.Item>
              <Form.Item
                name="ark_api_key"
                label={`火山方舟 API Key${setting?.has_ark_api_key ? `（已保存：${setting.ark_api_key_mask}，留空保持不变）` : ""}`}
              >
                <Input.Password placeholder="输入火山引擎方舟控制台创建的 API Key" />
              </Form.Item>
              <Form.Item
                name="llm_model"
                label="文案洗稿 & 语气分析模型（可下拉选择，也可直接粘贴 ep-xxxx）"
              >
                <ModelComboBox
                  presets={LLM_MODEL_PRESETS}
                  remoteModels={remoteLLMModels}
                  placeholder="下拉选择或手填 Model ID / Endpoint ID"
                />
              </Form.Item>
              <Form.Item
                name="vision_model"
                label="原视频画面与动作拆解模型（多模态视觉理解，替代真人视频直传）"
              >
                <ModelComboBox
                  presets={VISION_MODEL_PRESETS}
                  remoteModels={remoteLLMModels}
                  placeholder="下拉选择带视觉理解的模型，如 doubao-seed-1-6 / vision-pro"
                />
              </Form.Item>
              <Form.Item
                name="seedance_model"
                label="Seedance 视频生成模型（可下拉选择，也可直接粘贴 ep-xxxx）"
              >
                <ModelComboBox
                  presets={SEEDANCE_MODEL_PRESETS}
                  remoteModels={remoteSeedanceModels}
                  placeholder="下拉选择或手填 Seedance Model ID / Endpoint ID"
                />
              </Form.Item>
              <Form.Item
                name="public_media_base_url"
                label="公网媒体基址（可选：向 Seedance 传入 reference_audio 时需要）"
                extra="本地开发时可用 ngrok / cpolar 将 18085 端口映射为 https://xxx.ngrok-free.app 并填在这里；若留空，形象图自动走 Base64 传输，仅跳过 audio_url。"
              >
                <Input placeholder="https://your-tunnel-or-domain.com（末尾不加斜杠）" />
              </Form.Item>
            </Card>
          </Col>

          <Col xs={24} lg={12}>
            <Card
              title={
                <Space>
                  <SoundOutlined /> 火山语音开放平台（ASR 语音转文字 & 声音复刻 MegaTTS）
                </Space>
              }
              style={{ marginBottom: 16 }}
            >
              <Form.Item name="speech_base_url" label="语音服务地址">
                <Input placeholder="https://openspeech.bytedance.com" />
              </Form.Item>
              <Row gutter={12}>
                <Col span={12}>
                  <Form.Item name="speech_app_id" label="App ID">
                    <Input placeholder="火山语音控制台 AppID" />
                  </Form.Item>
                </Col>
                <Col span={12}>
                  <Form.Item name="tts_cluster" label="TTS Cluster（可选/手填）">
                    <ModelComboBox
                      presets={TTS_CLUSTER_PRESETS}
                      placeholder="volc_icl"
                    />
                  </Form.Item>
                </Col>
              </Row>
              <Form.Item
                name="speech_access_key"
                label={`Access Token${setting?.has_speech_access_key ? `（已保存：${setting.speech_access_key_mask}）` : ""}`}
              >
                <Input.Password placeholder="用于声音复刻与 TTS 合成（也可与 AppID 配合调用 ASR）" />
              </Form.Item>
              <Form.Item
                name="speech_api_key"
                label={`语音 v3 X-Api-Key（可选）${setting?.has_speech_api_key ? `（已保存：${setting.speech_api_key_mask}）` : ""}`}
              >
                <Input.Password placeholder="若新版 ASR 控制台提供单独 X-Api-Key，填在此处" />
              </Form.Item>
              <Row gutter={12}>
                <Col span={12}>
                  <Form.Item name="asr_resource_id" label="ASR Resource ID（可选/手填）">
                    <ModelComboBox
                      presets={ASR_RESOURCE_PRESETS}
                      placeholder="volc.seedasr.auc"
                    />
                  </Form.Item>
                </Col>
                <Col span={12}>
                  <Form.Item name="clone_resource_id" label="声音复刻 Resource ID（可选/手填）">
                    <ModelComboBox
                      presets={CLONE_RESOURCE_PRESETS}
                      placeholder="volc.megatts.voiceclone"
                    />
                  </Form.Item>
                </Col>
              </Row>
              <Row gutter={12}>
                <Col span={14}>
                  <Form.Item name="backup_parser_url" label="抖音备用解析接口 URL（可选）">
                    <Input placeholder="https://example.com/parse" />
                  </Form.Item>
                </Col>
                <Col span={10}>
                  <Form.Item
                    name="backup_parser_key"
                    label={`备用解析 Key${setting?.has_backup_parser_key ? `（${setting.backup_parser_key_mask}）` : ""}`}
                  >
                    <Input.Password placeholder="可选 Bearer Token" />
                  </Form.Item>
                </Col>
              </Row>
            </Card>
          </Col>
        </Row>

        {/* 火山引擎 IAM AK/SK & TOS 对象存储（人像资产库全闭环） */}
        <Card
          title={
            <Space>
              <CloudServerOutlined /> 火山方舟人像资产库 & TOS 私有桶中转（免域名全闭环）
            </Space>
          }
          extra={
            <Space size={8}>
              <Button size="small" loading={testingTOS} onClick={() => void handleTestTOS()}>
                测试 TOS 连通
              </Button>
              <Button size="small" loading={testingAsset} onClick={() => void handleTestArkAsset()}>
                测试资产库凭证
              </Button>
            </Space>
          }
          style={{ marginBottom: 16 }}
        >
          <Alert
            type="info"
            showIcon
            style={{ marginBottom: 14 }}
            message="配置说明：无需自定义域名或内网穿透！在火山引擎开通 TOS 对象存储并在「华北2（北京）」建一个私有桶，填写同一对 IAM AK/SK（具备 Ark 与 TOS 权限），即可在「形象管理」内直接扫码真人活体认证 + 上传图片自动经 TOS 内网预签名入库拿回 asset://asset-xxxxxx（入库后自动清理临时文件）。"
          />
          <Row gutter={16}>
            <Col xs={24} lg={12}>
              <Form.Item
                name="volc_access_key"
                label={`火山引擎 Access Key ID (AK)${setting?.has_volc_access_key ? `（已保存：${setting.volc_access_key_mask}，留空保持不变）` : ""}`}
              >
                <Input.Password placeholder="火山引擎「访问控制 -> 密钥管理」创建的 Access Key ID" />
              </Form.Item>
              <Form.Item
                name="volc_secret_key"
                label={`火山引擎 Secret Access Key (SK)${setting?.has_volc_secret_key ? `（已保存：${setting.volc_secret_key_mask}，留空保持不变）` : ""}`}
              >
                <Input.Password placeholder="对应的 Secret Access Key" />
              </Form.Item>
              <Form.Item
                name="ark_project_name"
                label="火山方舟项目名（ProjectName）"
                extra="通常保持默认 default 即可，须与调用视频生成 API Key 所属的方舟项目一致。"
              >
                <Input placeholder="default" />
              </Form.Item>
            </Col>
            <Col xs={24} lg={12}>
              <Form.Item
                name="tos_bucket"
                label="TOS 私有存储桶名称（Bucket）"
                extra="仅需填桶名（如 my-video-bleach），不要带 https:// 或域名；建议建为私有读写权限。"
              >
                <Input placeholder="例如：video-bleach-assets" />
              </Form.Item>
              <Row gutter={12}>
                <Col span={10}>
                  <Form.Item
                    name="tos_region"
                    label="TOS 地域（Region）"
                    extra="推荐 cn-beijing（与方舟同区免公网流量）"
                  >
                    <Input placeholder="cn-beijing" />
                  </Form.Item>
                </Col>
                <Col span={14}>
                  <Form.Item
                    name="tos_endpoint"
                    label="TOS Endpoint（可选，默认自动推导）"
                    extra="留空自动使用 tos-<region>.volces.com 与北京内网 ivolces.com"
                  >
                    <Input placeholder="留空自动推导（tos-cn-beijing.volces.com）" />
                  </Form.Item>
                </Col>
              </Row>
            </Col>
          </Row>
        </Card>

        {/* 提示词模板中心 */}
        <Card
          title={
            <Space>
              <ExperimentOutlined /> 默认提示词模板（持续迭代优化语气模仿与背景融合效果）
            </Space>
          }
          extra={
            <Popconfirm
              title="确认将全部 6 套提示词恢复为系统最新默认模板？"
              onConfirm={() => void handleResetPrompts()}
            >
              <Button size="small" icon={<ReloadOutlined />} loading={resettingPrompts}>
                恢复默认提示词
              </Button>
            </Popconfirm>
          }
          style={{ marginBottom: 16 }}
        >
          <Alert
            type="info"
            showIcon
            style={{ marginBottom: 14 }}
            message="Seedance 模板可用变量：{{background_directive}}（图片2背景融合指令，洗稿与换人物通用）、{{tone_directives}}（语气指令）、{{emotion}}（情绪）、{{pacing}}（节奏停顿）、{{gesture_cues}}（肢体表情）、{{visual_storyboard}}（洗稿模式纯文字动作分镜）、{{voice_description}}（音色描述）、{{camera_style}}（镜头风格）、{{script}}（口播/剧本文案）。换人物模式中 视频1=白模视频、图片1=人物形象、图片2=可选背景图、音频1=音色。"
          />
          <Row gutter={16}>
            <Col xs={24} lg={12}>
              <Form.Item name="seedance_prompt_template" label="【洗稿】Seedance 视频生成默认提示词模板">
                <Input.TextArea rows={9} />
              </Form.Item>
              <Form.Item name="tone_analysis_prompt" label="原视频语气与节奏分析提示词">
                <Input.TextArea rows={7} />
              </Form.Item>
              <Form.Item name="visual_analysis_prompt" label="原视频画面与秒级动作分镜拆解提示词">
                <Input.TextArea rows={7} />
              </Form.Item>
            </Col>
            <Col xs={24} lg={12}>
              <Form.Item name="swap_seedance_prompt_template" label="【换人物 · 白模参考】Seedance 默认提示词模板">
                <Input.TextArea rows={9} />
              </Form.Item>
              <Form.Item name="rewrite_prompt" label="爆款口播洗稿提示词">
                <Input.TextArea rows={7} />
              </Form.Item>
              <Form.Item name="title_prompt" label="标题与话题生成提示词">
                <Input.TextArea rows={7} />
              </Form.Item>
            </Col>
          </Row>
        </Card>

        <Button
          type="primary"
          size="large"
          htmlType="submit"
          icon={<SaveOutlined />}
          loading={saving}
        >
          保存全部配置
        </Button>
      </Form>
    </Space>
  );
}
