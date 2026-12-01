// Package voicecmd extracts Canvepp controls from a final Chinese transcript.
package voicecmd

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"canvepp/native/internal/companion"
)

type Draft struct {
	Prompt       string
	Params       companion.Params
	Action       string
	ExplicitSize bool
}

const number = "[0-9零〇一二两三四五六七八九十百千万]+"

var (
	ratioPattern   = regexp.MustCompile("^(?:横版|横向|竖版|竖向|画幅|比例)?(?:改成|设为|为)?(" + number + ")(?:比|:|/|比上)(" + number + ")")
	sizePattern    = regexp.MustCompile("^(?:尺寸|分辨率|像素)?(?:改成|设为|为)?(" + number + ")(?:x|×|乘以|乘|[*])(" + number + ")(?:像素)?")
	sidePattern    = regexp.MustCompile("^(宽度?|高度?)(?:改成|设为|度为|为|是)?(" + number + ")(?:个?像素)?")
	countPattern   = regexp.MustCompile("^(生成|出图|出|做|张数改成|数量改成|改成|改为|张数为|数量为|张数|数量)?(" + number + ")张")
	qualityPattern = regexp.MustCompile("^(?:质量(?:改成|改为|设为|为)?([高中低])|([高中低])(?:画质|质量))")
	holdPattern    = regexp.MustCompile("(?:请)?(?:先)?(?:不要|别|不想|不用|不|暂不|无需)(?:再|开始)?生成(?:" + number + "张)?$")
)

type instruction struct {
	width, height, count int
	ratioW, ratioH       int
	quality, action      string
}

// Parse preserves literal prompt clauses and applies only recognized controls.
// An unfinished utterance is a draft. Call only for final speech when executing an action.
func Parse(text string, previous Draft, allowQuality bool) (Draft, error) {
	result := previous
	result.Action = "draft"
	var in instruction
	var prompt strings.Builder
	separator := ""
	for _, clause := range clauses(text) {
		plain := strings.TrimSpace(clause.text)
		if plain == "" {
			continue
		}
		words, next, err := separate(plain, in)
		if err != nil {
			return previous, err
		}
		in = next
		if words != "" {
			if prompt.Len() > 0 {
				prompt.WriteString(separator)
			}
			prompt.WriteString(words)
			separator = clause.after
		}
	}
	if prompt.Len() > 0 {
		result.Prompt = prompt.String()
	}
	if in.action != "" {
		result.Action = in.action
	}
	result.ExplicitSize = previous.ExplicitSize || in.width != 0 || in.height != 0 || in.ratioW != 0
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
	if in.width != 0 {
		p.Width = in.width
	}
	if in.height != 0 {
		p.Height = in.height
	}
	if in.ratioW != 0 {
		scale := float64(in.ratioH) / float64(in.ratioW)
		switch {
		case in.width != 0 && in.height != 0:
			if math.Abs(float64(p.Height)-float64(p.Width)*scale) > 1 {
				return previous, fmt.Errorf("口述的宽高与比例不一致")
			}
		case in.height != 0:
			p.Width = int(math.Round(float64(p.Height) / scale))
		default:
			p.Height = int(math.Round(float64(p.Width) * scale))
		}
	}
	if p.Width < 64 || p.Width > 8192 || p.Height < 64 || p.Height > 8192 {
		return previous, fmt.Errorf("宽和高须在 64 到 8192 像素之间")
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

type clause struct{ text, after string }

func clauses(s string) []clause {
	var out []clause
	start := 0
	var quote rune
	pairs := map[rune]rune{'“': '”', '‘': '’', '「': '」', '『': '』', '"': '"'}
	for i, r := range s {
		if quote != 0 {
			if r == quote {
				quote = 0
			}
			continue
		}
		if end, ok := pairs[r]; ok {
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
	if updated, ok, err := controls(s, before); ok || err != nil {
		return "", updated, err
	}
	// Dictation may omit punctuation. Accept only a complete control suffix, outside quoted text.
	if strings.ContainsAny(s, "“”‘’「」『』\"") || strings.Contains(s, "写着") || strings.Contains(s, "写上") || strings.Contains(s, "标题是") || strings.Contains(s, "文字是") {
		return s, before, nil
	}
	if match := holdPattern.FindStringIndex(s); match != nil {
		before.action = "draft"
		return strings.TrimSpace(s[:match[0]]), before, nil
	}
	for i, r := range s {
		if i == 0 || !strings.ContainsRune("横竖宽高比张质生成分尺出", r) {
			continue
		}
		if updated, ok, err := controls(s[i:], before); ok || err != nil {
			return strings.TrimSpace(s[:i]), updated, err
		}
	}
	return s, before, nil
}

func controls(raw string, in instruction) (instruction, bool, error) {
	var invalid error
	s := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		if r >= '０' && r <= '９' {
			return r - '０' + '0'
		}
		switch r {
		case '：':
			return ':'
		case 'X', 'Ｘ', 'ｘ':
			return 'x'
		}
		return r
	}, raw)
	s = strings.TrimPrefix(s, "请")
	for s != "" {
		switch s {
		case "生成", "开始生成", "立即生成", "提交生成", "执行生成":
			in.action = "generate"
			return in, true, invalid
		case "定位", "定位这张", "在电脑上定位这张", "在桌面定位这张", "桌面定位":
			in.action = "focus"
			return in, true, invalid
		case "先不生成", "不要生成", "不生成", "只填参数", "只存草稿":
			in.action = "draft"
			return in, true, invalid
		}
		if m := ratioPattern.FindStringSubmatch(s); m != nil {
			w, h := integer(m[1]), integer(m[2])
			if w < 1 || h < 1 || w > 8192 || h > 8192 {
				invalid = fmt.Errorf("无法使用这个画幅比例")
			}
			in.ratioW, in.ratioH = w, h
			s = s[len(m[0]):]
			continue
		}
		if m := sizePattern.FindStringSubmatch(s); m != nil {
			w, h := integer(m[1]), integer(m[2])
			if w < 64 || w > 8192 || h < 64 || h > 8192 {
				invalid = fmt.Errorf("宽和高须在 64 到 8192 像素之间")
			}
			in.width, in.height = w, h
			s = s[len(m[0]):]
			continue
		}
		if m := sidePattern.FindStringSubmatch(s); m != nil {
			v := integer(m[2])
			if v < 64 || v > 8192 {
				invalid = fmt.Errorf("宽和高须在 64 到 8192 像素之间")
			}
			if strings.HasPrefix(m[1], "宽") {
				in.width = v
			} else {
				in.height = v
			}
			s = s[len(m[0]):]
			continue
		}
		if m := countPattern.FindStringSubmatch(s); m != nil {
			v := integer(m[2])
			if v < 1 || v > 4 {
				invalid = fmt.Errorf("每次可生成 1 到 4 张")
			}
			in.count = v
			switch m[1] {
			case "生成", "出图", "出", "做":
				in.action = "generate"
			}
			s = s[len(m[0]):]
			continue
		}
		if m := qualityPattern.FindStringSubmatch(s); m != nil {
			in.quality = map[string]string{"高": "high", "中": "medium", "低": "low"}[m[1]+m[2]]
			s = s[len(m[0]):]
			continue
		}
		return in, false, nil
	}
	return in, true, invalid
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
