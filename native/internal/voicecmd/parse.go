// Package voicecmd separates Chinese prompt dictation from Canvepp controls.
package voicecmd

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"canvepp/native/internal/companion"
)

type Draft struct {
	Prompt       string
	Params       companion.Params
	Action       string
	ExplicitSize bool
	AppendPrompt bool
}

type ChangeSummary struct {
	PromptChanged, RatioChanged, SizeChanged, CountChanged, QualityChanged bool
}

func ParseChanges(before, after Draft) ChangeSummary {
	a, b := before.Params, after.Params
	// Allow the half-pixel rounding used when resizing along either axis.
	cross := math.Abs(float64(a.Width)*float64(b.Height) - float64(a.Height)*float64(b.Width))
	ratioChanged := cross > float64(max(a.Width, a.Height, b.Width, b.Height))/2
	if min(a.Width, a.Height, b.Width, b.Height) <= 0 {
		ratioChanged = a.Width != b.Width || a.Height != b.Height
	}
	return ChangeSummary{
		PromptChanged: before.Prompt != after.Prompt, RatioChanged: ratioChanged,
		SizeChanged:  a.Width != b.Width || a.Height != b.Height,
		CountChanged: a.Count != b.Count, QualityChanged: a.Quality != b.Quality,
	}
}

const (
	number   = "[0-9零〇一二两三四五六七八九十百千万]+"
	request  = "(?:请|把|将|给我|帮我)*"
	change   = "(?:设置为|改成|改为|调成|调为|换成|设为|变成|度为|为|是|:)?"
	aspect   = "竖屏壁纸|手机壁纸|正方形|方图|方形|横屏|宽屏|横图|横版|横向|竖屏|竖图|竖版|竖向"
	generate = "开始生成|立即生成|直接生成|提交生成|执行生成|现在生成|生成"
	negate   = "(?:先|暂时)?(?:不要|别|不想|不用|不必|不需要|暂不|无需|不)(?:再)?"
)

var (
	ratioPattern   = regexp.MustCompile("^" + request + "(?:画幅|比例)?" + change + "(?:(?:" + aspect + ")" + change + ")?(" + number + ")(?:比上|比|:|/)(" + number + ")")
	formatPattern  = regexp.MustCompile("^" + request + "(?:画幅|比例)?" + change + "(" + aspect + ")")
	sizePattern    = regexp.MustCompile("^" + request + "(?:尺寸|分辨率|像素|宽高)?" + change + "(" + number + ")(?:x|×|乘以|乘|[*])(" + number + ")(?:像素)?")
	presetPattern  = regexp.MustCompile("^" + request + "(?:尺寸|分辨率|像素|宽高)?" + change + "(1080p|[124]k)")
	sidePattern    = regexp.MustCompile("^" + request + "(宽度?|高度?)" + change + "(" + number + ")(?:个?像素)?")
	countPattern   = regexp.MustCompile("^" + request + "(" + generate + "|再来|出图|出|来|画|做)?(" + number + ")张(?:图(?:片)?)?")
	countSetting   = regexp.MustCompile("^" + request + "(?:张数|数量)" + change + "(" + number + ")(?:张(?:图(?:片)?)?)?")
	bareCount      = regexp.MustCompile("^" + request + change + "(" + number + ")张(?:图(?:片)?)?")
	qualityPattern = regexp.MustCompile("^" + request + "(?:质量" + change + "([高中低])|([高中低])(?:画质|质量))")
	holdPattern    = regexp.MustCompile("^" + request + negate + "(?:" + generate + "|再来|出图|出|来|画|做)(?:" + number + "张(?:图(?:片)?)?)?")
	submitPattern  = regexp.MustCompile("^" + request + "(?:" + generate + ")")
)

var formats = map[string][2]int{
	"正方形": {1, 1}, "方图": {1, 1}, "方形": {1, 1},
	"横屏": {16, 9}, "宽屏": {16, 9},
	"横图": {3, 2}, "横版": {3, 2}, "横向": {3, 2},
	"竖屏": {9, 16}, "手机壁纸": {9, 16}, "竖屏壁纸": {9, 16},
	"竖图": {2, 3}, "竖版": {2, 3}, "竖向": {2, 3},
}

var literalCues = []string{"写着", "写上", "标题是", "文字是"}

type instruction struct {
	width, height, count    int
	ratioW, ratioH          int
	preset, quality, action string
	hold                    bool
}

type promptMode uint8

const (
	defaultPrompt promptMode = iota
	appendPrompt
	replacePrompt
	clearPrompt
)

var promptPrefixes = []struct {
	mode promptMode
	cues []string
}{
	{clearPrompt, []string{"清空提示词", "清除提示词", "删掉提示词", "重置提示词"}},
	{replacePrompt, []string{"重写提示词", "重新描述", "提示词改成", "提示词换成"}},
	{appendPrompt, []string{"后面加上", "再加上", "追加", "补充", "加上", "再加"}},
}

func promptEdit(s string) (string, promptMode) {
	for _, group := range promptPrefixes {
		for _, cue := range group.cues {
			if tail, ok := strings.CutPrefix(s, cue); ok {
				tail = strings.TrimSpace(tail)
				if group.mode == appendPrompt {
					tail = strings.TrimSpace(strings.TrimPrefix(tail, "提示词"))
				}
				return strings.TrimLeft(tail, "：: \t"), group.mode
			}
		}
	}
	return s, defaultPrompt
}

// Parse applies recognized controls atomically and preserves the original draft on error.
// The caller can use it for previews, but should only execute actions on final speech.
func Parse(text string, previous Draft, allowQuality bool) (Draft, error) {
	result := previous
	result.Action = "draft"
	var in instruction
	var prompt strings.Builder
	mode := defaultPrompt
	separator := ""
	literalNext := false
	for _, clause := range clauses(text) {
		plain := strings.TrimSpace(clause.text)
		if plain == "" {
			continue
		}
		words := plain
		if !literalNext {
			var edit promptMode
			plain, edit = promptEdit(plain)
			switch {
			case edit == clearPrompt:
				mode = clearPrompt
				prompt.Reset()
			case edit == replacePrompt:
				mode = replacePrompt
				prompt.Reset()
			case edit == appendPrompt && mode == defaultPrompt:
				mode = appendPrompt
			}
			if plain == "" {
				continue
			}
			var err error
			words, in, err = separate(plain, in)
			if err != nil {
				return previous, err
			}
		}
		literalNext = false
		for _, cue := range literalCues {
			if strings.HasSuffix(strings.TrimRight(plain, " ：:\t"), cue) {
				literalNext = true
				break
			}
		}
		if words != "" {
			if prompt.Len() > 0 {
				prompt.WriteString(separator)
			}
			prompt.WriteString(words)
			separator = clause.after
		}
	}
	if mode == clearPrompt {
		result.Prompt = ""
	}
	if prompt.Len() > 0 {
		result.Prompt = prompt.String()
		base := strings.TrimSpace(previous.Prompt)
		if base != "" && (mode == appendPrompt || mode == defaultPrompt && previous.AppendPrompt) {
			last, _ := utf8.DecodeLastRuneInString(base)
			first, _ := utf8.DecodeRuneInString(result.Prompt)
			if !strings.ContainsRune("，,。；;！？!?：:、", last) && !strings.ContainsRune("，,。；;！？!?：:、", first) {
				base += "，"
			}
			result.Prompt = base + result.Prompt
		}
	}
	if !in.hold && in.action != "" {
		result.Action = in.action
	}
	result.ExplicitSize = previous.ExplicitSize || in.width != 0 || in.height != 0 || in.ratioW != 0 || in.preset != ""
	p := &result.Params
	if p.Width == 0 {
		p.Width = 1024
	}
	if p.Height == 0 {
		p.Height = 1024
	}
	if p.Count == 0 {
		p.Count = 1
	}
	if err := applySize(p, in); err != nil {
		return previous, err
	}
	if in.count != 0 {
		p.Count = in.count
	}
	if in.quality != "" {
		if !allowQuality {
			return previous, fmt.Errorf("当前桌面生成方式不支持指定质量")
		}
		p.Quality = in.quality
	}
	return result, nil
}

func applySize(p *companion.Params, in instruction) error {
	rw, rh := in.ratioW, in.ratioH
	if rw == 0 && in.preset != "" {
		rw, rh = p.Width, p.Height
	}
	if in.preset == "1080p" {
		p.Width, p.Height = 1920, 1080
		if rw < rh {
			p.Width, p.Height = 1080, 1920
		}
		// This preset has a fixed 16:9 or 9:16 raster.
		rw, rh = p.Width, p.Height
	} else if in.preset != "" {
		edge := int(in.preset[0]-'0') * 1024
		long := float64(max(rw, rh))
		p.Width = int(math.Round(float64(edge*rw) / long))
		p.Height = int(math.Round(float64(edge*rh) / long))
	}
	if in.width != 0 {
		p.Width = in.width
	}
	if in.height != 0 {
		p.Height = in.height
	}
	if rw > 0 && rh > 0 {
		scale := float64(rh) / float64(rw)
		switch {
		case in.width != 0 && in.height != 0:
			if math.Abs(float64(p.Height)-float64(p.Width)*scale) > 1 {
				return fmt.Errorf("口述的宽高与比例不一致")
			}
		case in.height != 0:
			p.Width = int(math.Round(float64(p.Height) / scale))
		case in.width != 0 || in.preset == "":
			p.Height = int(math.Round(float64(p.Width) * scale))
		}
	}
	if p.Width < 64 || p.Width > 8192 || p.Height < 64 || p.Height > 8192 {
		return fmt.Errorf("宽和高须在 64 到 8192 像素之间")
	}
	return nil
}

type clause struct{ text, after string }

var quotePairs = map[rune]rune{'“': '”', '‘': '’', '「': '」', '『': '』', '"': '"'}

func clauses(s string) []clause {
	var out []clause
	start := 0
	var quote rune
	for i, r := range s {
		if quote != 0 {
			if r == quote {
				quote = 0
			}
			continue
		}
		if end, ok := quotePairs[r]; ok {
			quote = end
			continue
		}
		if strings.ContainsRune("，,。；;！？!?\n", r) {
			out = append(out, clause{s[start:i], string(r)})
			start = i + len(string(r))
		}
	}
	return append(out, clause{s[start:], ""})
}

func separate(s string, before instruction) (string, instruction, error) {
	for _, marker := range []string{"提示词是", "提示词为", "提示词：", "提示词:"} {
		if literal, ok := strings.CutPrefix(s, marker); ok {
			return strings.TrimSpace(literal), before, nil
		}
	}
	// Dictation may omit punctuation. Only a complete control suffix can be
	// removed, and any unquoted sign or title text takes the rest of its clause.
	var quote rune
	var previous rune
	for i, r := range s {
		last := previous
		previous = r
		if quote != 0 {
			if r == quote {
				quote = 0
			}
			continue
		}
		if end, ok := quotePairs[r]; ok {
			quote = end
			continue
		}
		tail := s[i:]
		for _, cue := range literalCues {
			if literal, ok := strings.CutPrefix(tail, cue); ok {
				first, _ := utf8.DecodeRuneInString(strings.TrimLeft(literal, " ：:\t"))
				if quotePairs[first] == 0 {
					return s, before, nil
				}
			}
		}
		if i != 0 && !strings.ContainsRune("请把将给帮改调换设变横竖宽高比张质生成分尺出正方手再来画做像数量不别暂先无立直提现执开在桌定", r) && !numberRune(r) {
			continue
		}
		if numberRune(r) && (numberRune(last) || strings.ContainsRune(":：比×乘xX/.-", last) && last != 0) {
			continue
		}
		if updated, ok, err := controls(tail, before); ok || err != nil {
			return strings.TrimSpace(s[:i]), updated, err
		}
	}
	return s, before, nil
}

func numberRune(r rune) bool {
	return r >= '0' && r <= '9' || r >= '０' && r <= '９' || strings.ContainsRune("零〇一二两三四五六七八九十百千万", r)
}

func controls(raw string, in instruction) (instruction, bool, error) {
	var invalid error
	s := normalizeControls(raw)
	for s != "" {
		switch strings.TrimPrefix(s, "请") {
		case "定位", "定位这张", "在电脑上定位这张", "在桌面定位这张", "桌面定位":
			in.action = "focus"
			return in, true, invalid
		case "只填参数", "只存草稿":
			in.hold = true
			return in, true, invalid
		}
		switch {
		case holdPattern.MatchString(s):
			match := holdPattern.FindString(s)
			in.hold = true
			s = strings.TrimSpace(s[len(match):])
		default:
			token, err := readControl(s, &in)
			if token == "" {
				return in, false, nil
			}
			if err != nil {
				invalid = err
			}
			s = strings.TrimSpace(s[len(token):])
		}
	}
	return in, true, invalid
}

func normalizeControls(raw string) string {
	var normalized strings.Builder
	var previous rune
	space := false
	for _, r := range raw {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		// Keep the boundary in “16:9 2K” so the ratio cannot consume the 2.
		if space && numberRune(previous) && numberRune(r) {
			normalized.WriteByte(' ')
		}
		space, previous = false, r
		switch {
		case r >= '０' && r <= '９':
			r = r - '０' + '0'
		case r == '：':
			r = ':'
		case r == 'Ｘ' || r == 'ｘ':
			r = 'x'
		}
		normalized.WriteRune(unicode.ToLower(r))
	}
	return normalized.String()
}

func readControl(s string, in *instruction) (string, error) {
	if m := ratioPattern.FindStringSubmatch(s); m != nil {
		w, h := integer(m[1]), integer(m[2])
		if min(w, h) < 1 || max(w, h) > 8192 {
			return m[0], fmt.Errorf("无法使用这个画幅比例")
		}
		in.ratioW, in.ratioH = w, h
		return m[0], nil
	}
	if m := formatPattern.FindStringSubmatch(s); m != nil {
		ratio := formats[m[1]]
		in.ratioW, in.ratioH = ratio[0], ratio[1]
		return m[0], nil
	}
	if m := sizePattern.FindStringSubmatch(s); m != nil {
		in.width, in.height = integer(m[1]), integer(m[2])
		return m[0], checkSides(in.width, in.height)
	}
	if m := presetPattern.FindStringSubmatch(s); m != nil {
		in.preset = m[1]
		return m[0], nil
	}
	if m := sidePattern.FindStringSubmatch(s); m != nil {
		v := integer(m[2])
		if strings.HasPrefix(m[1], "宽") {
			in.width = v
		} else {
			in.height = v
		}
		return m[0], checkSides(v, v)
	}
	if m := countPattern.FindStringSubmatch(s); m != nil {
		if m[1] != "" {
			in.action = "generate"
		}
		return m[0], setCount(in, m[2])
	}
	for _, pattern := range []*regexp.Regexp{countSetting, bareCount} {
		if m := pattern.FindStringSubmatch(s); m != nil {
			return m[0], setCount(in, m[1])
		}
	}
	if token := submitPattern.FindString(s); token != "" {
		in.action = "generate"
		return token, nil
	}
	if m := qualityPattern.FindStringSubmatch(s); m != nil {
		in.quality = map[string]string{"高": "high", "中": "medium", "低": "low"}[m[1]+m[2]]
		return m[0], nil
	}
	return "", nil
}

func checkSides(w, h int) error {
	if min(w, h) < 64 || max(w, h) > 8192 {
		return fmt.Errorf("宽和高须在 64 到 8192 像素之间")
	}
	return nil
}

func setCount(in *instruction, value string) error {
	in.count = integer(value)
	if in.count < 1 || in.count > 4 {
		return fmt.Errorf("每次可生成 1 到 4 张")
	}
	return nil
}

func integer(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	digits := map[rune]int{'零': 0, '一': 1, '二': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}
	units := map[rune]int{'十': 10, '百': 100, '千': 1000, '万': 10000}
	total, pending, previousUnit := 0, 0, 100000
	tailDigits := 0
	for _, r := range s {
		if r == '两' {
			r = '二'
		}
		if r == '〇' {
			r = '零'
		}
		if unit := units[r]; unit != 0 {
			if unit >= previousUnit {
				return -1
			}
			if pending == 0 {
				if total != 0 || unit != 10 {
					return -1
				}
				pending = 1
			}
			total += pending * unit
			pending, previousUnit = 0, unit
			tailDigits = 0
		} else {
			digit, ok := digits[r]
			if r >= '0' && r <= '9' {
				digit, ok = int(r-'0'), true
			}
			if !ok {
				return -1
			}
			tailDigits++
			pending = pending*10 + digit
			if pending > 100000 {
				return -1
			}
		}
	}
	// “一千五” denotes 1500; “一千零五” explicitly denotes 1005.
	if total != 0 && previousUnit >= 100 && tailDigits == 1 {
		pending *= previousUnit / 10
	}
	return total + pending
}
