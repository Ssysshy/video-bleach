import { useCallback, useEffect, useMemo, useState, type ReactElement } from "react";
import {
  Alert,
  App as AntApp,
  Button,
  Card,
  Checkbox,
  Empty,
  Input,
  Modal,
  Popconfirm,
  QRCode,
  Select,
  Space,
  Switch,
  Tag,
  Tooltip,
  Typography,
  Upload,
} from "antd";
import {
  CheckCircleOutlined,
  CloseCircleOutlined,
  CloudSyncOutlined,
  CloudUploadOutlined,
  CopyOutlined,
  DeleteOutlined,
  EditOutlined,
  LinkOutlined,
  LoadingOutlined,
  PlusOutlined,
  ReloadOutlined,
  SafetyCertificateOutlined,
  SettingOutlined,
  UserAddOutlined,
  UserOutlined,
} from "@ant-design/icons";
import dayjs from "dayjs";
import { useNavigate } from "react-router-dom";
import { errorText, request, upload, write } from "../api/client";
import type {
  ArkAssetGroup,
  AvatarItem,
  Diagnostics,
  VisualValidateSession,
} from "../model/types";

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

function groupTypeLabel(groupType: string): { text: string; color: string } {
  if (groupType === "LivenessFace") {
    return { text: "真人活体", color: "green" };
  }
  if (groupType === "AIGC") {
    return { text: "虚拟人像", color: "purple" };
  }
  if (groupType === "Public") {
    return { text: "公共组", color: "blue" };
  }
  return { text: groupType || "人像组", color: "default" };
}

export function Avatars(): ReactElement {
  const { message } = AntApp.useApp();
  const navigate = useNavigate();

  const [items, setItems] = useState<AvatarItem[]>([]);
  const [diag, setDiag] = useState<Diagnostics | null>(null);
  const [groups, setGroups] = useState<ArkAssetGroup[]>([]);
  const [loadingGroups, setLoadingGroups] = useState<boolean>(false);
  const [groupLoadError, setGroupLoadError] = useState<string>("");

  // 上传表单状态
  const [selectedGroupId, setSelectedGroupId] = useState<string>("");
  const [autoSync, setAutoSync] = useState<boolean>(true);
  const [name, setName] = useState<string>("");
  const [description, setDescription] = useState<string>("");
  const [uploading, setUploading] = useState<boolean>(false);
  const [syncingAvatarId, setSyncingAvatarId] = useState<number | null>(null);
  const [refreshingAvatarId, setRefreshingAvatarId] = useState<number | null>(null);

  // 真人活体认证弹窗状态
  const [livenessOpen, setLivenessOpen] = useState<boolean>(false);
  const [livenessName, setLivenessName] = useState<string>("");
  const [livenessDesc, setLivenessDesc] = useState<string>("");
  const [creatingSession, setCreatingSession] = useState<boolean>(false);
  const [verifyingSession, setVerifyingSession] = useState<boolean>(false);
  const [session, setSession] = useState<VisualValidateSession | null>(null);
  const [countdown, setCountdown] = useState<number>(0);

  // 新建虚拟人像组弹窗
  const [virtualGroupOpen, setVirtualGroupOpen] = useState<boolean>(false);
  const [virtualGroupName, setVirtualGroupName] = useState<string>("");
  const [virtualGroupDesc, setVirtualGroupDesc] = useState<string>("");
  const [creatingVirtualGroup, setCreatingVirtualGroup] = useState<boolean>(false);

  // 编辑 / 手动绑定 asset:// 弹窗
  const [editingAvatar, setEditingAvatar] = useState<AvatarItem | null>(null);
  const [editName, setEditName] = useState<string>("");
  const [editDesc, setEditDesc] = useState<string>("");
  const [editGroupId, setEditGroupId] = useState<string>("");
  const [editAssetUri, setEditAssetUri] = useState<string>("");
  const [savingEdit, setSavingEdit] = useState<boolean>(false);

  // 删除选项
  const [deleteRemoteAsset, setDeleteRemoteAsset] = useState<boolean>(false);

  const selectedGroup = useMemo(
    () => groups.find((g) => g.Id === selectedGroupId) ?? null,
    [groups, selectedGroupId],
  );

  const loadAvatars = useCallback(async () => {
    try {
      setItems(await request<AvatarItem[]>("/avatars"));
    } catch (err) {
      void message.error(errorText(err));
    }
  }, [message]);

  const loadGroups = useCallback(
    async (silent = false) => {
      setLoadingGroups(true);
      setGroupLoadError("");
      try {
        const list = await request<ArkAssetGroup[]>("/ark-assets/groups");
        const arr = Array.isArray(list) ? list : [];
        setGroups(arr);
        setSelectedGroupId((prev) => {
          if (prev && arr.some((g) => g.Id === prev)) return prev;
          const realPerson = arr.find((g) => g.GroupType === "LivenessFace");
          return realPerson?.Id || arr[0]?.Id || "";
        });
        if (!silent) {
          void message.success(`已同步 ${arr.length} 个火山方舟人像资产组`);
        }
      } catch (err) {
        const msg = errorText(err);
        setGroupLoadError(msg);
        if (!silent) {
          void message.error(msg);
        }
      } finally {
        setLoadingGroups(false);
      }
    },
    [message],
  );

  useEffect(() => {
    void loadAvatars();
    void (async () => {
      try {
        const d = await request<Diagnostics>("/system/diagnostics");
        setDiag(d);
        if (d.has_volc_ak_sk) {
          void loadGroups(true);
        }
      } catch {
        // ignore
      }
    })();
  }, [loadAvatars, loadGroups]);

  // 有任何形象处于 uploading / processing 时，每 3 秒自动轮询刷新状态
  const hasPendingSync = useMemo(
    () => items.some((it) => it.asset_status === "uploading" || it.asset_status === "processing"),
    [items],
  );

  useEffect(() => {
    if (!hasPendingSync) return;
    const timer = window.setInterval(() => {
      void loadAvatars();
    }, 3000);
    return () => window.clearInterval(timer);
  }, [hasPendingSync, loadAvatars]);

  // 真人活体认证二维码 180 秒倒计时
  useEffect(() => {
    if (!livenessOpen || !session || countdown <= 0) return;
    const timer = window.setInterval(() => {
      setCountdown((prev) => (prev > 0 ? prev - 1 : 0));
    }, 1000);
    return () => window.clearInterval(timer);
  }, [livenessOpen, session, countdown]);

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

      const shouldAutoSync = autoSync && Boolean(selectedGroup);
      if (selectedGroup) {
        fd.append("volc_group_id", selectedGroup.Id);
        fd.append("volc_group_name", selectedGroup.Name || selectedGroup.Id);
        fd.append("volc_group_type", selectedGroup.GroupType || "");
      }
      if (shouldAutoSync) {
        fd.append("auto_sync", "true");
      }

      const created = await upload<AvatarItem>("/avatars", fd);
      setName("");
      setDescription("");
      if (created.asset_status === "uploading" || created.asset_status === "processing") {
        void message.success(
          `图片已上传（${width}×${height}），正在经 TOS 自动入库火山方舟人像库，请稍候...`,
        );
      } else if (created.asset_status === "failed") {
        void message.warning(`图片已保存到本地，但同步方舟失败：${created.asset_error}`);
      } else {
        void message.success(`形象参考图上传成功（${width}×${height}）`);
      }
      await loadAvatars();
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setUploading(false);
    }
    return false;
  };

  const handleSyncAvatar = async (item: AvatarItem, overrideGroup?: ArkAssetGroup | null) => {
    const targetGroup =
      overrideGroup ||
      groups.find((g) => g.Id === item.volc_group_id) ||
      selectedGroup;
    if (!targetGroup) {
      void message.warning("请先在上方选择（或新建/认证）一个火山方舟人像资产组");
      return;
    }
    setSyncingAvatarId(item.id);
    try {
      await write<AvatarItem>(`/avatars/${item.id}/sync-ark`, {
        volc_group_id: targetGroup.Id,
        volc_group_name: targetGroup.Name || targetGroup.Id,
        volc_group_type: targetGroup.GroupType || "",
      });
      void message.success("已发起 TOS 中转上传与火山方舟入库，正在等待审核/人脸比对...");
      await loadAvatars();
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setSyncingAvatarId(null);
    }
  };

  const handleRefreshAvatar = async (item: AvatarItem) => {
    setRefreshingAvatarId(item.id);
    try {
      const updated = await write<AvatarItem>(`/avatars/${item.id}/refresh-ark`, {});
      if (updated.asset_status === "active") {
        void message.success(`已入库就绪：${updated.volc_asset_uri}`);
      } else if (updated.asset_status === "failed") {
        void message.error(`入库失败：${updated.asset_error}`);
      } else {
        void message.info("火山方舟仍在处理中，请稍后再试");
      }
      await loadAvatars();
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setRefreshingAvatarId(null);
    }
  };

  const handleDelete = async (item: AvatarItem) => {
    try {
      const qs = deleteRemoteAsset && item.volc_asset_id ? "?delete_remote=true" : "";
      await write(`/avatars/${item.id}${qs}`, undefined, "DELETE");
      setDeleteRemoteAsset(false);
      void message.success(
        deleteRemoteAsset && item.volc_asset_id ? "已同步删除本地形象与火山方舟资产" : "已删除本地形象",
      );
      await loadAvatars();
    } catch (err) {
      void message.error(errorText(err));
    }
  };

  const handleCopyURI = async (uri: string) => {
    try {
      await navigator.clipboard.writeText(uri);
      void message.success(`已复制 ${uri}`);
    } catch {
      void message.info(uri);
    }
  };

  // --- 真人活体认证全闭环 ---
  const openLivenessModal = () => {
    setLivenessName("");
    setLivenessDesc("");
    setSession(null);
    setCountdown(0);
    setLivenessOpen(true);
  };

  const handleCreateValidateSession = async () => {
    setCreatingSession(true);
    try {
      const res = await write<VisualValidateSession>("/ark-assets/validate-session", {});
      setSession(res);
      setCountdown(res.expires_in || 180);
      void message.success("已生成真人活体认证二维码，请使用手机扫码完成刷脸");
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setCreatingSession(false);
    }
  };

  const handleConfirmValidateResult = async () => {
    if (!session?.byted_token) return;
    setVerifyingSession(true);
    try {
      const created = await write<ArkAssetGroup>("/ark-assets/validate-result", {
        byted_token: session.byted_token,
        name: livenessName.trim(),
        description: livenessDesc.trim(),
      });
      void message.success(
        `真人活体认证成功！已创建并选中真人资产组：${created.Name || created.Id}`,
      );
      setLivenessOpen(false);
      setSession(null);
      await loadGroups(true);
      setSelectedGroupId(created.Id);
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setVerifyingSession(false);
    }
  };

  // --- 新建虚拟人像组 (AIGC) ---
  const handleCreateVirtualGroup = async () => {
    if (!virtualGroupName.trim()) {
      void message.warning("请填写虚拟人像组名称");
      return;
    }
    setCreatingVirtualGroup(true);
    try {
      const created = await write<ArkAssetGroup>("/ark-assets/groups", {
        name: virtualGroupName.trim(),
        description: virtualGroupDesc.trim(),
        group_type: "AIGC",
      });
      void message.success(`已创建虚拟人像组：${created.Name || created.Id}`);
      setVirtualGroupOpen(false);
      setVirtualGroupName("");
      setVirtualGroupDesc("");
      await loadGroups(true);
      setSelectedGroupId(created.Id);
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setCreatingVirtualGroup(false);
    }
  };

  // --- 编辑 / 手动绑定弹窗 ---
  const openEditModal = (item: AvatarItem) => {
    setEditingAvatar(item);
    setEditName(item.name);
    setEditDesc(item.description);
    setEditGroupId(item.volc_group_id || selectedGroupId || "");
    setEditAssetUri(item.volc_asset_uri || "");
  };

  const handleSaveEdit = async () => {
    if (!editingAvatar) return;
    setSavingEdit(true);
    try {
      const grp = groups.find((g) => g.Id === editGroupId);
      await write<AvatarItem>(`/avatars/${editingAvatar.id}`, {
        name: editName.trim() || editingAvatar.name,
        description: editDesc.trim(),
        volc_group_id: editGroupId.trim(),
        volc_group_name: grp ? grp.Name || grp.Id : editingAvatar.volc_group_name,
        volc_group_type: grp ? grp.GroupType : editingAvatar.volc_group_type,
        volc_asset_uri: editAssetUri.trim(),
      }, "PUT");
      void message.success("形象信息与方舟绑定已保存");
      setEditingAvatar(null);
      await loadAvatars();
    } catch (err) {
      void message.error(errorText(err));
    } finally {
      setSavingEdit(false);
    }
  };

  const renderStatusBadge = (item: AvatarItem) => {
    switch (item.asset_status) {
      case "active":
        return (
          <Tag icon={<CheckCircleOutlined />} color="success">
            已入库方舟
          </Tag>
        );
      case "uploading":
        return (
          <Tag icon={<LoadingOutlined />} color="processing">
            正在上传 TOS...
          </Tag>
        );
      case "processing":
        return (
          <Tag icon={<LoadingOutlined />} color="processing">
            方舟审核/比对中...
          </Tag>
        );
      case "failed":
        return (
          <Tag icon={<CloseCircleOutlined />} color="error">
            入库失败
          </Tag>
        );
      default:
        return <Tag>仅本地（未入库）</Tag>;
    }
  };

  const canAutoSync = Boolean(diag?.has_volc_ak_sk && (diag?.tos_ready || diag?.public_media_ready));

  return (
    <Space direction="vertical" size={16} style={{ width: "100%" }}>
      {/* 配置引导提醒 */}
      {diag && !canAutoSync && (
        <Alert
          type="warning"
          showIcon
          message="尚未完成「火山 IAM AK/SK + TOS 私有桶」配置，当前仅支持本地上传或手动绑定 asset:// ID"
          description="前往「系统配置」填好火山引擎 AK/SK 和北京区 TOS 私有桶名称（无需域名），即可在本页直接扫码完成真人活体认证，并在上传照片时自动入库拿回 asset://asset-xxxxxx。"
          action={
            <Button
              size="small"
              type="primary"
              icon={<SettingOutlined />}
              onClick={() => navigate("/settings")}
            >
              前往系统配置
            </Button>
          }
        />
      )}

      {/* 火山方舟人像资产组管理（全闭环入口） */}
      <Card
        size="small"
        title={
          <Space>
            <SafetyCertificateOutlined /> 火山方舟人像资产组（真人活体一次认证，同人换照永久自动入库）
          </Space>
        }
        extra={
          <Space wrap size={8}>
            <Button
              size="small"
              icon={<ReloadOutlined />}
              loading={loadingGroups}
              onClick={() => void loadGroups(false)}
            >
              刷新人像组
            </Button>
            <Button
              size="small"
              type="primary"
              icon={<SafetyCertificateOutlined />}
              onClick={openLivenessModal}
            >
              新增真人活体认证
            </Button>
            <Button
              size="small"
              icon={<UserAddOutlined />}
              onClick={() => setVirtualGroupOpen(true)}
            >
              新建虚拟人像组
            </Button>
          </Space>
        }
      >
        <Space wrap size={12} style={{ width: "100%", alignItems: "center" }}>
          <span style={{ fontWeight: 500 }}>默认入库人像组：</span>
          <Select
            style={{ minWidth: 340, maxWidth: 480 }}
            allowClear
            loading={loadingGroups}
            placeholder={
              groups.length === 0
                ? "暂无人像组（可点右侧「新增真人活体认证」或「刷新人像组」）"
                : "选择上传照片要归属的真人/虚拟人像组"
            }
            value={selectedGroupId || undefined}
            onChange={(val) => setSelectedGroupId(val || "")}
            options={groups.map((g) => {
              const meta = groupTypeLabel(g.GroupType);
              return {
                value: g.Id,
                label: `[${meta.text}] ${g.Name || g.Id}（${g.Id}）`,
              };
            })}
          />
          {selectedGroup && (
            <Tag color={groupTypeLabel(selectedGroup.GroupType).color}>
              {groupTypeLabel(selectedGroup.GroupType).text} · {selectedGroup.Id}
            </Tag>
          )}
          <Space size={6}>
            <Switch
              checked={autoSync}
              onChange={setAutoSync}
              disabled={!selectedGroup}
            />
            <span className="muted-tip">
              上传图片时自动经 TOS 入库火山方舟并获取 <code>asset://</code>
            </span>
          </Space>
        </Space>
        {groupLoadError && (
          <div style={{ color: "#cf1322", fontSize: 12, marginTop: 8 }}>
            拉取人像组失败：{groupLoadError}
          </div>
        )}
      </Card>

      {/* 上传形象图片 */}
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
              {autoSync && selectedGroup
                ? "选择图片并自动入库火山方舟"
                : "选择图片并上传本地（JPG/PNG/WEBP）"}
            </Button>
          </Upload>
        </Space>
        <div className="muted-tip" style={{ marginTop: 10 }}>
          上传限制：<strong>宽和高均须 ≥ 300px</strong>，且<strong>宽高比须在 0.4 ～ 2.5 之间</strong>（推荐 9:16、3:4、1:1 或 16:9 的清晰半身/中景人物照）。
          {autoSync && selectedGroup && (
            <span>
              {" "}
              当前已选中<strong>「{selectedGroup.Name || selectedGroup.Id}」</strong>，上传后将自动上传至 TOS 私有桶 → 调方舟 <code>CreateAsset</code> 做同人比对 → 入库成功自动清理 TOS 临时文件。
            </span>
          )}
        </div>
      </Card>

      {/* 形象列表 */}
      {items.length === 0 ? (
        <Card>
          <Empty description="暂无形象参考图，请先上传一张人物照片" />
        </Card>
      ) : (
        <div className="asset-grid">
          {items.map((item) => {
            const isSyncing =
              item.asset_status === "uploading" || item.asset_status === "processing";
            const grpMeta = item.volc_group_type ? groupTypeLabel(item.volc_group_type) : null;

            return (
              <Card
                key={item.id}
                size="small"
                cover={<img src={item.file_url} alt={item.name} className="avatar-thumb" />}
                actions={[
                  isSyncing ? (
                    <Tooltip key="refresh" title="立即向火山方舟查询审核状态">
                      <Button
                        type="text"
                        size="small"
                        icon={<CloudSyncOutlined />}
                        loading={refreshingAvatarId === item.id}
                        onClick={() => void handleRefreshAvatar(item)}
                      >
                        查状态
                      </Button>
                    </Tooltip>
                  ) : (
                    <Tooltip
                      key="sync"
                      title={
                        selectedGroup
                          ? `上传到「${selectedGroup.Name || selectedGroup.Id}」入库`
                          : "请先在上方选择人像组"
                      }
                    >
                      <Button
                        type="text"
                        size="small"
                        icon={<CloudUploadOutlined />}
                        loading={syncingAvatarId === item.id}
                        onClick={() => void handleSyncAvatar(item)}
                      >
                        {item.asset_status === "failed"
                          ? "重试入库"
                          : item.asset_status === "active"
                            ? "重新入库"
                            : "入库方舟"}
                      </Button>
                    </Tooltip>
                  ),
                  <Button
                    key="edit"
                    type="text"
                    size="small"
                    icon={<EditOutlined />}
                    onClick={() => openEditModal(item)}
                  >
                    绑定
                  </Button>,
                  <Popconfirm
                    key="del"
                    title="确认删除该形象图片？"
                    description={
                      item.volc_asset_id ? (
                        <Checkbox
                          checked={deleteRemoteAsset}
                          onChange={(e) => setDeleteRemoteAsset(e.target.checked)}
                        >
                          同时删除火山方舟资产库中的对应资产
                        </Checkbox>
                      ) : undefined
                    }
                    onCancel={() => setDeleteRemoteAsset(false)}
                    onConfirm={() => void handleDelete(item)}
                  >
                    <Button type="text" size="small" danger icon={<DeleteOutlined />}>
                      删除
                    </Button>
                  </Popconfirm>,
                ]}
              >
                <Card.Meta
                  title={
                    <Space size={6} wrap>
                      <span>{item.name}</span>
                    </Space>
                  }
                  description={
                    <Space direction="vertical" size={6} style={{ width: "100%" }}>
                      <div>{item.description || "无备注"}</div>
                      <div className="muted-tip">
                        {item.width}×{item.height} · {dayjs(item.created_at).format("MM-DD HH:mm")}
                      </div>

                      {/* 火山方舟资产状态与 asset:// 标识 */}
                      <Space size={4} wrap>
                        {renderStatusBadge(item)}
                        {grpMeta && (
                          <Tag color={grpMeta.color}>
                            {item.volc_group_name || grpMeta.text}
                          </Tag>
                        )}
                      </Space>

                      {item.volc_asset_uri && (
                        <Tooltip title="点击复制 asset:// 协议地址（生成视频时将自动优先使用）">
                          <Tag
                            color="cyan"
                            icon={<CopyOutlined />}
                            style={{
                              cursor: "pointer",
                              maxWidth: "100%",
                              overflow: "hidden",
                              textOverflow: "ellipsis",
                              marginRight: 0,
                            }}
                            onClick={() => void handleCopyURI(item.volc_asset_uri)}
                          >
                            {item.volc_asset_uri}
                          </Tag>
                        </Tooltip>
                      )}

                      {item.asset_error && (
                        <div style={{ color: "#cf1322", fontSize: 12, lineHeight: 1.45 }}>
                          {item.asset_error}
                        </div>
                      )}

                      {getAvatarValidationError(item.width, item.height) && (
                        <Tag color="warning">尺寸/比例不符 Seedance 要求，建议替换</Tag>
                      )}
                    </Space>
                  }
                />
              </Card>
            );
          })}
        </div>
      )}

      {/* 弹窗 1：新增真人活体认证（全闭环二维码） */}
      <Modal
        title={
          <Space>
            <SafetyCertificateOutlined /> 新增真人活体认证（应用内直连火山方舟）
          </Space>
        }
        open={livenessOpen}
        onCancel={() => {
          setLivenessOpen(false);
          setSession(null);
        }}
        footer={null}
        width={520}
        destroyOnClose
      >
        <Space direction="vertical" size={14} style={{ width: "100%" }}>
          <Alert
            type="info"
            showIcon
            message="每个真人仅需扫码刷脸认证一次"
            description="认证通过后会生成一个专属真人资产组（LivenessFace）。以后上传该真人的任意新妆造/新场景照片，只要选中这个组即可直接自动入库，无需再次刷脸。"
          />

          <div>
            <div style={{ marginBottom: 6, fontWeight: 500 }}>给这位真人起个名字（便于选择）</div>
            <Input
              placeholder="例如：本人-张三 / 达人小美"
              value={livenessName}
              onChange={(e) => setLivenessName(e.target.value)}
            />
          </div>
          <div>
            <div style={{ marginBottom: 6, fontWeight: 500 }}>备注（可选）</div>
            <Input
              placeholder="例如：主账号口播真人出镜形象"
              value={livenessDesc}
              onChange={(e) => setLivenessDesc(e.target.value)}
            />
          </div>

          {!session ? (
            <Button
              type="primary"
              block
              size="large"
              icon={<SafetyCertificateOutlined />}
              loading={creatingSession}
              onClick={() => void handleCreateValidateSession()}
            >
              生成手机活体认证二维码
            </Button>
          ) : (
            <Card size="small" style={{ textAlign: "center", background: "#f7fbfa" }}>
              <Space direction="vertical" size={10} align="center" style={{ width: "100%" }}>
                <QRCode
                  value={session.h5_link}
                  size={216}
                  status={countdown <= 0 ? "expired" : "active"}
                  onRefresh={() => void handleCreateValidateSession()}
                />
                <div style={{ fontSize: 13 }}>
                  {countdown > 0 ? (
                    <span>
                      请用手机浏览器或微信扫码完成活体刷脸（剩余有效时间：
                      <strong style={{ color: countdown <= 30 ? "#cf1322" : "#1b8a7d" }}>
                        {countdown} 秒
                      </strong>
                      ）
                    </span>
                  ) : (
                    <span style={{ color: "#cf1322" }}>
                      当前认证凭证已过期（180 秒限制），请重新生成二维码
                    </span>
                  )}
                </div>
                <Space wrap>
                  <Button
                    size="small"
                    icon={<LinkOutlined />}
                    onClick={() => void handleCopyURI(session.h5_link)}
                  >
                    复制 H5 认证链接
                  </Button>
                  <Button
                    size="small"
                    icon={<ReloadOutlined />}
                    loading={creatingSession}
                    onClick={() => void handleCreateValidateSession()}
                  >
                    重新生成二维码
                  </Button>
                </Space>
                <div className="muted-tip">
                  手机端提示认证完成并跳转页面后，请点击下方按钮从火山方舟换取专属真人资产组 ID：
                </div>
                <Button
                  type="primary"
                  size="large"
                  block
                  disabled={countdown <= 0}
                  loading={verifyingSession}
                  onClick={() => void handleConfirmValidateResult()}
                >
                  我已完成刷脸认证，获取真人资产组
                </Button>
              </Space>
            </Card>
          )}
        </Space>
      </Modal>

      {/* 弹窗 2：新建虚拟人像组（AIGC） */}
      <Modal
        title="新建虚拟人像资产组（AIGC，无需真人刷脸）"
        open={virtualGroupOpen}
        onCancel={() => setVirtualGroupOpen(false)}
        onOk={() => void handleCreateVirtualGroup()}
        okText="创建资产组"
        confirmLoading={creatingVirtualGroup}
      >
        <Space direction="vertical" size={12} style={{ width: "100%", marginTop: 8 }}>
          <div>
            <div style={{ marginBottom: 6, fontWeight: 500 }}>资产组名称</div>
            <Input
              placeholder="例如：虚拟数字人-阿星"
              value={virtualGroupName}
              onChange={(e) => setVirtualGroupName(e.target.value)}
            />
          </div>
          <div>
            <div style={{ marginBottom: 6, fontWeight: 500 }}>描述（可选）</div>
            <Input.TextArea
              rows={2}
              placeholder="例如：AI 生成的虚拟主播参考形象"
              value={virtualGroupDesc}
              onChange={(e) => setVirtualGroupDesc(e.target.value)}
            />
          </div>
        </Space>
      </Modal>

      {/* 弹窗 3：编辑形象信息 / 手动绑定 asset:// */}
      <Modal
        title="编辑形象与火山方舟资产绑定"
        open={Boolean(editingAvatar)}
        onCancel={() => setEditingAvatar(null)}
        onOk={() => void handleSaveEdit()}
        okText="保存"
        confirmLoading={savingEdit}
      >
        <Space direction="vertical" size={12} style={{ width: "100%", marginTop: 8 }}>
          <div>
            <div style={{ marginBottom: 6, fontWeight: 500 }}>形象名称</div>
            <Input value={editName} onChange={(e) => setEditName(e.target.value)} />
          </div>
          <div>
            <div style={{ marginBottom: 6, fontWeight: 500 }}>特征备注</div>
            <Input value={editDesc} onChange={(e) => setEditDesc(e.target.value)} />
          </div>
          <div>
            <div style={{ marginBottom: 6, fontWeight: 500 }}>归属人像资产组（GroupId）</div>
            <Select
              style={{ width: "100%" }}
              allowClear
              placeholder="选择要同步到的火山方舟人像组"
              value={editGroupId || undefined}
              onChange={(val) => setEditGroupId(val || "")}
              options={groups.map((g) => ({
                value: g.Id,
                label: `[${groupTypeLabel(g.GroupType).text}] ${g.Name || g.Id}（${g.Id}）`,
              }))}
            />
          </div>
          <div>
            <div style={{ marginBottom: 6, fontWeight: 500 }}>
              火山方舟资产协议地址（支持自动同步，也可手动粘贴）
            </div>
            <Input
              placeholder="例如：asset://asset-2026xxxx-xxxxx（留空表示解绑）"
              value={editAssetUri}
              onChange={(e) => setEditAssetUri(e.target.value)}
            />
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              直接粘贴 <code>asset-xxxxxx</code> 或 <code>asset://asset-xxxxxx</code> 均可自动规范化；绑定后 Seedance 生成视频将自动使用该资产协议。
            </Typography.Text>
          </div>
        </Space>
      </Modal>
    </Space>
  );
}
