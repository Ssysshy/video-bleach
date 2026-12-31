package volcengine

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	defaultArkOpenAPIHost    = "ark.cn-beijing.volcengineapi.com"
	defaultArkOpenAPIRegion  = "cn-beijing"
	defaultArkOpenAPIVersion = "2024-01-01"
	defaultArkOpenAPIService = "ark"
)

// ArkAssetClient 封装火山方舟控制面 OpenAPI（虚拟与真人人像资产库、真人活体认证会话）。
type ArkAssetClient struct {
	AccessKey   string
	SecretKey   string
	Region      string
	ProjectName string
	Host        string
	HTTP        *http.Client
}

func NewArkAssetClient(accessKey, secretKey, projectName string) *ArkAssetClient {
	projectName = strings.TrimSpace(projectName)
	if projectName == "" {
		projectName = "default"
	}
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   20 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     false,
		DisableKeepAlives:     true,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
	}
	return &ArkAssetClient{
		AccessKey:   SanitizeVolcCredential(accessKey),
		SecretKey:   SanitizeVolcCredential(secretKey),
		Region:      defaultArkOpenAPIRegion,
		ProjectName: projectName,
		Host:        defaultArkOpenAPIHost,
		HTTP:        &http.Client{Timeout: 90 * time.Second, Transport: transport},
	}
}

type ArkAssetGroup struct {
	Id          string `json:"Id"`
	Name        string `json:"Name"`
	Description string `json:"Description"`
	GroupType   string `json:"GroupType"` // LivenessFace | AIGC | Public
	ProjectName string `json:"ProjectName"`
	CreateTime  string `json:"CreateTime"`
	UpdateTime  string `json:"UpdateTime"`
}

type VisualValidateSession struct {
	BytedToken  string `json:"BytedToken"`
	H5Link      string `json:"H5Link"`
	CallbackURL string `json:"CallbackURL"`
}

type ArkAssetError struct {
	Code    string `json:"Code"`
	Message string `json:"Message"`
}

type ArkAssetInfo struct {
	Id         string         `json:"Id"`
	Name       string         `json:"Name"`
	GroupId    string         `json:"GroupId"`
	Status     string         `json:"Status"` // Processing | Active | Failed
	AssetType  string         `json:"AssetType"`
	Error      *ArkAssetError `json:"Error"`
	CreateTime string         `json:"CreateTime"`
	UpdateTime string         `json:"UpdateTime"`
}

type openAPIEnvelope struct {
	ResponseMetadata struct {
		RequestId string `json:"RequestId"`
		Action    string `json:"Action"`
		Version   string `json:"Version"`
		Service   string `json:"Service"`
		Region    string `json:"Region"`
		Error     *struct {
			Code    string `json:"Code"`
			CodeN   int    `json:"CodeN"`
			Message string `json:"Message"`
		} `json:"Error"`
	} `json:"ResponseMetadata"`
	Result json.RawMessage `json:"Result"`
}

func (c *ArkAssetClient) validate() error {
	if c.AccessKey == "" || c.SecretKey == "" {
		return fmt.Errorf("请先在「系统配置」中填写火山引擎 IAM Access Key (AK) 和 Secret Key (SK)")
	}
	if strings.ContainsAny(c.AccessKey, " \t\r\n/") {
		return fmt.Errorf("火山引擎 Access Key (AK) 格式异常（包含空格或斜杠），请只填写纯 AKLT... 字符串，不要包含「Access Key ID:」等前缀")
	}
	if strings.ContainsAny(c.SecretKey, " \t\r\n") {
		return fmt.Errorf("火山引擎 Secret Key (SK) 格式异常（包含空格或换行），请只填写纯密钥字符串")
	}
	return nil
}

// ListAssetGroups 获取当前项目下的所有人像素材资产组（合并拉取真人活体组 LivenessFace 与虚拟人像组 AIGC）。
func (c *ArkAssetClient) ListAssetGroups(ctx context.Context) ([]ArkAssetGroup, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	groupTypes := []string{"LivenessFace", "AIGC"}
	seen := make(map[string]struct{})
	var all []ArkAssetGroup
	var firstErr error
	successCount := 0

	for _, gt := range groupTypes {
		items, err := c.listAssetGroupsByType(ctx, gt)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		successCount++
		for _, it := range items {
			if it.GroupType == "" {
				it.GroupType = gt
			}
			if _, ok := seen[it.Id]; ok {
				continue
			}
			seen[it.Id] = struct{}{}
			all = append(all, it)
		}
	}
	if successCount == 0 && firstErr != nil {
		return nil, firstErr
	}
	return all, nil
}

func (c *ArkAssetClient) listAssetGroupsByType(ctx context.Context, groupType string) ([]ArkAssetGroup, error) {
	var all []ArkAssetGroup
	for page := 1; page <= 10; page++ {
		reqBody := map[string]any{
			"ProjectName": c.ProjectName,
			"Filter": map[string]any{
				"GroupType": groupType,
			},
			"PageNumber": page,
			"PageSize":   100,
		}
		var result struct {
			Items      []ArkAssetGroup `json:"Items"`
			TotalCount int             `json:"TotalCount"`
		}
		if err := c.doAction(ctx, "ListAssetGroups", reqBody, &result); err != nil {
			return nil, err
		}
		all = append(all, result.Items...)
		if len(result.Items) < 100 || (result.TotalCount > 0 && len(all) >= result.TotalCount) {
			break
		}
	}
	return all, nil
}

// CreateAssetGroup 创建新的虚拟人像素材组（GroupType 默认 AIGC）。
func (c *ArkAssetClient) CreateAssetGroup(ctx context.Context, name, description, groupType string) (string, error) {
	if err := c.validate(); err != nil {
		return "", err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("人像资产组名称不能为空")
	}
	if strings.TrimSpace(groupType) == "" {
		groupType = "AIGC"
	}
	reqBody := map[string]any{
		"Name":        trimRunes(name, 255),
		"GroupType":   groupType,
		"ProjectName": c.ProjectName,
	}
	if desc := strings.TrimSpace(description); desc != "" {
		reqBody["Description"] = trimRunes(desc, 300)
	}
	var result struct {
		Id string `json:"Id"`
	}
	if err := c.doAction(ctx, "CreateAssetGroup", reqBody, &result); err != nil {
		return "", err
	}
	if strings.TrimSpace(result.Id) == "" {
		return "", fmt.Errorf("火山方舟未返回 Asset Group ID")
	}
	return strings.TrimSpace(result.Id), nil
}

// UpdateAssetGroup 更新素材资产组名称或描述（常用于真人认证后给新建的 LivenessFace 组命名）。
func (c *ArkAssetClient) UpdateAssetGroup(ctx context.Context, groupID, name, description string) error {
	if err := c.validate(); err != nil {
		return err
	}
	reqBody := map[string]any{
		"Id":          strings.TrimSpace(groupID),
		"ProjectName": c.ProjectName,
	}
	if strings.TrimSpace(name) != "" {
		reqBody["Name"] = trimRunes(strings.TrimSpace(name), 255)
	}
	if strings.TrimSpace(description) != "" {
		reqBody["Description"] = trimRunes(strings.TrimSpace(description), 300)
	}
	var result struct {
		Id string `json:"Id"`
	}
	return c.doAction(ctx, "UpdateAssetGroup", reqBody, &result)
}

// CreateVisualValidateSession 拉起真人活体认证 H5 会话，返回 H5Link 与 180 秒有效的 BytedToken。
func (c *ArkAssetClient) CreateVisualValidateSession(ctx context.Context, callbackURL string) (VisualValidateSession, error) {
	if err := c.validate(); err != nil {
		return VisualValidateSession{}, err
	}
	callbackURL = strings.TrimSpace(callbackURL)
	if callbackURL == "" {
		callbackURL = "https://www.volcengine.com"
	}
	reqBody := map[string]any{
		"CallbackURL": callbackURL,
		"ProjectName": c.ProjectName,
	}
	var result VisualValidateSession
	if err := c.doAction(ctx, "CreateVisualValidateSession", reqBody, &result); err != nil {
		return VisualValidateSession{}, err
	}
	if strings.TrimSpace(result.BytedToken) == "" || strings.TrimSpace(result.H5Link) == "" {
		return VisualValidateSession{}, fmt.Errorf("火山方舟未返回有效的活体认证链接或 BytedToken")
	}
	if result.CallbackURL == "" {
		result.CallbackURL = callbackURL
	}
	return result, nil
}

// GetVisualValidateResult 使用真人活体认证完成后的 BytedToken 换取自动绑定的真人 Asset Group ID。
func (c *ArkAssetClient) GetVisualValidateResult(ctx context.Context, bytedToken string) (string, error) {
	if err := c.validate(); err != nil {
		return "", err
	}
	bytedToken = strings.TrimSpace(bytedToken)
	if bytedToken == "" {
		return "", fmt.Errorf("缺少 BytedToken")
	}
	reqBody := map[string]any{
		"BytedToken":  bytedToken,
		"ProjectName": c.ProjectName,
	}
	var result struct {
		GroupId string `json:"GroupId"`
	}
	if err := c.doAction(ctx, "GetVisualValidateResult", reqBody, &result); err != nil {
		return "", err
	}
	if strings.TrimSpace(result.GroupId) == "" {
		return "", fmt.Errorf("暂未获取到真人资产组 ID，请确认已在手机端完成活体刷脸认证后重试")
	}
	return strings.TrimSpace(result.GroupId), nil
}

// CreateAsset 向指定资产组异步创建/入库素材资产，返回 asset-xxxx ID。
func (c *ArkAssetClient) CreateAsset(ctx context.Context, groupID, mediaURL, assetType, name string) (string, error) {
	if err := c.validate(); err != nil {
		return "", err
	}
	groupID = strings.TrimSpace(groupID)
	mediaURL = strings.TrimSpace(mediaURL)
	if groupID == "" {
		return "", fmt.Errorf("缺少所属人像资产组 ID（GroupId）")
	}
	if mediaURL == "" {
		return "", fmt.Errorf("缺少可供火山拉取的图片 URL")
	}
	if strings.TrimSpace(assetType) == "" {
		assetType = "Image"
	}
	reqBody := map[string]any{
		"GroupId":     groupID,
		"URL":         mediaURL,
		"AssetType":   assetType,
		"ProjectName": c.ProjectName,
	}
	if n := strings.TrimSpace(name); n != "" {
		reqBody["Name"] = trimRunes(n, 64)
	}
	var result struct {
		Id string `json:"Id"`
	}
	if err := c.doAction(ctx, "CreateAsset", reqBody, &result); err != nil {
		return "", err
	}
	if strings.TrimSpace(result.Id) == "" {
		return "", fmt.Errorf("火山方舟 CreateAsset 未返回资产 ID")
	}
	return strings.TrimSpace(result.Id), nil
}

// GetAsset 查询单个素材资产的入库审核与人脸比对状态。
func (c *ArkAssetClient) GetAsset(ctx context.Context, assetID string) (ArkAssetInfo, error) {
	if err := c.validate(); err != nil {
		return ArkAssetInfo{}, err
	}
	assetID = strings.TrimPrefix(strings.TrimSpace(assetID), "asset://")
	if assetID == "" {
		return ArkAssetInfo{}, fmt.Errorf("缺少资产 ID")
	}
	reqBody := map[string]any{
		"Id":          assetID,
		"ProjectName": c.ProjectName,
	}
	var result ArkAssetInfo
	if err := c.doAction(ctx, "GetAsset", reqBody, &result); err != nil {
		return ArkAssetInfo{}, err
	}
	return result, nil
}

// DeleteAsset 删除火山方舟资产库中的指定资产。
func (c *ArkAssetClient) DeleteAsset(ctx context.Context, assetID string) error {
	if err := c.validate(); err != nil {
		return err
	}
	assetID = strings.TrimPrefix(strings.TrimSpace(assetID), "asset://")
	if assetID == "" {
		return nil
	}
	reqBody := map[string]any{
		"Id":          assetID,
		"ProjectName": c.ProjectName,
	}
	return c.doAction(ctx, "DeleteAsset", reqBody, nil)
}

func (c *ArkAssetClient) doAction(ctx context.Context, action string, reqBody any, out any) error {
	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return err
	}
	queryPairs := [][2]string{
		{"Action", action},
		{"Version", defaultArkOpenAPIVersion},
	}
	canonicalQuery := buildCanonicalQuery(queryPairs)
	reqURL := fmt.Sprintf("https://%s/?%s", c.Host, canonicalQuery)

	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bytes.NewReader(bodyBytes))
		if err != nil {
			return err
		}
		c.signOpenAPIRequest(req, canonicalQuery, bodyBytes, time.Now().UTC())

		resp, err := c.HTTP.Do(req)
		if err != nil {
			lastErr = err
			if attempt < 3 && isRetryableNetErr(err) && ctx.Err() == nil {
				time.Sleep(time.Duration(attempt) * 1200 * time.Millisecond)
				continue
			}
			return fmt.Errorf("调用火山方舟 %s 失败: %w", action, err)
		}

		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			if attempt < 3 && isRetryableNetErr(readErr) && ctx.Err() == nil {
				time.Sleep(time.Duration(attempt) * 1200 * time.Millisecond)
				continue
			}
			return fmt.Errorf("读取火山方舟 %s 响应失败: %w", action, readErr)
		}

		var env openAPIEnvelope
		if jsonErr := json.Unmarshal(raw, &env); jsonErr == nil && env.ResponseMetadata.Error != nil && env.ResponseMetadata.Error.Message != "" {
			return formatArkOpenAPIError(action, env.ResponseMetadata.Error.Code, env.ResponseMetadata.Error.Message)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("火山方舟 %s 返回 HTTP %d: %s", action, resp.StatusCode, truncateString(string(raw), 360))
		}
		if out != nil && len(env.Result) > 0 && string(env.Result) != "null" {
			if err := json.Unmarshal(env.Result, out); err != nil {
				return fmt.Errorf("解析火山方舟 %s 响应失败: %w", action, err)
			}
		}
		return nil
	}
	return fmt.Errorf("调用火山方舟 %s 失败: %w", action, lastErr)
}

func (c *ArkAssetClient) signOpenAPIRequest(req *http.Request, canonicalQuery string, bodyBytes []byte, now time.Time) {
	shortDate := now.Format("20060102")
	xDate := now.Format("20060102T150405Z")
	payloadHash := sha256Hex(bodyBytes)
	contentType := "application/json; charset=utf-8"

	req.Host = c.Host
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-Date", xDate)
	req.Header.Set("X-Content-Sha256", payloadHash)
	req.Header.Set("Connection", "close")

	canonicalHeaders := fmt.Sprintf("content-type:%s\nhost:%s\nx-content-sha256:%s\nx-date:%s\n",
		contentType, c.Host, payloadHash, xDate)
	signedHeaders := "content-type;host;x-content-sha256;x-date"

	canonicalReq := strings.Join([]string{
		http.MethodPost,
		"/",
		canonicalQuery,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	credScope := fmt.Sprintf("%s/%s/%s/request", shortDate, c.Region, defaultArkOpenAPIService)
	stringToSign := strings.Join([]string{
		"HMAC-SHA256",
		xDate,
		credScope,
		sha256Hex([]byte(canonicalReq)),
	}, "\n")

	signingKey := deriveVolcSigningKey(c.SecretKey, shortDate, c.Region, defaultArkOpenAPIService)
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))

	auth := fmt.Sprintf("HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		c.AccessKey, credScope, signedHeaders, signature)
	req.Header.Set("Authorization", auth)
}

func formatArkOpenAPIError(action, code, msg string) error {
	lowCode := strings.ToLower(code)
	lowMsg := strings.ToLower(msg)
	switch {
	case strings.Contains(lowCode, "signaturedoesnotmatch") || strings.Contains(lowCode, "invalidaccesskey"):
		return fmt.Errorf("火山方舟鉴权失败(%s)：请检查「系统配置」中的 IAM Access Key (AK) 和 Secret Key (SK) 是否正确。原始信息：%s", code, msg)
	case strings.Contains(lowCode, "accessdenied") || strings.Contains(lowMsg, "agreement") || strings.Contains(lowMsg, "protocol"):
		return fmt.Errorf("火山方舟拒绝访问(%s)：请确认已在火山方舟控制台「资产管理 / 虚拟与真人人像库」签署首次授权协议，且 IAM 账号具备 ArkFullAccess 权限。原始信息：%s", code, msg)
	default:
		return fmt.Errorf("火山方舟 %s 报错(%s): %s", action, code, msg)
	}
}

// HumanizeAssetError 将 GetAsset 返回的失败错误码转为友好中文说明。
func HumanizeAssetError(ae *ArkAssetError) string {
	if ae == nil {
		return "资产预处理失败"
	}
	code := strings.TrimSpace(ae.Code)
	msg := strings.TrimSpace(ae.Message)
	switch {
	case strings.EqualFold(code, "FaceMismatch"):
		return "人脸比对不一致（FaceMismatch）：上传的照片与该真人认证组不是同一个人，请确认选对了真人组或更换清晰正面照"
	case strings.EqualFold(code, "ContentRestricted"):
		return "内容安全审核未通过（ContentRestricted）：" + msg
	case strings.EqualFold(code, "TranscodingFailed"):
		return "图片解析/转码失败（TranscodingFailed）：" + msg
	case code != "" && msg != "":
		return fmt.Sprintf("%s: %s", code, msg)
	case msg != "":
		return msg
	case code != "":
		return code
	default:
		return "资产预处理失败"
	}
}

func trimRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
