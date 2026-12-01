package voicecmd

import (
	"testing"

	"canvepp/native/internal/companion"
)

func TestParseSpokenRequest(t *testing.T) {
	before := Draft{Prompt: "旧提示", Params: companion.Params{Width: 1024, Height: 1024, Count: 1}}
	for _, tt := range []struct {
		text, prompt, action string
		width, height, count int
	}{
		{"保留瓶身，把背景换成雾蓝色。横版三比二，宽一千五百三十六，生成两张", "保留瓶身，把背景换成雾蓝色", "generate", 1536, 1024, 2},
		{"保留瓶身横版三比二宽一五三六生成两张", "保留瓶身", "generate", 1536, 1024, 2},
		{"三比四，高两千零四十八，改成三张", "旧提示", "draft", 1536, 2048, 3},
		{"1536×1024，开始生成", "旧提示", "generate", 1536, 1024, 1},
		{"画两个杯子，海报上写着“生成两张”", "画两个杯子，海报上写着“生成两张”", "draft", 1024, 1024, 1},
		{"画一栋高三米的小屋，生成一张", "画一栋高三米的小屋", "generate", 1024, 1024, 1},
		{"提示词是生成两张", "生成两张", "draft", 1024, 1024, 1},
		{"不要生成两张，改成一张", "旧提示", "draft", 1024, 1024, 1},
		{"保留标签先不要生成两张", "保留标签", "draft", 1024, 1024, 1},
		{"不要生成文字", "不要生成文字", "draft", 1024, 1024, 1},
		{"宽一千五，高一千零五", "旧提示", "draft", 1500, 1005, 1},
		{"在电脑上定位这张", "旧提示", "focus", 1024, 1024, 1},
	} {
		d, err := Parse(tt.text, before, true)
		if err != nil || d.Prompt != tt.prompt || d.Action != tt.action || d.Params.Width != tt.width || d.Params.Height != tt.height || d.Params.Count != tt.count {
			t.Errorf("%s: got %+v (%v)", tt.text, d, err)
		}
	}
	for _, s := range []string{"生成五张", "宽十", "比例三比零", "尺寸1536乘1024，比例一比一", "高质量"} {
		if got, err := Parse(s, before, false); err == nil || got != before {
			t.Errorf("invalid %q changed draft: %+v (%v)", s, got, err)
		}
	}
	explicit, err := Parse("一比一", before, true)
	if err != nil || !explicit.ExplicitSize || explicit.Params != before.Params {
		t.Fatalf("speaking the current ratio should keep it for later edits: %+v (%v)", explicit, err)
	}
	for _, d := range []Draft{before, explicit} {
		next, err := Parse("背景换成雾蓝色", d, true)
		if err != nil || next.ExplicitSize != d.ExplicitSize {
			t.Fatalf("a prompt edit changed the size preference: %+v (%v)", next, err)
		}
	}
}
