package service

import "testing"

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
