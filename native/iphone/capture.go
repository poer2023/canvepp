package main

import (
	"slices"
	"strings"

	"canvepp/native/internal/companion"
	"canvepp/native/internal/voicecmd"
	"github.com/nsgo-dev/nsgo/core"
)

type speechCapture struct {
	board        *boardSession
	base         voicecmd.Draft
	target       selectionTarget
	allowQuality bool
	last         string
	stopping     bool
	sendOnFinish bool
	exit         speechDisplay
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
	return s.selectedTarget()
}

func (a *phone) microphone(s *boardSession) {
	if a.capture != nil {
		a.finishSpeech()
		return
	}
	a.startCapture(s, s.selectedTarget())
}

func (a *phone) startCapture(s *boardSession, target selectionTarget) {
	a.startSpeechCapture(s, target, false)
}

func (a *phone) startSpeechCapture(s *boardSession, target selectionTarget, fromHold bool) {
	if a.capture != nil {
		return
	}
	board := s.board.GetUntracked()
	if board == nil {
		a.haptic(core.HapticError)
		s.message.Set("载入电脑画布后可以录音。")
		return
	}
	a.cx.DismissKeyboard()
	d := s.draft.GetUntracked()
	target.References = slices.Clone(target.References)
	c := &speechCapture{board: s, base: voicecmd.Draft{Prompt: d.Prompt, Params: d.params(), ExplicitSize: !d.AutoPixels}, target: target, allowQuality: board.QualitySelectable}
	a.capture = c
	if !fromHold {
		a.haptic(core.HapticMedium)
	}
	a.transcript.Set("")
	a.holdingNode.Set("")
	a.closeComposer()
	a.recording.Set(true)
	a.speech.Set("")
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
		a.haptic(core.HapticLight)
		c.stopping = true
		a.speech.Set("正在转写…")
		stopSpeech()
	}
}

func (a *phone) speechText(c *speechCapture, text string, final bool) {
	if a.capture != c {
		return
	}
	trimmed := strings.TrimSpace(text)
	a.transcript.Set(trimmed)
	if trimmed == "" {
		if final {
			a.preserveSpeech(c, "未识别到完整语句，已有草稿已保留。")
		}
		return
	}
	c.last = trimmed
	if !final {
		return
	}
	result, err := c.parse(trimmed)
	if err != nil {
		a.preserveSpeech(c, err.Error()+"。已保留转写，可继续编辑。")
		return
	}
	a.saveSpeechDraft(c, result)
	a.resetSpeechUI()
	switch {
	case result.Action == "focus":
		a.focusDesktop(c.board, c.target.NodeID)
	case result.Action == "generate" || c.sendOnFinish && strings.TrimSpace(result.Prompt) != "":
		if !a.sendDraft(c.board, c.target) {
			a.openComposer()
		}
	default:
		a.openComposer()
	}
}

func (c *speechCapture) parse(text string) (voicecmd.Draft, error) {
	base := c.base
	base.AppendPrompt = true
	return voicecmd.Parse(text, base, c.allowQuality)
}

func (a *phone) saveSpeechDraft(c *speechCapture, result voicecmd.Draft) {
	d := c.board.draft.GetUntracked().withParams(result.Params)
	d.Prompt, d.AutoPixels = result.Prompt, !result.ExplicitSize
	a.setDraft(c.board, d)
	a.scheduleThumbnails()
}

func (a *phone) resetSpeechUI() {
	if c := a.capture; c != nil {
		c.exit = speechDisplay{a.transcript.GetUntracked(), a.speech.GetUntracked(), a.paramsOpen.GetUntracked()}
	}
	a.capture = nil
	a.paramsOpen.Set(false)
	a.customPxOpen.Set(false)
	a.speech.Set("")
	a.recording.Set(false)
	a.transcript.Set("")
	a.holdingNode.Set("")
}

func (a *phone) cancelSpeech() {
	if a.capture != nil {
		a.haptic(core.HapticSoft)
		cancelSpeech()
	}
	a.resetSpeechUI()
}

func (a *phone) preserveSpeech(c *speechCapture, message string) {
	a.haptic(core.HapticError)
	cancelSpeech()
	a.resetSpeechUI()
	if c.last != "" {
		if result, err := c.parse(c.last); err == nil {
			a.saveSpeechDraft(c, result)
		} else {
			d := c.board.draft.GetUntracked()
			if base := strings.TrimSpace(c.base.Prompt); base != "" {
				d.Prompt = base + "\n" + c.last
			} else {
				d.Prompt = c.last
			}
			a.setDraft(c.board, d)
		}
	}
	c.board.message.Set(message)
	if a.foreground {
		a.openComposer()
	}
}
