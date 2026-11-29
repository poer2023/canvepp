package main

import (
	ui "canvepp/native/internal/nsview"
	"canvepp/native/internal/skin"
)

const flatNoteSkin = "flat"

func resolveNoteSkin(override string, fallback skin.ID) skin.Skin {
	id := skin.ID(override)
	if id == "" {
		id = fallback
	}
	s, _ := skin.Lookup(id)
	return s
}

func noteSkinSeed(id string) uint32 {
	// FNV-1a over the shared note ID, independent of cards and sessions.
	hash := uint32(2166136261)
	for i := 0; i < len(id); i++ {
		hash = (hash ^ uint32(id[i])) * 16777619
	}
	return hash
}

func noteSkinParams(color string, dark bool, intensity, seed float32) skin.Params {
	background, ink := notePalette(color, dark)
	return skin.Params{Base: ui.Hex(background), Ink: ui.Hex(ink), Dark: dark, Intensity: intensity, Seed: seed}
}

func (a *desktop) applyNoteSkin(c *ui.Context, box ui.Element, n Note, color string) {
	s := resolveNoteSkin(n.SkinOverride, a.DefaultNoteSkin())
	if s.Program == nil {
		box.ShaderBackground(nil, nil, false)
		return
	}
	params := noteSkinParams(color, c.Theme().Dark, a.SkinIntensity(), float32(noteSkinSeed(n.ID)%4096))
	box.ShaderBackground(s.Program, params.Uniforms(), s.Animated && a.SkinMotionEnabled())
}

func (a *desktop) setNoteSessionSkin(edit *noteEditSession, override string) {
	if edit.placing && !edit.tools.provisional {
		edit.note.SkinOverride = override
		return
	}
	a.afterNoteSessionCommit(edit, func(err error) {
		if err == nil && a.noteSessionLive(edit) && edit.note.SkinOverride != override {
			content := edit.note.Content()
			content.SkinOverride = override
			next, updateErr := a.updateGlobalNote(edit.note.ID, edit.note.Revision, content, edit, func(delta NoteDelta) {
				if edit.placing {
					return
				}
				if edit.committed != nil {
					edit.committed.push(delta)
				} else {
					delta.CardID = edit.node.ID
					edit.canvas.recordNoteDelta(delta, nil)
				}
			})
			if updateErr == nil {
				edit.note = next
			}
			err = updateErr
		}
		if err != nil {
			a.noteToolError(edit, "便签皮肤未保存", err)
		}
	})
}
