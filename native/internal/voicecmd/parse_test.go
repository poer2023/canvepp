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

func TestNaturalParameters(t *testing.T) {
	before := Draft{Prompt: "玻璃瓶", Params: companion.Params{Width: 1152, Height: 1024, Count: 1}}
	for _, tc := range []struct {
		say, prompt          string
		width, height, count int
		generate             bool
	}{
		{"把画幅改成 16:9", "玻璃瓶", 1152, 648, 1, false},
		{"比例调成三比二", "玻璃瓶", 1152, 768, 1, false},
		{"换成 9 比 16", "玻璃瓶", 1152, 2048, 1, false},
		{"横版 3:2", "玻璃瓶", 1152, 768, 1, false},
		{"横版改成三比二", "玻璃瓶", 1152, 768, 1, false},
		{"竖版 2:3", "玻璃瓶", 1152, 1728, 1, false},
		{"竖屏 4:3", "玻璃瓶", 1152, 864, 1, false},
		{"3:4", "玻璃瓶", 1152, 1536, 1, false},
		{"1:1", "玻璃瓶", 1152, 1152, 1, false},
		{"将画幅设为正方形", "玻璃瓶", 1152, 1152, 1, false},
		{"方图", "玻璃瓶", 1152, 1152, 1, false},
		{"方形", "玻璃瓶", 1152, 1152, 1, false},
		{"横屏", "玻璃瓶", 1152, 648, 1, false},
		{"宽屏", "玻璃瓶", 1152, 648, 1, false},
		{"横图", "玻璃瓶", 1152, 768, 1, false},
		{"横版", "玻璃瓶", 1152, 768, 1, false},
		{"横向", "玻璃瓶", 1152, 768, 1, false},
		{"竖屏", "玻璃瓶", 1152, 2048, 1, false},
		{"手机壁纸", "玻璃瓶", 1152, 2048, 1, false},
		{"竖屏壁纸", "玻璃瓶", 1152, 2048, 1, false},
		{"竖图", "玻璃瓶", 1152, 1728, 1, false},
		{"竖版", "玻璃瓶", 1152, 1728, 1, false},
		{"竖向", "玻璃瓶", 1152, 1728, 1, false},
		{"1536×1024", "玻璃瓶", 1536, 1024, 1, false},
		{"把宽改成 1536", "玻璃瓶", 1536, 1024, 1, false},
		{"宽度调成 1920 高 1080", "玻璃瓶", 1920, 1080, 1, false},
		{"高度设为 2048", "玻璃瓶", 1152, 2048, 1, false},
		{"分辨率 1920x1080", "玻璃瓶", 1920, 1080, 1, false},
		{"宽高设置为 1920×1080", "玻璃瓶", 1920, 1080, 1, false},
		{"像素调为1K", "玻璃瓶", 1024, 910, 1, false},
		{"2K 画幅 16:9", "玻璃瓶", 2048, 1152, 1, false},
		{"画幅 16:9 2k", "玻璃瓶", 2048, 1152, 1, false},
		{"2K 3:2", "玻璃瓶", 2048, 1365, 1, false},
		{"2K 1:1", "玻璃瓶", 2048, 2048, 1, false},
		{"2K 9:16", "玻璃瓶", 1152, 2048, 1, false},
		{"竖向 4K", "玻璃瓶", 2731, 4096, 1, false},
		{"1080P", "玻璃瓶", 1920, 1080, 1, false},
		{"1080p 竖屏", "玻璃瓶", 1080, 1920, 1, false},
		{"极简玻璃香水瓶把画幅改成16比9宽1920来2张", "极简玻璃香水瓶", 1920, 1080, 2, true},
		{"清晨海边日出2K竖屏", "清晨海边日出", 1152, 2048, 1, false},
		{"香水瓶上写着「横版 3:2，来两张」2K竖屏", "香水瓶上写着「横版 3:2，来两张」", 1152, 2048, 1, false},
		{"标牌文字是画幅16比9生成两张", "标牌文字是画幅16比9生成两张", 1152, 1024, 1, false},
		{"海报标题是现在生成", "海报标题是现在生成", 1152, 1024, 1, false},
		{"海报标题是，生成两张，2K竖屏", "海报标题是，生成两张", 1152, 2048, 1, false},
		{"画幅16:9宽1536高1024", "玻璃瓶", 0, 0, 0, false},
	} {
		t.Run(tc.say, func(t *testing.T) {
			got, err := Parse(tc.say, before, false)
			if tc.width == 0 {
				if err == nil || got != before {
					t.Fatalf("contradictory size should preserve the draft: %+v (%v)", got, err)
				}
				return
			}
			action := "draft"
			if tc.generate {
				action = "generate"
			}
			want := Draft{Prompt: tc.prompt, Action: action,
				Params:       companion.Params{Width: tc.width, Height: tc.height, Count: tc.count},
				ExplicitSize: tc.width != before.Params.Width || tc.height != before.Params.Height}
			if err != nil || got != want {
				t.Fatalf("got %+v (%v), want %+v", got, err, want)
			}
		})
	}
	portrait := before
	portrait.Params.Width, portrait.Params.Height = 1024, 1536
	got, err := Parse("1080p", portrait, false)
	if err != nil || got.Params.Width != 1080 || got.Params.Height != 1920 {
		t.Errorf("1080p should inherit the portrait orientation: %+v (%v)", got, err)
	}
}

func TestCountsAndSubmit(t *testing.T) {
	for _, tt := range []struct {
		say, action string
		count       int
	}{
		{"生成两张", "generate", 2}, {"生成 2 张图", "generate", 2},
		{"出两张", "generate", 2}, {"出图三张", "generate", 3},
		{"来两张", "generate", 2}, {"再来三张", "generate", 3},
		{"画四张", "generate", 4}, {"帮我生成 2 张", "generate", 2}, {"给我出三张", "generate", 3},
		{"把张数改成 4 张", "draft", 4}, {"张数调成 3", "draft", 3}, {"数量改成 2", "draft", 2},
		{"改成 3 张", "draft", 3}, {"2 张图", "draft", 2}, {"三张", "draft", 3},
		{"生成", "generate", 1}, {"开始生成", "generate", 1}, {"立即生成", "generate", 1},
		{"直接生成", "generate", 1}, {"提交生成", "generate", 1}, {"执行生成", "generate", 1},
		{"现在生成", "generate", 1}, {"现在生成画幅3:2", "generate", 1},
		{"先别出四张，数量改为2", "draft", 2}, {"先不用现在生成", "draft", 1},
	} {
		got, err := Parse(tt.say, Draft{Prompt: "玻璃瓶"}, false)
		if err != nil || got.Prompt != "玻璃瓶" || got.Params.Count != tt.count || got.Action != tt.action {
			t.Errorf("%q: %+v (%v)", tt.say, got, err)
		}
	}
}

func TestPromptEdits(t *testing.T) {
	for _, tt := range []struct {
		say, prompt string
		appendMode  bool
	}{
		{"晨光与薄雾", "晨光与薄雾", false},
		{"晨光与薄雾", "玻璃瓶，晨光与薄雾", true},
		{"追加晨光", "玻璃瓶，晨光", false},
		{"补充提示词：晨光", "玻璃瓶，晨光", false},
		{"加上晨光", "玻璃瓶，晨光", false},
		{"再加上晨光", "玻璃瓶，晨光", false},
		{"再加晨光", "玻璃瓶，晨光", false},
		{"后面加上晨光，画幅3:2", "玻璃瓶，晨光", false},
		{"重写提示词：晨光", "晨光", true},
		{"重新描述晨光", "晨光", true},
		{"提示词改成晨光", "晨光", true},
		{"提示词换成晨光", "晨光", true},
		{"清空提示词", "", true},
		{"清除提示词", "", true},
		{"删掉提示词，晨光", "晨光", true},
		{"重置提示词晨光", "晨光", true},
		{"画幅3:2", "玻璃瓶", true},
	} {
		got, err := Parse(tt.say, Draft{Prompt: "玻璃瓶", AppendPrompt: tt.appendMode}, false)
		if err != nil || got.Prompt != tt.prompt || got.Action != "draft" {
			t.Errorf("%q: %+v (%v)", tt.say, got, err)
		}
	}
	got, err := Parse("补充提示词，晨光", Draft{Prompt: "玻璃瓶。"}, false)
	if err != nil || got.Prompt != "玻璃瓶。晨光" {
		t.Errorf("appending after punctuation: %+v (%v)", got, err)
	}
}

func TestParseChanges(t *testing.T) {
	before := Draft{Prompt: "玻璃瓶", Params: companion.Params{Width: 1536, Height: 1024, Count: 1, Quality: "low"}}
	for _, tc := range []struct {
		say  string
		want ChangeSummary
	}{
		{"", ChangeSummary{}},
		{"2K", ChangeSummary{SizeChanged: true}},
		{"画幅16:9", ChangeSummary{RatioChanged: true, SizeChanged: true}},
		{"两张", ChangeSummary{CountChanged: true}},
		{"质量高", ChangeSummary{QualityChanged: true}},
		{"清空提示词", ChangeSummary{PromptChanged: true}},
		{"现在生成", ChangeSummary{}},
		{"晨光，2K竖屏，生成两张，质量中", ChangeSummary{true, true, true, true, true}},
	} {
		d, err := Parse(tc.say, before, true)
		if got := ParseChanges(before, d); err != nil || got != tc.want {
			t.Errorf("%q: got %+v (%v), want %+v", tc.say, got, err, tc.want)
		}
	}
}
