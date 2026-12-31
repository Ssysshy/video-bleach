package douyin

import "testing"

func TestExtractShareURLAndAwemeID(t *testing.T) {
	share := "4.89 复制打开抖音，看看【测试博主的作品】这是一条测试口播 https://v.douyin.com/iRNBho6u/ 03/12 e@o.DU"
	got := ExtractShareURL(share)
	if got != "https://v.douyin.com/iRNBho6u/" {
		t.Fatalf("unexpected share url: %q", got)
	}

	full := "https://www.douyin.com/video/7481234567890123456?modeFrom=userPost"
	if id := ExtractAwemeID(full); id != "7481234567890123456" {
		t.Fatalf("unexpected aweme_id: %q", id)
	}
}

func TestParseAwemeDetailJSON(t *testing.T) {
	raw := `{
		"status_code": 0,
		"aweme_detail": {
			"aweme_id": "7481234567890123456",
			"desc": "不要再内耗了，听完这三句话",
			"author": {"nickname": "口播达人"},
			"video": {
				"duration": 32500,
				"cover": {"url_list": ["https://p3-sign.douyinpic.com/cover.jpeg"]},
				"bit_rate": [
					{
						"bit_rate": 2500000,
						"play_addr": {
							"width": 1080,
							"height": 1920,
							"url_list": ["https://v26-web.douyinvod.com/playwm/wm.mp4", "https://v26-web.douyinvod.com/clean_1080.mp4"]
						}
					},
					{
						"bit_rate": 1100000,
						"play_addr": {
							"width": 720,
							"height": 1280,
							"url_list": ["https://v26-web.douyinvod.com/clean_720.mp4"]
						}
					}
				]
			}
		}
	}`
	parsed, err := ParseAwemeDetailJSON([]byte(raw), "test")
	if err != nil {
		t.Fatalf("ParseAwemeDetailJSON failed: %v", err)
	}
	if parsed.AwemeID != "7481234567890123456" || parsed.Author != "口播达人" {
		t.Fatalf("unexpected metadata: %+v", parsed)
	}
	if len(parsed.PlayURLs) == 0 || parsed.PlayURLs[0] != "https://v26-web.douyinvod.com/clean_720.mp4" {
		t.Fatalf("expected clean 720p url, got %+v", parsed.PlayURLs)
	}
}

func TestParseSeparatedAudioAndMusic(t *testing.T) {
	raw := `{
		"aweme_detail": {
			"aweme_id": "7489999999999999999",
			"desc": "音画分离测试作品",
			"author": {"nickname": "测试号"},
			"music": {
				"play_url": {"url_list": ["https://sf3-cdn-tos.douyinstatic.com/obj/music_orig.mp3"]}
			},
			"video": {
				"duration": 18000,
				"play_addr": {"url_list": ["https://v26-web.douyinvod.com/merged.mp4"]},
				"bit_rate_audio": [
					{
						"audio_meta": {
							"url_list": {
								"main_url": "https://v26-web.douyinvod.com/dash_audio.m4a"
							}
						}
					}
				]
			}
		}
	}`
	parsed, err := ParseAwemeDetailJSON([]byte(raw), "test")
	if err != nil {
		t.Fatalf("ParseAwemeDetailJSON failed: %v", err)
	}
	if len(parsed.AudioURLs) == 0 || parsed.AudioURLs[0] != "https://v26-web.douyinvod.com/dash_audio.m4a" {
		t.Fatalf("expected dash audio url, got %+v", parsed.AudioURLs)
	}
	if len(parsed.MusicURLs) == 0 || parsed.MusicURLs[0] != "https://sf3-cdn-tos.douyinstatic.com/obj/music_orig.mp3" {
		t.Fatalf("expected music url, got %+v", parsed.MusicURLs)
	}
	if len(parsed.FallbackPlayURLs) == 0 || parsed.FallbackPlayURLs[0] != "https://v26-web.douyinvod.com/merged.mp4" {
		t.Fatalf("expected merged fallback play url, got %+v", parsed.FallbackPlayURLs)
	}
}
