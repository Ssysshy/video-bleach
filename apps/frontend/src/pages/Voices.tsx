import { useCallback, useEffect, useState, type ReactElement } from "react";
import {
  App as AntApp,
  Button,
  Card,
  Empty,
  Input,
  Popconfirm,
  Space,
  Table,
  Tag,
  Upload,
} from "antd";
import {
  AudioOutlined,
  CloudUploadOutlined,
  DeleteOutlined,
  PlusOutlined,
} from "@ant-design/icons";
import dayjs from "dayjs";
import { errorText, request, upload, write } from "../api/client";
import type { VoiceItem } from "../model/types";

export function Voices(): ReactElement {
  const { message } = AntApp.useApp();
  const [items, setItems] = useState<VoiceItem[]>([]);
  const [name, setName] = useState<string>("");
  const [description, setDescription] = useState<string>("");
  const [speakerId, setSpeakerId] = useState<string>("");
  const [uploading, setUploading] = useState<boolean>(false);
  const [cloningId, setCloningId] = useState<number | null>(null);

  const load = useCallback(async () => {
    try {
      setItems(await request<VoiceItem[]>("/voices"));
    } catch (err) {
      void message.error(errorText(err));
    }
  }, [message]);

  useEffect(() => {
    void load();
  }, [load]);

  const handleUpload = async (file: File) => {
    setUploading(true);
    try {
      const fd = new FormData();
      fd.append("file", file);
      if (name.trim()) fd.append("name", name.trim());
      if (description.trim()) fd.append("description", description.trim());
      if (speakerId.trim()) fd.append("volc_speaker_id", speakerId.trim());
      await upload<VoiceItem>("/voices", fd);
      setName("");
      setDescription("");
      setSpeakerId("");
      void message.success("音色干声上传并分析完成");
      await load();
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setUploading(false);
    }
    return false;
  };

  const handleSaveInline = async (record: VoiceItem, patch: Partial<VoiceItem>) => {
    try {
      await write<VoiceItem>(`/voices/${record.id}`, patch, "PUT");
      void message.success("音色信息已更新");
      await load();
    } catch (err) {
      void message.error(errorText(err));
    }
  };

  const handleClone = async (record: VoiceItem) => {
    if (!record.volc_speaker_id.trim()) {
      void message.warning("请先填写火山声音复刻控制台分配的 Speaker ID（如 S_xxxx）");
      return;
    }
    setCloningId(record.id);
    try {
      await write<VoiceItem>(`/voices/${record.id}/clone`, {
        volc_speaker_id: record.volc_speaker_id,
      });
      void message.success("已上传至火山引擎声音复刻服务");
      await load();
    } catch (err) {
      void message.error(errorText(err));
      await load();
    } finally {
      setCloningId(null);
    }
  };

  const handleDelete = async (id: number) => {
    try {
      await write(`/voices/${id}`, undefined, "DELETE");
      void message.success("已删除音色");
      await load();
    } catch (err) {
      void message.error(errorText(err));
    }
  };

  return (
    <Space direction="vertical" size={16} style={{ width: "100%" }}>
      <Card
        title={
          <Space>
            <AudioOutlined /> 上传音色样本（支持干声分析与火山 MegaTTS 复刻）
          </Space>
        }
      >
        <Space wrap size={12} style={{ width: "100%" }}>
          <Input
            style={{ width: 200 }}
            placeholder="音色名称（如：本人干声A）"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <Input
            style={{ width: 280 }}
            placeholder="音色特征描述（如：沉稳磁性男声、语速平稳）"
            value={description}
            onChange={(e) => setDescription(e.target.value)}
          />
          <Input
            style={{ width: 220 }}
            placeholder="火山 Speaker ID（可选，如 S_xxx）"
            value={speakerId}
            onChange={(e) => setSpeakerId(e.target.value)}
          />
          <Upload
            accept=".mp3,.wav,.m4a,.ogg,.flac,.aac"
            showUploadList={false}
            beforeUpload={(f) => handleUpload(f)}
          >
            <Button type="primary" icon={<PlusOutlined />} loading={uploading}>
              上传音频样本
            </Button>
          </Upload>
        </Space>
        <div className="muted-tip" style={{ marginTop: 10 }}>
          建议上传 10~30 秒无背景音乐、咬字清晰的干声录音。本地分析后可直接作为 Seedance 的音色参考音频，也可以点击「提交火山复刻」注册到 MegaTTS 用于长文本语音合成。
        </div>
      </Card>

      <Card title={`音色库（${items.length}）`}>
        {items.length === 0 ? (
          <Empty description="暂无音色样本，请先上传一段音频文件" />
        ) : (
          <Table
            rowKey="id"
            dataSource={items}
            pagination={false}
            columns={[
              {
                title: "音色名称 / 试听",
                width: 280,
                render: (_, record) => (
                  <div>
                    <div style={{ fontWeight: 600 }}>{record.name}</div>
                    <div className="muted-tip">
                      {record.duration_sec}s · {record.sample_rate}Hz ·{" "}
                      {dayjs(record.created_at).format("MM-DD HH:mm")}
                    </div>
                    <audio
                      controls
                      src={record.sample_url}
                      style={{ width: "100%", height: 30, marginTop: 6 }}
                    />
                  </div>
                ),
              },
              {
                title: "音色特征摘要（注入 Seedance 提示词）",
                render: (_, record) => (
                  <Input.TextArea
                    rows={2}
                    defaultValue={record.tone_summary}
                    onBlur={(e) => {
                      if (e.target.value !== record.tone_summary) {
                        void handleSaveInline(record, { tone_summary: e.target.value });
                      }
                    }}
                  />
                ),
              },
              {
                title: "火山 Speaker ID / 复刻状态",
                width: 260,
                render: (_, record) => (
                  <Space direction="vertical" size={6} style={{ width: "100%" }}>
                    <Input
                      size="small"
                      placeholder="填入 S_xxxx 后提交复刻"
                      defaultValue={record.volc_speaker_id}
                      onBlur={(e) => {
                        if (e.target.value !== record.volc_speaker_id) {
                          void handleSaveInline(record, { volc_speaker_id: e.target.value });
                        }
                      }}
                    />
                    <Space size={6}>
                      <Tag
                        color={
                          record.clone_status === "ready"
                            ? "success"
                            : record.clone_status === "failed"
                              ? "error"
                              : "default"
                        }
                      >
                        {record.clone_status === "ready"
                          ? "已就绪"
                          : record.clone_status === "failed"
                            ? "复刻失败"
                            : "仅本地参考"}
                      </Tag>
                      <Button
                        size="small"
                        icon={<CloudUploadOutlined />}
                        loading={cloningId === record.id}
                        onClick={() => void handleClone(record)}
                      >
                        提交火山复刻
                      </Button>
                    </Space>
                    {record.clone_error && (
                      <div style={{ color: "#cf1322", fontSize: 12 }}>{record.clone_error}</div>
                    )}
                  </Space>
                ),
              },
              {
                title: "操作",
                width: 90,
                render: (_, record) => (
                  <Popconfirm
                    title="确认删除该音色？"
                    onConfirm={() => void handleDelete(record.id)}
                  >
                    <Button danger type="text" icon={<DeleteOutlined />}>
                      删除
                    </Button>
                  </Popconfirm>
                ),
              },
            ]}
          />
        )}
      </Card>
    </Space>
  );
}
