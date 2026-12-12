package sim

import (
	"math"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/world"
)

// Day/night cycle and weather schedule bounds.
const (
	// DefaultDayLength is how long one full day/night cycle lasts on the server clock unless DayCycle.DayLength overrides it.
	DefaultDayLength = 48 * time.Minute
	// MinDayLength and MaxDayLength bound DayCycle.DayLength (the wire carries the length in whole seconds as a uint16).
	MinDayLength = time.Minute
	MaxDayLength = 65535 * time.Second
	// DefaultWeatherPeriod is how long one scheduled weather state lasts in a biome unless DayCycle.WeatherPeriod overrides it.
	DefaultWeatherPeriod = 8 * time.Minute
	// MinWeatherPeriod bounds DayCycle.WeatherPeriod from below.
	MinWeatherPeriod = 30 * time.Second
)

// DayCycle configures the server's day/night cycle and weather schedule. Both are pure functions of the server clock (World.SetClock) and this configuration, so every shard and every room of a server shows the same time of day and the same weather in a biome, and a restart does not reset them.
type DayCycle struct {
	// DayLength is one full day/night cycle; 0 uses DefaultDayLength, other values are clamped to [MinDayLength, MaxDayLength].
	DayLength time.Duration
	// WeatherPeriod is how long one weather state lasts in a biome; 0 uses DefaultWeatherPeriod, shorter values are raised to MinWeatherPeriod.
	WeatherPeriod time.Duration
	// Seed varies the weather schedule between servers; servers that share a seed and a clock show the same weather.
	Seed uint64
}

// Normalized returns c with its defaults applied and its durations clamped.
func (c DayCycle) Normalized() DayCycle {
	if c.DayLength <= 0 {
		c.DayLength = DefaultDayLength
	}
	c.DayLength = min(max(c.DayLength, MinDayLength), MaxDayLength).Truncate(time.Second)
	if c.WeatherPeriod <= 0 {
		c.WeatherPeriod = DefaultWeatherPeriod
	}
	c.WeatherPeriod = max(c.WeatherPeriod, MinWeatherPeriod)
	return c
}

// weatherChance is one weather state of a biome's schedule and its relative weight.
type weatherChance struct {
	kind   uint8
	weight uint32
}

// biomeWeather is each biome's weather schedule (world.BiomeID order): the states it can roll and how often. Every biome has at least two states.
var biomeWeather = [len(world.Biomes)][]weatherChance{
	world.BiomeWindrise:    {{protocol.WeatherClear, 5}, {protocol.WeatherCloudy, 3}, {protocol.WeatherRain, 2}, {protocol.WeatherStorm, 1}},
	world.BiomeDragonfrost: {{protocol.WeatherSnow, 5}, {protocol.WeatherCloudy, 2}, {protocol.WeatherClear, 2}},
	world.BiomeAmberCanyon: {{protocol.WeatherClear, 6}, {protocol.WeatherCloudy, 2}, {protocol.WeatherStorm, 1}},
	world.BiomeWetlands:    {{protocol.WeatherRain, 4}, {protocol.WeatherCloudy, 3}, {protocol.WeatherStorm, 2}, {protocol.WeatherClear, 2}},
}

// BiomeWeatherStates returns the weather states biome can roll, in schedule order.
func BiomeWeatherStates(biome world.BiomeID) []uint8 {
	if int(biome) >= len(biomeWeather) {
		return nil
	}
	out := make([]uint8, len(biomeWeather[biome]))
	for i, wc := range biomeWeather[biome] {
		out[i] = wc.kind
	}
	return out
}

// DayPhaseAt returns the time of day at server time now for a cycle of dayLength: 0 is midnight, 0.5 is noon. Cycles are counted from the Unix epoch.
func DayPhaseAt(now time.Time, dayLength time.Duration) float64 {
	length := DayCycle{DayLength: dayLength}.Normalized().DayLength.Milliseconds()
	ms := now.UTC().UnixMilli() % length
	if ms < 0 {
		ms += length
	}
	return float64(ms) / float64(length)
}

// weatherSlot is the index of the weather period containing now (floor division, so times before the epoch work too).
func weatherSlot(now time.Time, period time.Duration) int64 {
	ms, p := now.UTC().UnixMilli(), period.Milliseconds()
	slot := ms / p
	if ms < 0 && ms%p != 0 {
		slot--
	}
	return slot
}

// splitmix64 is a stateless 64-bit mixer for the weather schedule.
func splitmix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// BiomeWeatherAt returns the weather (protocol.Weather*) the schedule c picks for biome at server time now. It is constant within one weather period.
func BiomeWeatherAt(now time.Time, biome world.BiomeID, c DayCycle) uint8 {
	if int(biome) >= len(biomeWeather) {
		return protocol.WeatherClear
	}
	c = c.Normalized()
	table := biomeWeather[biome]
	var total uint32
	for _, wc := range table {
		total += wc.weight
	}
	h := splitmix64(c.Seed ^ splitmix64(uint64(weatherSlot(now, c.WeatherPeriod))) ^ uint64(biome)*0x632be59bd9b4e019)
	roll := uint32(h % uint64(total))
	for _, wc := range table {
		if roll < wc.weight {
			return wc.kind
		}
		roll -= wc.weight
	}
	return table[0].kind
}

// WorldClockAt returns the time of day and every biome's weather the schedule c gives at server time now.
func WorldClockAt(now time.Time, c DayCycle) protocol.WorldClockView {
	return worldClockInto(make([]uint8, len(world.Biomes)), now, c)
}

// worldClockInto is WorldClockAt writing the per-biome weather into weather (len(world.Biomes) entries).
func worldClockInto(weather []uint8, now time.Time, c DayCycle) protocol.WorldClockView {
	c = c.Normalized()
	phase := DayPhaseAt(now, c.DayLength)
	for _, b := range world.Biomes {
		weather[b.ID] = BiomeWeatherAt(now, b.ID, c)
	}
	return protocol.WorldClockView{
		DayLengthSec: uint16(c.DayLength / time.Second),
		Phase:        uint16(min(math.Floor(phase*65536), 65535)),
		Weather:      weather[:len(world.Biomes)],
	}
}

// SetDayCycle configures this World's day/night cycle and weather schedule (the zero DayCycle uses the defaults).
func (w *World) SetDayCycle(c DayCycle) {
	w.dayCycle = c.Normalized()
	w.clockAnnounce = worldClockAnnounce{}
}

// DayCycle returns this World's day/night configuration with its defaults applied.
func (w *World) DayCycle() DayCycle { return w.dayCycle.Normalized() }

// WorldClock returns this World's time of day and weather at its server clock.
func (w *World) WorldClock() protocol.WorldClockView { return WorldClockAt(w.now(), w.dayCycle) }

// worldClockAnnounceEverySec is the longest a room goes without restating its world clock in a snapshot; clients advance the time of day on their own clock in between (client.AdvanceDayFraction).
const worldClockAnnounceEverySec = 10

// worldClockAnnounce is the world clock a room last put into its snapshots.
type worldClockAnnounce struct {
	done    bool
	tick    uint64
	phase   uint16
	weather [len(world.Biomes)]uint8
}

// appendWorldClockExt puts the time of day and every biome's weather into the snapshot (protocol.ExtTagWorldClock), so all clients of the room render the same sky. The clock is announced in the first snapshot, whenever a biome's weather changes, whenever the server clock departs by more than a second from the steady tick-by-tick advance clients extrapolate, and at least every worldClockAnnounceEverySec; every snapshot built during an announcing tick carries it. Restating it in every snapshot would cost each client about 10 bytes a tick for no new information.
func (w *World) appendWorldClockExt(dst *protocol.Snapshot) {
	var weather [len(world.Biomes)]uint8
	v := worldClockInto(weather[:], w.now(), w.dayCycle)
	a := &w.clockAnnounce
	if !a.done || (a.tick != w.tick && w.worldClockStale(v, weather)) {
		*a = worldClockAnnounce{done: true, tick: w.tick, phase: v.Phase, weather: weather}
	}
	if a.tick != w.tick {
		return
	}
	dst.Ext = protocol.ExtSet(dst.Ext, protocol.ExtTagWorldClock, protocol.AppendWorldClock(make([]byte, 0, 5+len(weather)), v))
}

// worldClockStale reports whether the clients' extrapolation of the last announced world clock no longer matches v.
func (w *World) worldClockStale(v protocol.WorldClockView, weather [len(world.Biomes)]uint8) bool {
	a := &w.clockAnnounce
	if weather != a.weather || w.tick < a.tick {
		return true
	}
	rate := float64(max(1, w.tickRate))
	elapsed := float64(w.tick - a.tick)
	if elapsed >= worldClockAnnounceEverySec*rate {
		return true
	}
	day := float64(max(1, v.DayLengthSec))
	predicted := float64(a.phase) + elapsed/rate*65536/day
	diff := math.Mod(float64(v.Phase)-predicted, 65536)
	if diff < -32768 {
		diff += 65536
	} else if diff >= 32768 {
		diff -= 65536
	}
	return math.Abs(diff) > 65536/day
}
