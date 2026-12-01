package main

import (
	"slices"
	"strings"

	"canvepp/native/internal/companion"
	"canvepp/native/internal/voicecmd"
)

type speechCapture struct {
	board        *boardSession
	base         voicecmd.Draft
	target       selectionTarget
	allowQuality bool
	last         string
	parsed       bool
	stopping     bool
}

func findNode(board *companion.Board, id string) (companion.Node, bool) {
	if board != nil {
		for _, node := range board.Nodes {
			if node.ID == id {
				return node, true
			}
		}
	}
	return companion.Node{}, false
}

func hasStaleReference(board *companion.Board, refs []companion.Reference) bool {
	for _, ref := range refs {
		if node, ok := findNode(board, ref.NodeID); !ok || node.AssetVersionID != ref.AssetVersionID {
			return true
		}
	}
	return false
}

func (s *boardSession) selectedTarget() selectionTarget {
	refs := s.selection.Get()
	id := s.inspection.Get()
	if id == "" && len(refs) > 0 {
		id = refs[len(refs)-1].NodeID
	}
	return selectionTarget{NodeID: id, References: refs}
}

func (s *boardSession) draftTarget() selectionTarget {
	if target := s.draft.Get().Target; target != nil {
		return *target
	}
	return s.selectedTarget()
}

func (s *boardSession) draftForTarget(target selectionTarget) draft {
	d := s.draft.GetUntracked()
	if old := d.Target; d.AutoPixels && old != nil && (old.NodeID != target.NodeID || !slices.Equal(old.References, target.References)) {
		if board := s.board.GetUntracked(); board != nil {
			p := targetDefaults(board, target)
			d.Width, d.Height = numberText(p.Width), numberText(p.Height)
		}
	}
	return d
}

func (a *phone) replaceReferences(s *boardSession) {
	if a.capture != nil {
		return
	}
	target := s.selectedTarget()
	target.References = slices.Clone(target.References)
	d := s.draftForTarget(target)
	d.Target = &target
	s.message.Set("")
	a.setDraft(s, d)
	a.scheduleThumbnails()
}

func (a *phone) microphone(s *boardSession) {
	if a.capture != nil {
		a.finishSpeech()
		return
	}
	target := s.selectedTarget()
	if a.composing.GetUntracked() {
		target = s.draftTarget()
	}
	a.startCapture(s, target)
}

func (a *phone) startCapture(s *boardSession, target selectionTarget) {
	board := s.board.GetUntracked()
	if board == nil {
		s.message.Set("载入电脑画布后可以录音。")
		return
	}
	a.cx.DismissKeyboard()
	d := s.draftForTarget(target)
	target.References = slices.Clone(target.References)
	c := &speechCapture{board: s, base: voicecmd.Draft{Prompt: d.Prompt, Params: d.params(), ExplicitSize: !d.AutoPixels}, target: target, allowQuality: board.QualitySelectable}
	a.capture = c
	a.speech.Set("正在录音")
	s.message.Set("")
	err := startSpeech(func(text string, final bool) {
		a.cx.Post(func() { a.speechText(c, text, final) })
	}, func(err error) {
		a.cx.Post(func() {
			if a.capture == c {
				a.preserveSpeech(c, err.Error())
			}
		})
	})
	if err != nil {
		a.preserveSpeech(c, err.Error())
	}
}

func (a *phone) finishSpeech() {
	if c := a.capture; c != nil && !c.stopping {
		c.stopping = true
		a.speech.Set("正在转写…")
		stopSpeech()
	}
}

func (a *phone) speechText(c *speechCapture, text string, final bool) {
	if a.capture != c {
		return
	}
	if strings.TrimSpace(text) == "" {
		if final {
			a.preserveSpeech(c, "未识别到完整语句，已有草稿已保留。")
		}
		return
	}
	result, err := voicecmd.Parse(text, c.base, c.allowQuality)
	c.last, c.parsed = text, err == nil
	if err == nil {
		d := c.board.draft.GetUntracked().withParams(result.Params)
		d.Prompt, d.Target, d.AutoPixels = result.Prompt, &c.target, !result.ExplicitSize
		a.setDraft(c.board, d)
		a.scheduleThumbnails()
	}
	if !final {
		return
	}
	if err != nil {
		a.preserveSpeech(c, err.Error()+"。已保留转写，可继续编辑。")
		return
	}
	a.capture = nil
	a.speech.Set("")
	switch result.Action {
	case "generate":
		a.submit(c.board, c.target)
	case "focus":
		a.focusDesktop(c.board, c.target.NodeID)
	default:
		a.composing.Set(true)
	}
}

func (a *phone) preserveSpeech(c *speechCapture, message string) {
	a.capture = nil
	a.speech.Set("")
	cancelSpeech()
	if c.last != "" && !c.parsed {
		d := c.board.draft.GetUntracked()
		if base := strings.TrimSpace(c.base.Prompt); base != "" {
			d.Prompt = base + "\n" + strings.TrimSpace(c.last)
		} else {
			d.Prompt = strings.TrimSpace(c.last)
		}
		d.Target = &c.target
		a.setDraft(c.board, d)
	}
	c.board.message.Set(message)
	if a.foreground {
		a.composing.Set(true)
	}
}
