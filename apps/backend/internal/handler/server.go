package handler

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"video-bleach/apps/backend/internal/service"
)

type Server struct {
	Pipe *service.Pipeline
}

func New(pipe *service.Pipeline) *Server {
	return &Server{Pipe: pipe}
}

func ok(c *gin.Context, data any) {
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": data, "message": ""})
}

func fail(c *gin.Context, status int, msg string) {
	c.AbortWithStatusJSON(status, gin.H{"code": status, "data": nil, "message": msg})
}

func parseID(c *gin.Context) (uint64, bool) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || v == 0 {
		fail(c, http.StatusBadRequest, "编号无效")
		return 0, false
	}
	return v, true
}

func (s *Server) Router() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())

	r.Use(func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Vary", "Origin")
		}
		if c.Request.Method == http.MethodOptions {
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization")
			c.Status(http.StatusNoContent)
			c.Abort()
			return
		}
		c.Next()
	})

	r.GET("/healthz", func(c *gin.Context) {
		ok(c, gin.H{"status": "ok"})
	})

	api := r.Group("/api/v1")
	{
		// 本地媒体文件访问（支持视频 Range 拖动播放）
		api.GET("/files/*filepath", s.serveFile)

		// 系统配置与环境检测
		api.GET("/settings", s.getSettings)
		api.PUT("/settings", s.updateSettings)
		api.POST("/settings/reset-prompts", s.resetDefaultPrompts)
		api.POST("/settings/test-ark", s.testArk)
		api.POST("/settings/test-tos", s.testTOS)
		api.POST("/settings/test-ark-asset", s.testArkAsset)
		api.POST("/settings/ark-models", s.listArkModels)
		api.GET("/system/diagnostics", s.diagnostics)

		// 火山方舟人像资产组与真人活体认证
		api.GET("/ark-assets/groups", s.listArkAssetGroups)
		api.POST("/ark-assets/groups", s.createArkAssetGroup)
		api.POST("/ark-assets/validate-session", s.createVisualValidateSession)
		api.GET("/ark-assets/validate-callback", s.visualValidateCallback)
		api.POST("/ark-assets/validate-result", s.getVisualValidateResult)

		// 形象管理（数字人参考图 & 火山资产库自动同步）
		api.GET("/avatars", s.listAvatars)
		api.POST("/avatars", s.uploadAvatar)
		api.PUT("/avatars/:id", s.updateAvatar)
		api.POST("/avatars/:id/sync-ark", s.syncAvatarArk)
		api.POST("/avatars/:id/refresh-ark", s.refreshAvatarArk)
		api.DELETE("/avatars/:id", s.deleteAvatar)

		// 音色管理（上传干声、AI 分析音色、调用火山声音复刻）
		api.GET("/voices", s.listVoices)
		api.POST("/voices", s.uploadVoice)
		api.PUT("/voices/:id", s.updateVoice)
		api.POST("/voices/:id/clone", s.cloneVoice)
		api.DELETE("/voices/:id", s.deleteVoice)

		// 口播洗稿任务与流水线
		api.GET("/tasks", s.listTasks)
		api.POST("/tasks", s.createTask)
		api.GET("/tasks/:id", s.getTask)
		api.PUT("/tasks/:id", s.updateTask)
		api.DELETE("/tasks/:id", s.deleteTask)

		api.POST("/tasks/:id/extract-douyin", s.extractDouyin)
		api.POST("/tasks/:id/upload-source", s.uploadSourceVideo)
		api.POST("/tasks/:id/transcribe", s.transcribeTask)
		api.POST("/tasks/:id/analyze-visual", s.analyzeVisualTask)
		api.POST("/tasks/:id/rewrite", s.rewriteTask)
		api.POST("/tasks/:id/title-hashtags", s.titleHashtagsTask)
		api.POST("/tasks/:id/build-prompt", s.buildSeedancePrompt)
		api.POST("/tasks/:id/plan-segments", s.planSegments)
		api.POST("/tasks/:id/synthesize-audio", s.synthesizeAudio)
		api.POST("/tasks/:id/generate-video", s.generateVideo)
		api.POST("/tasks/:id/post-edit", s.postEditTask)
		api.POST("/tasks/:id/upload-bgm", s.uploadBGM)
		api.POST("/tasks/:id/upload-background", s.uploadBackgroundImage)
		api.DELETE("/tasks/:id/background", s.deleteBackgroundImage)
		api.GET("/tasks/:id/runs", s.listPromptRuns)
		api.DELETE("/tasks/:id/runs", s.clearPromptRuns)
		api.DELETE("/tasks/:id/runs/:runId", s.deletePromptRun)
	}

	return r
}

func (s *Server) serveFile(c *gin.Context) {
	rel := strings.TrimPrefix(c.Param("filepath"), "/")
	cleanRel := filepath.Clean(rel)
	if cleanRel == "." || strings.HasPrefix(cleanRel, "..") || strings.Contains(cleanRel, ".."+string(filepath.Separator)) {
		fail(c, http.StatusForbidden, "非法路径")
		return
	}
	absPath := filepath.Join(s.Pipe.Cfg.DataDir, cleanRel)
	absData, _ := filepath.Abs(s.Pipe.Cfg.DataDir)
	absTarget, _ := filepath.Abs(absPath)
	if !strings.HasPrefix(absTarget, absData+string(filepath.Separator)) {
		fail(c, http.StatusForbidden, "禁止访问目录外文件")
		return
	}
	if _, err := os.Stat(absTarget); err != nil {
		fail(c, http.StatusNotFound, "文件不存在")
		return
	}
	switch strings.ToLower(filepath.Ext(absTarget)) {
	case ".mp3":
		c.Header("Content-Type", "audio/mpeg")
	case ".wav":
		c.Header("Content-Type", "audio/wav")
	case ".mp4":
		c.Header("Content-Type", "video/mp4")
	case ".jpg", ".jpeg":
		c.Header("Content-Type", "image/jpeg")
	case ".png":
		c.Header("Content-Type", "image/png")
	case ".webp":
		c.Header("Content-Type", "image/webp")
	}
	c.File(absTarget)
}
