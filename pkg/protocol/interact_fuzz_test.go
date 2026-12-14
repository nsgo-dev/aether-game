package protocol_test

import (
	"testing"

	"github.com/nsgo-dev/aether-game/pkg/protocol"
)

// Fuzz targets for the server-time, mail-detail, emote, inspect and loot-roll decoders (seeds in fuzzSeeds).

func FuzzDecodeServerTime(f *testing.F) {
	addSeeds(f, "FuzzDecodeServerTime")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, ok := protocol.DecodeServerTime(data)
		if !ok {
			return
		}
		roundTrip(t, v, func(ms int64) []byte { return protocol.AppendServerTime(nil, ms) }, okDecoder(protocol.DecodeServerTime))
	})
}

func FuzzDecodeMailDetails(f *testing.F) {
	addSeeds(f, "FuzzDecodeMailDetails")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeMailDetails(data)
		if err != nil {
			return
		}
		assertMaxLen(t, "mail details", len(v), protocol.MaxMailItems)
		for _, d := range v {
			assertMaxLen(t, "mail extra attachments", len(d.Extra), protocol.MaxMailAttachments-1)
		}
		roundTrip(t, v, appendOnly(protocol.AppendMailDetails), protocol.DecodeMailDetails)
	})
}

func FuzzDecodeEmotes(f *testing.F) {
	addSeeds(f, "FuzzDecodeEmotes")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeEmotes(data)
		if err != nil {
			return
		}
		assertMaxLen(t, "emotes", len(v), protocol.MaxEmoteStates)
		roundTrip(t, v, appendOnly(protocol.AppendEmotes), protocol.DecodeEmotes)
	})
}

func FuzzDecodeInspectRequest(f *testing.F) {
	addSeeds(f, "FuzzDecodeInspectRequest")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeInspectRequest(data)
		if err != nil {
			return
		}
		roundTrip(t, v, appendOnly(protocol.AppendInspectRequest), protocol.DecodeInspectRequest)
	})
}

func FuzzDecodeInspectResult(f *testing.F) {
	addSeeds(f, "FuzzDecodeInspectResult")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeInspectResult(data)
		if err != nil {
			return
		}
		roundTrip(t, v, appendOnly(protocol.AppendInspectResult), protocol.DecodeInspectResult)
	})
}

func FuzzDecodeLootRolls(f *testing.F) {
	addSeeds(f, "FuzzDecodeLootRolls")
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := protocol.DecodeLootRolls(data)
		if err != nil {
			return
		}
		assertMaxLen(t, "open loot rolls", len(v.Open), protocol.MaxLootRollViews)
		assertMaxLen(t, "loot roll results", len(v.Results), protocol.MaxLootRollResults)
		roundTrip(t, v, appendOnly(protocol.AppendLootRolls), protocol.DecodeLootRolls)
	})
}
