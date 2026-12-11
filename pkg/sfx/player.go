package sfx

import (
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/sound"
	"github.com/nsgo-dev/nsgo/audio"
	"github.com/nsgo-dev/nsgo/core"
)

// Bank manages procedural combat SFX and zone BGM decoded into NSGo Game's
// sound.Mixer. On platforms without audio output (such as headless tests), all
// methods are safe no-ops.
type Bank struct {
	mixer     *sound.Mixer
	music     *sound.Music
	effects   [cueCount]*sound.Effect
	muted     bool
	inDungeon bool
	bgmActive bool
}

// NewBank initializes a sound.Mixer on cx and asynchronously decodes all
// procedural WAV combat cues when audio output is supported.
func NewBank(cx *core.Scope) *Bank {
	b := &Bank{}
	if cx == nil || cx.Env() == nil || !cx.Env().CanPlayAudio() {
		return b
	}
	m := sound.NewMixer(cx, "aether-sfx")
	m.SetDefaultMaster(0.8)
	m.SetDefaultVolume("sfx", 0.7)
	m.SetDefaultVolume("music", 0.28)
	b.mixer = m
	b.music = m.Music("music")
	b.music.Loop = true

	for _, cue := range AllCues() {
		c := cue
		src := audio.Source{Data: ClipBytes(c)}
		m.LoadEffect(src, "sfx", 4, func(eff *sound.Effect, err error) {
			if err == nil && eff != nil {
				b.effects[c] = eff
			}
		})
	}
	// The sectioned BGM tracks take a few hundred milliseconds each to synthesize; render them off the caller's goroutine so the first SetZoneBGM rarely has to wait.
	go func() {
		HubBGMBytes()
		DungeonBGMBytes()
	}()
	return b
}

// SetMuted mutes or unmutes combat SFX and BGM playback.
func (b *Bank) SetMuted(m bool) {
	if b == nil {
		return
	}
	b.muted = m
	if b.music != nil {
		if m {
			b.music.Stop(180 * time.Millisecond)
		} else if b.bgmActive {
			b.startZoneBGM()
		}
	}
}

// Muted reports whether audio playback is muted.
func (b *Bank) Muted() bool {
	if b == nil {
		return true
	}
	return b.muted
}

// SetVolumes updates master, music, and SFX volumes (0..1) live on the mixer.
func (b *Bank) SetVolumes(master, music, effects float32) {
	if b == nil || b.mixer == nil {
		return
	}
	_ = b.mixer.SetMaster(clampVol(master))
	_ = b.mixer.SetVolume("music", clampVol(music)*0.45)
	_ = b.mixer.SetVolume("sfx", clampVol(effects))
}

func clampVol(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// SetZoneBGM crossfades the procedural looping music between Sanctuary Hub and Dungeon.
func (b *Bank) SetZoneBGM(inDungeon bool) {
	if b == nil {
		return
	}
	b.inDungeon = inDungeon
	b.bgmActive = true
	if b.muted || b.music == nil {
		return
	}
	b.startZoneBGM()
}

func (b *Bank) startZoneBGM() {
	if b.music == nil {
		return
	}
	var wav []byte
	if b.inDungeon {
		wav = DungeonBGMBytes()
	} else {
		wav = HubBGMBytes()
	}
	b.music.PlayLooped(audio.Source{Data: wav}, 0, 500*time.Millisecond)
}

// StopBGM fades out and stops active background music.
func (b *Bank) StopBGM() {
	if b == nil {
		return
	}
	b.bgmActive = false
	if b.music != nil {
		b.music.Stop(200 * time.Millisecond)
	}
}

// Play triggers a single procedural cue if loaded and unmuted.
func (b *Bank) Play(cue CueKind, volume, rate float32) {
	if b == nil || b.muted || int(cue) >= len(b.effects) {
		return
	}
	eff := b.effects[cue]
	if eff == nil {
		return
	}
	eff.Play(audio.Voice{Volume: volume, Rate: rate})
}

// PlayEvent maps an authoritative protocol.CombatEvent to its matching procedural SFX cue.
func (b *Bank) PlayEvent(ev protocol.CombatEvent) {
	if b == nil || b.muted {
		return
	}
	// Slight deterministic pitch nudge based on event ID keeps rapid casts organic.
	rate := float32(0.95 + float64(ev.ID%5)*0.025)
	switch ev.Kind {
	case protocol.EventCastHit:
		b.Play(CueHit, 0.55, rate)
	case protocol.EventCritHit:
		b.Play(CueHit, 0.78, rate*1.18)
	case protocol.EventReaction:
		b.Play(CueInterrupt, 0.80, 1.15)
	case protocol.EventHeal:
		b.Play(CueHeal, 0.65, rate)
	case protocol.EventInterrupt:
		b.Play(CueInterrupt, 0.85, 1.0)
	case protocol.EventDispel:
		b.Play(CueDispel, 0.70, 1.0)
	case protocol.EventTaunt:
		b.Play(CueTaunt, 0.75, 1.0)
	case protocol.EventPhaseChange, protocol.EventStackResolve, protocol.EventSkillBurst:
		b.Play(CuePhase, 0.85, 1.0)
	case protocol.EventLootDrop:
		b.Play(CueLoot, 0.85, 1.0)
	}
}
