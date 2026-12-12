package protocol

import (
	"encoding/binary"
	"unicode/utf8"
)

// Social extension tags (ExtRangeSocial, 0x50..0x5F). They carry the social data that outgrew the fixed SocialView and ProfileUpdate layouts (100 friends, top-100 leaderboards, guild ranks and bank, the role-based group finder, raid groups and chat state) without changing those layouts: older clients and servers skip the fields.
const (
	// ExtTagSocialCmd (Command) is one social action addressed by name or value instead of a list index. Payload: AppendSocialCmd.
	ExtTagSocialCmd uint8 = ExtRangeSocial + 0
	// ExtTagFriendPage (ProfileUpdate) is one page of the friend list with live presence, plus one page of the block list. Payload: AppendFriendPage.
	ExtTagFriendPage uint8 = ExtRangeSocial + 1
	// ExtTagLeaderboardPage (ProfileUpdate) is one page of the selected leaderboard (top MaxBoardRows) and the player's own rank on it. Payload: AppendLeaderboardPage.
	ExtTagLeaderboardPage uint8 = ExtRangeSocial + 2
	// ExtTagGuildDetail (ProfileUpdate) is the player's guild rank permissions, bank and bank log. Payload: AppendGuildDetail.
	ExtTagGuildDetail uint8 = ExtRangeSocial + 3
	// ExtTagRoleQueue (ProfileUpdate) is the player's role-based group finder state. Payload: AppendRoleQueue.
	ExtTagRoleQueue uint8 = ExtRangeSocial + 4
	// ExtTagPartyDetail (ProfileUpdate) is the player's real party or raid group from the server registry, with the ready check. Payload: AppendPartyDetail.
	ExtTagPartyDetail uint8 = ExtRangeSocial + 5
	// ExtTagChatState (ProfileUpdate) is the player's chat state: flood mute and the /r reply target. Payload: AppendChatState.
	ExtTagChatState uint8 = ExtRangeSocial + 6
)

// Social extension limits.
const (
	// MaxFriendPageRows and MaxBlockPageRows are the rows of one friend and block list page.
	MaxFriendPageRows = 25
	MaxBlockPageRows  = 25
	// MaxBoardRows is how many rows a leaderboard ranks (top 100); MaxBoardPageRows of them travel per page.
	MaxBoardRows     = 100
	MaxBoardPageRows = 25
	// MaxGuildBankView and MaxGuildLogView bound the guild bank slots and log lines sent.
	MaxGuildBankView = 32
	MaxGuildLogView  = 12
	// MaxPartyDetailMembers is a full 10-player raid group.
	MaxPartyDetailMembers = 10
	// MaxSocialText bounds SocialCmd.Text in bytes (255 characters of up to 4 bytes).
	MaxSocialText = 1020
	// MaxGuildNameBytes bounds a guild name on the wire (16 characters of up to 3 bytes).
	MaxGuildNameBytes = 48
	// GuildRankSlots is the number of guild ranks in GuildDetail.Ranks.
	GuildRankSlots = 5
	// RoleQueueWaitUnknown is RoleQueueView.EstWaitSec when the server has no recent matches to estimate from.
	RoleQueueWaitUnknown uint16 = 0xFFFF
)

// Social command ops (SocialCmd.Op).
const (
	SocialOpFriendRequest  uint8 = 1  // Name, Text = optional message
	SocialOpFriendAccept   uint8 = 2  // Name
	SocialOpFriendDecline  uint8 = 3  // Name
	SocialOpFriendRemove   uint8 = 4  // Name
	SocialOpBlock          uint8 = 5  // Name
	SocialOpUnblock        uint8 = 6  // Name
	SocialOpFriendPage     uint8 = 7  // A = friend page, B = block page
	SocialOpBoardPage      uint8 = 10 // A = board, B = page
	SocialOpGuildCreate    uint8 = 20 // Name = guild name, Text = tag
	SocialOpGuildInvite    uint8 = 21 // Name
	SocialOpGuildMOTD      uint8 = 22 // Text
	SocialOpGuildRankPerm  uint8 = 23 // A = rank | flags<<8 | itemsPerDay<<16, B = goldPerDay
	SocialOpGuildLeader    uint8 = 24 // Name = new leader
	SocialOpGuildDisband   uint8 = 25
	SocialOpGuildDepGold   uint8 = 26 // A = gold
	SocialOpGuildDrawGold  uint8 = 27 // A = gold
	SocialOpGuildDepItem   uint8 = 28 // A = bag slot, B = count (0 = whole stack)
	SocialOpGuildDrawItem  uint8 = 29 // A = bank slot, B = count (0 = whole stack)
	SocialOpGuildKick      uint8 = 30 // Name
	SocialOpGuildPromote   uint8 = 31 // Name
	SocialOpGuildDemote    uint8 = 32 // Name
	SocialOpGuildLeave     uint8 = 33
	SocialOpPartyInvite    uint8 = 40 // Name
	SocialOpPartyAccept    uint8 = 41
	SocialOpPartyDecline   uint8 = 42
	SocialOpPartyLeader    uint8 = 43 // Name = new leader
	SocialOpPartyKick      uint8 = 44 // Name
	SocialOpPartyReady     uint8 = 45 // start a ready check (leader)
	SocialOpPartyReadyVote uint8 = 46 // A = 1 ready, 0 not ready
	SocialOpPartyRaid      uint8 = 47 // A = 1 convert to a 10-player raid group, 0 back to a 5-player party
	SocialOpPartyLeave     uint8 = 48
	// SocialOpRoleQueueJoin queues for the real-player group finder: A = wing (0..2 or QueueWingRandom) | difficulty<<8 | QueueRole* mask<<16.
	SocialOpRoleQueueJoin   uint8 = 50
	SocialOpRoleQueueLeave  uint8 = 51
	SocialOpRoleQueueAnswer uint8 = 52 // A = 1 accept the group, 0 decline
)

// PackRoleQueueJoin packs the SocialOpRoleQueueJoin argument.
func PackRoleQueueJoin(wing, diff, roles uint8) uint32 {
	return uint32(wing) | uint32(diff)<<8 | uint32(roles)<<16
}

// UnpackRoleQueueJoin is the inverse of PackRoleQueueJoin.
func UnpackRoleQueueJoin(a uint32) (wing, diff, roles uint8) {
	return uint8(a), uint8(a >> 8), uint8(a >> 16)
}

// SocialCmd is the ExtTagSocialCmd payload.
type SocialCmd struct {
	Op   uint8
	A    uint32
	B    uint32
	Name string // at most MaxNameLen bytes
	Text string // at most MaxSocialText bytes
}

func appendString16(buf []byte, s string, maxLen int) []byte {
	s = clampStr(s, maxLen)
	buf = binary.LittleEndian.AppendUint16(buf, uint16(len(s)))
	return append(buf, s...)
}

func (r *reader) readString16(maxLen int) (string, error) {
	n, err := r.readU16()
	if err != nil {
		return "", err
	}
	if int(n) > maxLen {
		return "", ErrLimitExceed
	}
	if r.remaining() < int(n) {
		return "", ErrTruncated
	}
	s := string(r.b[r.pos : r.pos+int(n)])
	r.pos += int(n)
	if !utf8.ValidString(s) {
		return "", ErrLimitExceed
	}
	return s, nil
}

// readBoundedString is readString that also refuses invalid UTF-8.
func (r *reader) readBoundedString(maxLen int) (string, error) {
	s, err := r.readString(maxLen)
	if err != nil {
		return "", err
	}
	if !utf8.ValidString(s) {
		return "", ErrLimitExceed
	}
	return s, nil
}

// AppendSocialCmd appends the ExtTagSocialCmd payload: Op uint8, A uint32, B uint32, Name (uint8 length + bytes), Text (uint16 length + bytes).
func AppendSocialCmd(buf []byte, c SocialCmd) []byte {
	buf = append(buf, c.Op)
	buf = binary.LittleEndian.AppendUint32(buf, c.A)
	buf = binary.LittleEndian.AppendUint32(buf, c.B)
	buf = appendString(buf, clampStr(c.Name, MaxNameLen))
	return appendString16(buf, c.Text, MaxSocialText)
}

// DecodeSocialCmd parses an ExtTagSocialCmd payload.
func DecodeSocialCmd(b []byte) (SocialCmd, error) {
	r := reader{b: b}
	var c SocialCmd
	var err error
	if c.Op, err = r.readU8(); err != nil {
		return SocialCmd{}, err
	}
	if c.A, err = r.readU32(); err != nil {
		return SocialCmd{}, err
	}
	if c.B, err = r.readU32(); err != nil {
		return SocialCmd{}, err
	}
	if c.Name, err = r.readBoundedString(MaxNameLen); err != nil {
		return SocialCmd{}, err
	}
	if c.Text, err = r.readString16(MaxSocialText); err != nil {
		return SocialCmd{}, err
	}
	if r.remaining() != 0 {
		return SocialCmd{}, ErrLimitExceed
	}
	return c, nil
}

// SocialCommand builds a Command carrying c (kind selects the command family the server dispatches it under; any social kind works).
func SocialCommand(kind uint8, c SocialCmd) Command {
	ext := []ExtField{{Tag: ExtTagSocialCmd, Data: AppendSocialCmd(nil, c)}}
	return Command{Kind: kind, Arg: SocialCmdArg, Ext: &ext}
}

// SocialCmdArg is the Command.Arg of a command that carries an ExtTagSocialCmd; it is outside every legacy sub-action range, so servers that do not know the extension ignore it.
const SocialCmdArg uint8 = 255

// FriendRow is one friend with live presence from any room on the server.
type FriendRow struct {
	Name     string
	Class    uint8
	Level    uint16
	Zone     string
	Online   bool
	Affinity uint16
	Blocked  bool
}

// FriendPage is the ExtTagFriendPage payload.
type FriendPage struct {
	Page         uint8
	Total        uint16 // friends in total
	Rows         []FriendRow
	BlockPage    uint8
	BlockedTotal uint16
	Blocked      []string
}

// AppendFriendPage appends the ExtTagFriendPage payload.
func AppendFriendPage(buf []byte, p FriendPage) []byte {
	rows := p.Rows
	if len(rows) > MaxFriendPageRows {
		rows = rows[:MaxFriendPageRows]
	}
	buf = append(buf, p.Page)
	buf = binary.LittleEndian.AppendUint16(buf, p.Total)
	buf = append(buf, uint8(len(rows)))
	for _, f := range rows {
		buf = appendString(buf, clampStr(f.Name, MaxNameLen))
		buf = append(buf, f.Class)
		buf = binary.LittleEndian.AppendUint16(buf, f.Level)
		buf = appendString(buf, clampStr(f.Zone, MaxNameLen))
		buf = binary.LittleEndian.AppendUint16(buf, f.Affinity)
		var flags uint8
		if f.Online {
			flags |= 1
		}
		if f.Blocked {
			flags |= 2
		}
		buf = append(buf, flags)
	}
	buf = append(buf, p.BlockPage)
	buf = binary.LittleEndian.AppendUint16(buf, p.BlockedTotal)
	return appendStringList(buf, p.Blocked, MaxBlockPageRows)
}

// DecodeFriendPage parses an ExtTagFriendPage payload.
func DecodeFriendPage(b []byte) (FriendPage, error) {
	r := reader{b: b}
	var p FriendPage
	var err error
	if p.Page, err = r.readU8(); err != nil {
		return FriendPage{}, err
	}
	if p.Total, err = r.readU16(); err != nil {
		return FriendPage{}, err
	}
	n, err := r.readU8()
	if err != nil {
		return FriendPage{}, err
	}
	if int(n) > MaxFriendPageRows {
		return FriendPage{}, ErrLimitExceed
	}
	p.Rows = make([]FriendRow, n)
	for i := range p.Rows {
		f := &p.Rows[i]
		if f.Name, err = r.readBoundedString(MaxNameLen); err != nil {
			return FriendPage{}, err
		}
		if f.Class, err = r.readU8(); err != nil {
			return FriendPage{}, err
		}
		if f.Level, err = r.readU16(); err != nil {
			return FriendPage{}, err
		}
		if f.Zone, err = r.readBoundedString(MaxNameLen); err != nil {
			return FriendPage{}, err
		}
		if f.Affinity, err = r.readU16(); err != nil {
			return FriendPage{}, err
		}
		flags, err := r.readU8()
		if err != nil {
			return FriendPage{}, err
		}
		f.Online, f.Blocked = flags&1 != 0, flags&2 != 0
	}
	if p.BlockPage, err = r.readU8(); err != nil {
		return FriendPage{}, err
	}
	if p.BlockedTotal, err = r.readU16(); err != nil {
		return FriendPage{}, err
	}
	if p.Blocked, err = r.readStringList(MaxBlockPageRows); err != nil {
		return FriendPage{}, err
	}
	return p, nil
}

// Leaderboards carried by ExtTagLeaderboardPage (LeaderboardPage.Board): the four legacy character boards, the guild level board, then one fastest Mythic Ascent clear board per five-player dungeon.
const (
	BoardExtLevel        uint8 = 0
	BoardExtPvPRating    uint8 = 1
	BoardExtAchievements uint8 = 2
	BoardExtAscentBest   uint8 = 3
	BoardExtGuildLevel   uint8 = 4
	BoardExtMythicTime0  uint8 = 5
	// BoardExtCount is the number of boards (three Mythic Ascent dungeons).
	BoardExtCount uint8 = 8
)

// LeaderboardPageRow is one ranked row; tied scores share a rank.
type LeaderboardPageRow struct {
	Rank  uint16
	Name  string // character or guild name
	Class uint8  // character class; the guild board sends the member count
	Score uint32 // level, rating, points, keystone level, guild level, or clear seconds on the time boards
}

// LeaderboardPage is the ExtTagLeaderboardPage payload.
type LeaderboardPage struct {
	Board    uint8
	Page     uint8
	Total    uint16 // ranked entries on the board (rows beyond MaxBoardRows are not sent)
	OwnRank  uint16 // 0 = unranked
	OwnScore uint32
	// AgeSec is how many seconds ago the board was computed.
	AgeSec uint16
	Rows   []LeaderboardPageRow
}

// AppendLeaderboardPage appends the ExtTagLeaderboardPage payload.
func AppendLeaderboardPage(buf []byte, p LeaderboardPage) []byte {
	rows := p.Rows
	if len(rows) > MaxBoardPageRows {
		rows = rows[:MaxBoardPageRows]
	}
	buf = append(buf, p.Board, p.Page)
	buf = binary.LittleEndian.AppendUint16(buf, p.Total)
	buf = binary.LittleEndian.AppendUint16(buf, p.OwnRank)
	buf = binary.LittleEndian.AppendUint32(buf, p.OwnScore)
	buf = binary.LittleEndian.AppendUint16(buf, p.AgeSec)
	buf = append(buf, uint8(len(rows)))
	for _, row := range rows {
		buf = binary.LittleEndian.AppendUint16(buf, row.Rank)
		buf = appendString(buf, clampStr(row.Name, MaxGuildNameBytes))
		buf = append(buf, row.Class)
		buf = binary.LittleEndian.AppendUint32(buf, row.Score)
	}
	return buf
}

// DecodeLeaderboardPage parses an ExtTagLeaderboardPage payload.
func DecodeLeaderboardPage(b []byte) (LeaderboardPage, error) {
	r := reader{b: b}
	var p LeaderboardPage
	var err error
	if p.Board, err = r.readU8(); err != nil {
		return LeaderboardPage{}, err
	}
	if p.Board >= BoardExtCount {
		return LeaderboardPage{}, ErrLimitExceed
	}
	if p.Page, err = r.readU8(); err != nil {
		return LeaderboardPage{}, err
	}
	if p.Total, err = r.readU16(); err != nil {
		return LeaderboardPage{}, err
	}
	if p.OwnRank, err = r.readU16(); err != nil {
		return LeaderboardPage{}, err
	}
	if p.OwnScore, err = r.readU32(); err != nil {
		return LeaderboardPage{}, err
	}
	if p.AgeSec, err = r.readU16(); err != nil {
		return LeaderboardPage{}, err
	}
	n, err := r.readU8()
	if err != nil {
		return LeaderboardPage{}, err
	}
	if int(n) > MaxBoardPageRows {
		return LeaderboardPage{}, ErrLimitExceed
	}
	p.Rows = make([]LeaderboardPageRow, n)
	for i := range p.Rows {
		row := &p.Rows[i]
		if row.Rank, err = r.readU16(); err != nil {
			return LeaderboardPage{}, err
		}
		if row.Name, err = r.readBoundedString(MaxGuildNameBytes); err != nil {
			return LeaderboardPage{}, err
		}
		if row.Class, err = r.readU8(); err != nil {
			return LeaderboardPage{}, err
		}
		if row.Score, err = r.readU32(); err != nil {
			return LeaderboardPage{}, err
		}
	}
	return p, nil
}

// GuildRankView is one guild rank's permissions (protocol mirror of progression.GuildRankPerm).
type GuildRankView struct {
	Flags       uint8
	GoldPerDay  uint32
	ItemsPerDay uint16
}

// GuildBankSlotView is one guild bank stack.
type GuildBankSlotView struct {
	ItemID string
	Count  uint16
}

// GuildLogView is one guild bank transaction.
type GuildLogView struct {
	At       int64 // unix seconds
	Member   string
	Withdraw bool
	ItemID   string // empty for gold
	Count    uint32
}

// GuildDetail is the ExtTagGuildDetail payload.
type GuildDetail struct {
	MyRank    uint8
	Level     uint16
	XP        uint32
	NextXP    uint32
	MOTD      string
	Ranks     [GuildRankSlots]GuildRankView
	BankGold  uint32
	GoldLeft  uint32 // the player's remaining gold withdrawals today
	ItemsLeft uint16 // the player's remaining item withdrawals today
	Bank      []GuildBankSlotView
	Log       []GuildLogView // newest last
}

// AppendGuildDetail appends the ExtTagGuildDetail payload.
func AppendGuildDetail(buf []byte, g GuildDetail) []byte {
	buf = append(buf, g.MyRank)
	buf = binary.LittleEndian.AppendUint16(buf, g.Level)
	buf = binary.LittleEndian.AppendUint32(buf, g.XP)
	buf = binary.LittleEndian.AppendUint32(buf, g.NextXP)
	buf = appendString(buf, clampStr(g.MOTD, 240))
	for _, rk := range g.Ranks {
		buf = append(buf, rk.Flags)
		buf = binary.LittleEndian.AppendUint32(buf, rk.GoldPerDay)
		buf = binary.LittleEndian.AppendUint16(buf, rk.ItemsPerDay)
	}
	buf = binary.LittleEndian.AppendUint32(buf, g.BankGold)
	buf = binary.LittleEndian.AppendUint32(buf, g.GoldLeft)
	buf = binary.LittleEndian.AppendUint16(buf, g.ItemsLeft)
	bank := g.Bank
	if len(bank) > MaxGuildBankView {
		bank = bank[:MaxGuildBankView]
	}
	buf = append(buf, uint8(len(bank)))
	for _, s := range bank {
		buf = appendString(buf, clampStr(s.ItemID, MaxNameLen))
		buf = binary.LittleEndian.AppendUint16(buf, s.Count)
	}
	log := g.Log
	if len(log) > MaxGuildLogView {
		log = log[len(log)-MaxGuildLogView:]
	}
	buf = append(buf, uint8(len(log)))
	for _, l := range log {
		buf = binary.LittleEndian.AppendUint64(buf, uint64(l.At))
		buf = appendString(buf, clampStr(l.Member, MaxNameLen))
		if l.Withdraw {
			buf = append(buf, 1)
		} else {
			buf = append(buf, 0)
		}
		buf = appendString(buf, clampStr(l.ItemID, MaxNameLen))
		buf = binary.LittleEndian.AppendUint32(buf, l.Count)
	}
	return buf
}

// DecodeGuildDetail parses an ExtTagGuildDetail payload.
func DecodeGuildDetail(b []byte) (GuildDetail, error) {
	r := reader{b: b}
	var g GuildDetail
	var err error
	if g.MyRank, err = r.readU8(); err != nil {
		return GuildDetail{}, err
	}
	if g.Level, err = r.readU16(); err != nil {
		return GuildDetail{}, err
	}
	if g.XP, err = r.readU32(); err != nil {
		return GuildDetail{}, err
	}
	if g.NextXP, err = r.readU32(); err != nil {
		return GuildDetail{}, err
	}
	if g.MOTD, err = r.readBoundedString(240); err != nil {
		return GuildDetail{}, err
	}
	for i := range g.Ranks {
		if g.Ranks[i].Flags, err = r.readU8(); err != nil {
			return GuildDetail{}, err
		}
		if g.Ranks[i].GoldPerDay, err = r.readU32(); err != nil {
			return GuildDetail{}, err
		}
		if g.Ranks[i].ItemsPerDay, err = r.readU16(); err != nil {
			return GuildDetail{}, err
		}
	}
	if g.BankGold, err = r.readU32(); err != nil {
		return GuildDetail{}, err
	}
	if g.GoldLeft, err = r.readU32(); err != nil {
		return GuildDetail{}, err
	}
	if g.ItemsLeft, err = r.readU16(); err != nil {
		return GuildDetail{}, err
	}
	n, err := r.readU8()
	if err != nil {
		return GuildDetail{}, err
	}
	if int(n) > MaxGuildBankView {
		return GuildDetail{}, ErrLimitExceed
	}
	g.Bank = make([]GuildBankSlotView, n)
	for i := range g.Bank {
		if g.Bank[i].ItemID, err = r.readBoundedString(MaxNameLen); err != nil {
			return GuildDetail{}, err
		}
		if g.Bank[i].Count, err = r.readU16(); err != nil {
			return GuildDetail{}, err
		}
	}
	if n, err = r.readU8(); err != nil {
		return GuildDetail{}, err
	}
	if int(n) > MaxGuildLogView {
		return GuildDetail{}, ErrLimitExceed
	}
	g.Log = make([]GuildLogView, n)
	for i := range g.Log {
		l := &g.Log[i]
		at, err := r.readU64()
		if err != nil {
			return GuildDetail{}, err
		}
		l.At = int64(at)
		if l.Member, err = r.readBoundedString(MaxNameLen); err != nil {
			return GuildDetail{}, err
		}
		w, err := r.readU8()
		if err != nil {
			return GuildDetail{}, err
		}
		l.Withdraw = w != 0
		if l.ItemID, err = r.readBoundedString(MaxNameLen); err != nil {
			return GuildDetail{}, err
		}
		if l.Count, err = r.readU32(); err != nil {
			return GuildDetail{}, err
		}
	}
	return g, nil
}

// Role queue states (RoleQueueView.State).
const (
	RoleQueueIdle     uint8 = 0
	RoleQueueQueued   uint8 = 1
	RoleQueueProposal uint8 = 2 // a group was found: answer the ready check
	RoleQueueForming  uint8 = 3 // everyone accepted: the group is moving into its instance
)

// RoleQueueView is the ExtTagRoleQueue payload: the role-based group finder state of one player.
type RoleQueueView struct {
	State      uint8
	Roles      uint8 // QueueRoleTank|Healer|DPS the player queued as
	Raid       bool
	Random     bool
	Wing       uint8
	Difficulty uint8
	WaitedSec  uint16
	// EstWaitSec is the server's estimate from the recent waits of players matched in the player's roles (RoleQueueWaitUnknown without data).
	EstWaitSec uint16
	// Queued is how many players are queued as tank, healer and DPS for the same dungeon and difficulty.
	Queued [3]uint16
	// Proposal fields (State RoleQueueProposal / RoleQueueForming).
	AssignedRole   uint8
	ProposalLeft   uint8 // seconds left to answer
	ProposalSize   uint8
	ProposalAccept uint8 // members who accepted
	MyAnswer       uint8 // 0 pending, 1 accepted, 2 declined
	// LockoutSec is the remaining queue lockout after declining a ready check.
	LockoutSec uint16
}

// AppendRoleQueue appends the ExtTagRoleQueue payload.
func AppendRoleQueue(buf []byte, v RoleQueueView) []byte {
	var flags uint8
	if v.Raid {
		flags |= 1
	}
	if v.Random {
		flags |= 2
	}
	buf = append(buf, v.State, v.Roles, flags, v.Wing, v.Difficulty)
	buf = binary.LittleEndian.AppendUint16(buf, v.WaitedSec)
	buf = binary.LittleEndian.AppendUint16(buf, v.EstWaitSec)
	for _, n := range v.Queued {
		buf = binary.LittleEndian.AppendUint16(buf, n)
	}
	buf = append(buf, v.AssignedRole, v.ProposalLeft, v.ProposalSize, v.ProposalAccept, v.MyAnswer)
	return binary.LittleEndian.AppendUint16(buf, v.LockoutSec)
}

// DecodeRoleQueue parses an ExtTagRoleQueue payload.
func DecodeRoleQueue(b []byte) (RoleQueueView, error) {
	if len(b) != 5+4+6+5+2 {
		return RoleQueueView{}, ErrLimitExceed
	}
	v := RoleQueueView{State: b[0], Roles: b[1], Raid: b[2]&1 != 0, Random: b[2]&2 != 0, Wing: b[3], Difficulty: b[4]}
	v.WaitedSec = binary.LittleEndian.Uint16(b[5:])
	v.EstWaitSec = binary.LittleEndian.Uint16(b[7:])
	for i := range v.Queued {
		v.Queued[i] = binary.LittleEndian.Uint16(b[9+2*i:])
	}
	v.AssignedRole, v.ProposalLeft, v.ProposalSize, v.ProposalAccept, v.MyAnswer = b[15], b[16], b[17], b[18], b[19]
	v.LockoutSec = binary.LittleEndian.Uint16(b[20:])
	if v.State > RoleQueueForming || v.Roles > 7 || v.MyAnswer > 2 {
		return RoleQueueView{}, ErrLimitExceed
	}
	return v, nil
}

// Party ready check answers (PartyMemberDetail.Ready).
const (
	ReadyUnknown  uint8 = 0
	ReadyYes      uint8 = 1
	ReadyNo       uint8 = 2
	ReadyNoAnswer uint8 = 3 // the check ended without an answer
)

// PartyMemberDetail is one real member of the player's party or raid group.
type PartyMemberDetail struct {
	Name   string
	Class  uint8
	Level  uint16
	Online bool
	Zone   string
	Ready  uint8
}

// PartyDetail is the ExtTagPartyDetail payload.
type PartyDetail struct {
	Leader  string
	Raid    bool
	Cap     uint8               // 5 or 10
	Members []PartyMemberDetail // leader first
	// ReadyLeft is the seconds left on a running ready check (0 = none running).
	ReadyLeft uint8
}

// AppendPartyDetail appends the ExtTagPartyDetail payload.
func AppendPartyDetail(buf []byte, p PartyDetail) []byte {
	buf = appendString(buf, clampStr(p.Leader, MaxNameLen))
	var flags uint8
	if p.Raid {
		flags |= 1
	}
	buf = append(buf, flags, p.Cap, p.ReadyLeft)
	members := p.Members
	if len(members) > MaxPartyDetailMembers {
		members = members[:MaxPartyDetailMembers]
	}
	buf = append(buf, uint8(len(members)))
	for _, m := range members {
		buf = appendString(buf, clampStr(m.Name, MaxNameLen))
		buf = append(buf, m.Class)
		buf = binary.LittleEndian.AppendUint16(buf, m.Level)
		online := uint8(0)
		if m.Online {
			online = 1
		}
		buf = append(buf, online)
		buf = appendString(buf, clampStr(m.Zone, MaxNameLen))
		buf = append(buf, m.Ready)
	}
	return buf
}

// DecodePartyDetail parses an ExtTagPartyDetail payload.
func DecodePartyDetail(b []byte) (PartyDetail, error) {
	r := reader{b: b}
	var p PartyDetail
	var err error
	if p.Leader, err = r.readBoundedString(MaxNameLen); err != nil {
		return PartyDetail{}, err
	}
	flags, err := r.readU8()
	if err != nil {
		return PartyDetail{}, err
	}
	p.Raid = flags&1 != 0
	if p.Cap, err = r.readU8(); err != nil {
		return PartyDetail{}, err
	}
	if p.ReadyLeft, err = r.readU8(); err != nil {
		return PartyDetail{}, err
	}
	n, err := r.readU8()
	if err != nil {
		return PartyDetail{}, err
	}
	if int(n) > MaxPartyDetailMembers {
		return PartyDetail{}, ErrLimitExceed
	}
	p.Members = make([]PartyMemberDetail, n)
	for i := range p.Members {
		m := &p.Members[i]
		if m.Name, err = r.readBoundedString(MaxNameLen); err != nil {
			return PartyDetail{}, err
		}
		if m.Class, err = r.readU8(); err != nil {
			return PartyDetail{}, err
		}
		if m.Level, err = r.readU16(); err != nil {
			return PartyDetail{}, err
		}
		online, err := r.readU8()
		if err != nil {
			return PartyDetail{}, err
		}
		m.Online = online != 0
		if m.Zone, err = r.readBoundedString(MaxNameLen); err != nil {
			return PartyDetail{}, err
		}
		if m.Ready, err = r.readU8(); err != nil {
			return PartyDetail{}, err
		}
		if m.Ready > ReadyNoAnswer {
			return PartyDetail{}, ErrLimitExceed
		}
	}
	return p, nil
}

// ChatState is the ExtTagChatState payload.
type ChatState struct {
	MutedSec uint16 // seconds left on the flood mute
	ReplyTo  string // who /r answers
}

// AppendChatState appends the ExtTagChatState payload.
func AppendChatState(buf []byte, c ChatState) []byte {
	buf = binary.LittleEndian.AppendUint16(buf, c.MutedSec)
	return appendString(buf, clampStr(c.ReplyTo, MaxNameLen))
}

// DecodeChatState parses an ExtTagChatState payload.
func DecodeChatState(b []byte) (ChatState, error) {
	r := reader{b: b}
	var c ChatState
	var err error
	if c.MutedSec, err = r.readU16(); err != nil {
		return ChatState{}, err
	}
	if c.ReplyTo, err = r.readBoundedString(MaxNameLen); err != nil {
		return ChatState{}, err
	}
	return c, nil
}
