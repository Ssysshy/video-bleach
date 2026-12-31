package service

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"video-bleach/apps/backend/internal/model"
	"video-bleach/apps/backend/internal/volcengine"
)

type validateCallbackState struct {
	ResultCode string
	ReceivedAt time.Time
}

var (
	validateCallbackMu    sync.RWMutex
	validateCallbackStore = map[string]validateCallbackState{}
)

// RecordValidateCallback 记录手机端活体认证 H5 跳转回调结果（可选加速电脑端感知）。
func RecordValidateCallback(bytedToken, resultCode string) {
	bytedToken = strings.TrimSpace(bytedToken)
	if bytedToken == "" {
		return
	}
	validateCallbackMu.Lock()
	defer validateCallbackMu.Unlock()
	// 清理超过 15 分钟的旧记录
	cutoff := time.Now().Add(-15 * time.Minute)
	for k, v := range validateCallbackStore {
		if v.ReceivedAt.Before(cutoff) {
			delete(validateCallbackStore, k)
		}
	}
	validateCallbackStore[bytedToken] = validateCallbackState{
		ResultCode: strings.TrimSpace(resultCode),
		ReceivedAt: time.Now(),
	}
}

// GetValidateCallback 查询某次活体认证是否已收到回调结果。
func GetValidateCallback(bytedToken string) (string, bool) {
	validateCallbackMu.RLock()
	defer validateCallbackMu.RUnlock()
	st, ok := validateCallbackStore[strings.TrimSpace(bytedToken)]
	if !ok {
		return "", false
	}
	return st.ResultCode, true
}

// NormalizeAssetURI 统一规范 asset://asset-xxxxxx 格式。
func NormalizeAssetURI(raw string) (assetID, assetURI string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", ""
	}
	if strings.HasPrefix(strings.ToLower(s), "asset://") {
		id := strings.TrimSpace(s[len("asset://"):])
		if id == "" {
			return "", ""
		}
		return id, "asset://" + id
	}
	return s, "asset://" + s
}

func (p *Pipeline) ArkAssetClient(s model.AppSetting) (*volcengine.ArkAssetClient, error) {
	ak, err := p.Secrets.Decrypt(s.VolcAccessKeyEnc)
	if err != nil {
		return nil, fmt.Errorf("解密火山引擎 Access Key 失败: %w", err)
	}
	sk, err := p.Secrets.Decrypt(s.VolcSecretKeyEnc)
	if err != nil {
		return nil, fmt.Errorf("解密火山引擎 Secret Key 失败: %w", err)
	}
	if strings.TrimSpace(ak) == "" || strings.TrimSpace(sk) == "" {
		return nil, fmt.Errorf("请先在「系统配置」中填写火山引擎 IAM Access Key (AK) 和 Secret Key (SK)")
	}
	return volcengine.NewArkAssetClient(ak, sk, s.ArkProjectName), nil
}

func (p *Pipeline) TOSClient(s model.AppSetting) (*volcengine.TOSClient, error) {
	ak, err := p.Secrets.Decrypt(s.VolcAccessKeyEnc)
	if err != nil {
		return nil, fmt.Errorf("解密火山引擎 Access Key 失败: %w", err)
	}
	sk, err := p.Secrets.Decrypt(s.VolcSecretKeyEnc)
	if err != nil {
		return nil, fmt.Errorf("解密火山引擎 Secret Key 失败: %w", err)
	}
	if strings.TrimSpace(ak) == "" || strings.TrimSpace(sk) == "" {
		return nil, fmt.Errorf("请先在「系统配置」中填写火山引擎 IAM Access Key (AK) 和 Secret Key (SK)")
	}
	if strings.TrimSpace(s.TOSBucket) == "" {
		return nil, fmt.Errorf("请先在「系统配置」中填写火山引擎 TOS 存储桶名称（Bucket）")
	}
	return volcengine.NewTOSClient(ak, sk, s.TOSBucket, s.TOSRegion, s.TOSEndpoint), nil
}

// StartAvatarArkSync 异步将本地形象图片经 TOS 私有桶中转上传至火山方舟资产库，并轮询至 Active 状态。
func (p *Pipeline) StartAvatarArkSync(avatarID uint64, groupID, groupName, groupType string) (*model.Avatar, error) {
	var avatar model.Avatar
	if err := p.DB.First(&avatar, avatarID).Error; err != nil {
		return nil, fmt.Errorf("形象不存在")
	}
	groupID = strings.TrimSpace(groupID)
	if groupID == "" {
		groupID = strings.TrimSpace(avatar.VolcGroupID)
	}
	if groupID == "" {
		return nil, fmt.Errorf("请先选择所属的火山方舟人像资产组（真人活体组或虚拟人像组）")
	}

	setting, err := p.GetSetting()
	if err != nil {
		return nil, err
	}
	arkAsset, err := p.ArkAssetClient(setting)
	if err != nil {
		return nil, err
	}

	var tosClient *volcengine.TOSClient
	if strings.TrimSpace(setting.TOSBucket) != "" {
		tosClient, err = p.TOSClient(setting)
		if err != nil {
			return nil, err
		}
	} else if strings.TrimSpace(setting.PublicMediaBaseURL) == "" {
		return nil, fmt.Errorf("请先在「系统配置」中填写火山引擎 TOS 存储桶（推荐）或公网媒体基址，以便火山方舟拉取图片入库")
	}

	avatar.VolcGroupID = groupID
	if strings.TrimSpace(groupName) != "" {
		avatar.VolcGroupName = strings.TrimSpace(groupName)
	}
	if strings.TrimSpace(groupType) != "" {
		avatar.VolcGroupType = strings.TrimSpace(groupType)
	}
	avatar.AssetStatus = "uploading"
	avatar.AssetError = ""
	if err := p.DB.Save(&avatar).Error; err != nil {
		return nil, err
	}

	go p.executeAvatarArkSync(avatar.ID, setting, arkAsset, tosClient)
	p.DecorateAvatar(&avatar)
	return &avatar, nil
}

func (p *Pipeline) executeAvatarArkSync(avatarID uint64, setting model.AppSetting, arkAsset *volcengine.ArkAssetClient, tosClient *volcengine.TOSClient) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	var avatar model.Avatar
	if err := p.DB.First(&avatar, avatarID).Error; err != nil {
		return
	}

	var tempTOSKey string
	cleanupTempTOS := func() {
		if tosClient != nil && tempTOSKey != "" {
			cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cleanCancel()
			if err := tosClient.DeleteObject(cleanCtx, tempTOSKey); err != nil {
				slog.Warn("清理 TOS 临时中转图片失败", "avatar_id", avatarID, "key", tempTOSKey, "error", err)
			} else {
				_ = p.DB.Model(&model.Avatar{}).Where("id = ?", avatarID).Update("tos_object_key", "").Error
			}
			tempTOSKey = ""
		}
	}

	failSync := func(err error) {
		slog.Error("形象同步火山方舟资产库失败", "avatar_id", avatarID, "error", err)
		_ = p.DB.Model(&model.Avatar{}).Where("id = ?", avatarID).Updates(map[string]any{
			"asset_status": "failed",
			"asset_error":  err.Error(),
		}).Error
		cleanupTempTOS()
	}

	// 1. 准备可供火山方舟服务端拉取的图片 URL（优先走火山 TOS 私有桶内网预签名 URL）
	var mediaURL string
	if tosClient != nil {
		ext := strings.ToLower(filepath.Ext(avatar.FilePath))
		if ext == "" {
			ext = ".jpg"
		}
		tempTOSKey = fmt.Sprintf("video-bleach/avatars/%d_%s%s", avatar.ID, uuid.NewString()[:8], ext)
		if err := tosClient.PutFile(ctx, tempTOSKey, p.AbsPath(avatar.FilePath)); err != nil {
			failSync(fmt.Errorf("上传形象图到 TOS 失败: %w", err))
			return
		}
		_ = p.DB.Model(&model.Avatar{}).Where("id = ?", avatarID).Update("tos_object_key", tempTOSKey).Error

		presigned, err := tosClient.PresignGetURL(tempTOSKey, 30*time.Minute, true)
		if err != nil {
			failSync(fmt.Errorf("生成 TOS 预签名链接失败: %w", err))
			return
		}
		mediaURL = presigned
	} else {
		mediaURL = p.PublicFileURL(setting, avatar.FilePath)
		if mediaURL == "" {
			failSync(fmt.Errorf("未配置 TOS 存储桶或公网媒体基址"))
			return
		}
	}

	// 2. 调用火山方舟 CreateAsset 发起异步入库
	assetID, err := arkAsset.CreateAsset(ctx, avatar.VolcGroupID, mediaURL, "Image", avatar.Name)
	if err != nil {
		failSync(err)
		return
	}
	assetURI := "asset://" + assetID
	_ = p.DB.Model(&model.Avatar{}).Where("id = ?", avatarID).Updates(map[string]any{
		"volc_asset_id":  assetID,
		"volc_asset_uri": assetURI,
		"asset_status":   "processing",
		"asset_error":    "",
	}).Error

	// 3. 异步轮询 GetAsset 直到 Active 或 Failed
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		info, err := arkAsset.GetAsset(ctx, assetID)
		if err != nil {
			slog.Warn("轮询 GetAsset 出错，稍后重试", "avatar_id", avatarID, "asset_id", assetID, "error", err)
		} else {
			st := strings.ToLower(strings.TrimSpace(info.Status))
			switch st {
			case "active":
				_ = p.DB.Model(&model.Avatar{}).Where("id = ?", avatarID).Updates(map[string]any{
					"volc_asset_id":  assetID,
					"volc_asset_uri": assetURI,
					"asset_status":   "active",
					"asset_error":    "",
				}).Error
				cleanupTempTOS()
				return
			case "failed":
				failSync(fmt.Errorf("%s", volcengine.HumanizeAssetError(info.Error)))
				return
			}
		}

		select {
		case <-ctx.Done():
			_ = p.DB.Model(&model.Avatar{}).Where("id = ?", avatarID).Updates(map[string]any{
				"asset_status": "processing",
				"asset_error":  "火山方舟仍在处理中，可稍后点击卡片上的「刷新状态」继续查询",
			}).Error
			return
		case <-ticker.C:
		}
	}
}

// RefreshAvatarAssetStatus 主动查询 GetAsset 刷新单条形象的火山方舟入库状态。
func (p *Pipeline) RefreshAvatarAssetStatus(ctx context.Context, avatarID uint64) (*model.Avatar, error) {
	var avatar model.Avatar
	if err := p.DB.First(&avatar, avatarID).Error; err != nil {
		return nil, fmt.Errorf("形象不存在")
	}
	assetID := strings.TrimSpace(avatar.VolcAssetID)
	if assetID == "" && strings.TrimSpace(avatar.VolcAssetURI) != "" {
		assetID, _ = NormalizeAssetURI(avatar.VolcAssetURI)
	}
	if assetID == "" {
		return nil, fmt.Errorf("该形象尚未提交至火山方舟资产库")
	}

	setting, err := p.GetSetting()
	if err != nil {
		return nil, err
	}
	arkAsset, err := p.ArkAssetClient(setting)
	if err != nil {
		return nil, err
	}

	info, err := arkAsset.GetAsset(ctx, assetID)
	if err != nil {
		return nil, err
	}

	avatar.VolcAssetID = assetID
	avatar.VolcAssetURI = "asset://" + assetID
	if strings.TrimSpace(info.GroupId) != "" {
		avatar.VolcGroupID = strings.TrimSpace(info.GroupId)
	}

	st := strings.ToLower(strings.TrimSpace(info.Status))
	switch st {
	case "active":
		avatar.AssetStatus = "active"
		avatar.AssetError = ""
		p.cleanupAvatarTempTOS(ctx, setting, &avatar)
	case "failed":
		avatar.AssetStatus = "failed"
		avatar.AssetError = volcengine.HumanizeAssetError(info.Error)
		p.cleanupAvatarTempTOS(ctx, setting, &avatar)
	default:
		avatar.AssetStatus = "processing"
		avatar.AssetError = ""
	}

	if err := p.DB.Save(&avatar).Error; err != nil {
		return nil, err
	}
	p.DecorateAvatar(&avatar)
	return &avatar, nil
}

func (p *Pipeline) cleanupAvatarTempTOS(ctx context.Context, setting model.AppSetting, avatar *model.Avatar) {
	if strings.TrimSpace(avatar.TOSObjectKey) == "" || strings.TrimSpace(setting.TOSBucket) == "" {
		return
	}
	tosClient, err := p.TOSClient(setting)
	if err != nil {
		return
	}
	if err := tosClient.DeleteObject(ctx, avatar.TOSObjectKey); err == nil {
		avatar.TOSObjectKey = ""
	}
}
