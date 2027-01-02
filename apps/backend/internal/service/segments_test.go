package service

import (
	"strings"
	"testing"

	"video-bleach/apps/backend/internal/model"
)

func TestSplitScriptByCadence(t *testing.T) {
	longScript := "你有没有发现，很多人一辈子都在跟自己较劲？其实真正消耗你的从来不是事情本身，而是你脑子里反复排练的焦虑。从今天开始，试着把注意力收回到手头正在做的这一件小事上。哪怕只完成百分之十，也比站在原地内耗强一百倍。记住，行动才是治愈一切精神内耗最好的解药，别再等所谓完美的时机了，现在就迈出第一步！"
	chunks := SplitScriptByCadence(longScript, 4.0, 10, 14)
	if len(chunks) < 3 {
		t.Fatalf("expected at least 3 segments for ~145 chars, got %d: %+v", len(chunks), chunks)
	}
	for i, c := range chunks {
		dur := estimateSegmentDuration(c, 4.0, 4, 15)
		if dur > 15 {
			t.Fatalf("segment %d exceeds 15s limit (%ds): %q", i+1, dur, c)
		}
	}
}

func TestBuildSeedancePromptWithBackgroundImage(t *testing.T) {
	pipe := &Pipeline{}
	setting := model.AppSetting{
		SeedancePromptTemplate: model.DefaultSeedancePrompt,
	}

	taskWithoutBg := model.Task{
		RewrittenText: "今天分享一个提高效率的小技巧。",
	}
	promptWithoutBg := pipe.BuildSeedancePrompt(setting, taskWithoutBg)
	if strings.Contains(promptWithoutBg, "图片2") {
		t.Fatalf("expected prompt without background image not to reference 图片2, got:\n%s", promptWithoutBg)
	}
	if !strings.Contains(promptWithoutBg, "图片1") {
		t.Fatalf("expected prompt to reference 图片1, got:\n%s", promptWithoutBg)
	}

	taskWithBg := model.Task{
		RewrittenText:       "今天分享一个提高效率的小技巧。",
		BackgroundImagePath: "tasks/1/bg_test.jpg",
	}
	promptWithBg := pipe.BuildSeedancePrompt(setting, taskWithBg)
	if !strings.Contains(promptWithBg, "图片2") {
		t.Fatalf("expected prompt with background image to reference 图片2, got:\n%s", promptWithBg)
	}
	if !strings.Contains(promptWithBg, "忽略图片1原有背景") {
		t.Fatalf("expected prompt with background image to instruct ignoring 图片1 background, got:\n%s", promptWithBg)
	}

	// 验证旧版自定义模板在上传背景图时也能自动兼容注入 图片2 背景指令
	legacySetting := model.AppSetting{
		SeedancePromptTemplate: model.LegacyDefaultSeedancePrompt,
	}
	legacyRendered := pipe.BuildSeedancePrompt(legacySetting, taskWithBg)
	if !strings.Contains(legacyRendered, "图片2") {
		t.Fatalf("expected legacy template fallback to inject 图片2 directive, got:\n%s", legacyRendered)
	}
}

func TestBuildSwapSeedancePrompt(t *testing.T) {
	pipe := &Pipeline{}
	setting := model.AppSetting{
		SwapSeedancePromptTemplate: model.DefaultSwapSeedancePrompt,
	}

	swapNoBg := model.Task{
		Mode:          model.TaskModeSwap,
		RewrittenText: "大家好，欢迎来到今天的分享。",
	}
	p1 := pipe.BuildSeedancePrompt(setting, swapNoBg)
	if !strings.Contains(p1, "视频1") || !strings.Contains(p1, "图片1") {
		t.Fatalf("expected swap prompt to reference 视频1 and 图片1, got:\n%s", p1)
	}
	if strings.Contains(p1, "图片2") {
		t.Fatalf("expected swap prompt without background not to reference 图片2, got:\n%s", p1)
	}

	swapWithBg := model.Task{
		Mode:                model.TaskModeSwap,
		RewrittenText:       "大家好，欢迎来到今天的分享。",
		BackgroundImagePath: "tasks/2/bg_office.jpg",
	}
	p2 := pipe.BuildSeedancePrompt(setting, swapWithBg)
	if !strings.Contains(p2, "视频1") || !strings.Contains(p2, "图片1") || !strings.Contains(p2, "图片2") {
		t.Fatalf("expected swap prompt with background to reference 视频1, 图片1 and 图片2, got:\n%s", p2)
	}
}
