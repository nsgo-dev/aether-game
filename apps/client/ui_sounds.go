package main

import (
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sfx"
)

// uiSoundState remembers what the UI cues last saw, so each cue plays once per transition.
type uiSoundState struct {
	modalOpen     bool
	questsDone    int
	questsKnown   bool
	lastErrorText string
}

// uiModalCue returns the cue for a change of "any panel open" from was to now.
func uiModalCue(was, now bool) (sfx.UIAction, bool) {
	switch {
	case now && !was:
		return sfx.UIPanelOpen, true
	case was && !now:
		return sfx.UIPanelClose, true
	}
	return 0, false
}

// completedQuests counts the finished quests of a profile's quest log.
func completedQuests(quests []protocol.QuestView) int {
	n := 0
	for _, q := range quests {
		if q.Completed {
			n++
		}
	}
	return n
}

// stepUISounds plays the panel open/close cue when the first panel opens or the last one closes; called once per frame.
func (a *clientApp) stepUISounds() {
	open := !a.inLobby.GetUntracked() && a.anyModalOpen()
	if cue, ok := uiModalCue(a.uiSounds.modalOpen, open); ok {
		a.sfx.PlayUI(cue)
	}
	a.uiSounds.modalOpen = open
}

// noteQuestLog plays the quest-complete cue when a profile update reports more finished quests than the last one (not on the first update after login).
func (a *clientApp) noteQuestLog(quests []protocol.QuestView) {
	done := completedQuests(quests)
	if a.uiSounds.questsKnown && done > a.uiSounds.questsDone {
		a.sfx.PlayUI(sfx.UIQuestComplete)
	}
	a.uiSounds.questsDone, a.uiSounds.questsKnown = done, true
}

// playErrorCue plays the error cue for an error message shown to the player, once per distinct message.
func (a *clientApp) playErrorCue(msg string) {
	if msg == "" || msg == a.uiSounds.lastErrorText {
		return
	}
	a.uiSounds.lastErrorText = msg
	a.sfx.PlayUI(sfx.UIError)
}
