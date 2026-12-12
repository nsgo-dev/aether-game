package protocol

// Additional CmdRealmAction sub-actions. Values sit above the RealmAct* range in protocol.go (the codex study block ends at 97) so older servers ignore them.
const (
	RealmActArena2v2Queue uint8 = 98 // join the server-wide rated 2v2 Arena queue (real players, matched by rating)
)

// SocialView.PvPQueue values: which PvP queue the character waits in.
const (
	PvPQueueNone         uint8 = 0
	PvPQueueArena        uint8 = 1 // rated 1v1 Arena
	PvPQueueBattleground uint8 = 2 // unrated 2v2 Battleground
	PvPQueueArena2v2     uint8 = 3 // rated 2v2 Arena
)
