import { useCallback, useEffect, useState, type ReactElement } from "react";
import {
  Alert,
  App as AntApp,
  Button,
  Card,
  Col,
  Form,
  Input,
  Row,
  Space,
  Tag,
} from "antd";
import {
  ApiOutlined,
  CheckCircleOutlined,
  CloseCircleOutlined,
  CloudSyncOutlined,
  ExperimentOutlined,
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
  const [syncingModels, setSyncingModels] = useState<boolean>(false);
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

        {/* 提示词模板中心 */}
        <Card
          title={
            <Space>
              <ExperimentOutlined /> 默认提示词模板（持续迭代优化语气模仿效果）
            </Space>
          }
          style={{ marginBottom: 16 }}
        >
          <Alert
            type="info"
            showIcon
            style={{ marginBottom: 14 }}
            message="Seedance 模板可用变量：{{tone_directives}}（语气指令）、{{emotion}}（情绪）、{{pacing}}（节奏停顿）、{{gesture_cues}}（肢体表情）、{{visual_storyboard}}（原视频抽帧拆解的秒级动作分镜）、{{voice_description}}（音色描述）、{{camera_style}}（镜头风格）、{{script}}（洗稿后台词）"
          />
          <Row gutter={16}>
            <Col xs={24} lg={12}>
              <Form.Item name="seedance_prompt_template" label="Seedance 视频生成默认提示词模板">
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
              <Form.Item name="rewrite_prompt" label="爆款口播洗稿提示词">
                <Input.TextArea rows={9} />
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
