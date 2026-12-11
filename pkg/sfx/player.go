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
	zone      ZoneKey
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
	// The sectioned BGM tracks take a few hundred milliseconds each to synthesize; render them off the caller's goroutine so the first SetZoneBGM rarely has to wait. On js/wasm the renderers also yield to the browser between bars (see bgm_yield_js.go).
	go func() {
		HubBGMBytes()
		DungeonBGMBytes()
		BossBGMBytes()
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

// ZoneKey selects which procedural background music track plays.
type ZoneKey uint8

const (
	// ZoneKeyHub is the Sanctuary Hub / overworld theme.
	ZoneKeyHub ZoneKey = iota
	// ZoneKeyDungeon is the dungeon exploration and trash-combat theme.
	ZoneKeyDungeon
	// ZoneKeyBoss is the faster, heavier boss-encounter theme.
	ZoneKeyBoss
	zoneKeyCount
)

// BGMBytes returns the looping WAV track for key; unknown keys fall back to the hub theme.
func BGMBytes(key ZoneKey) []byte {
	switch key {
	case ZoneKeyDungeon:
		return DungeonBGMBytes()
	case ZoneKeyBoss:
		return BossBGMBytes()
	default:
		return HubBGMBytes()
	}
}

// SetZoneBGM crossfades the procedural looping music between Sanctuary Hub and Dungeon. It always restarts the selected track; callers that want the boss theme or change-only switching use SetZoneKey.
func (b *Bank) SetZoneBGM(inDungeon bool) {
	if b == nil {
		return
	}
	key := ZoneKeyHub
	if inDungeon {
		key = ZoneKeyDungeon
	}
	b.zone = key
	b.bgmActive = true
	if b.muted || b.music == nil {
		return
	}
	b.startZoneBGM()
}

// SetZoneKey crossfades to the track for key. Calling it again with the key that is already playing is a no-op, so callers may invoke it every frame (for example while a boss is engaged).
func (b *Bank) SetZoneKey(key ZoneKey) {
	if b == nil {
		return
	}
	if key >= zoneKeyCount {
		key = ZoneKeyHub
	}
	if b.bgmActive && b.zone == key {
		return
	}
	b.zone = key
	b.bgmActive = true
	if b.muted || b.music == nil {
		return
	}
	b.startZoneBGM()
}

// ZoneKey reports the most recently selected BGM track.
func (b *Bank) ZoneKey() ZoneKey {
	if b == nil {
		return ZoneKeyHub
	}
	return b.zone
}

func (b *Bank) startZoneBGM() {
	if b.music == nil {
		return
	}
	b.music.PlayLooped(audio.Source{Data: BGMBytes(b.zone)}, 0, 500*time.Millisecond)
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

// EventSound describes how one protocol combat event kind sounds. Silent marks a kind that intentionally plays nothing; Jitter applies the per-event pitch nudge on top of Rate.
type EventSound struct {
	Cue    CueKind
	Volume float32
	Rate   float32
	Jitter bool
	Silent bool
}

// eventSounds maps every protocol.Event* kind. A kind missing here is a coverage bug caught by TestEveryProtocolEventKindHasSound; a kind that should stay quiet gets an explicit Silent entry.
var eventSounds = map[uint8]EventSound{
	protocol.EventCastHit:      {Cue: CueHit, Volume: 0.55, Rate: 1, Jitter: true},
	protocol.EventCritHit:      {Cue: CueHit, Volume: 0.78, Rate: 1.18, Jitter: true},
	protocol.EventReaction:     {Cue: CueInterrupt, Volume: 0.80, Rate: 1.15},
	protocol.EventHeal:         {Cue: CueHeal, Volume: 0.65, Rate: 1, Jitter: true},
	protocol.EventCritHeal:     {Cue: CueHeal, Volume: 0.82, Rate: 1.12, Jitter: true},
	protocol.EventInterrupt:    {Cue: CueInterrupt, Volume: 0.85, Rate: 1},
	protocol.EventDispel:       {Cue: CueDispel, Volume: 0.70, Rate: 1},
	protocol.EventTaunt:        {Cue: CueTaunt, Volume: 0.75, Rate: 1},
	protocol.EventPhaseChange:  {Cue: CuePhase, Volume: 0.85, Rate: 1},
	protocol.EventStackResolve: {Cue: CuePhase, Volume: 0.85, Rate: 1},
	protocol.EventSkillBurst:   {Cue: CuePhase, Volume: 0.85, Rate: 1},
	protocol.EventLootDrop:     {Cue: CueLoot, Volume: 0.85, Rate: 1},
	protocol.EventHoTTick:      {Cue: CueHoTTick, Volume: 0.22, Rate: 1, Jitter: true},
	protocol.EventDoTTick:      {Cue: CueDoTTick, Volume: 0.22, Rate: 1, Jitter: true},
	protocol.EventPlayerHit:    {Cue: CuePlayerHurt, Volume: 0.60, Rate: 1, Jitter: true},
	protocol.EventAbsorb:       {Cue: CueAbsorb, Volume: 0.50, Rate: 1, Jitter: true},
	protocol.EventDodge:        {Cue: CueDodge, Volume: 0.55, Rate: 1, Jitter: true},
	protocol.EventCastFail:     {Cue: CueCastFail, Volume: 0.45, Rate: 1},
	protocol.EventAchievement:  {Cue: CueAchievement, Volume: 0.85, Rate: 1},
}

// EventSoundFor returns the sound mapping for a protocol combat event kind; ok is false for kinds this package does not know.
func EventSoundFor(kind uint8) (EventSound, bool) {
	s, ok := eventSounds[kind]
	return s, ok
}

// PlayEvent maps an authoritative protocol.CombatEvent to its matching procedural SFX cue.
func (b *Bank) PlayEvent(ev protocol.CombatEvent) {
	if b == nil || b.muted {
		return
	}
	s, ok := eventSounds[ev.Kind]
	if !ok || s.Silent {
		return
	}
	rate := s.Rate
	if s.Jitter {
		// Slight deterministic pitch nudge based on event ID keeps rapid casts organic.
		rate *= float32(0.95 + float64(ev.ID%5)*0.025)
	}
	b.Play(s.Cue, s.Volume, rate)
}
