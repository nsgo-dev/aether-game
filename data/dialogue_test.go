package data_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/dialogue"
)

var yarnJump = regexp.MustCompile(`<<jump\s+([A-Za-z0-9_]+)\s*>>`)

// yarnJumps maps each node title of a Yarn source to the nodes it jumps to. pkg/dialogue does not expose jump targets (https://github.com/nsgo-dev/nsgo-game/issues/3936), so the source is scanned.
func yarnJumps(t *testing.T, src string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	cur := ""
	for line := range strings.SplitSeq(src, "\n") {
		if title, ok := strings.CutPrefix(line, "title:"); ok {
			cur = strings.TrimSpace(title)
			out[cur] = nil
			continue
		}
		for _, m := range yarnJump.FindAllStringSubmatch(line, -1) {
			out[cur] = append(out[cur], m[1])
		}
	}
	return out
}

// dialogueEnds explores every choice path of the node with a Runner and reports whether one of them ends the conversation, so the player can always leave. Nodes already on the path are not re-entered.
func dialogueEnds(t *testing.T, script *dialogue.Script, node string) bool {
	t.Helper()
	type path []int
	queue := []path{nil}
	for steps := 0; len(queue) > 0 && steps < 512; steps++ {
		choices := queue[0]
		queue = queue[1:]
		r := dialogue.NewRunner(script, dialogue.Options{})
		st, err := r.Start(node)
		if err != nil {
			t.Fatalf("Start(%s): %v", node, err)
		}
		depth := 0
		for {
			for st.Kind == dialogue.StepLine {
				if st, err = r.Continue(); err != nil {
					t.Fatalf("Continue(%s): %v", node, err)
				}
			}
			if st.Kind != dialogue.StepChoices {
				return true // ended
			}
			if depth == len(choices) {
				for i := range st.Choices {
					queue = append(queue, append(slices.Clone(choices), i))
				}
				break
			}
			if st, err = r.Choose(choices[depth]); err != nil {
				t.Fatalf("Choose(%s %v): %v", node, choices, err)
			}
			depth++
		}
	}
	return false
}

func TestNPCDialogueGraphIsSoundInBothLocales(t *testing.T) {
	b := loadBundle(t)
	scripts := map[string]*dialogue.Script{"zh": b.NPCDialogue, "en": data.NPCDialogueEN()}
	var graphs [2]map[string][]string
	for i, lang := range []string{"zh", "en"} {
		raw, err := data.NPCDialogueSource(lang)
		if err != nil {
			t.Fatal(err)
		}
		script := scripts[lang]
		jumps := yarnJumps(t, string(raw))
		graphs[i] = jumps
		for node, targets := range jumps {
			for _, target := range targets {
				if !script.HasNode(target) {
					t.Errorf("%s: node %q jumps to missing node %q", lang, node, target)
				}
			}
		}
		// Every node is reachable from an NPC entry node.
		reached := map[string]bool{}
		var walk func(string)
		walk = func(n string) {
			if reached[n] {
				return
			}
			reached[n] = true
			for _, next := range jumps[n] {
				walk(next)
			}
		}
		npcs := 0
		for _, npc := range world.TownNPCs {
			if !script.HasNode(npc.YarnNode) {
				t.Errorf("%s: NPC %q has no dialogue node %q", lang, npc.ID, npc.YarnNode)
				continue
			}
			npcs++
			walk(npc.YarnNode)
		}
		if npcs < 8 {
			t.Errorf("%s: %d NPCs have dialogue, want >= 8", lang, npcs)
		}
		for _, node := range script.Nodes() {
			if !reached[node] {
				t.Errorf("%s: node %q is unreachable from every NPC entry", lang, node)
			}
			if !dialogueEnds(t, script, node) {
				t.Errorf("%s: node %q has no path that ends the conversation", lang, node)
			}
		}
	}
	// Both locales share one graph: same nodes, same jumps.
	zh, en := graphs[0], graphs[1]
	if len(zh) != len(en) {
		t.Errorf("zh has %d nodes, en has %d", len(zh), len(en))
	}
	for node, targets := range zh {
		if got, ok := en[node]; !ok || !slices.Equal(got, targets) {
			t.Errorf("node %q jumps to %v in zh but %v in en", node, targets, got)
		}
	}
}

// Every quest giver and turn-in NPC offers the quest panel (<<open_npc_quests>>) from its dialogue menu in both locales, so each quest is reachable through dialogue.
func TestEveryQuestNPCOpensItsQuestsFromDialogue(t *testing.T) {
	b := loadBundle(t)
	for _, lang := range []string{"zh", "en"} {
		raw, err := data.NPCDialogueSource(lang)
		if err != nil {
			t.Fatal(err)
		}
		opens := map[string]bool{}
		cur := ""
		for line := range strings.SplitSeq(string(raw), "\n") {
			if title, ok := strings.CutPrefix(line, "title:"); ok {
				cur, _, _ = strings.Cut(strings.TrimSpace(title), "_")
			}
			if strings.Contains(line, "<<open_npc_quests>>") {
				opens[cur] = true
			}
		}
		for _, q := range b.Quests.Quests {
			meta := data.MetaForQuest(q.ID)
			for _, node := range []string{meta.GiverNPC, meta.TurnInNPC} {
				if node != "" && !opens[node] {
					t.Errorf("%s: quest %q uses NPC %q, whose dialogue never opens its quests", lang, q.ID, node)
				}
			}
		}
	}
}
