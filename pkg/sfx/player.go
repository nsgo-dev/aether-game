package sfx

import (
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/sound"
	"github.com/nsgo-dev/nsgo/audio"
	"github.com/nsgo-dev/nsgo/core"
)

// Bank manages procedural combat SFX decoded into NSGo Game's sound.Mixer.
// On platforms without audio output (such as headless tests), all methods are safe no-ops.
type Bank struct {
	mixer   *sound.Mixer
	effects [cueCount]*sound.Effect
	muted   bool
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
	b.mixer = m

	for _, cue := range AllCues() {
		c := cue
		src := audio.Source{Data: ClipBytes(c)}
		m.LoadEffect(src, "sfx", 4, func(eff *sound.Effect, err error) {
			if err == nil && eff != nil {
				b.effects[c] = eff
			}
		})
	}
	return b
}

// SetMuted mutes or unmutes combat SFX playback.
func (b *Bank) SetMuted(m bool) {
	if b == nil {
		return
	}
	b.muted = m
}

// Muted reports whether combat SFX playback is muted.
func (b *Bank) Muted() bool {
	if b == nil {
		return true
	}
	return b.muted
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
	case protocol.EventHeal:
		b.Play(CueHeal, 0.65, rate)
	case protocol.EventInterrupt:
		b.Play(CueInterrupt, 0.85, 1.0)
	case protocol.EventDispel:
		b.Play(CueDispel, 0.70, 1.0)
	case protocol.EventTaunt:
		b.Play(CueTaunt, 0.75, 1.0)
	case protocol.EventPhaseChange, protocol.EventStackResolve:
		b.Play(CuePhase, 0.85, 1.0)
	case protocol.EventLootDrop:
		b.Play(CueLoot, 0.85, 1.0)
	}
}
