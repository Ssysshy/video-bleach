package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	Addr        string
	PublicURL   string
	Origin      string
	DataDir     string
	SQLitePath  string
	Secret      string
	ChromePath  string
	FFmpegPath  string
	FFprobePath string
}

func Load() (Config, error) {
	dataDir := env("DATA_DIR", filepath.Join("..", "..", ".local", "data"))
	absDataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return Config{}, fmt.Errorf("解析 DATA_DIR 失败: %w", err)
	}
	if err := os.MkdirAll(absDataDir, 0o755); err != nil {
		return Config{}, fmt.Errorf("创建数据目录失败: %w", err)
	}

	sqlitePath := env("SQLITE_PATH", filepath.Join(absDataDir, "video_bleach.db"))
	if !filepath.IsAbs(sqlitePath) {
		sqlitePath, err = filepath.Abs(sqlitePath)
		if err != nil {
			return Config{}, fmt.Errorf("解析 SQLITE_PATH 失败: %w", err)
		}
	}

	secret := strings.TrimSpace(os.Getenv("APP_SECRET"))
	if len(secret) < 32 {
		secret, err = loadOrCreateLocalSecret(filepath.Join(absDataDir, "secret.key"))
		if err != nil {
			return Config{}, err
		}
	}

	c := Config{
		Addr:        env("HTTP_ADDR", ":18085"),
		PublicURL:   strings.TrimRight(env("PUBLIC_URL", "http://127.0.0.1:18085"), "/"),
		Origin:      strings.TrimRight(env("FRONTEND_ORIGIN", "http://127.0.0.1:15175"), "/"),
		DataDir:     absDataDir,
		SQLitePath:  sqlitePath,
		Secret:      secret,
		ChromePath:  strings.TrimSpace(os.Getenv("CHROME_PATH")),
		FFmpegPath:  env("FFMPEG_PATH", "ffmpeg"),
		FFprobePath: env("FFPROBE_PATH", "ffprobe"),
	}

	for _, raw := range []string{c.PublicURL, c.Origin} {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return Config{}, fmt.Errorf("PUBLIC_URL 或 FRONTEND_ORIGIN 格式无效: %s", raw)
		}
	}

	return c, nil
}

func loadOrCreateLocalSecret(path string) (string, error) {
	if raw, err := os.ReadFile(path); err == nil {
		val := strings.TrimSpace(string(raw))
		if len(val) >= 32 {
			return val, nil
		}
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("生成本地密钥失败: %w", err)
	}
	val := hex.EncodeToString(buf)
	if err := os.WriteFile(path, []byte(val), 0o600); err != nil {
		return "", fmt.Errorf("写入本地密钥失败: %w", err)
	}
	return val, nil
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
