package volcengine

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const emptyPayloadSHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// TOSClient 封装火山引擎对象存储（TOS）TOS4-HMAC-SHA256 签名请求与预签名 URL 生成。
type TOSClient struct {
	AccessKey        string
	SecretKey        string
	Bucket           string
	Region           string
	Endpoint         string // 公网 Endpoint，供本机上传/删除/探测（如 tos-cn-beijing.volces.com）
	InternalEndpoint string // 同地域内网 Endpoint，供方舟服务端免公网流量拉取（如 tos-cn-beijing.ivolces.com）
	HTTP             *http.Client
}

func NewTOSClient(accessKey, secretKey, bucket, region, customEndpoint string) *TOSClient {
	region = strings.TrimSpace(region)
	if region == "" {
		region = "cn-beijing"
	}
	bucket = strings.TrimSpace(bucket)
	endpoint := normalizeTOSEndpoint(customEndpoint, bucket, region)
	internal := endpoint
	// 若使用默认北京区公网 Endpoint，自动推导方舟同地域内网 Endpoint（免公网流量、外网不可直访更安全）
	if strings.EqualFold(region, "cn-beijing") && strings.EqualFold(endpoint, "tos-cn-beijing.volces.com") {
		internal = "tos-cn-beijing.ivolces.com"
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
		ResponseHeaderTimeout: 90 * time.Second,
	}
	return &TOSClient{
		AccessKey:        SanitizeVolcCredential(accessKey),
		SecretKey:        SanitizeVolcCredential(secretKey),
		Bucket:           bucket,
		Region:           region,
		Endpoint:         endpoint,
		InternalEndpoint: internal,
		HTTP:             &http.Client{Timeout: 120 * time.Second, Transport: transport},
	}
}

func normalizeTOSEndpoint(raw, bucket, region string) string {
	ep := strings.TrimSpace(raw)
	ep = strings.TrimPrefix(ep, "https://")
	ep = strings.TrimPrefix(ep, "http://")
	ep = strings.TrimRight(ep, "/")
	if idx := strings.Index(ep, "/"); idx > 0 {
		ep = ep[:idx]
	}
	if bucket != "" && strings.HasPrefix(strings.ToLower(ep), strings.ToLower(bucket)+".") {
		ep = ep[len(bucket)+1:]
	}
	if ep == "" {
		ep = fmt.Sprintf("tos-%s.volces.com", region)
	}
	return ep
}

func (c *TOSClient) validate() error {
	if c.AccessKey == "" || c.SecretKey == "" {
		return fmt.Errorf("请先在「系统配置」中填写火山引擎 IAM Access Key (AK) 和 Secret Key (SK)")
	}
	if strings.ContainsAny(c.AccessKey, " \t\r\n/") {
		return fmt.Errorf("火山引擎 Access Key (AK) 格式异常（包含空格或斜杠），请只填写纯 AKLT... 字符串，不要包含「Access Key ID:」等前缀")
	}
	if strings.ContainsAny(c.SecretKey, " \t\r\n") {
		return fmt.Errorf("火山引擎 Secret Key (SK) 格式异常（包含空格或换行），请只填写纯密钥字符串")
	}
	if c.Bucket == "" {
		return fmt.Errorf("请先在「系统配置」中填写火山引擎 TOS 存储桶名称（Bucket）")
	}
	return nil
}

// CheckBucket 通过 HEAD 请求探测 TOS 存储桶连通性与 AK/SK 权限。
func (c *TOSClient) CheckBucket(ctx context.Context) error {
	if err := c.validate(); err != nil {
		return err
	}
	host := c.Bucket + "." + c.Endpoint
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://"+host+"/", nil)
	if err != nil {
		return err
	}
	c.signHeaderRequest(req, host, "/", emptyPayloadSHA256, "", time.Now().UTC())
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("连接 TOS 失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("TOS 存储桶「%s」在地域 %s 中不存在，请核对 Bucket 名称与地域", c.Bucket, c.Region)
	}
	if resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("TOS 鉴权失败（HTTP 403）：请检查 AK/SK 是否正确，以及该账号是否具备 TOSFullAccess / 桶读写权限")
	}
	return fmt.Errorf("TOS 连通性检查返回 HTTP %d", resp.StatusCode)
}

// PutFile 将本地文件上传到 TOS 私有桶。
func (c *TOSClient) PutFile(ctx context.Context, objectKey, localPath string) error {
	if err := c.validate(); err != nil {
		return err
	}
	data, err := os.ReadFile(localPath)
	if err != nil {
		return fmt.Errorf("读取本地文件失败: %w", err)
	}
	contentType := detectMediaContentType(localPath, data)
	return c.PutBytes(ctx, objectKey, data, contentType)
}

// PutBytes 将字节数据上传到 TOS 私有桶。
func (c *TOSClient) PutBytes(ctx context.Context, objectKey string, data []byte, contentType string) error {
	if err := c.validate(); err != nil {
		return err
	}
	objectKey = strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if objectKey == "" {
		return fmt.Errorf("TOS objectKey 不能为空")
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	host := c.Bucket + "." + c.Endpoint
	canonicalURI := encodeURIPath("/" + objectKey)
	payloadHash := sha256Hex(data)

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, "https://"+host+canonicalURI, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.ContentLength = int64(len(data))
	c.signHeaderRequest(req, host, canonicalURI, payloadHash, contentType, time.Now().UTC())

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("上传文件到 TOS 失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	return fmt.Errorf("TOS 上传返回 HTTP %d: %s", resp.StatusCode, truncateString(string(body), 300))
}

// DeleteObject 删除 TOS 中转临时对象。
func (c *TOSClient) DeleteObject(ctx context.Context, objectKey string) error {
	if err := c.validate(); err != nil {
		return err
	}
	objectKey = strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if objectKey == "" {
		return nil
	}
	host := c.Bucket + "." + c.Endpoint
	canonicalURI := encodeURIPath("/" + objectKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, "https://"+host+canonicalURI, nil)
	if err != nil {
		return err
	}
	c.signHeaderRequest(req, host, canonicalURI, emptyPayloadSHA256, "", time.Now().UTC())

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("删除 TOS 临时文件失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNotFound {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	return fmt.Errorf("TOS 删除对象返回 HTTP %d: %s", resp.StatusCode, truncateString(string(body), 240))
}

// PresignGetURL 生成 TOS4-HMAC-SHA256 临时下载预签名 URL。
// 当 useInternal=true 且桶在 cn-beijing 时，优先使用方舟同机房内网域名（tos-cn-beijing.ivolces.com）。
func (c *TOSClient) PresignGetURL(objectKey string, expires time.Duration, useInternal bool) (string, error) {
	if err := c.validate(); err != nil {
		return "", err
	}
	return c.presignGetURLAt(objectKey, expires, useInternal, time.Now().UTC())
}

func (c *TOSClient) presignGetURLAt(objectKey string, expires time.Duration, useInternal bool, now time.Time) (string, error) {
	objectKey = strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if objectKey == "" {
		return "", fmt.Errorf("TOS objectKey 不能为空")
	}
	expSec := int64(expires.Seconds())
	if expSec <= 0 {
		expSec = 1800
	}
	if expSec > 604800 {
		expSec = 604800
	}

	targetEndpoint := c.Endpoint
	if useInternal && c.InternalEndpoint != "" {
		targetEndpoint = c.InternalEndpoint
	}
	host := c.Bucket + "." + targetEndpoint
	canonicalURI := encodeURIPath("/" + objectKey)

	shortDate := now.Format("20060102")
	xDate := now.Format("20060102T150405Z")
	credScope := fmt.Sprintf("%s/%s/tos/request", shortDate, c.Region)
	credential := c.AccessKey + "/" + credScope

	queryPairs := [][2]string{
		{"X-Tos-Algorithm", "TOS4-HMAC-SHA256"},
		{"X-Tos-Credential", credential},
		{"X-Tos-Date", xDate},
		{"X-Tos-Expires", strconv.FormatInt(expSec, 10)},
		{"X-Tos-SignedHeaders", "host"},
	}
	canonicalQuery := buildCanonicalQuery(queryPairs)
	canonicalHeaders := fmt.Sprintf("host:%s\n", host)
	signedHeaders := "host"

	canonicalReq := strings.Join([]string{
		http.MethodGet,
		canonicalURI,
		canonicalQuery,
		canonicalHeaders,
		signedHeaders,
		"UNSIGNED-PAYLOAD",
	}, "\n")

	stringToSign := strings.Join([]string{
		"TOS4-HMAC-SHA256",
		xDate,
		credScope,
		sha256Hex([]byte(canonicalReq)),
	}, "\n")

	signingKey := deriveVolcSigningKey(c.SecretKey, shortDate, c.Region, "tos")
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))

	return fmt.Sprintf("https://%s%s?%s&X-Tos-Signature=%s", host, canonicalURI, canonicalQuery, signature), nil
}

func (c *TOSClient) signHeaderRequest(req *http.Request, host, canonicalURI, payloadHash, contentType string, now time.Time) {
	shortDate := now.Format("20060102")
	xDate := now.Format("20060102T150405Z")
	credScope := fmt.Sprintf("%s/%s/tos/request", shortDate, c.Region)

	req.Host = host
	req.Header.Set("X-Tos-Date", xDate)
	req.Header.Set("X-Tos-Content-Sha256", payloadHash)

	headers := [][2]string{
		{"host", host},
		{"x-tos-content-sha256", payloadHash},
		{"x-tos-date", xDate},
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
		headers = append(headers, [2]string{"content-type", contentType})
	}
	sort.Slice(headers, func(i, j int) bool {
		return headers[i][0] < headers[j][0]
	})

	var ch strings.Builder
	signedNames := make([]string, 0, len(headers))
	for _, kv := range headers {
		ch.WriteString(kv[0])
		ch.WriteByte(':')
		ch.WriteString(strings.TrimSpace(kv[1]))
		ch.WriteByte('\n')
		signedNames = append(signedNames, kv[0])
	}
	signedHeaders := strings.Join(signedNames, ";")

	canonicalReq := strings.Join([]string{
		req.Method,
		canonicalURI,
		"",
		ch.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	stringToSign := strings.Join([]string{
		"TOS4-HMAC-SHA256",
		xDate,
		credScope,
		sha256Hex([]byte(canonicalReq)),
	}, "\n")

	signingKey := deriveVolcSigningKey(c.SecretKey, shortDate, c.Region, "tos")
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))

	auth := fmt.Sprintf("TOS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		c.AccessKey, credScope, signedHeaders, signature)
	req.Header.Set("Authorization", auth)
	req.Header.Set("Connection", "close")
}

// SanitizeVolcCredential 清理从火山控制台整行复制 AK/SK 时误带的标签前缀、引号和首尾空白。
func SanitizeVolcCredential(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, `"'`)
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	for _, prefix := range []string{
		"access key id:", "access key id：", "access key id ",
		"accesskeyid:", "accesskeyid：", "accesskeyid ",
		"access key:", "access key：", "access key ",
		"secret access key:", "secret access key：", "secret access key ",
		"secretaccesskey:", "secretaccesskey：", "secretaccesskey ",
		"secret key:", "secret key：", "secret key ",
		"ak:", "ak：", "sk:", "sk：",
	} {
		if strings.HasPrefix(lower, prefix) {
			s = strings.TrimSpace(s[len(prefix):])
			s = strings.Trim(s, `"'`)
			break
		}
	}
	// 如果仍包含 "Access Key" 前缀且后面紧跟 AKLT...，直接截取 AKLT 开头部分
	if idx := strings.Index(s, "AKLT"); idx > 0 && strings.ContainsAny(s[:idx], " :：\t") {
		s = strings.TrimSpace(s[idx:])
	}
	return strings.TrimSpace(s)
}

// --- 火山引擎通用 V4 签名辅助函数（供 TOS 与 Ark OpenAPI 共享） ---

func hmacSHA256(key []byte, content string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(content))
	return mac.Sum(nil)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func deriveVolcSigningKey(secretKey, shortDate, region, service string) []byte {
	kDate := hmacSHA256([]byte(secretKey), shortDate)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	return hmacSHA256(kService, "request")
}

func rfc3986Encode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') ||
			(c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			b.WriteString(fmt.Sprintf("%%%02X", c))
		}
	}
	return b.String()
}

func encodeURIPath(p string) string {
	if p == "" || p == "/" {
		return "/"
	}
	parts := strings.Split(p, "/")
	for i, part := range parts {
		parts[i] = rfc3986Encode(part)
	}
	res := strings.Join(parts, "/")
	if !strings.HasPrefix(res, "/") {
		res = "/" + res
	}
	return res
}

func buildCanonicalQuery(pairs [][2]string) string {
	encoded := make([][2]string, len(pairs))
	for i, p := range pairs {
		encoded[i] = [2]string{rfc3986Encode(p[0]), rfc3986Encode(p[1])}
	}
	sort.Slice(encoded, func(i, j int) bool {
		if encoded[i][0] != encoded[j][0] {
			return encoded[i][0] < encoded[j][0]
		}
		return encoded[i][1] < encoded[j][1]
	})
	parts := make([]string, len(encoded))
	for i, p := range encoded {
		parts[i] = p[0] + "=" + p[1]
	}
	return strings.Join(parts, "&")
}

func detectMediaContentType(path string, raw []byte) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".mp4":
		return "video/mp4"
	}
	if ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(path))); ct != "" {
		return ct
	}
	if len(raw) > 0 {
		return http.DetectContentType(raw)
	}
	return "application/octet-stream"
}
