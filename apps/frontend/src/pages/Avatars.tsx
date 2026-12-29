import { useCallback, useEffect, useState, type ReactElement } from "react";
import {
  App as AntApp,
  Button,
  Card,
  Empty,
  Input,
  Popconfirm,
  Space,
  Tag,
  Upload,
} from "antd";
import { DeleteOutlined, PlusOutlined, UserOutlined } from "@ant-design/icons";
import dayjs from "dayjs";
import { errorText, request, upload, write } from "../api/client";
import type { AvatarItem } from "../model/types";

const MIN_IMAGE_EDGE = 300;
const MIN_ASPECT_RATIO = 0.4;
const MAX_ASPECT_RATIO = 2.5;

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
      reject(new Error("无法读取图片尺寸，请检查图片文件是否有效"));
    };
    img.src = objectUrl;
  });
}

function getAvatarValidationError(width: number, height: number): string | null {
  if (width < MIN_IMAGE_EDGE || height < MIN_IMAGE_EDGE) {
    return `图片尺寸过小（${width}×${height}），要求宽和高都必须 ≥ ${MIN_IMAGE_EDGE}px`;
  }
  const ratio = width / height;
  if (ratio < MIN_ASPECT_RATIO || ratio > MAX_ASPECT_RATIO) {
    return `图片宽高比不合规（${width}×${height}，比例 ${ratio.toFixed(2)}），要求宽高比在 ${MIN_ASPECT_RATIO} ～ ${MAX_ASPECT_RATIO} 之间（推荐 9:16、3:4、1:1 或 16:9）`;
  }
  return null;
}

export function Avatars(): ReactElement {
  const { message } = AntApp.useApp();
  const [items, setItems] = useState<AvatarItem[]>([]);
  const [name, setName] = useState<string>("");
  const [description, setDescription] = useState<string>("");
  const [uploading, setUploading] = useState<boolean>(false);

  const load = useCallback(async () => {
    try {
      setItems(await request<AvatarItem[]>("/avatars"));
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
      const { width, height } = await readImageDimensions(file);
      const validationErr = getAvatarValidationError(width, height);
      if (validationErr) {
        void message.error(validationErr);
        return false;
      }

      const fd = new FormData();
      fd.append("file", file);
      if (name.trim()) fd.append("name", name.trim());
      if (description.trim()) fd.append("description", description.trim());
      await upload<AvatarItem>("/avatars", fd);
      setName("");
      setDescription("");
      void message.success(`形象参考图上传成功（${width}×${height}）`);
      await load();
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setUploading(false);
    }
    return false;
  };

  const handleDelete = async (id: number) => {
    try {
      await write(`/avatars/${id}`, undefined, "DELETE");
      void message.success("已删除形象");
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
            <UserOutlined /> 上传数字人 / 口播形象图片
          </Space>
        }
      >
        <Space wrap size={12} style={{ width: "100%" }}>
          <Input
            style={{ width: 220 }}
            placeholder="形象名称（如：客厅坐姿正面）"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <Input
            style={{ width: 320 }}
            placeholder="特征备注（如：室内自然光、穿灰衬衫、半身构图）"
            value={description}
            onChange={(e) => setDescription(e.target.value)}
          />
          <Upload
            accept=".jpg,.jpeg,.png,.webp"
            showUploadList={false}
            beforeUpload={(f) => handleUpload(f)}
          >
            <Button type="primary" icon={<PlusOutlined />} loading={uploading}>
              选择图片并上传（JPG/PNG/WEBP）
            </Button>
          </Upload>
        </Space>
        <div className="muted-tip" style={{ marginTop: 10 }}>
          上传限制：<strong>宽和高均须 ≥ 300px</strong>，且<strong>宽高比须在 0.4 ～ 2.5 之间</strong>（推荐 9:16、3:4、1:1 或 16:9 的清晰半身/中景人物照），以符合 Seedance 参考图校验规范。
        </div>
      </Card>

      {items.length === 0 ? (
        <Card>
          <Empty description="暂无形象参考图，请先上传一张人物照片" />
        </Card>
      ) : (
        <div className="asset-grid">
          {items.map((item) => (
            <Card
              key={item.id}
              size="small"
              cover={<img src={item.file_url} alt={item.name} className="avatar-thumb" />}
              actions={[
                <Popconfirm
                  key="del"
                  title="确认删除该形象图片？"
                  onConfirm={() => void handleDelete(item.id)}
                >
                  <Button type="text" danger icon={<DeleteOutlined />}>
                    删除
                  </Button>
                </Popconfirm>,
              ]}
            >
              <Card.Meta
                title={item.name}
                description={
                  <div>
                    <div>{item.description || "无备注"}</div>
                    <div className="muted-tip" style={{ marginTop: 4 }}>
                      {item.width}×{item.height} · {dayjs(item.created_at).format("MM-DD HH:mm")}
                    </div>
                    {getAvatarValidationError(item.width, item.height) && (
                      <Tag color="warning" style={{ marginTop: 6 }}>
                        尺寸/比例不符 Seedance 要求，建议替换
                      </Tag>
                    )}
                  </div>
                }
              />
            </Card>
          ))}
        </div>
      )}
    </Space>
  );
}
