package sim

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

// PresetOpsTargets lists known cross-realm / room targets selectable in Report & Moderation UI.
var PresetOpsTargets = [4]string{
	"影刃·零",
	"霜语·暗星",
	"铁砧-风鸣群岛",
	"白芷-晨曦港",
}

// PresetReportReasons lists the 4 structured player report categories.
var PresetReportReasons = [4]string{
	"疑似使用外挂 / 加速作弊",
	"恶意刷屏 / 违规言论",
	"虚假交易 / 欺诈行为",
	"副本恶意挂机 / 消极游戏",
}

// PresetGMAnnouncements lists 4 quick-broadcast operational announcement templates.
var PresetGMAnnouncements = [4]struct {
	Kind  uint8
	Title string
	Body  string
}{
	{Kind: 0, Title: "星落之夜双倍掉率开启", Body: "全服大世界宝箱、世界事件与副本首领掉率提升，按 F6 前往活动中心领 300 结晶！"},
	{Kind: 1, Title: "服务器例行热更新通知", Body: "预计 30 分钟后进行不停服热更新，请各位冒险者合理安排副本进度。"},
	{Kind: 2, Title: "紧急补偿发放公告", Body: "感谢冒险者支持，输入礼包码 AETHER2026 即可领取 300 星辉结晶与 200 金币补偿！"},
	{Kind: 3, Title: "反作弊安全盾封禁公示", Body: "安全盾已完成新一轮异常加速与脚本巡检，维护公平竞技环境，欢迎积极举报。"},
}

type peerAntiCheatState struct {
	score       uint16
	flags       uint8
	cmdWindowTk uint64
	cmdCount    int
	lastCmdKind uint8
	lastCmdArg  uint8
	sameCmdCnt  int
	// strikeTick is the tick each detector last reported a strike to the hub's escalation (LiveOpsHub.ReportViolation), so one burst counts once per second per detector.
	strikeTick map[string]uint64
	// afk is set once the player stayed idle for the hub's AFK policy FlagAfter (see World.StepAFK).
	afk    bool
	alerts []string
}

// LiveOpsHub holds thread-safe authoritative operational state shared across rooms
// on a Server (announcements, player reports, bans/mutes, and anti-cheat audit logs).
type LiveOpsHub struct {
	mu            sync.RWMutex
	nextAnnID     uint16
	nextReportID  uint32
	gmNames       map[string]bool
	announcements []protocol.AnnouncementView
	// reports is the moderation queue in memory, newest first (at most MaxReportsInMemory); reportStore keeps every report when attached.
	reports     []progression.ReportRecord
	reportStore progression.ReportStore
	// reportTimes holds each reporter's report times within the last reportWindow, for the per-reporter rate limit.
	reportTimes map[string][]time.Time
	// chatLogs keeps the last chatLogLines chat lines the server logged for each character (canonical name), captured into reports.
	chatLogs  map[string][]progression.ReportChatLine
	chatSweep int
	// cheat is the anti-cheat escalation state (see ReportViolation).
	cheat cheatState
	// afk is the idle policy the rooms apply (see World.StepAFK).
	afk AFKPolicy
	// motd is the message of the day and version notes sent at login (motd.go); settings persists it when attached.
	motd     MOTD
	settings progression.SettingsStore
	bans     map[string]sanctionEntry // keyed by banKey(target, kind)
	alerts   []string
	// mail routes player and system letters between rooms sharing this hub (see mailCourier).
	mail *mailCourier
	// social is the server-wide guild / friend / Auction House / leaderboard / PvP / LFG registry (see SocialHub), created on first use.
	social *SocialHub
	// now is the clock used for sanction expiry; nil uses time.Now.
	now func() time.Time
	// store persists bans and mutes when set (see AttachSanctionStore).
	store progression.SanctionStore
	// sanctionWriter writes sanction changes to store off the World goroutines, strictly in order and retried on failure (the same writer the SocialHub uses); created on first use.
	sanctionWriter *socialWriter
	// listeners are told about every new ban or mute, outside mu, so servers can kick online targets.
	listeners []func(target string, kind uint8, reason string)
	// holds are short in-memory join blocks keyed by canonical name (see HoldCharacter): IsBanned reports them, so the join path every server already runs refuses the character while an operator rewrites its save.
	holds map[string]holdEntry
	// metrics are the anti-cheat and economy gauges exported on /metrics (see metrics.go).
	metrics opsMetrics
}

type holdEntry struct {
	reason string
	count  int
}

// OnlinePlayer is one character currently in a room, as tracked by the shared SocialHub presence registry the rooms keep up to date.
type OnlinePlayer struct {
	Name    string `json:"name"`
	Class   uint8  `json:"class"`
	Level   uint16 `json:"level"`
	Zone    string `json:"zone"`
	RoomTag string `json:"room"`
}

// OnlinePlayers lists every character the rooms sharing this hub registered as online, sorted by name.
func (h *LiveOpsHub) OnlinePlayers() []OnlinePlayer {
	s := h.Social()
	s.mu.Lock()
	out := make([]OnlinePlayer, 0, len(s.online))
	for _, e := range s.online {
		out = append(out, OnlinePlayer{Name: e.Name, Class: e.Class, Level: e.Level, Zone: e.Zone, RoomTag: e.RoomTag})
	}
	s.mu.Unlock()
	slices.SortFunc(out, func(a, b OnlinePlayer) int {
		return strings.Compare(progression.CanonicalName(a.Name), progression.CanonicalName(b.Name))
	})
	return out
}

// OnlinePlayer returns the presence of one online character.
func (h *LiveOpsHub) OnlinePlayer(name string) (OnlinePlayer, bool) {
	e, ok := h.Social().onlineEntry(name)
	if !ok {
		return OnlinePlayer{}, false
	}
	return OnlinePlayer{Name: e.Name, Class: e.Class, Level: e.Level, Zone: e.Zone, RoomTag: e.RoomTag}, true
}

// HoldCharacter blocks name from joining (IsBanned reports reason while held) until the returned release runs, without recording a ban: operator tools that rewrite an offline character's save use it so the character cannot log in midway and overwrite the rewrite. Holds nest; release is idempotent.
func (h *LiveOpsHub) HoldCharacter(name, reason string) (release func()) {
	key := normPlayerName(name)
	if key == "" {
		return func() {}
	}
	h.mu.Lock()
	if h.holds == nil {
		h.holds = make(map[string]holdEntry)
	}
	e := h.holds[key]
	e.count++
	if e.reason == "" {
		e.reason = reason
	}
	h.holds[key] = e
	h.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			e := h.holds[key]
			if e.count <= 1 {
				delete(h.holds, key)
				return
			}
			e.count--
			h.holds[key] = e
		})
	}
}

func (h *LiveOpsHub) held(target string) (string, bool) {
	key := normPlayerName(target)
	h.mu.RLock()
	defer h.mu.RUnlock()
	e, ok := h.holds[key]
	return e.reason, ok
}

// ResetReports drops every queued player report, including the sample report NewLiveOpsHub seeds for the offline demo, so a dedicated server's moderation queue only holds reports its players filed.
func (h *LiveOpsHub) ResetReports() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reports = nil
	clear(h.reportTimes)
}

// reportPanelSize is how many of the newest reports the in-game GM panel (OpsSystemView.Reports) and ReviewReport address by index.
const reportPanelSize = 8

// Reports returns the newest reports of the moderation queue as the in-game GM panel shows them (at most reportPanelSize), newest first.
func (h *LiveOpsHub) Reports() []protocol.PlayerReportView {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.reportViewsLocked()
}

func (h *LiveOpsHub) reportViewsLocked() []protocol.PlayerReportView {
	n := min(len(h.reports), reportPanelSize)
	if n == 0 {
		return nil
	}
	out := make([]protocol.PlayerReportView, n)
	for i, r := range h.reports[:n] {
		out[i] = reportView(r)
	}
	return out
}

func reportView(r progression.ReportRecord) protocol.PlayerReportView {
	status := uint8(0)
	switch r.Status {
	case progression.ReportUpheld:
		status = 1
	case progression.ReportDismissed:
		status = 2
	}
	reason := reportCategoryLabel(r.Category)
	if r.Note != "" {
		reason += "：" + r.Note
	}
	return protocol.PlayerReportView{ID: uint16(r.ID), Reporter: r.Reporter, Target: r.Target, Reason: reason, Status: status}
}

// reportCategoryLabel is the Chinese label of a report category key, shown in the in-game GM panel and in-game notices.
func reportCategoryLabel(key string) string {
	switch key {
	case "chat":
		return "违规聊天"
	case "cheating":
		return "疑似作弊"
	case "name":
		return "不当角色名"
	}
	return key
}

// Sanctions returns every active ban (kind 0) and mute (kind 1) with its expiry (zero for permanent), sorted by kind then target.
func (h *LiveOpsHub) Sanctions() []progression.Sanction {
	h.mu.RLock()
	defer h.mu.RUnlock()
	now := h.clock()
	var out []progression.Sanction
	for _, b := range h.bans {
		if !b.active(now) {
			continue
		}
		out = append(out, progression.Sanction{Target: b.view.Target, Kind: b.view.Kind, Reason: b.view.Reason, CreatedAt: b.createdAt, ExpiresAt: b.expiresAt})
	}
	slices.SortFunc(out, func(a, b progression.Sanction) int {
		if a.Kind != b.Kind {
			return int(a.Kind) - int(b.Kind)
		}
		return strings.Compare(progression.CanonicalName(a.Target), progression.CanonicalName(b.Target))
	})
	return out
}

// sanctionEntry is a ban or mute with its absolute expiry; the wire view's RemainingMin is derived from expiresAt when read.
type sanctionEntry struct {
	view      protocol.BanRecordView
	createdAt time.Time
	expiresAt time.Time // zero means permanent
}

func (e sanctionEntry) active(now time.Time) bool {
	return e.expiresAt.IsZero() || now.Before(e.expiresAt)
}

// remainingMinutes rounds the time left up to whole minutes, capped to the wire field; permanent sanctions report 0.
func (e sanctionEntry) remainingMinutes(now time.Time) uint16 {
	if e.expiresAt.IsZero() {
		return 0
	}
	left := e.expiresAt.Sub(now)
	if left <= 0 {
		return 0
	}
	mins := (left + time.Minute - 1) / time.Minute
	if mins > math.MaxUint16 {
		return math.MaxUint16
	}
	return uint16(mins)
}

// NewLiveOpsHub constructs an initialized LiveOpsHub with default operational announcements.
func NewLiveOpsHub() *LiveOpsHub {
	h := &LiveOpsHub{
		nextAnnID:    3,
		nextReportID: 1,
		gmNames:      make(map[string]bool),
		bans:         make(map[string]sanctionEntry),
		mail:         newMailCourier(),
		announcements: []protocol.AnnouncementView{
			{ID: 1, Kind: 0, Title: "3.2「星落之夜」庆典开启", Body: "登录签到即领 300 星辉结晶，按 F6 参与星陨世界事件与 S1 星穹纪元通行证！"},
			{ID: 2, Kind: 3, Title: "反作弊安全盾实时护航", Body: "服务端权威位移校验与指令限流已开启，按 F8 可查看安全状态或提交违规举报。"},
			{ID: 3, Kind: 1, Title: "官方公测福利码派送中", Body: "输入礼包码 AETHER2026 / STARFALL888 / WELCOME666 即可免费兑换结晶与强化碎片。"},
		},
		reports: []progression.ReportRecord{
			{ID: 1, CreatedAt: time.Now(), Reporter: "白芷-晨曦港", Target: "影刃·零", Category: "cheating", Note: "疑似使用外挂 / 加速作弊", Status: progression.ReportOpen, ChatLog: []progression.ReportChatLine{}},
		},
		reportTimes: make(map[string][]time.Time),
		chatLogs:    make(map[string][]progression.ReportChatLine),
		afk:         DefaultAFKPolicy(),
		motd:        DefaultMOTD(),
	}
	h.cheat.policy = DefaultEscalationPolicy()
	created := time.Now()
	h.bans[banKey("影刃·零", 1)] = sanctionEntry{
		view:      protocol.BanRecordView{Target: "影刃·零", Kind: 1, Reason: "世界频道刷屏禁言"},
		createdAt: created,
		expiresAt: created.Add(60 * time.Minute),
	}
	return h
}

// SetClock replaces the clock used for sanction expiry (tests).
func (h *LiveOpsHub) SetClock(now func() time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.now = now
}

func (h *LiveOpsHub) clock() time.Time {
	if h.now != nil {
		return h.now()
	}
	return time.Now()
}

// AttachSanctionStore loads the bans and mutes persisted in store, replacing the in-memory sample entries, and persists every later change there. Expired records are dropped from the store while loading.
func (h *LiveOpsHub) AttachSanctionStore(store progression.SanctionStore) error {
	if store == nil {
		return nil
	}
	list, err := store.ListSanctions()
	if err != nil {
		return fmt.Errorf("load sanctions: %w", err)
	}
	h.mu.Lock()
	now := h.clock()
	h.store = store
	clear(h.bans)
	var expired []progression.Sanction
	for _, sn := range list {
		if !sn.Active(now) {
			expired = append(expired, sn)
			continue
		}
		h.bans[banKey(sn.Target, sn.Kind)] = sanctionEntry{
			view:      protocol.BanRecordView{Target: sn.Target, Kind: sn.Kind, Reason: sn.Reason},
			createdAt: sn.CreatedAt,
			expiresAt: sn.ExpiresAt,
		}
	}
	h.mu.Unlock()
	for _, sn := range expired {
		if err := store.DeleteSanction(sn.Target, sn.Kind); err != nil {
			return fmt.Errorf("drop expired sanction %q: %w", sn.Target, err)
		}
	}
	return nil
}

// OnSanction registers fn to run after every ban (kind 0) or mute (kind 1) is recorded. fn runs on the caller's goroutine without the hub lock held.
func (h *LiveOpsHub) OnSanction(fn func(target string, kind uint8, reason string)) {
	if fn == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.listeners = append(h.listeners, fn)
}

// sanctionPersistWait bounds how long an operator call that reports persistence errors (BanPlayerFor, MutePlayerFor) waits for its queued write.
const sanctionPersistWait = 5 * time.Second

// persistSanctionLocked queues a sanction store write on the sanction writer. The caller holds h.mu; enqueueing never blocks.
func (h *LiveOpsHub) persistSanctionLocked(desc string, op func(progression.SanctionStore) error) {
	store := h.store
	if store == nil {
		return
	}
	if h.sanctionWriter == nil {
		h.sanctionWriter = newSocialWriter(nil, h.RecordAntiCheatAlert, socialWriteRetryBase, socialWriteRetryMax)
	}
	h.sanctionWriter.enqueue(socialOp{desc: desc, run: func(progression.SocialStore) error { return op(store) }})
}

// FlushSanctions waits until every queued sanction write reached the store, giving up after socialFlushTimeout.
func (h *LiveOpsHub) FlushSanctions() error {
	h.mu.Lock()
	w := h.sanctionWriter
	h.mu.Unlock()
	if w == nil {
		return nil
	}
	done := make(chan struct{})
	w.enqueue(socialOp{desc: "flush sanctions", run: func(progression.SocialStore) error { close(done); return nil }})
	select {
	case <-done:
		return nil
	case <-time.After(socialFlushTimeout):
		return fmt.Errorf("sanction writes still pending after %s", socialFlushTimeout)
	}
}

// sanction records a ban or mute lasting d (d <= 0 is permanent), persists it, and notifies listeners. The write goes through the sanction writer; with wait the call blocks (up to sanctionPersistWait) for the first attempt and reports its error, otherwise it returns at once. A failed write keeps being retried either way.
func (h *LiveOpsHub) sanction(kind uint8, target, reason string, d time.Duration, wait bool) (protocol.BanRecordView, error) {
	target = strings.TrimSpace(target)
	reason = strings.TrimSpace(reason)
	h.mu.Lock()
	now := h.clock()
	entry := sanctionEntry{
		view:      protocol.BanRecordView{Target: target, Kind: kind, Reason: reason},
		createdAt: now,
	}
	if d > 0 {
		entry.expiresAt = now.Add(d)
	}
	h.bans[banKey(target, kind)] = entry
	persisted := h.store != nil
	first := make(chan error, 1)
	sn := progression.Sanction{Target: target, Kind: kind, Reason: reason, CreatedAt: entry.createdAt, ExpiresAt: entry.expiresAt}
	attempted := false // only touched by the writer goroutine
	h.persistSanctionLocked("save sanction "+target, func(st progression.SanctionStore) error {
		err := st.SaveSanction(sn)
		if !attempted {
			attempted = true
			first <- err
		}
		return err
	})
	listeners := slices.Clone(h.listeners)
	h.mu.Unlock()

	rec := entry.view
	rec.RemainingMin = entry.remainingMinutes(now)
	var err error
	if persisted && wait {
		select {
		case err = <-first:
		case <-time.After(sanctionPersistWait):
			err = errors.New("写入仍在排队")
		}
		if err != nil {
			h.RecordAntiCheatAlert(fmt.Sprintf("封禁/禁言记录持久化失败（%s）：%v，写入将自动重试", target, err))
		}
	}
	for _, fn := range listeners {
		fn(target, kind, reason)
	}
	return rec, err
}

// lift removes an active ban or mute and deletes its persisted record.
func (h *LiveOpsHub) lift(kind uint8, target string) bool {
	k := banKey(target, kind)
	h.mu.Lock()
	entry, ok := h.bans[k]
	if ok {
		delete(h.bans, k)
	}
	active := ok && entry.active(h.clock())
	if ok {
		h.persistSanctionLocked("delete sanction "+target, func(st progression.SanctionStore) error { return st.DeleteSanction(target, kind) })
	}
	h.mu.Unlock()
	return active
}

// activeSanction returns the reason of an unexpired sanction; an expired one is pruned from memory and the store.
func (h *LiveOpsHub) activeSanction(target string, kind uint8) (string, bool) {
	k := banKey(target, kind)
	h.mu.RLock()
	entry, ok := h.bans[k]
	now := h.clock()
	h.mu.RUnlock()
	if !ok {
		return "", false
	}
	if entry.active(now) {
		return entry.view.Reason, true
	}
	h.mu.Lock()
	// Re-check under the write lock: a new sanction may have replaced the expired one meanwhile.
	cur, still := h.bans[k]
	pruned := still && cur.createdAt.Equal(entry.createdAt) && !cur.active(now)
	if pruned {
		delete(h.bans, k)
		// Pruned on the caller's goroutine (often a World tick): the store delete goes through the writer instead of blocking here.
		t := entry.view.Target
		h.persistSanctionLocked("prune sanction "+t, func(st progression.SanctionStore) error { return st.DeleteSanction(t, kind) })
	}
	h.mu.Unlock()
	if still && !pruned && cur.active(now) {
		return cur.view.Reason, true
	}
	return "", false
}

func banKey(target string, kind uint8) string {
	return progression.CanonicalName(target) + ":" + strconv.Itoa(int(kind))
}

func normPlayerName(name string) string {
	return progression.CanonicalName(name)
}

// SetGMNames replaces the authorized GM character whitelist.
func (h *LiveOpsHub) SetGMNames(names ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	clear(h.gmNames)
	for _, n := range names {
		if k := normPlayerName(n); k != "" {
			h.gmNames[k] = true
		}
	}
}

// AddGMName grants GM permissions to one character name.
func (h *LiveOpsHub) AddGMName(name string) {
	k := normPlayerName(name)
	if k == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.gmNames == nil {
		h.gmNames = make(map[string]bool)
	}
	h.gmNames[k] = true
}

// IsGMName reports whether name is authorized on the server GM whitelist.
func (h *LiveOpsHub) IsGMName(name string) bool {
	k := normPlayerName(name)
	if k == "" {
		return false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.gmNames[k]
}

// PostAnnouncement prepends a new live server announcement (capped at 6 recent items).
func (h *LiveOpsHub) PostAnnouncement(kind uint8, title, body string) protocol.AnnouncementView {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.nextAnnID++
	an := protocol.AnnouncementView{
		ID:    h.nextAnnID,
		Kind:  kind,
		Title: strings.TrimSpace(title),
		Body:  strings.TrimSpace(body),
	}
	if an.Title == "" {
		an.Title = "全服运营公告"
	}
	h.announcements = append([]protocol.AnnouncementView{an}, h.announcements...)
	if len(h.announcements) > 6 {
		h.announcements = h.announcements[:6]
	}
	return an
}

// Player report limits.
const (
	// ReportLimitPerHour is how many reports one character may file per reportWindow.
	ReportLimitPerHour = 5
	reportWindow       = time.Hour
	// ChatLogLines is how many of the reported player's last server-logged chat lines a report captures.
	ChatLogLines = 20
	// MaxReportsInMemory bounds the in-memory moderation queue; the report store keeps every report.
	MaxReportsInMemory = 2000
	// chatLogRetention drops a character's captured chat lines once its newest line is this old.
	chatLogRetention = 24 * time.Hour
)

// Report refusals.
var (
	ErrReportRateLimited = fmt.Errorf("举报过于频繁：每小时最多提交 %d 次举报", ReportLimitPerHour)
	ErrReportSelf        = errors.New("不能举报自己")
	ErrReportNoTarget    = errors.New("请指定要举报的玩家")
	ErrReportCategory    = errors.New("无效的举报类型")
	ErrReportNotFound    = errors.New("未找到该举报记录")
	ErrReportResolved    = errors.New("该举报已处理")
)

// LogChat records one chat line character name sent (after the server accepted it), keeping the last ChatLogLines per character for player reports.
func (h *LiveOpsHub) LogChat(name, channel, to, text string) {
	key := normPlayerName(name)
	if key == "" || strings.TrimSpace(text) == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.clock()
	if h.chatLogs == nil {
		h.chatLogs = make(map[string][]progression.ReportChatLine)
	}
	lines := append(h.chatLogs[key], progression.ReportChatLine{At: now, Channel: channel, To: to, Text: text})
	if len(lines) > ChatLogLines {
		lines = slices.Clone(lines[len(lines)-ChatLogLines:])
	}
	h.chatLogs[key] = lines
	h.chatSweep++
	if h.chatSweep >= 4096 {
		h.chatSweep = 0
		for k, l := range h.chatLogs {
			if len(l) == 0 || now.Sub(l[len(l)-1].At) > chatLogRetention {
				delete(h.chatLogs, k)
			}
		}
	}
}

// ChatLog returns the last chat lines the server logged for character name, oldest first.
func (h *LiveOpsHub) ChatLog(name string) []progression.ReportChatLine {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return slices.Clone(h.chatLogs[normPlayerName(name)])
}

// enqueueOpsWriteLocked queues fn on the hub's background writer (the one sanction writes use), strictly in order and retried on failure. The caller holds h.mu.
func (h *LiveOpsHub) enqueueOpsWriteLocked(desc string, fn func() error) {
	if h.sanctionWriter == nil {
		h.sanctionWriter = newSocialWriter(nil, h.RecordAntiCheatAlert, socialWriteRetryBase, socialWriteRetryMax)
	}
	h.sanctionWriter.enqueue(socialOp{desc: desc, run: func(progression.SocialStore) error { return fn() }})
}

// AttachReportStore loads the newest persisted reports into the moderation queue (replacing the in-memory sample) and rebuilds the per-reporter rate limit from them; every later report and resolution is written to store.
func (h *LiveOpsHub) AttachReportStore(store progression.ReportStore) error {
	if store == nil {
		return nil
	}
	list, _, err := store.ListReports("", 0, MaxReportsInMemory)
	if err != nil {
		return fmt.Errorf("load reports: %w", err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reportStore = store
	h.reports = list
	h.nextReportID = 0
	if h.reportTimes == nil {
		h.reportTimes = make(map[string][]time.Time)
	}
	clear(h.reportTimes)
	now := h.clock()
	for _, r := range list {
		h.nextReportID = max(h.nextReportID, r.ID)
		if now.Sub(r.CreatedAt) < reportWindow {
			key := normPlayerName(r.Reporter)
			h.reportTimes[key] = append(h.reportTimes[key], r.CreatedAt)
		}
	}
	return nil
}

// recentReportsLocked prunes and returns key's report times inside reportWindow.
func (h *LiveOpsHub) recentReportsLocked(key string, now time.Time) []time.Time {
	kept := h.reportTimes[key][:0]
	for _, at := range h.reportTimes[key] {
		if now.Sub(at) < reportWindow {
			kept = append(kept, at)
		}
	}
	if len(kept) == 0 {
		delete(h.reportTimes, key)
		return nil
	}
	h.reportTimes[key] = kept
	return kept
}

// SubmitReport files reporter's report of target for category (protocol.ReportCategory*) with an optional note. It captures target's last ChatLogLines server-logged chat lines, persists the report through the attached ReportStore, and refuses more than ReportLimitPerHour reports per reporter per hour.
func (h *LiveOpsHub) SubmitReport(reporter, target string, category uint8, note string) (progression.ReportRecord, error) {
	reporter, target = strings.TrimSpace(reporter), strings.TrimSpace(target)
	rk, tk := normPlayerName(reporter), normPlayerName(target)
	if tk == "" {
		return progression.ReportRecord{}, ErrReportNoTarget
	}
	if rk == tk {
		return progression.ReportRecord{}, ErrReportSelf
	}
	catKey := protocol.ReportCategoryKey(category)
	if catKey == "" {
		return progression.ReportRecord{}, ErrReportCategory
	}
	note = clampUTF8(strings.TrimSpace(note), protocol.MaxReportNote)
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.clock()
	if h.reportTimes == nil {
		h.reportTimes = make(map[string][]time.Time)
	}
	if rk != "" && len(h.recentReportsLocked(rk, now)) >= ReportLimitPerHour {
		return progression.ReportRecord{}, ErrReportRateLimited
	}
	h.nextReportID++
	rec := progression.ReportRecord{
		ID:        h.nextReportID,
		CreatedAt: now,
		Reporter:  reporter,
		Target:    target,
		Category:  catKey,
		Note:      note,
		ChatLog:   slices.Clone(h.chatLogs[tk]),
		Status:    progression.ReportOpen,
	}
	if rec.ChatLog == nil {
		rec.ChatLog = []progression.ReportChatLine{}
	}
	if rk != "" {
		h.reportTimes[rk] = append(h.reportTimes[rk], now)
	}
	h.reports = append([]progression.ReportRecord{rec}, h.reports...)
	if len(h.reports) > MaxReportsInMemory {
		h.reports = h.reports[:MaxReportsInMemory]
	}
	h.persistReportLocked(rec)
	return rec, nil
}

func (h *LiveOpsHub) persistReportLocked(rec progression.ReportRecord) {
	if store := h.reportStore; store != nil {
		h.enqueueOpsWriteLocked(fmt.Sprintf("save report %d", rec.ID), func() error { return store.SaveReport(rec) })
	}
}

// OpenReports counts the open reports among the newest MaxReportsInMemory.
func (h *LiveOpsHub) OpenReports() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	n := 0
	for _, r := range h.reports {
		if r.Status == progression.ReportOpen {
			n++
		}
	}
	return n
}

// ListReports returns up to limit reports with the given status (every report when status is ""), newest first, after skipping offset, and how many reports have that status: from the report store when one is attached (after the queued writes reached it), otherwise from memory. The status filter applies before paging.
func (h *LiveOpsHub) ListReports(status string, offset, limit int) ([]progression.ReportRecord, int, error) {
	offset, limit = max(0, offset), max(1, limit)
	h.mu.RLock()
	store := h.reportStore
	h.mu.RUnlock()
	if store != nil {
		if err := h.FlushSanctions(); err != nil {
			return nil, 0, err
		}
		return store.ListReports(status, offset, limit)
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	matching := h.reports
	if status != "" {
		matching = nil
		for _, r := range h.reports {
			if r.Status == status {
				matching = append(matching, r)
			}
		}
	}
	total := len(matching)
	if offset >= total {
		return nil, total, nil
	}
	return slices.Clone(matching[offset:min(total, offset+limit)]), total, nil
}

// ErrReportBanNotSaved reports that an upheld report's ban applies in memory but its first write to the sanction store failed (the write keeps being retried).
var ErrReportBanNotSaved = errors.New("report upheld and its ban applied, but the ban could not be saved yet")

// ResolveReport closes the open report id: upheld bans its target for banFor (0 means a day), otherwise it is dismissed. actor names the moderator; note is the resolution comment. A report older than the in-memory queue is loaded from the report store. It waits for the ban's first write and returns ErrReportBanNotSaved (with the resolved report) when that write failed.
func (h *LiveOpsHub) ResolveReport(id uint32, upheld bool, actor, note string, banFor time.Duration) (progression.ReportRecord, error) {
	return h.resolveReport(id, upheld, actor, note, banFor, true)
}

func (h *LiveOpsHub) resolveReport(id uint32, upheld bool, actor, note string, banFor time.Duration, waitBan bool) (progression.ReportRecord, error) {
	h.mu.RLock()
	inMemory := slices.ContainsFunc(h.reports, func(r progression.ReportRecord) bool { return r.ID == id })
	store := h.reportStore
	h.mu.RUnlock()
	var stored progression.ReportRecord
	if !inMemory && store != nil {
		// Older than the newest MaxReportsInMemory: the store has it (after the queued report writes reached it).
		if err := h.FlushSanctions(); err != nil {
			return progression.ReportRecord{}, err
		}
		rec, ok, err := store.LoadReport(id)
		if err != nil {
			return progression.ReportRecord{}, err
		}
		if !ok {
			return progression.ReportRecord{}, ErrReportNotFound
		}
		stored = rec
	} else if !inMemory {
		return progression.ReportRecord{}, ErrReportNotFound
	}
	h.mu.Lock()
	rec := &stored
	if idx := slices.IndexFunc(h.reports, func(r progression.ReportRecord) bool { return r.ID == id }); idx >= 0 {
		rec = &h.reports[idx]
	}
	if rec.Status != progression.ReportOpen {
		h.mu.Unlock()
		return *rec, ErrReportResolved
	}
	rec.Status = progression.ReportDismissed
	if upheld {
		rec.Status = progression.ReportUpheld
	}
	rec.ResolvedBy = actor
	rec.ResolvedAt = h.clock()
	rec.Resolution = strings.TrimSpace(note)
	out := *rec
	h.persistReportLocked(out)
	h.mu.Unlock()
	if upheld {
		if banFor <= 0 {
			banFor = 24 * time.Hour
		}
		if _, err := h.sanction(0, out.Target, "举报核实："+reportCategoryLabel(out.Category), banFor, waitBan); err != nil {
			return out, fmt.Errorf("%w: %v", ErrReportBanNotSaved, err)
		}
	}
	return out, nil
}

// ReviewReport resolves the report at idx of Reports (the in-game GM panel): ban upholds it and bans the target for a day, otherwise it is dismissed.
func (h *LiveOpsHub) ReviewReport(idx int, ban bool) (protocol.PlayerReportView, bool) {
	h.mu.RLock()
	if idx < 0 || idx >= min(len(h.reports), reportPanelSize) {
		h.mu.RUnlock()
		return protocol.PlayerReportView{}, false
	}
	id := h.reports[idx].ID
	h.mu.RUnlock()
	// Re-reviewing a closed report (ErrReportResolved) changes nothing and only reports its state again.
	// The in-game panel runs on a room goroutine, so it does not wait for the ban's store write (which keeps being retried).
	rec, err := h.resolveReport(id, ban, "GM", "", 24*time.Hour, false)
	if err != nil && !errors.Is(err, ErrReportResolved) {
		return protocol.PlayerReportView{}, false
	}
	return reportView(rec), true
}

// clampUTF8 cuts s to at most n bytes without splitting a character.
func clampUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// BanPlayer bans target for minutes (0 defaults to 1440 minutes).
func (h *LiveOpsHub) BanPlayer(target, reason string, minutes uint16) protocol.BanRecordView {
	if minutes == 0 {
		minutes = 1440
	}
	// In-game GM commands run on a World goroutine: the write is queued, never waited for.
	rec, _ := h.sanction(0, target, banReason(reason), time.Duration(minutes)*time.Minute, false)
	return rec
}

func banReason(reason string) string {
	if strings.TrimSpace(reason) == "" {
		return "违反游戏安全条例"
	}
	return reason
}

func muteReason(reason string) string {
	if strings.TrimSpace(reason) == "" {
		return "违规言论禁言"
	}
	return reason
}

// BanPlayerFor bans target for d (d <= 0 is permanent). The ban is applied even when persisting it fails; the error reports that the first write attempt failed (it keeps being retried). It waits for the write, so call it from operator tooling, not from a World tick.
func (h *LiveOpsHub) BanPlayerFor(target, reason string, d time.Duration) (protocol.BanRecordView, error) {
	return h.sanction(0, target, banReason(reason), d, true)
}

// UnbanPlayer removes an active ban for target.
func (h *LiveOpsHub) UnbanPlayer(target string) bool {
	return h.lift(0, target)
}

// MutePlayer mutes target from sending chat messages for minutes (0 defaults to 60 minutes).
func (h *LiveOpsHub) MutePlayer(target, reason string, minutes uint16) protocol.BanRecordView {
	if minutes == 0 {
		minutes = 60
	}
	rec, _ := h.sanction(1, target, muteReason(reason), time.Duration(minutes)*time.Minute, false)
	return rec
}

// MutePlayerFor mutes target for d (d <= 0 is permanent), with the same persistence contract as BanPlayerFor.
func (h *LiveOpsHub) MutePlayerFor(target, reason string, d time.Duration) (protocol.BanRecordView, error) {
	return h.sanction(1, target, muteReason(reason), d, true)
}

// UnmutePlayer lifts an active chat mute for target.
func (h *LiveOpsHub) UnmutePlayer(target string) bool {
	return h.lift(1, target)
}

// IsBanned checks if target has an unexpired account ban, or an operator hold (see HoldCharacter), and returns its reason.
func (h *LiveOpsHub) IsBanned(target string) (string, bool) {
	if reason, ok := h.held(target); ok {
		return reason, true
	}
	return h.activeSanction(target, 0)
}

// IsMuted checks if target has an unexpired chat mute and returns its reason.
func (h *LiveOpsHub) IsMuted(target string) (string, bool) {
	return h.activeSanction(target, 1)
}

// RecordAntiCheatAlert appends a global anti-cheat audit alert.
func (h *LiveOpsHub) RecordAntiCheatAlert(msg string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.alerts = append([]string{msg}, h.alerts...)
	if len(h.alerts) > 6 {
		h.alerts = h.alerts[:6]
	}
}

// Snapshot returns a thread-safe copy of live-ops data for HTTP Admin APIs or ProfileUpdate.
func (h *LiveOpsHub) Snapshot() (anns []protocol.AnnouncementView, reps []protocol.PlayerReportView, bans []protocol.BanRecordView, alerts []string) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	anns = append([]protocol.AnnouncementView(nil), h.announcements...)
	reps = h.reportViewsLocked()
	alerts = append([]string(nil), h.alerts...)
	now := h.clock()
	for _, b := range h.bans {
		if !b.active(now) {
			continue
		}
		view := b.view
		view.RemainingMin = b.remainingMinutes(now)
		bans = append(bans, view)
	}
	sort.Slice(bans, func(i, j int) bool {
		if bans[i].Kind != bans[j].Kind {
			return bans[i].Kind < bans[j].Kind
		}
		return bans[i].Target < bans[j].Target
	})
	return anns, reps, bans, alerts
}

// ---- anti-cheat escalation ----

// EscalationPolicy turns repeated anti-cheat violations into a temporary kick: Strikes violations (each detector counts at most once per second) within Window remove the character and lock it out for Lockout.
type EscalationPolicy struct {
	Strikes int
	Window  time.Duration
	Lockout time.Duration
}

// DefaultEscalationPolicy is five strikes within a minute, then a ten-minute lockout.
func DefaultEscalationPolicy() EscalationPolicy {
	return EscalationPolicy{Strikes: 5, Window: time.Minute, Lockout: 10 * time.Minute}
}

// CheatAlert is one anti-cheat event listed by the admin API: a strike a detector reported, or the escalation that kicked the character.
type CheatAlert struct {
	At       time.Time `json:"at"`
	Player   string    `json:"player"`
	Detector string    `json:"detector"`
	Detail   string    `json:"detail"`
	// Strikes is the number of strikes within the policy window when the alert was recorded.
	Strikes int `json:"strikes"`
	// Action is "strike" for a recorded violation, or "temporary_kick" when the strikes escalated.
	Action string `json:"action"`
	// LockoutUntil is when a temporary kick's lockout ends.
	LockoutUntil time.Time `json:"lockoutUntil,omitzero"`
}

// Cheat alert actions.
const (
	CheatActionStrike = "strike"
	CheatActionKick   = "temporary_kick"
)

// CheatLockoutReasonPrefix starts the ban reason of an escalation lockout, so the server can tell the player why it was removed (protocol.JoinRejectCheatKick).
const CheatLockoutReasonPrefix = "反作弊临时封禁"

// maxCheatAlerts bounds the alert list kept for the admin API.
const maxCheatAlerts = 500

type cheatState struct {
	policy  EscalationPolicy
	strikes map[string][]time.Time
	alerts  []CheatAlert // newest first
	kicks   uint64
}

// SetEscalationPolicy replaces the strike policy (operators tune it at startup; tests shorten it). A zero field keeps the default.
func (h *LiveOpsHub) SetEscalationPolicy(p EscalationPolicy) {
	def := DefaultEscalationPolicy()
	if p.Strikes <= 0 {
		p.Strikes = def.Strikes
	}
	if p.Window <= 0 {
		p.Window = def.Window
	}
	if p.Lockout <= 0 {
		p.Lockout = def.Lockout
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cheat.policy = p
}

// IsCheatLockout reports whether a ban reason is an escalation lockout.
func IsCheatLockout(reason string) bool { return strings.HasPrefix(reason, CheatLockoutReasonPrefix) }

// ReportViolation records one strike of detector against character player. When the strikes within the policy window reach the limit, the character is banned for the policy's lockout (which kicks it from every server sharing the hub), the strikes reset, and escalated reports true. Every strike and escalation is listed in CheatAlerts.
func (h *LiveOpsHub) ReportViolation(player, detector, detail string) (escalated bool) {
	key := normPlayerName(player)
	if key == "" {
		return false
	}
	h.mu.Lock()
	now := h.clock()
	pol := h.cheat.policy
	if pol.Strikes <= 0 {
		pol = DefaultEscalationPolicy()
	}
	if h.cheat.strikes == nil {
		h.cheat.strikes = make(map[string][]time.Time)
	}
	kept := h.cheat.strikes[key][:0]
	for _, at := range h.cheat.strikes[key] {
		if now.Sub(at) < pol.Window {
			kept = append(kept, at)
		}
	}
	kept = append(kept, now)
	alert := CheatAlert{At: now, Player: strings.TrimSpace(player), Detector: detector, Detail: detail, Strikes: len(kept), Action: CheatActionStrike}
	h.cheatAlertLocked(alert)
	if len(kept) < pol.Strikes {
		h.cheat.strikes[key] = kept
		h.mu.Unlock()
		return false
	}
	delete(h.cheat.strikes, key)
	h.cheat.kicks++
	kick := alert
	kick.Action = CheatActionKick
	kick.LockoutUntil = now.Add(pol.Lockout)
	kick.Detail = fmt.Sprintf("%d 次违规（%s）在 %s 内，临时封禁 %s", len(kept), detector, pol.Window, pol.Lockout)
	h.cheatAlertLocked(kick)
	h.mu.Unlock()
	h.RecordAntiCheatAlert(fmt.Sprintf("[%s] %s", kick.Player, kick.Detail))
	_, _ = h.sanction(0, player, fmt.Sprintf("%s：多次触发反作弊检测（%s）", CheatLockoutReasonPrefix, detector), pol.Lockout, false)
	return true
}

func (h *LiveOpsHub) cheatAlertLocked(a CheatAlert) {
	h.cheat.alerts = append([]CheatAlert{a}, h.cheat.alerts...)
	if len(h.cheat.alerts) > maxCheatAlerts {
		h.cheat.alerts = h.cheat.alerts[:maxCheatAlerts]
	}
}

// CheatAlerts returns the anti-cheat strikes and escalations, newest first.
func (h *LiveOpsHub) CheatAlerts() []CheatAlert {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return slices.Clone(h.cheat.alerts)
}

// CheatKicks returns how many times repeated violations escalated to a temporary kick.
func (h *LiveOpsHub) CheatKicks() uint64 {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.cheat.kicks
}

// ClearStrikes forgets player's pending strikes (a GM reset).
func (h *LiveOpsHub) ClearStrikes(player string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.cheat.strikes, normPlayerName(player))
}

// ---- idle (AFK) handling ----

// AFKPolicy flags a player idle for FlagAfter as away from keyboard (out of the group finders, no World Boss or PvP credit) and disconnects it, after saving, once idle for KickAfter.
type AFKPolicy struct {
	FlagAfter time.Duration
	KickAfter time.Duration
}

// Default AFK policy: flagged after 15 minutes without input, disconnected after 20.
const (
	DefaultAFKFlagAfter = 15 * time.Minute
	DefaultAFKKickAfter = 20 * time.Minute
)

// DefaultAFKPolicy returns the default AFK policy.
func DefaultAFKPolicy() AFKPolicy {
	return AFKPolicy{FlagAfter: DefaultAFKFlagAfter, KickAfter: DefaultAFKKickAfter}
}

// SetAFKPolicy replaces the idle policy of every room sharing the hub. A zero FlagAfter keeps the default; KickAfter is raised to at least FlagAfter.
func (h *LiveOpsHub) SetAFKPolicy(p AFKPolicy) {
	if p.FlagAfter <= 0 {
		p.FlagAfter = DefaultAFKFlagAfter
	}
	if p.KickAfter < p.FlagAfter {
		p.KickAfter = p.FlagAfter
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.afk = p
}

// AFKPolicy returns the idle policy in force.
func (h *LiveOpsHub) AFKPolicy() AFKPolicy {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.afk.FlagAfter <= 0 {
		return DefaultAFKPolicy()
	}
	return h.afk
}

// AFKKickReason is the notice a player disconnected for idling receives.
const AFKKickReason = "长时间未操作，已保存进度并断开连接"

// IsAFK reports whether the human at peer is flagged away from keyboard.
func (w *World) IsAFK(peer netplay.PeerID) bool {
	p := w.players[peer]
	return p != nil && !p.isBot && p.ac.afk
}

// StepAFK applies the hub's idle policy to this room's humans and returns the peers idle past KickAfter, whose profiles it has queued for saving; the server disconnects them. A player idle past FlagAfter is flagged AFK: it leaves the dungeon, role and PvP queues and earns no World Boss or PvP credit until it acts again. The server calls it once per tick; it does its work once per second.
func (w *World) StepAFK() []netplay.PeerID {
	rate := uint64(max(1, w.tickRate))
	if w.tick%rate != 0 {
		return nil
	}
	pol := w.ensureOpsHub().AFKPolicy()
	flagTicks := uint64(math.Ceil(pol.FlagAfter.Seconds() * float64(rate)))
	kickTicks := uint64(math.Ceil(pol.KickAfter.Seconds() * float64(rate)))
	var kick []netplay.PeerID
	for _, id := range w.sortedPeerIDs() {
		p := w.players[id]
		if p == nil || p.isBot {
			continue
		}
		idle := w.tick - min(p.lastActiveTick, w.tick)
		switch {
		case idle >= kickTicks:
			w.persistProfileNow(p)
			kick = append(kick, id)
		case idle >= flagTicks:
			if !p.ac.afk {
				w.flagAFK(p)
			}
		case p.ac.afk:
			p.ac.afk = false
			w.markProfileDirty(p.peerID, "欢迎回来，已解除暂离状态")
		}
	}
	return kick
}

// flagAFK marks p away from keyboard and takes it out of every group finder queue.
func (w *World) flagAFK(p *playerState) {
	p.ac.afk = true
	hub := w.social()
	hub.LFGLeave(p.name)
	hub.RoleQueueLeave(p.name)
	hub.LeavePvPQueue(p.name)
	if p.queue.state != protocol.QueueStateIdle {
		p.queue = lfgQueueState{}
	}
	pol := w.ensureOpsHub().AFKPolicy()
	text := fmt.Sprintf("你已暂离（%s 未操作）：已退出组队与 PvP 排队，暂离期间不获得世界首领与 PvP 奖励；继续闲置 %s 将保存并断开连接", pol.FlagAfter, pol.KickAfter-pol.FlagAfter)
	w.markProfileDirty(p.peerID, text)
	w.pushDirectChat(p.peerID, protocol.ChatMessage{Sender: "System", Text: text, System: true, Channel: protocol.ChatChannelWhisper, Target: p.name})
}

// SetLiveOpsHub attaches a server-shared LiveOpsHub to w.
func (w *World) SetLiveOpsHub(hub *LiveOpsHub) {
	if hub != nil {
		w.opsHub = hub
	}
}

func (w *World) ensureOpsHub() *LiveOpsHub {
	if w.opsHub == nil {
		w.opsHub = NewLiveOpsHub()
	}
	return w.opsHub
}

// checkInputAntiCheat validates incoming movement inputs against NaN/Inf/out-of-range injection.
func (w *World) checkInputAntiCheat(p *playerState, in *protocol.Input) {
	if p == nil || p.isBot {
		return
	}
	invalid := math.IsNaN(float64(in.MoveX)) || math.IsInf(float64(in.MoveX), 0) ||
		math.IsNaN(float64(in.MoveZ)) || math.IsInf(float64(in.MoveZ), 0) ||
		math.Abs(float64(in.MoveX)) > 1.05 || math.Abs(float64(in.MoveZ)) > 1.05
	if invalid {
		in.MoveX = 0
		in.MoveZ = 0
		w.recordAntiCheatViolation(p, protocol.AntiCheatFlagInvalid, 20, "拦截异常非法位移向量注入")
	}
}

// checkCommandAntiCheat blocks banned accounts and rate-limits automated command floods
// (> 60 identical commands/sec or > 400 total commands/sec).
func (w *World) checkCommandAntiCheat(p *playerState, cmd protocol.Command) bool {
	if p == nil || p.isBot {
		return true
	}
	hub := w.ensureOpsHub()
	if reason, banned := hub.IsBanned(p.name); banned {
		w.markProfileDirty(p.peerID, "账号封禁中，操作被拦截："+reason)
		return false
	}
	rate := uint64(max(1, w.tickRate))
	if w.tick-p.ac.cmdWindowTk >= rate {
		p.ac.cmdWindowTk = w.tick
		p.ac.cmdCount = 0
		p.ac.sameCmdCnt = 0
	}
	p.ac.cmdCount++
	if cmd.Kind == p.ac.lastCmdKind && cmd.Arg == p.ac.lastCmdArg {
		p.ac.sameCmdCnt++
	} else {
		p.ac.lastCmdKind = cmd.Kind
		p.ac.lastCmdArg = cmd.Arg
		p.ac.sameCmdCnt = 1
	}
	// Per-kind flood limits on real connections are enforced per packet by pkg/server (CommandRateLimits); this is the last line for in-process callers.
	if p.ac.sameCmdCnt > 60 || p.ac.cmdCount > 400 {
		w.recordAntiCheatViolation(p, protocol.AntiCheatFlagFlood, 25, "检测到异常高频指令洪泛，已触发限流")
		return false
	}
	return true
}

// Anti-cheat detector names reported to LiveOpsHub.ReportViolation and listed in CheatAlert.Detector.
const (
	DetectorInputRate    = "input_rate"
	DetectorSpeed        = "speed"
	DetectorTeleport     = "teleport"
	DetectorCommandFlood = "command_flood"
	DetectorInvalidInput = "invalid_input"
)

// detectorOf names the detector behind an anti-cheat flag bit.
func detectorOf(flag uint8) string {
	switch {
	case flag&protocol.AntiCheatFlagTeleport != 0:
		return DetectorTeleport
	case flag&protocol.AntiCheatFlagSpeed != 0:
		return DetectorSpeed
	case flag&protocol.AntiCheatFlagFlood != 0:
		return DetectorCommandFlood
	case flag&protocol.AntiCheatFlagInvalid != 0:
		return DetectorInvalidInput
	}
	return "other"
}

// teleportFactor: a single-tick move more than this many times the farthest legal step is classified as a teleport rather than a speed hack.
const teleportFactor = 4

// recordMovementViolation reports a horizontal step of dist over a tick of dt whose legal maximum was limit (all in metres), after enforceSpeedLimit clamped it: a jump past teleportFactor times the legal step is flagged as a teleport, anything else as overspeed.
func (w *World) recordMovementViolation(p *playerState, dist, limit, dt float32) {
	if p == nil || p.isBot || dt <= 0 {
		return
	}
	if dist > limit*teleportFactor {
		w.recordAntiCheatViolation(p, protocol.AntiCheatFlagTeleport|protocol.AntiCheatFlagSpeed, 25, fmt.Sprintf("单帧位移 %.1f 米远超上限 %.1f 米（疑似瞬移），已回滚位置", dist, limit))
		return
	}
	w.recordAntiCheatViolation(p, protocol.AntiCheatFlagSpeed, 10, fmt.Sprintf("移动速度 %.1f 超出上限 %.1f，已校正位置", dist/dt, limit/dt))
}

// recordAntiCheatViolation flags p, logs the alert, and reports one strike per detector per second to the hub's escalation, which turns repeated violations into a temporary kick.
func (w *World) recordAntiCheatViolation(p *playerState, flag uint8, scoreDelta uint16, detail string) {
	if p == nil || p.isBot {
		return
	}
	w.flagAntiCheat(p, flag, scoreDelta, detail)
	det := detectorOf(flag)
	if p.ac.strikeTick == nil {
		p.ac.strikeTick = make(map[string]uint64)
	}
	if last, ok := p.ac.strikeTick[det]; ok && w.tick-last < uint64(max(1, w.tickRate)) {
		return
	}
	p.ac.strikeTick[det] = w.tick
	w.ensureOpsHub().ReportViolation(p.name, det, detail)
}

// flagAntiCheat raises p's risk score and records the alert without reporting a strike (the GM probe uses it directly).
func (w *World) flagAntiCheat(p *playerState, flag uint8, scoreDelta uint16, detail string) {
	if p == nil || p.isBot {
		return
	}
	p.ac.flags |= flag
	p.ac.score += scoreDelta
	if p.ac.score > 100 {
		p.ac.score = 100
	}
	if p.ac.score >= 60 {
		p.ac.flags |= protocol.AntiCheatFlagFlagged
	}
	msg := fmt.Sprintf("[%s] %s (风险 %d/100)", p.name, detail, p.ac.score)
	p.ac.alerts = append([]string{msg}, p.ac.alerts...)
	if len(p.ac.alerts) > 6 {
		p.ac.alerts = p.ac.alerts[:6]
	}
	w.ensureOpsHub().metrics.antiCheatFlags.Add(1)
	w.ensureOpsHub().RecordAntiCheatAlert(msg)
	w.markProfileDirty(p.peerID, "反作弊安全盾告警："+detail)
}

func (w *World) buildOpsSystemView(p *playerState) *protocol.OpsSystemView {
	if p == nil || p.profile == nil {
		return nil
	}
	hub := w.ensureOpsHub()
	anns, reps, bans, hubAlerts := hub.Snapshot()
	banReason, banned := hub.IsBanned(p.name)
	_, muted := hub.IsMuted(p.name)
	alerts := append([]string(nil), p.ac.alerts...)
	if len(alerts) == 0 {
		alerts = hubAlerts
	}
	return &protocol.OpsSystemView{
		IsGM:             hub.IsGMName(p.name),
		Muted:            muted || p.profile.Ops.Muted,
		Banned:           banned || p.profile.Ops.Banned,
		BanReason:        banReason,
		MallBoughtMask:   p.profile.Ops.MallBoughtMask,
		GiftRedeemedMask: p.profile.Ops.GiftRedeemedMask,
		AntiCheatScore:   p.ac.score,
		AntiCheatFlags:   p.ac.flags,
		AntiCheatAlerts:  alerts,
		Announcements:    anns,
		Reports:          reps,
		Bans:             bans,
	}
}

// handleOpsAction processes Mall packs, Gift Codes, Player Reports, Anti-Cheat probes,
// Ban/Mute moderation, and GM console commands sent via protocol.CmdOpsAction.
func (w *World) handleOpsAction(p *playerState, arg uint8) {
	if p == nil || p.isBot || p.profile == nil {
		return
	}
	hub := w.ensureOpsHub()
	var notice string

	if arg >= protocol.OpsActGMGold500 && !hub.IsGMName(p.name) {
		w.markProfileDirty(p.peerID, "权限不足：需要 GM 权限才能执行此操作")
		return
	}

	switch {
	case arg < 6: // OpsActMallBuyPackBase..+5
		def, err := p.profile.BuyMallPack(arg)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("购买特惠礼包【%s】成功：%s", def.Name, def.Desc)

	case arg >= protocol.OpsActRedeemGiftBase && arg < protocol.OpsActRedeemGiftBase+4:
		idx := arg - protocol.OpsActRedeemGiftBase
		def, err := p.profile.RedeemGiftCodeByIndex(idx)
		if err != nil {
			w.markProfileDirty(p.peerID, err.Error())
			return
		}
		notice = fmt.Sprintf("兑换礼包码 %s 成功：%s", def.Code, def.Desc)

	case arg >= protocol.OpsActReportBase && arg < protocol.OpsActReportBase+16:
		rel := arg - protocol.OpsActReportBase
		tIdx := int(rel / 4)
		rIdx := int(rel % 4)
		cat := protocol.ReportCategoryCheating
		if rIdx == 1 {
			cat = protocol.ReportCategoryChat
		}
		rp, err := hub.SubmitReport(p.name, PresetOpsTargets[tIdx], cat, PresetReportReasons[rIdx])
		if err != nil {
			w.markProfileDirty(p.peerID, "举报失败："+err.Error())
			return
		}
		notice = fmt.Sprintf("举报已受理 #%d：已举报【%s】（%s）", rp.ID, rp.Target, PresetReportReasons[rIdx])

	case arg == protocol.OpsActGMGold500:
		got := p.profile.CreditGold(500)
		p.profile.Achievements.Stats.TotalGoldEarned += uint64(got)
		notice = fmt.Sprintf("[GM] 已发放 +%d 金币", got)

	case arg == protocol.OpsActGMCrystals500:
		p.profile.EnsureEconomyInitialized()
		got := p.profile.CreditCurrency(progression.CurrencyCrystals, 500)
		notice = fmt.Sprintf("[GM] 已发放 +%d 星辉结晶", got)

	case arg == protocol.OpsActGMLevelUp:
		p.profile.AddXP(p.profile.NextLevelXP())
		w.applyProfileStats(p, true)
		notice = fmt.Sprintf("[GM] 角色已直升至 Lv.%d！", p.profile.Level)

	case arg == protocol.OpsActGMFullHeal:
		w.applyProfileStats(p, true)
		p.energy = 100
		p.stamina = p.maxStamina()
		notice = "[GM] 生命/法力/元素能量与体力已全满恢复"

	case arg >= protocol.OpsActGMAnnounceBase && arg < protocol.OpsActGMAnnounceBase+4:
		preset := PresetGMAnnouncements[arg-protocol.OpsActGMAnnounceBase]
		an := hub.PostAnnouncement(preset.Kind, preset.Title, preset.Body)
		notice = fmt.Sprintf("[全服公告] %s：%s", an.Title, an.Body)
		w.markAllHumanProfilesDirty(notice)
		return

	case arg >= protocol.OpsActGMReportDismiss0 && arg < protocol.OpsActGMReportDismiss0+4:
		idx := int(arg - protocol.OpsActGMReportDismiss0)
		rp, ok := hub.ReviewReport(idx, false)
		if !ok {
			w.markProfileDirty(p.peerID, "未找到该举报记录")
			return
		}
		notice = fmt.Sprintf("[GM] 已驳回举报 #%d（%s）", rp.ID, rp.Target)

	case arg >= protocol.OpsActGMReportBan0 && arg < protocol.OpsActGMReportBan0+4:
		idx := int(arg - protocol.OpsActGMReportBan0)
		rp, ok := hub.ReviewReport(idx, true)
		if !ok {
			w.markProfileDirty(p.peerID, "未找到该举报记录")
			return
		}
		hub.PostAnnouncement(3, "违规封禁公示", fmt.Sprintf("核实举报 #%d：玩家【%s】因「%s」已被封禁 24 小时", rp.ID, rp.Target, rp.Reason))
		notice = fmt.Sprintf("[GM] 已核实举报 #%d 并封禁【%s】", rp.ID, rp.Target)
		w.markAllHumanProfilesDirty(notice)
		return

	case arg >= protocol.OpsActGMBanToggleBase && arg < protocol.OpsActGMBanToggleBase+4:
		target := PresetOpsTargets[arg-protocol.OpsActGMBanToggleBase]
		if _, banned := hub.IsBanned(target); banned {
			hub.UnbanPlayer(target)
			notice = fmt.Sprintf("[GM] 已解除【%s】账号封禁", target)
		} else {
			hub.BanPlayer(target, "GM 人工核查封禁", 1440)
			notice = fmt.Sprintf("[GM] 已封禁【%s】24 小时", target)
		}

	case arg >= protocol.OpsActGMMuteToggleBase && arg < protocol.OpsActGMMuteToggleBase+4:
		target := PresetOpsTargets[arg-protocol.OpsActGMMuteToggleBase]
		if _, muted := hub.IsMuted(target); muted {
			hub.UnmutePlayer(target)
			notice = fmt.Sprintf("[GM] 已解除【%s】禁言", target)
		} else {
			hub.MutePlayer(target, "GM 人工禁言处理", 60)
			notice = fmt.Sprintf("[GM] 已禁言【%s】60 分钟", target)
		}

	case arg == protocol.OpsActGMSimulateCheat:
		// A diagnostic probe: it shows the alert path without counting as a strike, so a GM testing it is never kicked.
		w.flagAntiCheat(p, protocol.AntiCheatFlagSpeed, 30, "安全盾探针：拦截超速瞬移异常并回滚坐标")
		return

	case arg == protocol.OpsActGMClearAntiCheat:
		p.ac.score = 0
		p.ac.flags = 0
		p.ac.alerts = nil
		clear(p.ac.strikeTick)
		hub.ClearStrikes(p.name)
		notice = "[GM] 已重置反作弊风险分并清空告警日志"

	default:
		return
	}

	w.persistProfile(p)
	w.markProfileDirty(p.peerID, notice)
}

func (w *World) markAllHumanProfilesDirty(notice string) {
	for _, id := range w.sortedPeerIDs() {
		pl := w.players[id]
		if pl != nil && !pl.isBot && pl.profile != nil {
			w.markProfileDirty(pl.peerID, notice)
		}
	}
}

// handleOpsChatCommand handles /gm, /report, and /redeem slash commands in HandleChat. Every reply goes to the asker only, except a GM's /gm announce, which is a public broadcast by design.
func (w *World) handleOpsChatCommand(p *playerState, text, lower string) (protocol.ChatMessage, bool) {
	hub := w.ensureOpsHub()
	gmReply := func(text string) protocol.ChatMessage { return privateReplyFrom(p, "GM", text) }
	if strings.HasPrefix(lower, "/redeem ") {
		code := strings.TrimSpace(text[len("/redeem "):])
		def, err := p.profile.RedeemGiftCode(code)
		if err != nil {
			return privateSystemReply(p, err.Error()), true
		}
		w.persistProfile(p)
		w.markProfileDirty(p.peerID, fmt.Sprintf("兑换礼包码 %s 成功", def.Code))
		return privateSystemReply(p, fmt.Sprintf("兑换礼包码 %s 成功：%s", def.Code, def.Desc)), true
	}
	if strings.HasPrefix(lower, "/report ") || lower == "/report" {
		const usage = "用法：/report <玩家名> <chat|cheating|name> [说明]"
		parts := strings.Fields(strings.TrimSpace(text[len("/report"):]))
		if len(parts) < 2 {
			return privateSystemReply(p, usage), true
		}
		cat, ok := protocol.ParseReportCategory(parts[1])
		if !ok {
			return privateSystemReply(p, usage), true
		}
		rp, err := hub.SubmitReport(p.name, parts[0], cat, strings.Join(parts[2:], " "))
		if err != nil {
			return privateSystemReply(p, "举报失败："+err.Error()), true
		}
		w.markProfileDirty(p.peerID, fmt.Sprintf("已提交举报 #%d", rp.ID))
		return privateSystemReply(p, fmt.Sprintf("已受理举报 #%d：目标【%s】类型「%s」", rp.ID, rp.Target, reportCategoryLabel(rp.Category))), true
	}
	if strings.HasPrefix(lower, "/gm ") || lower == "/gm" {
		if !hub.IsGMName(p.name) {
			return privateSystemReply(p, "权限不足：仅授权 GM 可使用 /gm 指令"), true
		}
		rest := ""
		if len(text) > len("/gm") {
			rest = strings.TrimSpace(text[len("/gm"):])
		}
		parts := strings.Fields(rest)
		if len(parts) == 0 {
			return privateSystemReply(p, "GM指令：/gm gold <数> | crystals <数> | level | heal | announce <内容> | ban <名> <因> | unban <名> | mute <名> | unmute <名>"), true
		}
		sub := strings.ToLower(parts[0])
		switch sub {
		case "gold":
			amt := 500
			if len(parts) >= 2 {
				if v, err := strconv.Atoi(parts[1]); err == nil && v > 0 && v <= 100000 {
					amt = v
				}
			}
			amt = p.profile.CreditGold(amt)
			p.profile.Achievements.Stats.TotalGoldEarned += uint64(amt)
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, fmt.Sprintf("[GM] +%dG", amt))
			return gmReply(fmt.Sprintf("已为 %s 发放 %d 金币", p.name, amt)), true
		case "crystals":
			amt := 500
			if len(parts) >= 2 {
				if v, err := strconv.Atoi(parts[1]); err == nil && v > 0 && v <= 100000 {
					amt = v
				}
			}
			p.profile.EnsureEconomyInitialized()
			got := p.profile.CreditCurrency(progression.CurrencyCrystals, amt)
			w.persistProfile(p)
			w.markProfileDirty(p.peerID, fmt.Sprintf("[GM] +%d 结晶", got))
			return gmReply(fmt.Sprintf("已为 %s 发放 %d 星辉结晶", p.name, got)), true
		case "level":
			w.handleOpsAction(p, protocol.OpsActGMLevelUp)
			return gmReply(fmt.Sprintf("角色已升至 Lv.%d", p.profile.Level)), true
		case "heal":
			w.handleOpsAction(p, protocol.OpsActGMFullHeal)
			return gmReply("状态已全满恢复"), true
		case "announce":
			body := strings.TrimSpace(rest[len(parts[0]):])
			if body == "" {
				return gmReply("用法：/gm announce <公告内容>"), true
			}
			an := hub.PostAnnouncement(2, "GM 全服广播", body)
			w.markAllHumanProfilesDirty("[全服公告] " + an.Body)
			return protocol.ChatMessage{Sender: "全服公告", Text: an.Body, System: true}, true
		case "ban":
			if len(parts) < 2 {
				return gmReply("用法：/gm ban <玩家名> [原因]"), true
			}
			reason := "GM 封禁处理"
			if len(parts) > 2 {
				reason = strings.Join(parts[2:], " ")
			}
			rec := hub.BanPlayer(parts[1], reason, 1440)
			w.markAllHumanProfilesDirty(fmt.Sprintf("已封禁 %s", rec.Target))
			return gmReply(fmt.Sprintf("已封禁【%s】（%s）", rec.Target, rec.Reason)), true
		case "unban":
			if len(parts) < 2 {
				return gmReply("用法：/gm unban <玩家名>"), true
			}
			hub.UnbanPlayer(parts[1])
			w.markAllHumanProfilesDirty(fmt.Sprintf("已解封 %s", parts[1]))
			return gmReply(fmt.Sprintf("已解除【%s】封禁", parts[1])), true
		case "mute":
			if len(parts) < 2 {
				return gmReply("用法：/gm mute <玩家名>"), true
			}
			rec := hub.MutePlayer(parts[1], "GM 禁言", 60)
			w.markAllHumanProfilesDirty(fmt.Sprintf("已禁言 %s", rec.Target))
			return gmReply(fmt.Sprintf("已禁言【%s】60 分钟", rec.Target)), true
		case "unmute":
			if len(parts) < 2 {
				return gmReply("用法：/gm unmute <玩家名>"), true
			}
			hub.UnmutePlayer(parts[1])
			w.markAllHumanProfilesDirty(fmt.Sprintf("已解除禁言 %s", parts[1]))
			return gmReply(fmt.Sprintf("已解除【%s】禁言", parts[1])), true
		}
		return gmReply("未知 GM 指令：" + sub), true
	}
	return protocol.ChatMessage{}, false
}
