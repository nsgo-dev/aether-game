package data

import (
	"embed"
	"fmt"
	"sync"

	"github.com/nsgo-dev/nsgo-game/pkg/dialogue"
)

// npc_en.yarn is the English translation of npc.yarn: the same node titles, choices and commands with English text, so a locale switch changes the words and never the dialogue graph.
//
//go:embed npc_en.yarn
var dialogueLocaleFS embed.FS

var (
	npcDialogueENOnce sync.Once
	npcDialogueEN     *dialogue.Script
	npcDialogueENErr  error
)

// NPCDialogueEN returns the parsed English NPC dialogue (npc_en.yarn). The file is embedded and checked by the data tests, so a parse failure is a build defect and panics here.
func NPCDialogueEN() *dialogue.Script {
	npcDialogueENOnce.Do(func() {
		raw, err := dialogueLocaleFS.ReadFile("npc_en.yarn")
		if err != nil {
			npcDialogueENErr = fmt.Errorf("data: read npc_en.yarn: %w", err)
			return
		}
		npcDialogueEN, npcDialogueENErr = dialogue.ParseYarn(string(raw))
	})
	if npcDialogueENErr != nil {
		panic(npcDialogueENErr)
	}
	return npcDialogueEN
}

// NPCDialogueSource returns the raw Yarn source of the NPC dialogue for lang ("en" for English, anything else for the Chinese original), for tools and tests that inspect jump targets.
func NPCDialogueSource(lang string) ([]byte, error) {
	if lang == "en" {
		return dialogueLocaleFS.ReadFile("npc_en.yarn")
	}
	return embeddedFS.ReadFile("npc.yarn")
}
