package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sfx"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/world"
	"github.com/nsgo-dev/nsgo-game/pkg/dialogue"
	"github.com/nsgo-dev/nsgo-game/pkg/gameloop"
	"github.com/nsgo-dev/nsgo-game/pkg/input"
	"github.com/nsgo-dev/nsgo-game/pkg/math3d"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo-game/pkg/world3d"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/gpu"
)

const (
	windowWidth   = 1120
	windowHeight  = 680
	dragTurnRate  = 0.008
	dragPitchRate = 0.005
)

type appOptions struct {
	wsURL           string
	authURL         string // account API base URL override; empty derives it from the server address
	authToken       string
	room            string
	name            string
	classIdx        uint8
	gender          uint8
	appearance      *protocol.Appearance
	lobbyCloseup    bool
	fillBots        bool
	startInHub      bool
	showLobby       bool
	startAtLauncher bool
	ephemeralSave   bool
	// touchControls lets device tests simulate mobile controls on a desktop host.
	touchControls bool
	saveDir       string
	dbDSN         string
	avatarPath    string
	transport     netplay.Transport
	serverPeer    netplay.PeerID
}

// maxTrackedQuests is how many non-main quests the HUD quest tracker lists beneath the Main Story line.
const maxTrackedQuests = 5

type trackedQuestRow struct {
	cat      uint8
	title    string
	progress string
	ready    bool
}

type hudViewModel struct {
	connected         bool
	mode              string
	zone              uint8
	encounterIdx      uint8
	difficulty        uint8
	isRaid            bool
	raidBossIdx       uint8
	keystoneLevel     uint8
	affixMask         uint8
	keystoneRun       bool
	keystoneLimit     uint16
	keystoneElapse    uint16
	roomID            uint64
	encounterState    uint8
	encounterSec      float32
	bossHP            int32
	bossMaxHP         int32
	bossName          string
	bossPhase         uint8
	bossElement       uint8
	bossCast          string
	bossProg          float32
	bossTeleKind      uint8
	bossInterruptible bool
	bossExposed       bool
	bossShielded      bool
	bossEnraged       bool
	bossEnrageSec     uint16
	bossTargetName    string
	targetName        string
	targetLevel       uint8
	targetHP          int32
	targetMaxHP       int32
	targetElement     uint8
	targetDist        float32
	// Target-of-target: the player the current add/monster target is attacking (from the snapshot's ExtTagAddTargets), empty when it attacks nobody.
	totName             string
	totHP               int32
	totMaxHP            int32
	totSelf             bool
	addsLine            string
	partyMembers        []partyMemberVM
	feedLine            string
	chatLine            string
	chatItems           []chatLineItem
	combatItems         []string
	bannerLine          string
	transferLine        string // non-empty while the server moves this player to another room
	phaseBanner         string
	noticeToast         string
	questLine           string
	mainQuestTitle      string
	trackedQuests       [maxTrackedQuests]trackedQuestRow
	trackedQuestCount   int
	readyQuestCount     int
	npcPrompt           string
	nearbyLootPrompt    string
	nearbyLootCount     int
	interactKind        uint8 // 0=none, 1=NPC Yarn dialogue, 2=Overworld Chest, 3=Portal, 4=Ground Loot, 5=Gather Node
	interactIdx         int
	interactNode        string
	className           string
	level               uint16
	xp                  uint32
	nextXP              uint32
	talentPoints        int
	skillLabels         [protocol.AbilitySlots]string
	selfHP              int32
	selfMaxHP           int32
	selfShield          int32
	selfMana            int32
	selfMaxMP           int32
	selfStamina         float32
	selfMaxStam         float32
	selfEnergy          float32
	selfGCD             float32
	selfPotionCD        float32
	selfThreatPct       uint8
	selfCombatFlags     uint8
	inCombat            bool
	hasAggro            bool
	highThreatWarn      bool
	comboStep           uint8
	biomeName           string
	compassLine         string
	castSlot            uint8
	castProg            float32
	cooldowns           [protocol.AbilitySlots]float32
	shielded            bool
	cursed              bool
	gliding             bool
	mountedID           uint8
	moveMode            uint8
	moving              bool
	altitude            float32
	playerBuffs         []protocol.BuffView
	bossBuffs           []protocol.BuffView
	activeSummonCount   int
	activeSummonSummary string
	weActive            bool
	weIdx               uint8
	weProgress          uint16
	weGoal              uint16
	weTimeLeft          uint16
	weCompleted         bool
	weDist              int
	selfX               float32
	selfY               float32
	selfZ               float32
}

type chatLineItem struct {
	kind    uint8 // 0=system, 1=player, 2=combat, 3=empty-tab hint (chatKindHint)
	channel uint8 // protocol.ChatChannel* of a player line
	sender  string
	text    string
}

type savedCharRoster struct {
	items []progression.ProfileSnapshot
}

type clientApp struct {
	opts       appOptions
	bundle     *data.Bundle
	terrain    *world3d.Heightmap
	actions    *input.Actions
	rootRef    *core.Ref
	session    *client.Session
	renderer   toonRenderer
	sfx        *sfx.Bank
	mode       string
	hud        *core.Signal[*hudViewModel]
	minimap    *core.Signal[*minimapSnapshot]
	profileSig *core.Signal[*protocol.ProfileUpdate]
	floatSig   *core.Signal[*floatingFrame]
	gpuStatus  *core.Signal[string]

	inLobby            *core.Signal[bool]
	lobbyName          *core.Signal[string]
	lobbyRoom          *core.Signal[string]
	lobbyWS            *core.Signal[string]
	lobbyClass         *core.Signal[uint8]
	lobbyGender        *core.Signal[uint8]
	lobbyAppearance    *core.Signal[protocol.Appearance]
	lobbyEquipped      [protocol.EquipSlots]string
	hasLobbyEquipped   bool
	lobbyCustomizeOpen *core.Signal[bool]
	lobbyCloseup       *core.Signal[bool]
	lobbyCreating      *core.Signal[bool]
	lobbyError         *core.Signal[string]
	lobbyNotice        *core.Signal[string]
	savedChars         *core.Signal[*savedCharRoster]
	localStore         progression.Store
	localSaves         *progression.SaveQueue
	localSavePending   *core.Signal[bool]
	saveWarning        *core.Signal[string]
	lobbyOrbitYaw      float32

	acct *accountState // remote account session, server address persistence and room browser

	// On-screen touch controls (nil for keyboard/controller layouts) and the one-finger camera drag on the open world.
	touch          *input.TouchControls
	touchFrame     *core.Signal[uint64]
	touchShields   *core.Signal[[]core.Bounds]
	touchWasActive bool
	touchLookID    int
	touchLookLast  core.Point

	bagOpen            *core.Signal[bool]
	charOpen           *core.Signal[bool]
	charTab            *core.Signal[int]
	forgeSlot          *core.Signal[int]
	forgeSubTab        *core.Signal[int]
	winStack           *base.WindowStack
	charPanStartYaw    float32
	charOrbitYaw       float32
	charZoom           float32
	paperdoll          *paperdollRenderer
	pipelineCache      *gpu.PipelineCache
	bagTab             *core.Signal[int]
	bagFilter          *core.Signal[int]
	bagShowPouches     *core.Signal[bool]
	selectedBagSlot    *core.Signal[int]
	selectedBankSlot   *core.Signal[int]
	hoveredItem        *core.Signal[itemHoverTarget]
	hoveredBuff        *core.Signal[buffHoverTarget]
	tooltipHeight      *core.Signal[core.Points]
	viewportSize       core.Size
	questOpen          *core.Signal[bool]
	questTab           *core.Signal[int]
	questCatFilter     *core.Signal[int] // 0=全部, 1=主线, 2=支线, 3=日常, 4=周常, 5=世界
	achVer             *core.Signal[int]
	worldMapOpen       *core.Signal[bool]
	skillOpen          *core.Signal[bool]
	trainerOpen        *core.Signal[bool]
	trainerTab         *core.Signal[int]
	talentOpen         *core.Signal[bool]
	shopOpen           *core.Signal[bool]
	shopTab            *core.Signal[int]
	shopSubMode        *core.Signal[int] // 0=Buy, 1=Sell Bag, 2=Buyback
	shopCategory       *core.Signal[int] // 0=All, 1=Consumable, 2=Gear, 3=Gem
	crystals           *core.Signal[int]
	gachaVer           *core.Signal[int]
	gachaMsg           *core.Signal[string]
	meterOpen          *core.Signal[bool]
	meterTab           *core.Signal[int]
	socialOpen         *core.Signal[bool]
	socialTab          *core.Signal[int]
	socialVer          *core.Signal[int]
	friendDraft        *core.Signal[string]
	friendSubTab       *core.Signal[int]
	friendOnlineOnly   *core.Signal[bool]
	reportTarget       *core.Signal[string]
	selectedMail       *core.Signal[int] // MailView.ID of the selected letter, 0 = none
	mailDeleteArm      confirmArm
	mailDeleteArmVer   *core.Signal[int]
	charDeleteArm      confirmArm
	charDeleteArmVer   *core.Signal[int]
	guildOpen          *core.Signal[bool]
	guildTab           *core.Signal[int]
	guildNameDraft     *core.Signal[string]
	guildTagDraft      *core.Signal[string]
	guildNoticeDraft   *core.Signal[string]
	partyOpen          *core.Signal[bool]
	partyTab           *core.Signal[int]
	auctionOpen        *core.Signal[bool]
	auctionTab         *core.Signal[int] // 0=拍卖行, 1=货币账本, 2=玩家交易, 3=邮箱收发
	auctionSubTab      *core.Signal[int] // 0=浏览拍品, 1=寄售上架
	auctionCat         *core.Signal[string]
	auctionQuery       *core.Signal[string]
	auctionFilter      *core.Signal[auctionFilter]
	auctionVer         *core.Signal[int]
	auctionMsg         *core.Signal[string]
	mailToDraft        *core.Signal[string]
	mailGoldDraft      *core.Signal[int]
	mailAttachSlots    *core.Signal[[]int] // bag slots attached to the letter being composed (economy_tabs.go)
	serverSec          *core.Signal[int64] // server clock in Unix seconds, ticking once a second for countdowns (servertime.go)
	chatMuteUntil      time.Time           // server time the flood mute of the last ExtTagChatState ends (zero when not muted); chatInputHint counts it down
	inspectSig         *core.Signal[*protocol.InspectResult]
	help               *helpUI // in-game help panel (help_panel.go)
	pad                *padUI  // controller device tracking, glyphs and panel focus navigation (gamepad_focus.go, glyphs.go)
	lootRollSig        *core.Signal[*lootRollState]
	profOpen           *core.Signal[bool]
	profTab            *core.Signal[int]  // 0=采集, 1=炼金, 2=锻造, 3=工程, 4=烹饪, 5=魔导制造
	profGatherFilter   *core.Signal[int]  // -1=全部, 0=采矿, 1=采药, 2=垂钓, 3=灵材
	profCraftOnly      *core.Signal[bool] // true=仅显示当前材料与等级可制造配方
	petOpen            *core.Signal[bool]
	petTab             *core.Signal[int] // 0=战斗宠物, 1=猎人战兽, 2=战斗召唤
	achOpen            *core.Signal[bool]
	achTab             *core.Signal[int] // 0=成就总览, 1=称号管理, 2=大陆探索, 3=冒险统计
	achCatFilter       *core.Signal[int] // 0=全部, 1..6=分类
	eventOpen          *core.Signal[bool]
	eventTab           *core.Signal[int] // 0=节日活动, 1=世界事件, 2=赛季活动
	addonOpen          *core.Signal[bool]
	addonTab           *core.Signal[int] // 0=UI插件, 1=快捷键自定义, 2=动作条与小地图
	opsOpen            *core.Signal[bool]
	opsTab             *core.Signal[int] // 0=公告与礼包, 1=玩家举报, 2=反作弊与封禁, 3=GM控制台
	opsRepTarget       *core.Signal[int]
	opsRepReason       *core.Signal[int]
	dismissedAnnID     *core.Signal[uint16]
	realmOpen          *core.Signal[bool]
	realmTab           *core.Signal[int] // 0=PvP竞技, 1=阵营声望, 2=星穹庄园, 3=全服排行, 4=博物图鉴
	realmLBTab         *core.Signal[int] // 0=战力, 1=竞技场, 2=成就, 3=庄园
	uiAddonVer         *core.Signal[int]
	uiKeybindVer       *core.Signal[int]
	capturingKeyAction *core.Signal[string]
	nonLatinKeys       bool // the keyboard layout types letters of another script, so letter bindings follow key positions (ui_addons.go)
	minimapZoom        *core.Signal[float32]
	minimapRotate      *core.Signal[bool]
	minimapFilters     *core.Signal[uint8]
	minimapFilterOpen  *core.Signal[bool]
	actionBarPage      *core.Signal[int] // 0=战斗技能, 1=战备消耗
	actionBarLocked    *core.Signal[bool]
	uiAddons           map[string]bool
	uiKeybinds         map[string]string
	gearPresets        [2]gearLoadoutPreset
	autoLootLastAt     time.Time
	lfgOpen            *core.Signal[bool]
	lfgTab             *core.Signal[int] // 0=地下城查找器, 1=团队查找器, 2=跨服组队, 3=副本进度
	lfgSelected        *core.Signal[int] // -1 = Random Dungeon, 0..2 = Specific Wing
	raidFinderTarget   *core.Signal[int] // -1 = Random Raid Boss, 0..2 = Specific Raid Boss
	xrealmCatFilter    *core.Signal[int] // 0=全部, 1=五人地下城, 2=史诗M+, 3=十人团本
	lfgDifficulty      *core.Signal[uint8]
	lfgKeyLevel        *core.Signal[uint8]
	lfgRoleTank        *core.Signal[bool]
	lfgRoleHeal        *core.Signal[bool]
	lfgRoleDPS         *core.Signal[bool]
	mountOpen          *core.Signal[bool]
	walkMode           *core.Signal[bool]
	autoRun            *core.Signal[bool]
	teleportOpen       *core.Signal[bool]
	mountSelected      *core.Signal[uint8]
	victoryDismissed   *core.Signal[bool]
	settingsOpen       *core.Signal[bool]
	settingsTab        *core.Signal[int]
	setQuality         *core.Signal[string]
	setShadows         *core.Signal[bool]
	setShowVFX         *core.Signal[bool]
	setShowPlates      *core.Signal[bool]
	setShowDmg         *core.Signal[bool]
	setFoliage         *core.Signal[bool]
	setVSync           *core.Signal[bool]
	setFPSCap          *core.Signal[int]
	setVolMaster       *core.Signal[int]
	setVolMusic        *core.Signal[int]
	setVolSFX          *core.Signal[int]
	setFPSFn           func(int)
	mutedSig           *core.Signal[bool]

	weather         *weatherSystem
	weatherAutoSig  *core.Signal[bool]
	weatherKindSig  *core.Signal[WeatherKind]
	weatherClockSig *core.Signal[string]
	weatherMenuOpen *core.Signal[bool]

	entryStage        *core.Signal[int]
	loginAccount      *core.Signal[string]
	loginPass         *core.Signal[string]
	selectedRegionIdx *core.Signal[int]
	selectedServerIdx *core.Signal[int]
	mapSelectedRegion *core.Signal[int]
	bagFilterCat      *core.Signal[int]
	loadingToHub      bool

	guildContrib   int
	gacha          gachaState
	localSysChat   []chatLineItem
	achKills       int
	achBossKills   int
	achGlideSec    float32
	achPulls       int
	achDonated     bool
	achNotified    map[string]bool
	prevVictory    bool
	pendingRestart bool
	reconnect      reconnectState
	connLostBanner string
	// Server-directed room transfers (PvP match, LFG group, party invite): last followed transfer Seq, and the room to fall back to if the move is refused.
	lastTransferSeq uint32
	transferFrom    string
	transferPending bool

	mapZoom      *core.Signal[float32]
	mapPanX      *core.Signal[float32]
	mapPanY      *core.Signal[float32]
	mapPinActive *core.Signal[bool]
	mapPinX      *core.Signal[float32]
	mapPinZ      *core.Signal[float32]
	mapDragging  bool
	mapDragMoved bool
	mapDragStart core.Point
	mapLastMouse core.Point
	lastRegionID int

	dlgRunner   *dialogue.Runner
	dlgState    *core.Signal[*dialogueViewState]
	dlgAutoPlay *core.Signal[bool]
	dlgAutoLast time.Time

	hudDrawer    *core.Signal[bool]
	chatOpen     *core.Signal[bool]
	chatDraft    *core.Signal[string]
	chatTab      *core.Signal[int]    // 0=综合, 1=小队, 2=战斗
	hoveredSkill *core.Signal[int]    // -1=none, 0..5=skill, 6=HP potion, 7=MP potion
	hoveredDock  *core.Signal[string] // hover tooltip text for the bottom-right micro-menu / bag bar
	locale       *core.Signal[string] // current UI locale (locale.go), zh-CN by default

	prefs         *prefsState                        // persisted player settings (ui_config_settings.go)
	heldLatches   map[string]*bool                   // toggle-mode state of held-key actions (accessibility.go)
	rebindNotice  *core.Signal[string]               // result of the last key rebind, shown in the settings panel
	reconnectView *core.Signal[reconnectOverlayView] // full-screen reconnect overlay (reconnect.go)
	uiSounds      uiSoundState                       // UI cue edge tracking (ui_sounds.go)

	cancelLocal context.CancelFunc
	localDone   chan error
	startedAt   time.Time

	camYaw            float32
	camPitch          float32
	camDist           float32
	dragging          bool
	dragMoved         bool
	dragStart         core.Point
	lastMouse         core.Point
	shakeUntil        time.Time
	shakeMag          float32
	bossHitFlashUntil time.Time
	phaseBannerText   string
	phaseBannerUntil  time.Time
	noticeToastText   string    // translated server notice shown as a short HUD toast
	noticeToastUntil  time.Time // when the notice toast hides
	lastKnownLevel    uint16
	allyTarget        netplay.PeerID
	pendingCastSlot   uint8
	pendingUseHP      bool
	pendingUseMP      bool

	lastHeroX         float32
	lastHeroZ         float32
	hasLastHeroPos    bool
	lastHeroMotion    time.Time
	lastSnap          protocol.Snapshot
	hasSnap           bool
	lastProfile       protocol.ProfileUpdate
	hasLastProfile    bool
	bagBySlot         [48]protocol.BagItemView
	bankBySlot        [48]protocol.BagItemView
	cachedGearVis     uint16
	hasCachedGear     bool
	lastHUD           hudViewModel
	hasLastHUD        bool
	lastMinimap       minimapSnapshot
	hasLastMinimap    bool
	lastMinimapPushAt time.Time
	lastFloat         floatingFrame
	hasLastFloat      bool
	lastFloatPushAt   time.Time
	lastFloatPetSig   uint64
	lastWorldFrameAt  time.Time
	wingCursor        uint8
	hasWingCursor     bool
	seenEventID       uint32
	combatUI          combatUIState
	lastBGMZone       int
	vfx               []activeVFX
	floats            []floatingCombatText
	combatFeed        []string
	// Per-frame HUD build caches (eliminating repeated fmt.Sprintf, chat & quest rebuilds at 60Hz).
	cachedSkillLabels    [3][protocol.AbilitySlots]string
	hasSkillLabels       bool
	profileVer           uint64
	cachedQuestVer       uint64
	cachedQuestKey       string // the quest log control the cached quest line names (inputHint)
	cachedMainQuest      string
	cachedQuestLine      string
	cachedTrackedQ       [maxTrackedQuests]trackedQuestRow
	cachedTrackedCnt     int
	cachedReadyQCnt      int
	localChatVer         uint64
	cachedChatKey        uint64
	cachedChatLine       string
	cachedChatItems      []chatLineItem
	combatFeedVer        uint64
	cachedFeedVer        uint64
	cachedFeedLine       string
	cachedFeedItems      []string
	cachedSessChatVer    uint64
	interpSnap           protocol.Snapshot
	minimapScratch       minimapSnapshot
	platesScratch        []worldPlate
	hudPartyScratch      []partyMemberVM
	hudBuffsScratch      []protocol.BuffView
	hudBossBuffsScratch  []protocol.BuffView
	cachedCompassKey     [5]int32
	cachedCompassHeading string
	cachedCompassPinDir  string
	cachedCompassValid   bool
	cachedCompassLine    string
}

func newApp(cx *core.Scope, opts appOptions) (*clientApp, core.Node) {
	desktop.SetTitle(cx, "以太之境 · Aether")
	// Cap display link at 60 Hz on ProMotion screens so Metal rendering leaves
	// ample headroom on the single NSGo engine goroutine for instant UI/input.
	cx.SetPreferredFrameRate(core.FrameRateRange{Minimum: 30, Maximum: 60, Preferred: 60})

	bundle, err := data.Load()
	if err != nil {
		panic(fmt.Errorf("load embedded game data: %w", err))
	}
	registerDataLocale(bundle)

	actions := input.NewActions()
	// Movement binds both physical KeyCode (immune to IME/layout shifts) and logical Key (for headless tests & arrows). Every default key maps to exactly one action (see fixedKeybinds / rebindableKeybinds).
	bindDefaultKeys(actions)
	actions.BindAxis("move_x", "left", "right")
	actions.BindAxis("move_z", "forward", "backward")
	bindGamepadControls(actions)
	var app *clientApp
	// This effect runs before the one WatchKeys adds, so the first letter of another script already finds its action.
	stopLayout := cx.Effect(func() {
		if keys := core.KeysDown(cx); app != nil {
			cx.Untrack(func() { app.followKeyboardLayout(keys) })
		}
	})
	stopKeys := actions.WatchKeys(cx)
	actions.WatchLifecycle(cx)
	actions.WatchGamepads(cx)

	localStore, saveWarning := localProgressionStore(cx, opts)
	savedList, listErr := localStore.List()
	startLobbyError := ""
	if listErr != nil {
		startLobbyError = fmt.Sprintf("读取角色列表失败：%v", listErr)
	}

	startName := opts.name
	startClass := opts.classIdx % 3
	startGender := opts.gender % 2
	startAp := protocol.DefaultAppearance(startClass)
	var startEquipped [protocol.EquipSlots]string
	hasStartEquipped := false
	if opts.appearance != nil {
		startAp = opts.appearance.Normalize()
	} else if opts.showLobby && len(savedList) > 0 {
		latest := savedList[0]
		startName = latest.Name
		startClass = latest.Class % 3
		startGender = latest.Gender % 2
		startAp = latest.Appearance.Normalize()
		startEquipped = latest.EquippedIDs()
		hasStartEquipped = true
	}

	clsDef := bundle.ClassByIndex(startClass)
	var defaultSkills [protocol.AbilitySlots]string
	for i := range protocol.AbilitySlots {
		defaultSkills[i] = fmt.Sprintf("%d %s", i+1, zhSkill(clsDef.Skills[i]))
	}

	app = &clientApp{
		opts:    opts,
		bundle:  bundle,
		terrain: world.OverworldTerrain(),
		actions: actions,
		rootRef: new(core.Ref),
		sfx:     sfx.NewBank(cx),
		hud: core.NewSignal(cx, &hudViewModel{
			mode:        "连接中...",
			className:   zhClass(clsDef),
			skillLabels: defaultSkills,
			selfStamina: 100,
			selfMaxStam: 100,
		}),
		minimap:            core.NewSignal(cx, &minimapSnapshot{}),
		profileSig:         core.NewSignal(cx, &protocol.ProfileUpdate{Level: 1, NextXP: 150, WaypointMask: 1}),
		floatSig:           core.NewSignal(cx, &floatingFrame{}),
		gpuStatus:          core.NewSignal(cx, ""),
		inLobby:            core.NewSignal(cx, opts.showLobby),
		lobbyName:          core.NewSignal(cx, startName),
		lobbyRoom:          core.NewSignal(cx, opts.room),
		lobbyWS:            core.NewSignal(cx, opts.wsURL),
		lobbyClass:         core.NewSignal(cx, startClass),
		lobbyGender:        core.NewSignal(cx, startGender),
		lobbyAppearance:    core.NewSignal(cx, startAp),
		lobbyEquipped:      startEquipped,
		hasLobbyEquipped:   hasStartEquipped,
		lobbyCustomizeOpen: core.NewSignal(cx, false),
		lobbyCloseup:       core.NewSignal(cx, opts.lobbyCloseup),
		lobbyCreating:      core.NewSignal(cx, len(savedList) == 0),
		lobbyError:         core.NewSignal(cx, startLobbyError),
		lobbyNotice:        core.NewSignal(cx, ""),
		savedChars:         core.NewSignal(cx, &savedCharRoster{items: savedList}),
		localStore:         localStore,
		localSavePending:   core.NewSignal(cx, false),
		saveWarning:        core.NewSignal(cx, saveWarning),
		touchFrame:         core.NewSignal(cx, uint64(0)),
		touchShields:       core.NewSignalFunc[[]core.Bounds](cx, nil, equalBounds),
		touchLookID:        -1,
		lobbyOrbitYaw:      0.16,
		bagOpen:            core.NewSignal(cx, false),
		charOpen:           core.NewSignal(cx, false),
		charTab:            core.NewSignal(cx, 0),
		forgeSlot:          core.NewSignal(cx, 0),
		forgeSubTab:        core.NewSignal(cx, 0),
		charZoom:           charDefaultZm,
		bagTab:             core.NewSignal(cx, 0),
		bagFilter:          core.NewSignal(cx, 0),
		bagShowPouches:     core.NewSignal(cx, false),
		selectedBagSlot:    core.NewSignal(cx, 0),
		selectedBankSlot:   core.NewSignal(cx, 0),
		hoveredItem:        core.NewSignal(cx, itemHoverTarget{}),
		hoveredBuff:        core.NewSignal(cx, buffHoverTarget{}),
		tooltipHeight:      core.NewSignal(cx, core.Points(160)),
		viewportSize:       core.Size{Width: windowWidth, Height: windowHeight},
		questOpen:          core.NewSignal(cx, false),
		questTab:           core.NewSignal(cx, 0),
		questCatFilter:     core.NewSignal(cx, 0),
		achVer:             core.NewSignal(cx, 0),
		worldMapOpen:       core.NewSignal(cx, false),
		skillOpen:          core.NewSignal(cx, false),
		trainerOpen:        core.NewSignal(cx, false),
		trainerTab:         core.NewSignal(cx, 0),
		talentOpen:         core.NewSignal(cx, false),
		shopOpen:           core.NewSignal(cx, false),
		shopTab:            core.NewSignal(cx, 0),
		shopSubMode:        core.NewSignal(cx, 0),
		shopCategory:       core.NewSignal(cx, 0),
		crystals:           core.NewSignal(cx, 0), // the server's Economy view sets the real balance
		gachaVer:           core.NewSignal(cx, 0),
		gachaMsg:           core.NewSignal(cx, ""),
		meterOpen:          core.NewSignal(cx, false),
		meterTab:           core.NewSignal(cx, 0),
		socialOpen:         core.NewSignal(cx, false),
		socialTab:          core.NewSignal(cx, 0),
		socialVer:          core.NewSignal(cx, 0),
		friendDraft:        core.NewSignal(cx, ""),
		friendSubTab:       core.NewSignal(cx, 0),
		friendOnlineOnly:   core.NewSignal(cx, false),
		reportTarget:       core.NewSignal(cx, ""),
		selectedMail:       core.NewSignal(cx, 0),
		mailDeleteArmVer:   core.NewSignal(cx, 0),
		charDeleteArmVer:   core.NewSignal(cx, 0),
		guildOpen:          core.NewSignal(cx, false),
		guildTab:           core.NewSignal(cx, 0),
		guildNameDraft:     core.NewSignal(cx, ""),
		guildTagDraft:      core.NewSignal(cx, ""),
		guildNoticeDraft:   core.NewSignal(cx, ""),
		partyOpen:          core.NewSignal(cx, false),
		partyTab:           core.NewSignal(cx, 0),
		auctionOpen:        core.NewSignal(cx, false),
		auctionTab:         core.NewSignal(cx, 0),
		auctionSubTab:      core.NewSignal(cx, 0),
		auctionCat:         core.NewSignal(cx, "全部"),
		auctionQuery:       core.NewSignal(cx, ""),
		auctionFilter:      core.NewSignal(cx, auctionFilter{Rarity: protocol.AuctionRarityAny}),
		auctionVer:         core.NewSignal(cx, 0),
		auctionMsg:         core.NewSignal(cx, ""),
		mailToDraft:        core.NewSignal(cx, ""),
		mailGoldDraft:      core.NewSignal(cx, 50),
		mailAttachSlots:    core.NewSignalFunc[[]int](cx, nil, slices.Equal[[]int]),
		serverSec:          core.NewSignal(cx, time.Now().Unix()),
		inspectSig:         core.NewSignal[*protocol.InspectResult](cx, nil),
		lootRollSig:        core.NewSignal[*lootRollState](cx, nil),
		profOpen:           core.NewSignal(cx, false),
		profTab:            core.NewSignal(cx, 0),
		profGatherFilter:   core.NewSignal(cx, -1),
		profCraftOnly:      core.NewSignal(cx, false),
		petOpen:            core.NewSignal(cx, false),
		petTab:             core.NewSignal(cx, 0),
		achOpen:            core.NewSignal(cx, false),
		achTab:             core.NewSignal(cx, 0),
		achCatFilter:       core.NewSignal(cx, 0),
		eventOpen:          core.NewSignal(cx, false),
		eventTab:           core.NewSignal(cx, 0),
		addonOpen:          core.NewSignal(cx, false),
		addonTab:           core.NewSignal(cx, 0),
		opsOpen:            core.NewSignal(cx, false),
		opsTab:             core.NewSignal(cx, 0),
		opsRepTarget:       core.NewSignal(cx, 0),
		opsRepReason:       core.NewSignal(cx, 0),
		dismissedAnnID:     core.NewSignal(cx, uint16(0)),
		realmOpen:          core.NewSignal(cx, false),
		realmTab:           core.NewSignal(cx, 0),
		realmLBTab:         core.NewSignal(cx, 0),
		uiAddonVer:         core.NewSignal(cx, 0),
		uiKeybindVer:       core.NewSignal(cx, 0),
		capturingKeyAction: core.NewSignal(cx, ""),
		minimapZoom:        core.NewSignal(cx, float32(1.0)),
		minimapRotate:      core.NewSignal(cx, false),
		minimapFilters:     core.NewSignal(cx, mmFilterAll),
		minimapFilterOpen:  core.NewSignal(cx, false),
		actionBarPage:      core.NewSignal(cx, 0),
		actionBarLocked:    core.NewSignal(cx, false),
		lfgOpen:            core.NewSignal(cx, false),
		lfgTab:             core.NewSignal(cx, 0),
		lfgSelected:        core.NewSignal(cx, lfgSelectRandom),
		raidFinderTarget:   core.NewSignal(cx, lfgSelectRandom),
		xrealmCatFilter:    core.NewSignal(cx, 0),
		lfgDifficulty:      core.NewSignal(cx, uint8(0)),
		lfgKeyLevel:        core.NewSignal(cx, progression.MinKeystoneLevel),
		lfgRoleTank:        core.NewSignal(cx, true),
		lfgRoleHeal:        core.NewSignal(cx, false),
		lfgRoleDPS:         core.NewSignal(cx, true),
		mountOpen:          core.NewSignal(cx, false),
		walkMode:           core.NewSignal(cx, false),
		autoRun:            core.NewSignal(cx, false),
		teleportOpen:       core.NewSignal(cx, false),
		mountSelected:      core.NewSignal(cx, uint8(1)),
		victoryDismissed:   core.NewSignal(cx, false),
		settingsOpen:       core.NewSignal(cx, false),
		settingsTab:        core.NewSignal(cx, 0),
		setQuality:         core.NewSignal(cx, "high"),
		setShadows:         core.NewSignal(cx, true),
		setShowVFX:         core.NewSignal(cx, true),
		setShowPlates:      core.NewSignal(cx, true),
		setShowDmg:         core.NewSignal(cx, true),
		setFoliage:         core.NewSignal(cx, true),
		setVSync:           core.NewSignal(cx, true),
		setFPSCap:          core.NewSignal(cx, 60),
		setVolMaster:       core.NewSignal(cx, 80),
		setVolMusic:        core.NewSignal(cx, 60),
		setVolSFX:          core.NewSignal(cx, 70),
		setFPSFn: func(fps int) {
			if fps < 30 {
				fps = 30
			}
			cx.SetPreferredFrameRate(core.FrameRateRange{Minimum: 30, Maximum: float32(fps), Preferred: float32(fps)})
		},
		mutedSig:          core.NewSignal(cx, false),
		weather:           newWeatherSystem(),
		weatherAutoSig:    core.NewSignal(cx, true),
		weatherKindSig:    core.NewSignal(cx, WeatherClear),
		weatherClockSig:   core.NewSignal(cx, "14:32"),
		weatherMenuOpen:   core.NewSignal(cx, false),
		entryStage:        core.NewSignal(cx, entryChars),
		loginAccount:      core.NewSignal(cx, ""),
		loginPass:         core.NewSignal(cx, ""),
		selectedRegionIdx: core.NewSignal(cx, 0),
		selectedServerIdx: core.NewSignal(cx, 0),
		mapSelectedRegion: core.NewSignal(cx, 1), // Windrise Archipelago (风鸣群岛) default
		bagFilterCat:      core.NewSignal(cx, 0),
		gacha:             gachaState{},
		achNotified:       make(map[string]bool),
		mapZoom:           core.NewSignal(cx, float32(1.0)),
		mapPanX:           core.NewSignal(cx, float32(0)),
		mapPanY:           core.NewSignal(cx, float32(0)),
		mapPinActive:      core.NewSignal(cx, false),
		mapPinX:           core.NewSignal(cx, float32(0)),
		mapPinZ:           core.NewSignal(cx, float32(0)),
		lastRegionID:      -1,
		dlgState:          core.NewSignal(cx, &dialogueViewState{}),
		dlgAutoPlay:       core.NewSignal(cx, false),
		chatOpen:          core.NewSignal(cx, false),
		hudDrawer:         core.NewSignal(cx, false),
		chatDraft:         core.NewSignal(cx, ""),
		chatTab:           core.NewSignal(cx, 0),
		hoveredSkill:      core.NewSignal(cx, -1),
		hoveredDock:       core.NewSignal(cx, ""),
		locale:            newLocaleSignal(cx),
		prefs:             newPrefsState(cx),
		rebindNotice:      core.NewSignal(cx, ""),
		reconnectView:     core.NewSignal(cx, reconnectOverlayView{}),
		startedAt:         time.Now(),
		camPitch:          cameraPitch,
		camDist:           cameraDistance,
		lastBGMZone:       -1,
	}

	app.combatUI = newCombatUIState(cx)
	app.help = newHelpUI(cx)
	app.pad = newPadUI(cx)
	app.acct = newAccountState(cx, opts.authURL)
	// WatchLifecycle clears held inputs, but auto-run lives outside the input map.
	cx.Effect(func() {
		if cx.Env().Lifecycle() != core.LifecycleActive || app.inLobby.Get() || app.chatOpen.Get() {
			app.autoRun.Set(false)
		}
	})
	// The lobby remembers the last server address and account; an explicit -ws (or a test transport) wins, and -quick never picks up a stored remote address.
	if opts.showLobby && opts.wsURL == "" && opts.transport == nil {
		if addr, ok := app.acct.storage.GetItem(settingServerAddr); ok {
			app.lobbyWS.Set(addr)
		}
	}
	if acct, ok := app.acct.storage.GetItem(settingAccount); ok {
		app.loginAccount.Set(acct)
	}

	app.winStack = base.NewWindowStack(cx)
	app.winStack.SetViewport(core.Size{Width: windowWidth, Height: windowHeight})
	app.pipelineCache, _ = gpu.NewPipelineCache("")
	app.initUISystems()
	if ks, ok := localStore.(*kvProfileStore); ok {
		ks.onWriteErr = func(err error) {
			app.saveWarning.Set(fmt.Sprintf("存档写入失败（%v），本次进度可能无法保留", err))
		}
	}
	if opts.touchControls || platformTouchControls(runtime.GOOS, core.Untracked(cx, cx.Env().Pointer)) {
		tc, err := input.NewTouchControls(cx, aetherTouchLayout())
		if err != nil {
			panic(fmt.Errorf("build touch controls: %w", err))
		}
		tc.BindActions(actions)
		app.touch = tc
		app.styleTouchControls()
	}

	if opts.startAtLauncher && opts.showLobby {
		app.entryStage.Set(entryLauncher)
	}
	if !opts.showLobby {
		app.connect(opts.startInHub)
	}

	// Where the platform reports its layout, the first key already matches, even if it types punctuation. F is a letter in every script.
	cx.Effect(func() {
		name := strings.ToLower(core.KeyCodeLabel(cx, "KeyF"))
		cx.Untrack(func() { app.followKeyboardLayout([]string{name}) })
	})

	cx.Cleanup(func() {
		stopLayout()
		stopKeys()
		app.sfx.StopBGM()
		app.disconnect()
		if app.localSaves != nil {
			if err := app.localSaves.Close(); err != nil {
				log.Printf("aether: local progress still unsaved at shutdown: %v", err)
			}
		}
		if closer, ok := app.localStore.(io.Closer); ok {
			_ = closer.Close()
		}
	})

	loop := &gameloop.Loop{
		Rate: sim.DefaultTickRate,
		Update: func(time.Duration) {
			app.step()
		},
		Draw: func(float64) {},
	}
	loop.Run(cx)

	return app, app.view(cx)
}

func (a *clientApp) activeClassIdx() uint8 {
	if a.hasSnap && a.session != nil {
		local := a.session.PeerID()
		for _, p := range a.lastSnap.Players {
			if p.PeerID == local {
				return p.Class
			}
		}
	}
	return a.lobbyClass.Get()
}

func (a *clientApp) activeGender() uint8 {
	if a.hasSnap && a.session != nil {
		local := a.session.PeerID()
		for _, p := range a.lastSnap.Players {
			if p.PeerID == local {
				return p.Gender % 2
			}
		}
	}
	return a.lobbyGender.Get() % 2
}

func (a *clientApp) activeViewport() core.Size {
	vp := a.viewportSize
	if vp.Width <= 0 {
		vp.Width = windowWidth
	}
	if vp.Height <= 0 {
		vp.Height = windowHeight
	}
	return vp
}

func (a *clientApp) dockLeftOffset(winW, winH, marginX, topMin core.Points) core.Point {
	vp := a.activeViewport()
	centerX := (vp.Width - winW) * 0.5
	centerY := (vp.Height - winH) * 0.5
	targetTop := max(topMin, centerY-12)
	return core.Point{X: marginX - centerX, Y: targetTop - centerY}
}

func (a *clientApp) dockRightOffset(winW, winH, marginX, bottomMargin core.Points) core.Point {
	vp := a.activeViewport()
	centerX := (vp.Width - winW) * 0.5
	centerY := (vp.Height - winH) * 0.5
	targetLeft := vp.Width - winW - marginX
	targetTop := max(core.Points(24), vp.Height-winH-bottomMargin)
	return core.Point{X: targetLeft - centerX, Y: targetTop - centerY}
}

func (a *clientApp) dockBottomCenterOffset(winH, bottomMargin core.Points) core.Point {
	vp := a.activeViewport()
	centerY := (vp.Height - winH) * 0.5
	targetTop := max(core.Points(24), vp.Height-winH-bottomMargin)
	return core.Point{X: 0, Y: targetTop - centerY}
}

func (a *clientApp) totalGold() int {
	if prof := a.profileSig.Get(); prof != nil {
		return int(prof.Gold)
	}
	return 0
}

// noticeToastDuration is how long a server notice stays on the HUD toast; the line also stays in system chat.
const noticeToastDuration = 4 * time.Second

// showServerNotice surfaces a server ProfileUpdate notice: translated into system chat and a short HUD toast.
func (a *clientApp) showServerNotice(raw string, now time.Time) {
	text := noticeText(raw)
	if text == "" {
		return
	}
	a.noticeToastText = text
	a.noticeToastUntil = now.Add(noticeToastDuration)
	a.appendLocalSystemChat(text)
}

func (a *clientApp) appendLocalSystemChat(text string) {
	a.localSysChat = append(a.localSysChat, chatLineItem{kind: 0, text: text})
	a.localChatVer++
	if len(a.localSysChat) > 8 {
		a.localSysChat = a.localSysChat[len(a.localSysChat)-8:]
	}
	if a.hasSnap {
		vm := a.buildHUDModel(a.lastSnap)
		if len(vm.partyMembers) > 0 {
			vm.partyMembers = append([]partyMemberVM(nil), vm.partyMembers...)
		}
		if len(vm.playerBuffs) > 0 {
			vm.playerBuffs = append([]protocol.BuffView(nil), vm.playerBuffs...)
		}
		if len(vm.bossBuffs) > 0 {
			vm.bossBuffs = append([]protocol.BuffView(nil), vm.bossBuffs...)
		}
		a.lastHUD = vm
		a.hasLastHUD = true
		a.hud.Set(&vm)
	}
}

func (a *clientApp) closeAllModals() {
	a.hudDrawer.Set(false)
	a.bagOpen.Set(false)
	a.charOpen.Set(false)
	a.questOpen.Set(false)
	a.worldMapOpen.Set(false)
	a.skillOpen.Set(false)
	a.trainerOpen.Set(false)
	a.talentOpen.Set(false)
	a.shopOpen.Set(false)
	a.meterOpen.Set(false)
	a.combatUI.logOpen.Set(false)
	a.socialOpen.Set(false)
	a.guildOpen.Set(false)
	a.partyOpen.Set(false)
	a.auctionOpen.Set(false)
	a.profOpen.Set(false)
	a.petOpen.Set(false)
	a.achOpen.Set(false)
	a.eventOpen.Set(false)
	a.addonOpen.Set(false)
	a.opsOpen.Set(false)
	a.realmOpen.Set(false)
	a.capturingKeyAction.Set("")
	a.minimapFilterOpen.Set(false)
	a.lfgOpen.Set(false)
	a.mountOpen.Set(false)
	a.teleportOpen.Set(false)
	a.settingsOpen.Set(false)
	a.help.open.Set(false)
	a.pad.menuOpen.Set(false)
	a.inspectSig.Set(nil)
	a.weatherMenuOpen.Set(false)
	a.hoveredItem.Set(itemHoverTarget{})
	a.hoveredBuff.Set(buffHoverTarget{})
	a.dlgState.Set(&dialogueViewState{open: false})
}

// handleCancel is Esc (and the controller's B in a panel): it declines a pending ready check, else closes the topmost panel or prompt (dismissTopPanel), else opens settings when openSettings is set.
func (a *clientApp) handleCancel(openSettings bool) {
	if q := a.activeQueue(); q != nil && q.State == protocol.QueueStateReady {
		a.sendQueueAction(protocol.QueueActDecline)
	} else if !a.dismissTopPanel() && openSettings {
		a.settingsOpen.Set(true)
	}
	a.focusWorldRoot()
}

// dismissTopPanel closes the topmost panel or prompt: the inspect sheet, an NPC dialogue, the highest floating window, any other open modal (the world map), then the party loot roll window; it reports whether something closed.
func (a *clientApp) dismissTopPanel() bool {
	if a.hudDrawer.Get() {
		a.hudDrawer.Set(false)
		return true
	}
	if a.inspectSig.Get() != nil {
		a.inspectSig.Set(nil)
		return true
	}
	if st := a.dlgState.Get(); st != nil && st.open {
		a.dlgState.Set(&dialogueViewState{open: false})
		return true
	}
	if a.winStack.CloseTop() {
		return true
	}
	if a.anyModalOpen() {
		a.closeAllModals()
		return true
	}
	if a.lootRollPanelVisible() {
		a.dismissLootRolls()
		return true
	}
	return false
}

func (a *clientApp) anyModalOpen() bool {
	if a.teleportOpen.Get() {
		return true
	}
	if a.bagOpen.Get() || a.charOpen.Get() || a.questOpen.Get() || a.worldMapOpen.Get() || a.skillOpen.Get() || a.trainerOpen.Get() || a.talentOpen.Get() || a.shopOpen.Get() || a.meterOpen.Get() || a.combatUI.logOpen.Get() || a.socialOpen.Get() || a.guildOpen.Get() || a.partyOpen.Get() || a.auctionOpen.Get() || a.profOpen.Get() || a.petOpen.Get() || a.achOpen.Get() || a.eventOpen.Get() || a.addonOpen.Get() || a.opsOpen.Get() || a.realmOpen.Get() || a.lfgOpen.Get() || a.mountOpen.Get() || a.settingsOpen.Get() || a.help.open.Get() || a.pad.menuOpen.Get() || a.inspectSig.Get() != nil {
		return true
	}
	if st := a.dlgState.Get(); st != nil && st.open {
		return true
	}
	return false
}

func (a *clientApp) toggleHubDungeon() {
	if a.session == nil {
		return
	}
	if a.hasSnap && a.lastSnap.Zone == protocol.ZoneHub {
		_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: a.lastSnap.EncounterIndex})
	} else {
		_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdReturnHub})
	}
}

func (a *clientApp) cycleNextWing() {
	if a.session == nil || len(a.bundle.Encounters.Encounters) == 0 {
		return
	}
	count := uint8(len(a.bundle.Encounters.Encounters))
	if !a.hasWingCursor && a.hasSnap {
		a.wingCursor = a.lastSnap.EncounterIndex
	}
	a.wingCursor = (a.wingCursor + 1) % count
	a.hasWingCursor = true
	_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdEnterDungeon, Arg: a.wingCursor})
}

func (a *clientApp) enterSelectedDungeon(wing, diff uint8) {
	if a.session == nil {
		return
	}
	if int(wing) >= len(a.bundle.Encounters.Encounters) {
		wing = 0
	}
	if diff >= data.DifficultyCount {
		diff = data.DifficultyCount - 1
	}
	a.wingCursor = wing
	if wing < data.FivePlayerWingCount {
		a.lfgSelected.Set(int(wing))
	}
	a.lfgDifficulty.Set(diff)
	a.victoryDismissed.Set(false)
	a.closeAllModals()
	if wing >= data.RaidWingStart {
		bossIdx := wing - data.RaidWingStart
		_ = a.session.SendCommand(protocol.Command{
			Kind: protocol.CmdInstanceAction,
			Arg:  protocol.InstanceActEnterRaidBase + bossIdx*4 + diff,
		})
	} else {
		_ = a.session.SendCommand(protocol.Command{
			Kind: protocol.CmdInstanceAction,
			Arg:  protocol.InstanceActEnterDungeonBase + wing*4 + diff,
		})
	}
}

func (a *clientApp) sendInstanceAction(arg uint8) {
	if a.session == nil {
		return
	}
	_ = a.session.SendCommand(protocol.Command{
		Kind: protocol.CmdInstanceAction,
		Arg:  arg,
	})
}

func (a *clientApp) interactNearbyNPC() {
	vm := a.hud.Get()
	if vm == nil {
		return
	}
	switch vm.interactKind {
	case 1:
		a.startNPCDialogue(vm.interactNode)
	case 2:
		if a.session != nil {
			_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdOpenChest, Arg: uint8(vm.interactIdx)})
		}
	case 3:
		wing := vm.interactIdx
		if wing < 0 || wing >= len(a.bundle.Encounters.Encounters) {
			wing = 0
		}
		a.closeAllModals()
		a.lfgSelected.Set(wing)
		a.lfgOpen.Set(true)
	case 5:
		a.sendProfessionCmd(protocol.ProfActGatherBase + uint8(vm.interactIdx))
	case 6:
		a.sendEventCmd(protocol.EventActWEContribute)
	}
}

func (a *clientApp) submitChat(text string) {
	msg := strings.TrimSpace(text)
	if msg == "" {
		msg = strings.TrimSpace(a.chatDraft.Get())
	}
	if msg != "" && a.session != nil {
		if chatTabSendsParty(a.chatTab.Get(), msg) {
			_ = a.session.SendChannelChat(protocol.ChatChannelParty, "", msg)
		} else {
			_ = a.session.SendChat(msg)
		}
	}
	a.chatDraft.Set("")
	a.chatOpen.Set(false)
	a.actions.Reset()
	a.focusWorldRoot()
}

func (a *clientApp) cancelChat() {
	a.chatDraft.Set("")
	a.chatOpen.Set(false)
	a.actions.Reset()
	a.focusWorldRoot()
}

func (a *clientApp) focusWorldRoot() {
	if a.rootRef != nil {
		a.rootRef.Focus()
	}
}

func (a *clientApp) onRootKeyDown(ev core.KeyEvent) bool {
	if capAct := a.capturingKeyAction.Get(); capAct != "" {
		k := a.latinKeyName(ev)
		if k == "escape" {
			a.capturingKeyAction.Set("")
			return true
		}
		if k != "" {
			a.rebindAction(capAct, k)
			return true
		}
	}
	if a.inLobby.Get() && a.entryStage.Get() == entryLauncher && !ev.Modifiers.Platform && (ev.Key == "Enter" || ev.Code == "Enter") {
		a.startFromTitle()
		return true
	}
	if a.inLobby.Get() || a.chatOpen.Get() || ev.Modifiers.Platform {
		return false
	}
	switch ev.Code {
	case "KeyW", "KeyA", "KeyS", "KeyD", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight", "Space", "F4", "F5", "F6", "F7", "F8", "F9":
		return true
	}
	return a.keyIsBound(a.latinKeyName(ev))
}

func (a *clientApp) step() {
	a.drainAccountResults()
	a.actions.Step()
	a.stepUISounds()
	a.stepInputDevices(time.Second / sim.DefaultTickRate)
	a.stepGamepadNav()
	if !a.inLobby.Get() && a.session == nil && a.reconnect.active {
		a.stepReconnect(time.Now())
		return
	}
	if a.inLobby.Get() || a.session == nil {
		if a.localSavePending.Get() {
			// The queue retries in the background. Never force a database write on each frame.
			if stats := a.localSaves.Stats(); stats.Pending == 0 && stats.InFlight == 0 {
				a.localSavePending.Set(false)
				if a.entryStage.Get() == entryChars && !a.accountsEnabled() {
					a.refreshSavedCharacters()
				}
			}
		}
		if a.inLobby.Get() && a.entryStage.Get() == entryLoading {
			a.finishWorldLoading()
		}
		return
	}

	if a.chatOpen.Get() {
		if a.actions.JustPressed("cancel") {
			a.cancelChat()
		}
		a.stepSession(protocol.Input{Yaw: a.camYaw, TargetID: 0, AllyTarget: uint32(a.allyTarget)})
		a.finishStep()
		return
	}

	if a.teleportOpen.Get() || a.actions.JustPressed("open_teleport") {
		if a.actions.JustPressed("cancel") {
			a.handleCancel(true)
		} else if a.actions.JustPressed("open_teleport") {
			a.toggleTravel()
		}
		a.stepSession(protocol.Input{Yaw: a.camYaw, AllyTarget: uint32(a.allyTarget)})
		a.finishStep()
		return
	}

	if a.actions.JustPressed("cancel") {
		a.handleCancel(true)
	}

	if a.actions.JustPressed("chat") {
		a.closeAllModals()
		a.actions.Reset()
		a.chatOpen.Set(true)
		a.stepSession(protocol.Input{Yaw: a.camYaw, TargetID: 0, AllyTarget: uint32(a.allyTarget)})
		a.finishStep()
		return
	}

	// Friendly party selection via F1-F3 (for Cleric single-target healing/dispelling).
	if a.hasSnap {
		if a.actions.JustPressed("ally1") && len(a.lastSnap.Players) >= 1 {
			a.allyTarget = a.lastSnap.Players[0].PeerID
		} else if a.actions.JustPressed("ally2") && len(a.lastSnap.Players) >= 2 {
			a.allyTarget = a.lastSnap.Players[1].PeerID
		} else if a.actions.JustPressed("ally3") && len(a.lastSnap.Players) >= 3 {
			a.allyTarget = a.lastSnap.Players[2].PeerID
		}
	}

	var castSlot uint8
	if a.pendingCastSlot > 0 {
		castSlot = a.pendingCastSlot
		a.pendingCastSlot = 0
	}
	switch {
	case a.actions.JustPressed("skill1"):
		castSlot = 1
	case a.actions.JustPressed("skill2"):
		castSlot = 2
	case a.actions.JustPressed("skill3"):
		castSlot = 3
	case a.actions.JustPressed("skill4"):
		castSlot = 4
	case a.actions.JustPressed("skill5"):
		castSlot = 5
	case a.actions.JustPressed("skill6"):
		castSlot = 6
	}
	var flags uint8
	if a.actions.JustPressed("target") {
		flags |= protocol.InputFlagTabTarget
	}
	retrySettlement := a.pendingRestart && a.lastSnap.EncounterState != protocol.EncounterActive
	if a.lastSnap.Zone == protocol.ZoneDungeon && (a.actions.JustPressed("restart") || retrySettlement) {
		flags |= protocol.InputFlagRestart
	}
	a.pendingRestart = false
	if a.actions.Pressed("jump") || a.actions.JustPressed("jump") {
		flags |= protocol.InputFlagJump
	}
	// Shift (dash, then sprint while held) and descend are the held keys; the toggle-held-keys accessibility option latches them per press.
	if a.heldAction("dash") {
		flags |= protocol.InputFlagDash
	}
	if a.walkMode.Get() {
		flags |= protocol.InputFlagWalk
	}
	if a.heldAction("descend") {
		flags |= protocol.InputFlagDescend
	}
	if a.actions.JustPressed("use_hp") || a.pendingUseHP {
		flags |= protocol.InputFlagUseHP
		a.pendingUseHP = false
		if a.renderer.particles != nil && !a.renderer.vfxOff {
			if hx, hy, hz, ok := a.localHeroPos(); ok {
				a.renderer.particles.SpawnPotionBurst(hx, hy, hz, false)
			}
		}
	}
	if a.actions.JustPressed("use_mp") || a.pendingUseMP {
		flags |= protocol.InputFlagUseMP
		a.pendingUseMP = false
		if a.renderer.particles != nil && !a.renderer.vfxOff {
			if hx, hy, hz, ok := a.localHeroPos(); ok {
				a.renderer.particles.SpawnPotionBurst(hx, hy, hz, true)
			}
		}
	}
	if a.actions.JustPressed("bag") {
		a.bagOpen.Set(!a.bagOpen.Get())
	}
	if a.actions.JustPressed("character") {
		a.charOpen.Set(!a.charOpen.Get())
	}
	if a.actions.JustPressed("quest_log") {
		open := !a.questOpen.Get()
		a.closeAllModals()
		a.questOpen.Set(open)
	}
	if a.actions.JustPressed("minimap") {
		open := !a.worldMapOpen.Get()
		a.closeAllModals()
		a.worldMapOpen.Set(open)
	}
	if a.actions.JustPressed("skills") {
		open := !a.skillOpen.Get()
		a.closeAllModals()
		a.skillOpen.Set(open)
	}
	if a.actions.JustPressed("talents") {
		open := !a.talentOpen.Get()
		a.closeAllModals()
		a.talentOpen.Set(open)
	}
	if a.actions.JustPressed("meter") {
		open := !a.meterOpen.Get()
		a.closeAllModals()
		a.meterOpen.Set(open)
	}
	if a.actions.JustPressed("combat_log") {
		open := !a.combatUI.logOpen.Get()
		a.closeAllModals()
		a.combatUI.logOpen.Set(open)
	}
	if a.actions.JustPressed("focus") {
		a.toggleFocus(time.Now())
	}
	if a.actions.JustPressed("social") {
		open := !a.socialOpen.Get()
		a.closeAllModals()
		a.socialOpen.Set(open)
	}
	if a.actions.JustPressed("guild") {
		open := !a.guildOpen.Get()
		a.closeAllModals()
		a.guildOpen.Set(open)
	}
	if a.actions.JustPressed("party") {
		open := !a.partyOpen.Get()
		a.closeAllModals()
		a.partyOpen.Set(open)
	}
	if a.actions.JustPressed("auction") {
		open := !a.auctionOpen.Get()
		a.closeAllModals()
		a.auctionOpen.Set(open)
	}
	if a.actions.JustPressed("professions") {
		open := !a.profOpen.Get()
		a.closeAllModals()
		a.profOpen.Set(open)
	}
	if a.actions.JustPressed("pets") {
		open := !a.petOpen.Get()
		a.closeAllModals()
		a.petOpen.Set(open)
	}
	if a.actions.JustPressed("achievements") {
		open := !a.achOpen.Get()
		a.closeAllModals()
		a.achOpen.Set(open)
	}
	if a.actions.JustPressed("events") {
		open := !a.eventOpen.Get()
		a.closeAllModals()
		a.eventOpen.Set(open)
	}
	if a.actions.JustPressed("addons") {
		open := !a.addonOpen.Get()
		a.closeAllModals()
		a.addonOpen.Set(open)
	}
	if a.actions.JustPressed("ops") {
		open := !a.opsOpen.Get()
		a.closeAllModals()
		a.opsOpen.Set(open)
	}
	if a.actions.JustPressed("realm") {
		open := !a.realmOpen.Get()
		a.closeAllModals()
		a.realmOpen.Set(open)
	}
	if a.actions.JustPressed("help") {
		open := !a.help.open.Get()
		a.closeAllModals()
		a.help.open.Set(open)
	}
	if a.addonEnabled(AddonAutoAssist) && a.session != nil && a.hud.Get().nearbyLootCount > 0 && time.Since(a.autoLootLastAt) >= 1200*time.Millisecond {
		a.autoLootLastAt = time.Now()
		_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdPickupLoot, Arg: 255})
	}
	if a.actions.JustPressed("lfg") {
		open := !a.lfgOpen.Get()
		a.closeAllModals()
		a.lfgOpen.Set(open)
	}
	if a.actions.JustPressed("shop") {
		open := !a.shopOpen.Get()
		a.closeAllModals()
		a.shopOpen.Set(open)
	}
	if a.actions.JustPressed("mount") {
		a.toggleMount()
	}
	if a.actions.JustPressed("interact") {
		a.interactNearbyNPC()
	}
	if a.actions.JustPressed("pickup_loot") && a.session != nil {
		_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdPickupLoot, Arg: 255})
	}
	if a.actions.JustPressed("toggle_fly") && a.session != nil {
		_ = a.session.SendCommand(protocol.Command{Kind: protocol.CmdMovementAction, Arg: protocol.MoveActToggleFly})
	}
	if a.actions.JustPressed("toggle_autorun") {
		a.autoRun.Set(!a.autoRun.Get())
	}
	if a.actions.JustPressed("toggle_walk") {
		a.walkMode.Set(!a.walkMode.Get())
	}
	if a.actions.JustPressed("auto_equip") {
		a.handleSendErr(a.session.SendCommand(protocol.Command{Kind: protocol.CmdAutoEquip}))
	}
	if a.actions.JustPressed("toggle_zone") {
		a.toggleHubDungeon()
	}
	if a.actions.JustPressed("next_wing") {
		a.cycleNextWing()
	}
	if a.actions.JustPressed("craft") {
		a.handleSendErr(a.session.SendCommand(protocol.Command{Kind: protocol.CmdCraft, Arg: 255}))
	}

	worldX, worldZ := a.movementAxes()
	a.stepSession(protocol.Input{
		MoveX:      worldX,
		MoveZ:      worldZ,
		Yaw:        a.camYaw,
		TargetID:   0,
		AllyTarget: uint32(a.allyTarget),
		CastSlot:   castSlot,
		Flags:      flags,
	})

	a.finishStep()
}

func (a *clientApp) handleSendErr(err error) {
	if err == nil {
		return
	}
	a.connLostBanner = fmt.Sprintf("网络发送失败：%v", err)
}

func (a *clientApp) stepSession(in protocol.Input) {
	if a.session == nil {
		return
	}
	err := a.session.Step(in)
	if err == nil {
		err = a.session.LastError()
	}
	now := time.Now()
	if rej, rejected := a.session.JoinRejected(); rejected {
		if a.transferPending {
			// A refused room transfer (room cap, full room) leaves the peer seated in its old room on the server, so rejoin it instead of dropping to character select.
			a.transferPending = false
			a.session.SwitchRoom(a.transferFrom)
			a.setConnLostBanner("无法进入目标房间（" + rejectReason(rej) + "），已返回原房间")
			return
		}
		a.handleJoinReject(rej, now)
		return
	}
	if a.session.HasSnapshot() {
		a.transferPending = false
		prevRoom := a.session.Room()
		if view, moved := a.session.FollowRoomTransfer(&a.lastTransferSeq); moved {
			a.transferPending = true
			a.transferFrom = prevRoom
			a.setConnLostBanner("正在进入：" + view.Reason)
		}
	}
	hasSnapshot := a.session.HasSnapshot()
	if hasSnapshot && a.reconnect.active {
		// Only the first snapshot proves the rejoin fully succeeded; until then failed attempts keep counting.
		a.reconnect.finish()
		a.hideReconnectOverlay()
		a.connLostBanner = ""
	}
	isRemote := a.reconnect.url != ""
	stale := isRemote && a.session.WorldStalled(now, reconnectJoinTimeout, reconnectStaleAfter)
	if err == nil && !stale {
		if !a.reconnect.active {
			a.connLostBanner = ""
		}
		return
	}
	if !isRemote {
		// A closed loopback endpoint cannot deliver another authoritative snapshot. Stop predicting movement against its last terrain height.
		if errors.Is(err, netplay.ErrClosed) {
			a.returnToCharSelect(tr("local.disconnected"))
			return
		}
		if err != nil {
			a.connLostBanner = fmt.Sprintf("本地会话异常：%v", err)
		}
		return
	}
	a.beginReconnect(now)
}

func (a *clientApp) localHeroPos() (float32, float32, float32, bool) {
	if !a.hasSnap || a.session == nil {
		return 0, 0, 0, false
	}
	localPeer := a.session.PeerID()
	for _, pl := range a.lastSnap.Players {
		if pl.PeerID == localPeer {
			return pl.X, pl.Y, pl.Z, true
		}
	}
	return 0, 0, 0, false
}

// trackVictoryEdge runs the client-side effects of a boss victory once per win: achievement counters and fireworks. It grants nothing: rewards are server-authoritative, so the crystal balance only changes through the server's Economy view.
func (a *clientApp) trackVictoryEdge(snap protocol.Snapshot) {
	if snap.EncounterState != protocol.EncounterVictory {
		a.prevVictory = false
		return
	}
	if a.prevVictory {
		return
	}
	a.prevVictory = true
	a.achBossKills++
	if a.renderer.particles != nil && !a.renderer.vfxOff {
		hx, hy, hz, _ := a.localHeroPos()
		a.renderer.particles.SpawnVictoryFireworks(snap.Boss.X, snap.Boss.Z, hx, hy, hz)
	}
	a.checkAchievements()
}

func (a *clientApp) finishStep() {
	now := time.Now()
	a.pruneVFX(now)
	a.pruneFloatingTexts(now)
	// stepSession may have dropped the session this frame (reconnect started or join rejected).
	if a.session == nil {
		return
	}

	a.trackShopOpening()
	a.tickServerClock()
	notices := a.session.DrainNotices()
	queued := ""
	if prof, ok := a.session.Profile(); ok && len(notices) > 0 && notices[len(notices)-1] == prof.LastNotice {
		// A party waiting for a free instance room gets the queue reason and position in the player's language from the structured trailer rather than the server's Chinese notice text, which is the newest profile's notice.
		if q := instanceQueueNotice(prof.Ext); q != "" {
			notices, queued = notices[:len(notices)-1], q
		}
	}
	for _, notice := range notices {
		a.showServerNotice(notice, now)
	}
	if queued != "" {
		a.showLocalNotice(queued, now)
	}
	if prof, ok := a.session.Profile(); ok {
		a.ingestCombatRulesExt(prof.Ext, a.serverNow())
		a.renderer.localWeaponEnhance = prof.Enhance[0]
		a.renderer.localWeaponEnchant = prof.Enchants[0]
		if a.paperdoll != nil {
			a.paperdoll.weaponEnhance = prof.Enhance[0]
			a.paperdoll.weaponEnchant = prof.Enchants[0]
		}
		if a.hasLastProfile && a.renderer.particles != nil && !a.renderer.vfxOff {
			if hx, hy, hz, hasPos := a.localHeroPos(); hasPos {
				// Equipment enhancement, enchantment, or gem socketing sparks.
				for i := range prof.Enhance {
					if prof.Enhance[i] > a.lastProfile.Enhance[i] ||
						(prof.Enchants[i] != 0 && prof.Enchants[i] != a.lastProfile.Enchants[i]) ||
						(prof.Gems[i] != 0 && prof.Gems[i] != a.lastProfile.Gems[i]) {
						a.renderer.particles.SpawnEnhanceBurst(hx, hy, hz)
						break
					}
				}
				// Newly unlocked mount or newly completed quest celebration burst.
				if prof.UnlockedMounts&^a.lastProfile.UnlockedMounts != 0 {
					a.renderer.particles.SpawnCelebrationBurst(hx, hy, hz)
				} else {
					for _, qv := range prof.Quests {
						isDone := qv.State == protocol.QuestStateReadyClaim || qv.State == protocol.QuestStateClaimed
						if !isDone {
							continue
						}
						wasDone := false
						for _, oldQ := range a.lastProfile.Quests {
							oldDone := oldQ.State == protocol.QuestStateReadyClaim || oldQ.State == protocol.QuestStateClaimed
							if oldQ.ID == qv.ID && oldDone {
								wasDone = true
								break
							}
						}
						if !wasDone {
							a.renderer.particles.SpawnCelebrationBurst(hx, hy, hz)
							break
						}
					}
				}
			}
		}
		if !a.hasLastProfile || !profilesEqual(&a.lastProfile, &prof) {
			a.lastProfile = cloneProfile(prof)
			a.hasLastProfile = true
			var indexed [48]protocol.BagItemView
			for _, bi := range a.lastProfile.Bag {
				if int(bi.Slot) < len(indexed) && bi.ItemID != "" && bi.Count > 0 {
					indexed[bi.Slot] = bi
				}
			}
			a.bagBySlot = indexed
			var bankIndexed [48]protocol.BagItemView
			for _, bi := range a.lastProfile.Bank {
				if int(bi.Slot) < len(bankIndexed) && bi.ItemID != "" && bi.Count > 0 {
					bankIndexed[bi.Slot] = bi
				}
			}
			a.bankBySlot = bankIndexed
			a.cachedGearVis = protocol.GearVisualFromEquipped(a.lastProfile.Equipped, a.activeClassIdx())
			a.hasCachedGear = true
			pCopy := a.lastProfile
			a.profileVer++
			a.chatMuteUntil = chatMuteDeadline(pCopy.Ext, a.serverNow())
			a.profileSig.Set(&pCopy)
			a.lootRollSig.Set(nextLootRollState(a.lootRollSig.Get(), pCopy.Ext, a.serverNow()))
			a.absorbInspectResult(pCopy.Ext)
			if pCopy.Economy != nil {
				a.crystals.Set(int(pCopy.Economy.Crystals))
				a.applyWishView(pCopy.Economy.Wish, pCopy.LastNotice)
			}
		}
		if prof.Level > 0 {
			if a.lastKnownLevel > 0 && prof.Level > a.lastKnownLevel {
				a.phaseBannerText = tr("banner.levelup", prof.Level)
				a.phaseBannerUntil = now.Add(3600 * time.Millisecond)
				a.sfx.PlayUI(sfx.UILevelUp)
				if a.hasSnap {
					for _, pl := range a.lastSnap.Players {
						if pl.PeerID == a.session.PeerID() {
							a.floats = append(a.floats, floatingCombatText{
								x: pl.X, y: pl.Y + 2.6, z: pl.Z,
								text:      fmt.Sprintf("LEVEL UP! Lv.%d", prof.Level),
								color:     core.RGB(0xfde047),
								size:      22,
								startedAt: now,
								duration:  2200 * time.Millisecond,
							})
							if a.renderer.particles != nil && !a.renderer.vfxOff {
								a.renderer.particles.SpawnLevelUpPos(pl.X, pl.Y, pl.Z)
							}
							break
						}
					}
				}
			}
			a.lastKnownLevel = prof.Level
		}
		a.noteQuestLog(prof.Quests)
	}
	if a.session.SnapshotInto(&a.lastSnap) {
		snap := a.lastSnap
		if a.hasWingCursor && snap.EncounterIndex == a.wingCursor {
			a.hasWingCursor = false
		}
		a.hasSnap = true
		localPeer := a.session.PeerID()
		var place bgmPlace
		for _, pl := range snap.Players {
			if pl.PeerID == localPeer {
				ap := pl.Appearance.Normalize()
				if a.lobbyAppearance.Get() != ap {
					a.lobbyAppearance.Set(ap)
				}
				place.x, place.z, place.hasPos = pl.X, pl.Z, true
				break
			}
		}
		if prof := a.profileSig.GetUntracked(); prof != nil && prof.Social != nil && prof.Social.PvPMatch != "" {
			place.inPvP = true
		}
		a.ingestEvents(snap.Events, now)
		// SetZoneKey only restarts the music (crossfading) when the key changes, so it is safe every snapshot: it follows the biome, the town, a PvP match and an engaged boss.
		a.sfx.SetZoneKey(bgmZoneKey(&snap, place))
		if int(snap.Zone) != a.lastBGMZone {
			prevZone := a.lastBGMZone
			a.lastBGMZone = int(snap.Zone)
			if prevZone >= 0 && a.renderer.particles != nil && !a.renderer.vfxOff {
				if hx, hy, hz, ok := a.localHeroPos(); ok {
					a.renderer.particles.SpawnTeleportWarpPos(hx, hy, hz)
				}
			}
		}
		minimapUrgent := !a.hasLastMinimap || a.lastMinimap.zone != snap.Zone || a.lastMinimap.encounterIdx != snap.EncounterIndex
		if minimapUrgent || now.Sub(a.lastMinimapPushAt) >= 80*time.Millisecond {
			buildMinimapSnapshotInto(&a.minimapScratch, snap, a.session.PeerID(), a.allyTarget, a.camYaw)
			var quests []protocol.QuestView
			if prof := a.profileSig.GetUntracked(); prof != nil {
				quests = prof.Quests
			}
			a.minimapScratch.questMarks = buildMinimapQuestMarks(a.minimapScratch.questMarks, quests, snap.NPCs)
			minimapInterval := 250 * time.Millisecond
			if a.hasLastMinimap && (!approxF32(a.lastMinimap.camYaw, a.minimapScratch.camYaw, 0.01) || !minimapPlayersEqual(a.lastMinimap.players, a.minimapScratch.players)) {
				minimapInterval = 80 * time.Millisecond
			}
			if minimapUrgent || (now.Sub(a.lastMinimapPushAt) >= minimapInterval && !minimapSnapshotsEqual(&a.lastMinimap, &a.minimapScratch)) {
				ms := minimapSnapshot{
					zone:          a.minimapScratch.zone,
					encounterIdx:  a.minimapScratch.encounterIdx,
					camYaw:        a.minimapScratch.camYaw,
					hasBoss:       a.minimapScratch.hasBoss,
					bossX:         a.minimapScratch.bossX,
					bossZ:         a.minimapScratch.bossZ,
					bossInterrupt: a.minimapScratch.bossInterrupt,
					teleKind:      a.minimapScratch.teleKind,
					teleX:         a.minimapScratch.teleX,
					teleZ:         a.minimapScratch.teleZ,
					teleRadius:    a.minimapScratch.teleRadius,
					hasWE:         a.minimapScratch.hasWE,
					weX:           a.minimapScratch.weX,
					weZ:           a.minimapScratch.weZ,
					weRadius:      a.minimapScratch.weRadius,
					players:       append([]minimapEntity(nil), a.minimapScratch.players...),
					adds:          append([][2]float32(nil), a.minimapScratch.adds...),
					pets:          append([]minimapPet(nil), a.minimapScratch.pets...),
					questMarks:    append([]minimapQuestMark(nil), a.minimapScratch.questMarks...),
				}
				a.lastMinimap = ms
				a.hasLastMinimap = true
				a.lastMinimapPushAt = now
				msCopy := ms
				a.minimap.Set(&msCopy)
			}
		}
		vm := a.buildHUDModel(snap)
		if vm.gliding {
			a.achGlideSec += 1.0 / float32(sim.DefaultTickRate)
			if int(a.achGlideSec) == 15 {
				a.checkAchievements()
			}
		}
		a.trackVictoryEdge(snap)
		if !a.hasLastHUD || !hudModelsEqual(&a.lastHUD, &vm) {
			if len(vm.partyMembers) > 0 {
				vm.partyMembers = append([]partyMemberVM(nil), vm.partyMembers...)
			}
			if len(vm.playerBuffs) > 0 {
				vm.playerBuffs = append([]protocol.BuffView(nil), vm.playerBuffs...)
			}
			if len(vm.bossBuffs) > 0 {
				vm.bossBuffs = append([]protocol.BuffView(nil), vm.bossBuffs...)
			}
			a.lastHUD = vm
			a.hasLastHUD = true
			a.hud.Set(&vm)
		}
	} else if zt, moving := a.session.Transferring(); moving && a.hasLastHUD && a.lastHUD.transferLine == "" {
		// The session dropped the old room's snapshots, so no new HUD model is built until the destination room's first snapshot; raise the loading screen over the last one meanwhile.
		vm := a.lastHUD
		vm.transferLine = zoneTransferLine(zt)
		a.lastHUD = vm
		a.hud.Set(&vm)
	}
	if a.weather != nil {
		zone := uint8(protocol.ZoneHub)
		wing := uint8(0)
		biome := world.BiomeWindrise
		if a.hasSnap {
			zone = a.lastSnap.Zone
			wing = a.lastSnap.EncounterIndex
			if zone == protocol.ZoneHub && a.session != nil {
				localPeer := a.session.PeerID()
				for _, pl := range a.lastSnap.Players {
					if pl.PeerID == localPeer {
						biome = world.BiomeAt(pl.X, pl.Z).ID
						break
					}
				}
			}
		}
		a.weather.Step(1.0/float32(sim.DefaultTickRate), zone, wing, biome)
		a.renderer.weather = a.weather.current
		a.renderer.hasWeather = true
		if a.weatherKindSig.Get() != a.weather.target {
			a.weatherKindSig.Set(a.weather.target)
		}
		clk := a.weather.ClockString()
		if a.weatherClockSig.Get() != clk {
			a.weatherClockSig.Set(clk)
		}
		if notice := a.weather.DrainNotice(); notice != "" {
			a.appendLocalSystemChat(notice)
		}
	}
	if a.hasSnap && a.session != nil && !a.anyModalOpen() && (a.renderer.hasViewProj || len(a.floats) > 0) {
		hasFloats := len(a.floats) > 0 || (a.hasLastFloat && len(a.lastFloat.items) > 0)
		floatInterval := 250 * time.Millisecond
		var petSig uint64 = uint64(len(a.lastSnap.Pets))
		for _, pl := range a.lastSnap.Players {
			petSig = petSig*1315423911 ^ (uint64(pl.PeerID)<<12 | uint64(pl.TitleID))
		}
		for _, pe := range a.lastSnap.Pets {
			petSig = petSig*1315423911 ^ (uint64(pe.EntityID)<<24 | uint64(pe.ModelID)<<16 | uint64(pe.TimeLeftSec)<<8 ^ uint64(uint32(pe.HP)))
		}
		if we := a.lastSnap.WorldEvent; we != nil && we.Active {
			petSig = petSig*1315423911 ^ (uint64(we.EventIdx)<<24 | uint64(we.Progress)<<12 | uint64(we.TimeLeftSec))
		}
		petSig = petSig*1315423911 ^ emoteSignature(&a.lastSnap)
		petsChanged := petSig != a.lastFloatPetSig
		if hasFloats || petsChanged || (a.hasLastFloat && !viewProjEqual(a.lastFloat.viewProj, a.renderer.lastViewProj)) {
			floatInterval = 50 * time.Millisecond
		}
		if !a.hasLastFloat || hasFloats || petsChanged || now.Sub(a.lastFloatPushAt) >= floatInterval {
			a.platesScratch = buildWorldPlatesInto(a.platesScratch, a.lastSnap, a.session.PeerID(), a.terrain)
			a.platesScratch = appendEmotePlates(a.platesScratch, &a.lastSnap)
			cand := floatingFrame{
				items:    a.floats,
				plates:   a.platesScratch,
				viewProj: a.renderer.lastViewProj,
				hasVP:    a.renderer.hasViewProj,
				now:      now,
			}
			if !a.hasLastFloat || hasFloats || petsChanged || !floatingFramesEqual(&a.lastFloat, &cand) {
				var items []floatingCombatText
				if len(a.floats) > 0 {
					items = make([]floatingCombatText, len(a.floats))
					copy(items, a.floats)
				}
				plates := make([]worldPlate, len(a.platesScratch))
				copy(plates, a.platesScratch)
				ff := floatingFrame{
					items:    items,
					plates:   plates,
					viewProj: a.renderer.lastViewProj,
					hasVP:    a.renderer.hasViewProj,
					now:      now,
				}
				a.lastFloat = ff
				a.hasLastFloat = true
				a.lastFloatPushAt = now
				a.lastFloatPetSig = petSig
				ffCopy := ff
				a.floatSig.Set(&ffCopy)
			}
		}
	}
}

func approxF32(a, b, eps float32) bool {
	d := a - b
	return d >= -eps && d <= eps
}

func minimapPlayersEqual(a, b []minimapEntity) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		pa, pb := a[i], b[i]
		if pa.peer != pb.peer || pa.isLocal != pb.isLocal || pa.isAllySel != pb.isAllySel || pa.down != pb.down ||
			!approxF32(pa.x, pb.x, 0.08) || !approxF32(pa.z, pb.z, 0.08) || !approxF32(pa.yaw, pb.yaw, 0.03) {
			return false
		}
	}
	return true
}

func viewProjEqual(a, b math3d.Mat4) bool {
	for i := range 16 {
		if !approxF32(a[i], b[i], 1e-4) {
			return false
		}
	}
	return true
}

func minimapSnapshotsEqual(a, b *minimapSnapshot) bool {
	if a.zone != b.zone ||
		a.encounterIdx != b.encounterIdx ||
		!approxF32(a.camYaw, b.camYaw, 0.01) ||
		a.hasBoss != b.hasBoss ||
		!approxF32(a.bossX, b.bossX, 0.08) ||
		!approxF32(a.bossZ, b.bossZ, 0.08) ||
		a.bossInterrupt != b.bossInterrupt ||
		a.teleKind != b.teleKind ||
		!approxF32(a.teleX, b.teleX, 0.08) ||
		!approxF32(a.teleZ, b.teleZ, 0.08) ||
		!approxF32(a.teleRadius, b.teleRadius, 0.08) ||
		a.hasWE != b.hasWE ||
		!approxF32(a.weX, b.weX, 0.25) ||
		!approxF32(a.weZ, b.weZ, 0.25) ||
		len(a.players) != len(b.players) ||
		len(a.adds) != len(b.adds) ||
		len(a.pets) != len(b.pets) ||
		!slices.Equal(a.questMarks, b.questMarks) {
		return false
	}
	if !minimapPlayersEqual(a.players, b.players) {
		return false
	}
	for i := range a.adds {
		if !approxF32(a.adds[i][0], b.adds[i][0], 0.45) || !approxF32(a.adds[i][1], b.adds[i][1], 0.45) {
			return false
		}
	}
	for i := range a.pets {
		if a.pets[i].kind != b.pets[i].kind || !approxF32(a.pets[i].x, b.pets[i].x, 0.45) || !approxF32(a.pets[i].z, b.pets[i].z, 0.45) {
			return false
		}
	}
	return true
}

func floatingFramesEqual(a, b *floatingFrame) bool {
	if a.hasVP != b.hasVP || len(a.plates) != len(b.plates) {
		return false
	}
	if !viewProjEqual(a.viewProj, b.viewProj) {
		return false
	}
	for i := range a.plates {
		pa, pb := a.plates[i], b.plates[i]
		if pa.title != pb.title || pa.badge != pb.badge || pa.hpText != pb.hpText ||
			pa.color != pb.color || pa.targeted != pb.targeted || pa.isBoss != pb.isBoss ||
			!approxF32(pa.hpFrac, pb.hpFrac, 0.005) ||
			!approxF32(pa.x, pb.x, 0.16) || !approxF32(pa.y, pb.y, 0.16) || !approxF32(pa.z, pb.z, 0.16) {
			return false
		}
	}
	return true
}

func cloneProfile(p protocol.ProfileUpdate) protocol.ProfileUpdate {
	if len(p.Bag) > 0 {
		bag := make([]protocol.BagItemView, len(p.Bag))
		copy(bag, p.Bag)
		p.Bag = bag
	}
	if len(p.Bank) > 0 {
		bank := make([]protocol.BagItemView, len(p.Bank))
		copy(bank, p.Bank)
		p.Bank = bank
	}
	if len(p.Buyback) > 0 {
		bb := make([]protocol.BuybackView, len(p.Buyback))
		copy(bb, p.Buyback)
		p.Buyback = bb
	}
	if len(p.Quests) > 0 {
		qs := make([]protocol.QuestView, len(p.Quests))
		copy(qs, p.Quests)
		p.Quests = qs
	}
	if p.LastClear != nil {
		lc := *p.LastClear
		if len(lc.Drops) > 0 {
			drops := make([]protocol.BagItemView, len(lc.Drops))
			copy(drops, lc.Drops)
			lc.Drops = drops
		}
		p.LastClear = &lc
	}
	if p.Guild != nil {
		g := *p.Guild
		p.Guild = &g
	}
	if len(p.Friends) > 0 {
		fs := make([]protocol.FriendView, len(p.Friends))
		copy(fs, p.Friends)
		p.Friends = fs
	}
	if len(p.FriendRequests) > 0 {
		rs := make([]protocol.FriendRequestView, len(p.FriendRequests))
		copy(rs, p.FriendRequests)
		p.FriendRequests = rs
	}
	if p.Party != nil {
		pv := *p.Party
		if len(pv.Members) > 0 {
			ms := make([]protocol.PartyMemberView, len(pv.Members))
			copy(ms, pv.Members)
			pv.Members = ms
		}
		p.Party = &pv
	}
	if p.Queue != nil {
		qv := *p.Queue
		if len(qv.Matched) > 0 {
			ms := make([]protocol.PartyMemberView, len(qv.Matched))
			copy(ms, qv.Matched)
			qv.Matched = ms
		}
		p.Queue = &qv
	}
	if p.InstanceProgress != nil {
		ip := *p.InstanceProgress
		p.InstanceProgress = &ip
	}
	if p.Economy != nil {
		ec := *p.Economy
		if len(ec.Auctions) > 0 {
			ah := make([]protocol.AuctionListingView, len(ec.Auctions))
			copy(ah, ec.Auctions)
			ec.Auctions = ah
		}
		if len(ec.Mails) > 0 {
			ms := make([]protocol.MailView, len(ec.Mails))
			copy(ms, ec.Mails)
			ec.Mails = ms
		}
		if ec.Trade != nil {
			tr := *ec.Trade
			tr.MyItems = append([]protocol.TradeItemView(nil), tr.MyItems...)
			tr.PartnerItems = append([]protocol.TradeItemView(nil), tr.PartnerItems...)
			ec.Trade = &tr
		}
		if ec.Wish != nil {
			wv := *ec.Wish
			wv.Pulls = append([]protocol.WishPullView(nil), wv.Pulls...)
			ec.Wish = &wv
		}
		p.Economy = &ec
	}
	if p.Professions != nil {
		pr := *p.Professions
		p.Professions = &pr
	}
	if p.Pets != nil {
		pt := *p.Pets
		if pt.Duel != nil {
			dl := *pt.Duel
			pt.Duel = &dl
		}
		p.Pets = &pt
	}
	return p
}

func profilesEqual(a, b *protocol.ProfileUpdate) bool {
	if a.Level != b.Level ||
		a.XP != b.XP ||
		a.NextXP != b.NextXP ||
		a.Clears != b.Clears ||
		a.Gold != b.Gold ||
		a.BonusHP != b.BonusHP ||
		a.BonusPower != b.BonusPower ||
		a.BonusSpeed != b.BonusSpeed ||
		a.Equipped != b.Equipped ||
		a.Enhance != b.Enhance ||
		a.Enchants != b.Enchants ||
		a.Gems != b.Gems ||
		a.BonusCritPct != b.BonusCritPct ||
		a.BonusCDRPct != b.BonusCDRPct ||
		a.BonusReactionPct != b.BonusReactionPct ||
		a.TalentPoints != b.TalentPoints ||
		a.TalentRanks != b.TalentRanks ||
		a.OpenedChestMask != b.OpenedChestMask ||
		a.WaypointMask != b.WaypointMask ||
		a.SkyseedMask != b.SkyseedMask ||
		a.SkillRanks != b.SkillRanks ||
		a.LastNotice != b.LastNotice ||
		a.UnlockedOutfits != b.UnlockedOutfits ||
		a.WingClears != b.WingClears ||
		a.WingBestSec != b.WingBestSec ||
		a.FriendAffinityTotal != b.FriendAffinityTotal ||
		a.RandomClears != b.RandomClears ||
		a.DailyRandomClaimed != b.DailyRandomClaimed ||
		a.DailyBonusClaimed != b.DailyBonusClaimed ||
		a.UnlockedMounts != b.UnlockedMounts ||
		a.SelectedMount != b.SelectedMount ||
		a.BankGold != b.BankGold ||
		len(a.Bag) != len(b.Bag) ||
		len(a.Bank) != len(b.Bank) ||
		len(a.Quests) != len(b.Quests) ||
		len(a.Friends) != len(b.Friends) ||
		len(a.FriendRequests) != len(b.FriendRequests) {
		return false
	}
	for i := range a.Bag {
		if a.Bag[i] != b.Bag[i] {
			return false
		}
	}
	for i := range a.Bank {
		if a.Bank[i] != b.Bank[i] {
			return false
		}
	}
	for i := range a.Quests {
		if a.Quests[i] != b.Quests[i] {
			return false
		}
	}
	for i := range a.Friends {
		if a.Friends[i] != b.Friends[i] {
			return false
		}
	}
	for i := range a.FriendRequests {
		if a.FriendRequests[i] != b.FriendRequests[i] {
			return false
		}
	}
	if (a.LastClear == nil) != (b.LastClear == nil) {
		return false
	}
	if a.LastClear != nil {
		if a.LastClear.Wing != b.LastClear.Wing ||
			a.LastClear.Difficulty != b.LastClear.Difficulty ||
			a.LastClear.ClearSec != b.LastClear.ClearSec ||
			a.LastClear.GoldGained != b.LastClear.GoldGained ||
			a.LastClear.XPGained != b.LastClear.XPGained ||
			a.LastClear.NewBest != b.LastClear.NewBest ||
			a.LastClear.RandomBonus != b.LastClear.RandomBonus ||
			a.LastClear.RandomGold != b.LastClear.RandomGold ||
			a.LastClear.RandomXP != b.LastClear.RandomXP ||
			a.LastClear.RandomShards != b.LastClear.RandomShards ||
			len(a.LastClear.Drops) != len(b.LastClear.Drops) {
			return false
		}
		for i := range a.LastClear.Drops {
			if a.LastClear.Drops[i] != b.LastClear.Drops[i] {
				return false
			}
		}
	}
	if (a.Guild == nil) != (b.Guild == nil) {
		return false
	}
	if a.Guild != nil && *a.Guild != *b.Guild {
		return false
	}
	if (a.Party == nil) != (b.Party == nil) {
		return false
	}
	if a.Party != nil {
		if a.Party.Name != b.Party.Name ||
			a.Party.Realm != b.Party.Realm ||
			a.Party.TargetWing != b.Party.TargetWing ||
			a.Party.TargetDiff != b.Party.TargetDiff ||
			a.Party.LootMode != b.Party.LootMode ||
			a.Party.ReadyCheck != b.Party.ReadyCheck ||
			a.Party.HasTrinity != b.Party.HasTrinity ||
			a.Party.CrossRealm != b.Party.CrossRealm ||
			a.Party.IsRaid != b.Party.IsRaid ||
			a.Party.ListedCrossRealm != b.Party.ListedCrossRealm ||
			len(a.Party.Members) != len(b.Party.Members) {
			return false
		}
		for i := range a.Party.Members {
			if a.Party.Members[i] != b.Party.Members[i] {
				return false
			}
		}
	}
	if (a.Queue == nil) != (b.Queue == nil) {
		return false
	}
	if a.Queue != nil {
		qa, qb := a.Queue, b.Queue
		if qa.State != qb.State ||
			qa.Random != qb.Random ||
			qa.IsRaid != qb.IsRaid ||
			qa.CrossRealm != qb.CrossRealm ||
			qa.Wing != qb.Wing ||
			qa.Difficulty != qb.Difficulty ||
			qa.RoleMask != qb.RoleMask ||
			qa.AssignedRole != qb.AssignedRole ||
			qa.ElapsedSec != qb.ElapsedSec ||
			qa.ReadyLeftSec != qb.ReadyLeftSec ||
			qa.TanksFound != qb.TanksFound ||
			qa.HealersFound != qb.HealersFound ||
			qa.DPSFound != qb.DPSFound ||
			qa.CallToArms != qb.CallToArms ||
			qa.BonusGold != qb.BonusGold ||
			qa.BonusXP != qb.BonusXP ||
			qa.BonusShards != qb.BonusShards ||
			len(qa.Matched) != len(qb.Matched) {
			return false
		}
		for i := range qa.Matched {
			if qa.Matched[i] != qb.Matched[i] {
				return false
			}
		}
	}
	if (a.InstanceProgress == nil) != (b.InstanceProgress == nil) {
		return false
	}
	if a.InstanceProgress != nil && *a.InstanceProgress != *b.InstanceProgress {
		return false
	}
	if (a.Economy == nil) != (b.Economy == nil) {
		return false
	}
	if a.Economy != nil {
		ea, eb := a.Economy, b.Economy
		if ea.Crystals != eb.Crystals ||
			ea.Valor != eb.Valor ||
			ea.Honor != eb.Honor ||
			len(ea.Auctions) != len(eb.Auctions) ||
			len(ea.Mails) != len(eb.Mails) ||
			(ea.Trade == nil) != (eb.Trade == nil) ||
			(ea.Wish == nil) != (eb.Wish == nil) {
			return false
		}
		// A wish's pulls are fixed by its Seq, so Seq and the pity counters identify the view.
		if ea.Wish != nil && (ea.Wish.Seq != eb.Wish.Seq || ea.Wish.Pity5 != eb.Wish.Pity5 || ea.Wish.Pity4 != eb.Wish.Pity4) {
			return false
		}
		for i := range ea.Auctions {
			if ea.Auctions[i] != eb.Auctions[i] {
				return false
			}
		}
		for i := range ea.Mails {
			if ea.Mails[i] != eb.Mails[i] {
				return false
			}
		}
		if ea.Trade != nil {
			ta, tb := ea.Trade, eb.Trade
			if ta.PartnerName != tb.PartnerName ||
				ta.PartnerRealm != tb.PartnerRealm ||
				ta.MyGold != tb.MyGold ||
				ta.PartnerGold != tb.PartnerGold ||
				ta.MyLocked != tb.MyLocked ||
				ta.PartnerLocked != tb.PartnerLocked ||
				len(ta.MyItems) != len(tb.MyItems) ||
				len(ta.PartnerItems) != len(tb.PartnerItems) {
				return false
			}
			for i := range ta.MyItems {
				if ta.MyItems[i] != tb.MyItems[i] {
					return false
				}
			}
			for i := range ta.PartnerItems {
				if ta.PartnerItems[i] != tb.PartnerItems[i] {
					return false
				}
			}
		}
	}
	if (a.Professions == nil) != (b.Professions == nil) {
		return false
	}
	if a.Professions != nil && *a.Professions != *b.Professions {
		return false
	}
	if (a.Pets == nil) != (b.Pets == nil) {
		return false
	}
	if a.Pets != nil {
		ap, bp := a.Pets, b.Pets
		if ap.UnlockedBattleMask != bp.UnlockedBattleMask ||
			ap.ActiveBattlePet != bp.ActiveBattlePet ||
			ap.BattleLevels != bp.BattleLevels ||
			ap.BattleXPs != bp.BattleXPs ||
			ap.DuelWins != bp.DuelWins ||
			ap.TamedBeastMask != bp.TamedBeastMask ||
			ap.ActiveBeast != bp.ActiveBeast ||
			ap.BeastStance != bp.BeastStance ||
			ap.BeastHP != bp.BeastHP ||
			ap.BeastMaxHP != bp.BeastMaxHP ||
			ap.SummonCDs != bp.SummonCDs ||
			(ap.Duel == nil) != (bp.Duel == nil) {
			return false
		}
		if ap.Duel != nil && *ap.Duel != *bp.Duel {
			return false
		}
	}
	// Achievement and event progress and the extension fields (quests past the fixed list, the full achievement catalog, the festival window) change without touching anything compared above.
	if !viewPtrEqual(a.Achievements, b.Achievements) || !viewPtrEqual(a.Events, b.Events) || !extFieldsEqual(a.Ext, b.Ext) {
		return false
	}
	return socialViewsEqual(a.Social, b.Social)
}

func viewPtrEqual[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func extFieldsEqual(a, b []protocol.ExtField) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		da, db := a[i].Data, b[i].Data
		// The festival window leads with the server time the update was built at; two updates that differ only there show the same thing.
		if a[i].Tag == protocol.ExtTagEventWindow && len(da) > 8 && len(db) > 8 {
			da, db = da[8:], db[8:]
		}
		if a[i].Tag != b[i].Tag || !bytes.Equal(da, db) {
			return false
		}
	}
	return true
}

// socialViewsEqual reports whether two SocialViews show the same prompts and lists, so a pending party invite or duel challenge alone still refreshes the profile signal.
func socialViewsEqual(a, b *protocol.SocialView) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.PartyInviteFrom != b.PartyInviteFrom ||
		a.DuelFrom != b.DuelFrom ||
		a.PvPQueue != b.PvPQueue ||
		a.PvPQueueSec != b.PvPQueueSec ||
		a.PvPPractice != b.PvPPractice ||
		a.PvPMatch != b.PvPMatch ||
		a.AuctionPage != b.AuctionPage ||
		a.AuctionPages != b.AuctionPages ||
		a.BoardRanks != b.BoardRanks ||
		(a.Transfer == nil) != (b.Transfer == nil) ||
		!slices.Equal(a.GuildInvites, b.GuildInvites) ||
		!slices.Equal(a.DuelCandidates, b.DuelCandidates) ||
		!slices.Equal(a.LFGHumans, b.LFGHumans) ||
		!slices.Equal(a.GuildMembers, b.GuildMembers) ||
		!slices.Equal(a.GuildDirectory, b.GuildDirectory) {
		return false
	}
	if a.Transfer != nil && *a.Transfer != *b.Transfer {
		return false
	}
	for i := range a.Leaderboards {
		if !slices.Equal(a.Leaderboards[i], b.Leaderboards[i]) {
			return false
		}
	}
	return true
}

func hudModelsEqual(a, b *hudViewModel) bool {
	if a.connected != b.connected ||
		a.mode != b.mode ||
		a.zone != b.zone ||
		a.encounterIdx != b.encounterIdx ||
		a.difficulty != b.difficulty ||
		a.isRaid != b.isRaid ||
		a.raidBossIdx != b.raidBossIdx ||
		a.keystoneLevel != b.keystoneLevel ||
		a.affixMask != b.affixMask ||
		a.keystoneRun != b.keystoneRun ||
		a.keystoneLimit != b.keystoneLimit ||
		a.keystoneElapse != b.keystoneElapse ||
		a.roomID != b.roomID ||
		a.encounterState != b.encounterState ||
		int(a.encounterSec) != int(b.encounterSec) ||
		a.bossHP != b.bossHP ||
		a.bossMaxHP != b.bossMaxHP ||
		a.bossName != b.bossName ||
		a.bossPhase != b.bossPhase ||
		a.bossTeleKind != b.bossTeleKind ||
		a.bossEnraged != b.bossEnraged ||
		a.bossEnrageSec != b.bossEnrageSec ||
		a.bossElement != b.bossElement ||
		a.bossCast != b.bossCast ||
		int(a.bossProg*100) != int(b.bossProg*100) ||
		a.bossInterruptible != b.bossInterruptible ||
		a.bossExposed != b.bossExposed ||
		a.bossShielded != b.bossShielded ||
		a.bossTargetName != b.bossTargetName ||
		a.targetName != b.targetName ||
		a.targetLevel != b.targetLevel ||
		a.targetHP != b.targetHP ||
		a.targetMaxHP != b.targetMaxHP ||
		a.targetElement != b.targetElement ||
		int(a.targetDist) != int(b.targetDist) ||
		a.totName != b.totName ||
		a.totHP != b.totHP ||
		a.totMaxHP != b.totMaxHP ||
		a.totSelf != b.totSelf ||
		a.addsLine != b.addsLine ||
		a.feedLine != b.feedLine ||
		a.chatLine != b.chatLine ||
		a.bannerLine != b.bannerLine ||
		a.transferLine != b.transferLine ||
		a.phaseBanner != b.phaseBanner ||
		a.noticeToast != b.noticeToast ||
		a.questLine != b.questLine ||
		a.mainQuestTitle != b.mainQuestTitle ||
		a.trackedQuestCount != b.trackedQuestCount ||
		a.trackedQuests != b.trackedQuests ||
		a.readyQuestCount != b.readyQuestCount ||
		a.npcPrompt != b.npcPrompt ||
		a.nearbyLootPrompt != b.nearbyLootPrompt ||
		a.nearbyLootCount != b.nearbyLootCount ||
		a.interactKind != b.interactKind ||
		a.interactIdx != b.interactIdx ||
		a.interactNode != b.interactNode ||
		a.className != b.className ||
		a.level != b.level ||
		a.xp != b.xp ||
		a.nextXP != b.nextXP ||
		a.talentPoints != b.talentPoints ||
		a.skillLabels != b.skillLabels ||
		a.selfHP != b.selfHP ||
		a.selfMaxHP != b.selfMaxHP ||
		a.selfShield != b.selfShield ||
		a.selfMana != b.selfMana ||
		a.selfMaxMP != b.selfMaxMP ||
		int(a.selfStamina) != int(b.selfStamina) ||
		int(a.selfMaxStam) != int(b.selfMaxStam) ||
		int(a.selfEnergy) != int(b.selfEnergy) ||
		int(a.selfGCD*10) != int(b.selfGCD*10) ||
		int(a.selfPotionCD*10) != int(b.selfPotionCD*10) ||
		a.selfThreatPct != b.selfThreatPct ||
		a.selfCombatFlags != b.selfCombatFlags ||
		a.inCombat != b.inCombat ||
		a.hasAggro != b.hasAggro ||
		a.highThreatWarn != b.highThreatWarn ||
		a.comboStep != b.comboStep ||
		a.biomeName != b.biomeName ||
		a.compassLine != b.compassLine ||
		a.castSlot != b.castSlot ||
		int(a.castProg*100) != int(b.castProg*100) ||
		a.shielded != b.shielded ||
		a.cursed != b.cursed ||
		a.gliding != b.gliding ||
		a.mountedID != b.mountedID ||
		a.moveMode != b.moveMode ||
		a.moving != b.moving ||
		int(a.altitude) != int(b.altitude) ||
		len(a.partyMembers) != len(b.partyMembers) ||
		len(a.playerBuffs) != len(b.playerBuffs) ||
		len(a.bossBuffs) != len(b.bossBuffs) ||
		a.activeSummonCount != b.activeSummonCount ||
		a.activeSummonSummary != b.activeSummonSummary ||
		a.weActive != b.weActive ||
		a.weIdx != b.weIdx ||
		a.weProgress != b.weProgress ||
		a.weGoal != b.weGoal ||
		a.weTimeLeft != b.weTimeLeft ||
		a.weCompleted != b.weCompleted ||
		a.weDist != b.weDist ||
		int(a.selfX) != int(b.selfX) ||
		int(a.selfY) != int(b.selfY) ||
		int(a.selfZ) != int(b.selfZ) {
		return false
	}
	for i := range a.cooldowns {
		if int(a.cooldowns[i]*10) != int(b.cooldowns[i]*10) {
			return false
		}
	}
	for i := range a.partyMembers {
		if a.partyMembers[i] != b.partyMembers[i] {
			return false
		}
	}
	for i := range a.playerBuffs {
		if a.playerBuffs[i] != b.playerBuffs[i] {
			return false
		}
	}
	for i := range a.bossBuffs {
		if a.bossBuffs[i] != b.bossBuffs[i] {
			return false
		}
	}
	return true
}

// bgmZoneKey picks the music for snap: the boss theme while a dungeon boss is alive and engaged (it has a target or has taken damage), the dungeon theme elsewhere in a dungeon, and the hub theme outside.
// bgmPlace is where the local hero is, for picking the music: its ground position (when known) and whether a PvP match is running.
type bgmPlace struct {
	x, z   float32
	hasPos bool
	inPvP  bool
}

// bgmTownRadius is how far from the Sanctuary Town center the town theme keeps playing before the biome's wilderness theme takes over.
const bgmTownRadius = world.TownSafeRadius * 2.5

// bgmZoneKey picks the music for a snapshot: the PvP theme during a match, the boss theme while a dungeon boss is engaged, the dungeon theme otherwise inside instances, the town theme in and around Sanctuary Town, and the biome's own theme in the open world.
func bgmZoneKey(snap *protocol.Snapshot, at bgmPlace) sfx.ZoneKey {
	if at.inPvP {
		return sfx.ZoneKeyPvP
	}
	if snap.Zone != protocol.ZoneDungeon {
		if !at.hasPos || at.x*at.x+at.z*at.z <= bgmTownRadius*bgmTownRadius {
			return sfx.ZoneKeyHub
		}
		switch world.BiomeAt(at.x, at.z).ID {
		case world.BiomeDragonfrost:
			return sfx.ZoneKeyPeaks
		case world.BiomeAmberCanyon:
			return sfx.ZoneKeyCanyon
		case world.BiomeWetlands:
			return sfx.ZoneKeyWetlands
		default:
			return sfx.ZoneKeyPlains
		}
	}
	b := snap.Boss
	if b.MaxHP > 0 && b.HP > 0 && (b.TargetPeer != 0 || b.HP < b.MaxHP) {
		return sfx.ZoneKeyBoss
	}
	return sfx.ZoneKeyDungeon
}

// combatEventRange is how far (metres, on the ground plane) from the local hero an open-world combat event still plays its sound and floating numbers.
const combatEventRange = 45

// combatEventNearLocal reports whether ev should play its sound and floating text for the local player at (hx, hz): always when the player is its source or target or its position is unknown, otherwise when either end of the event lies within combatEventRange.
func combatEventNearLocal(ev protocol.CombatEvent, localPeer uint32, hx, hz float32, hasPos bool) bool {
	if !hasPos || ev.SourcePeer == localPeer || (localPeer != 0 && ev.TargetID == localPeer) {
		return true
	}
	within := func(x, z float32) bool {
		dx, dz := x-hx, z-hz
		return dx*dx+dz*dz <= combatEventRange*combatEventRange
	}
	return within(ev.FromX, ev.FromZ) || within(ev.ToX, ev.ToZ)
}

func (a *clientApp) ingestEvents(events []protocol.CombatEvent, now time.Time) {
	hx, _, hz, hasPos := a.localHeroPos()
	localPeer := uint32(a.session.PeerID())
	names := a.combatNamesFor(&a.lastSnap)
	for _, ev := range events {
		if ev.ID <= a.seenEventID {
			continue
		}
		a.seenEventID = ev.ID
		// Open-world rooms broadcast every fight in the hub: only nearby ones (or ones involving this player) make sound and numbers, and reach the combat log.
		if a.lastSnap.Zone == protocol.ZoneDungeon || combatEventNearLocal(ev, localPeer, hx, hz, hasPos) {
			a.sfx.PlayEvent(ev)
			a.spawnFloatingText(ev, now)
			a.recordCombatLog(ev, names, localPeer, now)
		}

		dur := 450 * time.Millisecond
		if ev.Kind == protocol.EventSkillBurst {
			dur = 750 * time.Millisecond
			a.shakeUntil = now.Add(220 * time.Millisecond)
			a.shakeMag = 0.26
		} else if ev.Kind == protocol.EventInterrupt || ev.Kind == protocol.EventPhaseChange || ev.Kind == protocol.EventReaction {
			dur = 650 * time.Millisecond
			a.shakeUntil = now.Add(180 * time.Millisecond)
			a.shakeMag = 0.22
		} else if ev.Kind == protocol.EventCritHit {
			a.shakeUntil = now.Add(120 * time.Millisecond)
			a.shakeMag = 0.14
		}
		if a.lastSnap.Zone == protocol.ZoneDungeon {
			switch ev.Kind {
			case protocol.EventCritHit, protocol.EventReaction, protocol.EventInterrupt, protocol.EventSkillBurst:
				a.bossHitFlashUntil = now.Add(85 * time.Millisecond)
			}
		}
		switch ev.Kind {
		case protocol.EventPhaseChange:
			a.phaseBannerText = tr("banner.phase", ev.Value, zhName(ev.Label))
			a.phaseBannerUntil = now.Add(3200 * time.Millisecond)
		case protocol.EventReaction:
			a.phaseBannerText = tr("banner.reaction", zhReactionName(ev.Label), ev.Value)
			a.phaseBannerUntil = now.Add(1800 * time.Millisecond)
		case protocol.EventInterrupt:
			a.phaseBannerText = tr("banner.interrupt", zhName(ev.Label))
			a.phaseBannerUntil = now.Add(2200 * time.Millisecond)
		case protocol.EventSkillBurst:
			a.phaseBannerText = tr("banner.burst", zhName(ev.Label))
			a.phaseBannerUntil = now.Add(2000 * time.Millisecond)
		case protocol.EventCastFail:
			// Value carries the server's reason code; the banner shows it in the UI language.
			if ev.SourcePeer == localPeer {
				code := uint8(protocol.CastFailGeneric)
				if ev.Value > 0 && ev.Value < int32(protocol.CastFailReasonCount) {
					code = uint8(ev.Value)
				}
				a.phaseBannerText = castFailText(code, ev.Label)
				a.phaseBannerUntil = now.Add(1100 * time.Millisecond)
			}
		case protocol.EventAchievement:
			if ev.SourcePeer == uint32(a.session.PeerID()) {
				if ev.Label != "" {
					a.phaseBannerText = ev.Label
					a.phaseBannerUntil = now.Add(2800 * time.Millisecond)
				}
				if a.renderer.particles != nil && !a.renderer.vfxOff {
					if hx, hy, hz, ok := a.localHeroPos(); ok {
						a.renderer.particles.SpawnCelebrationBurst(hx, hy, hz)
					}
				}
			}
		}
		a.vfx = append(a.vfx, activeVFX{ev: ev, startedAt: now, duration: dur})
		if a.renderer.particles != nil && !a.renderer.vfxOff {
			a.renderer.particles.SpawnCombatEvent(ev)
		}

		if msg := formatFeedEvent(ev); msg != "" {
			a.combatFeed = append(a.combatFeed, msg)
			a.combatFeedVer++
			if len(a.combatFeed) > 8 {
				a.combatFeed = a.combatFeed[len(a.combatFeed)-8:]
			}
		}
		if ev.Kind == protocol.EventLootDrop {
			a.achKills++
			a.checkAchievements()
		}
	}
}

func (a *clientApp) pruneVFX(now time.Time) {
	if len(a.vfx) == 0 {
		return
	}
	kept := a.vfx[:0]
	for _, fx := range a.vfx {
		if now.Sub(fx.startedAt) < fx.duration {
			kept = append(kept, fx)
		}
	}
	a.vfx = kept
}

func formatFeedEvent(ev protocol.CombatEvent) string {
	switch ev.Kind {
	case protocol.EventCastHit:
		if ev.Value > 0 {
			return fmt.Sprintf("命中  %s -%d", zhName(ev.Label), ev.Value)
		}
		return ""
	case protocol.EventCritHit:
		if ev.Value > 0 {
			return fmt.Sprintf("暴击  %s -%d!", zhName(ev.Label), ev.Value)
		}
		return ""
	case protocol.EventSkillBurst:
		if ev.Value > 0 {
			return fmt.Sprintf("爆发  %s -%d", zhName(ev.Label), ev.Value)
		}
		return "爆发  " + zhName(ev.Label)
	case protocol.EventHeal:
		if ev.Value > 0 {
			return fmt.Sprintf("治疗  %s +%d", zhName(ev.Label), ev.Value)
		}
		return ""
	case protocol.EventCritHeal:
		if ev.Value > 0 {
			return fmt.Sprintf("暴击治疗  %s +%d!", zhName(ev.Label), ev.Value)
		}
		return ""
	case protocol.EventHoTTick:
		if ev.Value > 0 {
			return fmt.Sprintf("持续治疗  %s +%d", zhName(ev.Label), ev.Value)
		}
		return ""
	case protocol.EventDoTTick:
		if ev.Value > 0 {
			return fmt.Sprintf("持续伤害  %s -%d", zhName(ev.Label), ev.Value)
		}
		return ""
	case protocol.EventPlayerHit:
		if ev.Value > 0 {
			return fmt.Sprintf("承伤  %s -%d", zhName(ev.Label), ev.Value)
		}
		return ""
	case protocol.EventAbsorb:
		if ev.Value > 0 {
			return fmt.Sprintf("护盾吸收  %d", ev.Value)
		}
		return ""
	case protocol.EventDodge:
		return "闪避  灵巧规避攻击"
	case protocol.EventInterrupt:
		return fmt.Sprintf("打断  %s", zhName(ev.Label))
	case protocol.EventReaction:
		return fmt.Sprintf("反应  %s +%d", zhReactionName(ev.Label), ev.Value)
	case protocol.EventDispel:
		if ev.Value > 0 {
			return fmt.Sprintf("驱散  %s", zhName(ev.Label))
		}
		return ""
	case protocol.EventPhaseChange:
		return fmt.Sprintf("阶段 %d  %s", ev.Value, zhName(ev.Label))
	case protocol.EventStackResolve:
		return fmt.Sprintf("分摊  %s", zhName(ev.Label))
	case protocol.EventTaunt:
		return "嘲讽  仇恨已稳固"
	case protocol.EventLootDrop:
		return "获得  " + zhNotice(ev.Label)
	default:
		return ""
	}
}

func (a *clientApp) buildHUDModel(snap protocol.Snapshot) hudViewModel {
	localPeer := a.session.PeerID()
	enc := a.bundle.EncounterByIndex(snap.EncounterIndex)
	if !a.hasSkillLabels {
		for ci := range 3 {
			cls := a.bundle.ClassByIndex(uint8(ci))
			for s := range protocol.AbilitySlots {
				a.cachedSkillLabels[ci][s] = fmt.Sprintf("%d %s", s+1, zhSkill(cls.Skills[s]))
			}
		}
		a.hasSkillLabels = true
	}
	if a.cachedFeedVer != a.combatFeedVer {
		a.cachedFeedVer = a.combatFeedVer
		if len(a.combatFeed) > 0 {
			cp := make([]string, len(a.combatFeed))
			copy(cp, a.combatFeed)
			a.cachedFeedItems = cp
			a.cachedFeedLine = strings.Join(cp, "\n")
		} else {
			a.cachedFeedItems = nil
			a.cachedFeedLine = ""
		}
	}
	sessChatVer := a.session.ChatVersion()
	chatKey := sessChatVer<<32 ^ a.localChatVer
	if a.cachedChatKey != chatKey || a.cachedChatItems == nil {
		rawChat := a.session.ChatLog()
		a.cachedChatKey = chatKey
		a.cachedSessChatVer = sessChatVer
		a.cachedChatLine = formatChatFeed(rawChat)
		a.cachedChatItems = mergeLocalSystemChat(buildChatItems(rawChat), a.localSysChat)
	}
	if snap.Zone != protocol.ZoneDungeon || snap.EncounterState != protocol.EncounterVictory {
		if a.victoryDismissed.Get() {
			a.victoryDismissed.Set(false)
		}
	}
	vm := hudViewModel{
		connected:         true,
		mode:              zhMode(a.mode),
		zone:              snap.Zone,
		encounterIdx:      snap.EncounterIndex,
		difficulty:        snap.Difficulty,
		isRaid:            snap.IsRaid,
		raidBossIdx:       snap.RaidBossIdx,
		keystoneLevel:     snap.KeystoneLevel,
		affixMask:         snap.AffixMask,
		keystoneRun:       snap.KeystoneRun,
		keystoneLimit:     snap.KeystoneLimit,
		keystoneElapse:    snap.KeystoneElapse,
		roomID:            snap.RoomID,
		encounterState:    snap.EncounterState,
		encounterSec:      snap.EncounterSec,
		bossName:          zhName(enc.BossName),
		bossHP:            snap.Boss.HP,
		bossMaxHP:         snap.Boss.MaxHP,
		bossPhase:         max(uint8(1), snap.Boss.Phase),
		bossElement:       snap.Boss.Element,
		bossCast:          zhName(snap.Boss.CastName),
		bossProg:          snap.Boss.CastProgress,
		bossTeleKind:      snap.Boss.TelegraphKind,
		bossInterruptible: snap.Boss.Flags&protocol.BossFlagInterruptible != 0,
		bossExposed:       snap.Boss.Flags&protocol.BossFlagExposed != 0,
		bossShielded:      snap.Boss.Flags&protocol.BossFlagShielded != 0,
		bossEnraged:       snap.Boss.Flags&protocol.BossFlagEnraged != 0,
		bossEnrageSec:     snap.Boss.EnrageSec,
		feedLine:          a.cachedFeedLine,
		chatLine:          a.cachedChatLine,
		chatItems:         a.cachedChatItems,
		combatItems:       a.cachedFeedItems,
	}
	if snap.Zone == protocol.ZoneDungeon && len(snap.Adds) > 0 {
		var addParts []string
		for _, add := range snap.Adds {
			addParts = append(addParts, fmt.Sprintf("%s %d/%d", zhName(add.Name), add.HP, add.MaxHP))
		}
		vm.addsLine = "目标 (" + a.inputHint("target") + " 切换)：" + strings.Join(addParts, "  ·  ")
	}
	prof, hasProf := a.session.Profile()
	vm.level = 1
	vm.nextXP = 150
	if hasProf {
		if questKey := a.inputHint("quest_log"); a.cachedQuestVer != a.profileVer || a.cachedQuestVer == 0 || a.cachedQuestKey != questKey {
			a.cachedMainQuest, a.cachedQuestLine, a.cachedTrackedQ, a.cachedTrackedCnt, a.cachedReadyQCnt = buildQuestTrackerVM(prof, questKey)
			a.cachedQuestVer = max(uint64(1), a.profileVer)
			a.cachedQuestKey = questKey
		}
		vm.mainQuestTitle = a.cachedMainQuest
		vm.questLine = a.cachedQuestLine
		vm.trackedQuests = a.cachedTrackedQ
		vm.trackedQuestCount = a.cachedTrackedCnt
		vm.readyQuestCount = a.cachedReadyQCnt
		if prof.Level > 0 {
			vm.level = prof.Level
		}
		vm.xp = prof.XP
		if prof.NextXP > 0 {
			vm.nextXP = prof.NextXP
		}
		vm.talentPoints = int(prof.TalentPoints)
	}

	if cap(a.hudPartyScratch) < len(snap.Players) {
		a.hudPartyScratch = make([]partyMemberVM, 0, len(snap.Players))
	} else {
		a.hudPartyScratch = a.hudPartyScratch[:0]
	}
	vm.partyMembers = a.hudPartyScratch
	if len(snap.Boss.Buffs) > 0 {
		a.hudBossBuffsScratch = append(a.hudBossBuffsScratch[:0], snap.Boss.Buffs...)
		vm.bossBuffs = a.hudBossBuffsScratch
	}
	for _, pe := range snap.Pets {
		if pe.Kind == protocol.PetKindSummon && pe.OwnerPeer == uint32(localPeer) {
			vm.activeSummonCount++
			if vm.activeSummonSummary != "" {
				vm.activeSummonSummary += " · "
			}
			vm.activeSummonSummary += fmt.Sprintf("%s %ds", pe.Name, pe.TimeLeftSec)
		}
	}
	var totalDmg, totalHeal int32
	var topThreat int32 = -1
	var localTargetID uint32
	var localX, localZ float32
	for _, p := range snap.Players {
		totalDmg += p.DamageDone
		totalHeal += p.HealingDone
		if p.Threat > topThreat && p.Flags&protocol.PlayerFlagDown == 0 {
			topThreat = p.Threat
			vm.bossTargetName = zhName(p.Name)
		}
		if p.PeerID == localPeer {
			localTargetID = p.TargetID
			localX, localZ = p.X, p.Z
			cls := a.bundle.ClassByIndex(p.Class)
			vm.className = zhClass(cls)
			vm.skillLabels = a.cachedSkillLabels[int(p.Class)%3]
			vm.selfHP = p.HP
			vm.selfMaxHP = p.MaxHP
			vm.selfShield = p.Shield
			vm.selfMana = p.Mana
			vm.selfMaxMP = p.MaxMana
			vm.selfStamina = p.Stamina
			vm.selfMaxStam = p.MaxStamina
			if vm.selfMaxStam <= 0 {
				vm.selfMaxStam = 100
			}
			vm.selfEnergy = p.Energy
			vm.selfGCD = p.GCD
			vm.selfPotionCD = p.PotionCD
			vm.selfThreatPct = p.ThreatPct
			vm.selfCombatFlags = p.CombatFlags
			vm.inCombat = p.CombatFlags&protocol.CombatFlagInCombat != 0
			vm.hasAggro = p.CombatFlags&protocol.CombatFlagHasAggro != 0
			vm.highThreatWarn = p.CombatFlags&protocol.CombatFlagHighThreatWarn != 0
			vm.comboStep = p.ComboStep
			// Scan nearby glowing ground loot drops within pickup range (8m).
			nearDrops := 0
			var firstDropLabel string
			for _, ld := range snap.Drops {
				ddx, ddz := p.X-ld.X, p.Z-ld.Z
				if ddx*ddx+ddz*ddz <= 64.0 {
					nearDrops++
					if firstDropLabel == "" {
						if ld.ItemID != "" {
							firstDropLabel = zhItemByID(a.bundle, ld.ItemID)
							if ld.Count > 1 {
								firstDropLabel += fmt.Sprintf(" ×%d", ld.Count)
							}
						} else if ld.Gold > 0 {
							firstDropLabel = fmt.Sprintf("%d G", ld.Gold)
						}
					}
				}
			}
			vm.nearbyLootCount = nearDrops
			if nearDrops == 1 {
				vm.nearbyLootPrompt = fmt.Sprintf("按 %s 拾取 · %s", a.inputHint("pickup_loot"), firstDropLabel)
			} else if nearDrops > 1 {
				vm.nearbyLootPrompt = fmt.Sprintf("按 %s 全部拾取 (%d 件 · %s 等)", a.inputHint("pickup_loot"), nearDrops, firstDropLabel)
			}

			nowHUD := time.Now()
			if snap.Zone == protocol.ZoneHub {
				biome := world.BiomeAt(p.X, p.Z)
				regionID := int(biome.ID)
				if i := world.DistrictAt(p.X, p.Z); i >= 0 {
					spot := world.FastTravelSpots[i]
					biome.Name, biome.Subtitle = spot.Name, spot.Subtitle
					regionID = len(world.Biomes) + i
				}
				vm.biomeName = biome.Name
				if a.lastRegionID >= 0 && regionID != a.lastRegionID {
					a.phaseBannerText = fmt.Sprintf("踏入区域 · %s（%s）", biome.Name, biome.Subtitle)
					a.phaseBannerUntil = nowHUD.Add(2600 * time.Millisecond)
				}
				a.lastRegionID = regionID
				heading := cardinalLabel(a.camYaw)
				pinActive := a.mapPinActive.Get()
				rx := int32(math.Round(float64(p.X)))
				rz := int32(math.Round(float64(p.Z)))
				var cKey [5]int32
				cKey[0] = int32(regionID)
				var pinDir string
				if pinActive {
					dx := a.mapPinX.Get() - p.X
					dz := a.mapPinZ.Get() - p.Z
					dist := int32(math.Round(math.Sqrt(float64(dx*dx + dz*dz))))
					pinDir = cardinalFromVector(dx, dz)
					cKey[1] = 1
					cKey[2] = dist
					if !a.cachedCompassValid || a.cachedCompassKey != cKey || a.cachedCompassHeading != heading || a.cachedCompassPinDir != pinDir {
						a.cachedCompassKey = cKey
						a.cachedCompassHeading = heading
						a.cachedCompassPinDir = pinDir
						a.cachedCompassValid = true
						a.cachedCompassLine = fmt.Sprintf("%s  ·  罗盘 %s  ·  追踪标点 %s %dm  ·  M 地图 · V 技能", biome.Name, heading, pinDir, dist)
					}
				} else {
					cKey[2] = rx
					cKey[3] = rz
					if !a.cachedCompassValid || a.cachedCompassKey != cKey || a.cachedCompassHeading != heading {
						a.cachedCompassKey = cKey
						a.cachedCompassHeading = heading
						a.cachedCompassPinDir = ""
						a.cachedCompassValid = true
						a.cachedCompassLine = fmt.Sprintf("%s  ·  罗盘 %s  ·  坐标 (%d, %d)  ·  M 世界地图  ·  V 技能书", biome.Name, heading, rx, rz)
					}
				}
				vm.compassLine = a.cachedCompassLine
			}
			vm.castSlot = p.CastingSlot
			vm.castProg = p.CastProgress
			vm.cooldowns = p.Cooldowns
			vm.shielded = p.Flags&protocol.PlayerFlagShielded != 0
			vm.cursed = p.Flags&protocol.PlayerFlagCursed != 0
			vm.gliding = p.Flags&protocol.PlayerFlagGliding != 0
			vm.mountedID = p.MountID
			vm.moveMode = p.MoveMode
			vm.selfX = p.X
			vm.selfY = p.Y
			vm.selfZ = p.Z
			if snap.Zone == protocol.ZoneHub {
				gY := world.GroundHeight(a.renderer.terrain, p.X, p.Z)
				if alt := p.Y - gY; alt > 0.2 {
					vm.altitude = alt
				}
			}
			// Ground mode covers both idle and running. Use observed travel, allowing for repeated snapshots between server updates.
			if a.hasLastHeroPos {
				tdx, tdz := p.X-a.lastHeroX, p.Z-a.lastHeroZ
				distSq := tdx*tdx + tdz*tdz
				switch {
				case distSq > 15*15:
					a.lastHeroMotion = time.Time{}
					if a.renderer.particles != nil && !a.renderer.vfxOff {
						a.renderer.particles.SpawnTeleportWarp(math3d.Vec3{X: p.X, Y: p.Y + 0.5, Z: p.Z})
					}
				case distSq > .000001:
					a.lastHeroMotion = nowHUD
				}
				vm.moving = nowHUD.Sub(a.lastHeroMotion) < 100*time.Millisecond
			}
			a.lastHeroX = p.X
			a.lastHeroZ = p.Z
			a.hasLastHeroPos = true
			if len(p.Buffs) > 0 {
				a.hudBuffsScratch = append(a.hudBuffsScratch[:0], p.Buffs...)
				vm.playerBuffs = a.hudBuffsScratch
			}

			a.advanceDialogueAutoPlay(nowHUD)
			if snap.Zone == protocol.ZoneHub {
				// Check proximity to any of the living Sanctuary Town NPCs (using live patrolling positions!).
				bestNPCDistSq := float32(4.0 * 4.0)
				for i, npc := range world.TownNPCs {
					nx, nz := npc.X, npc.Z
					for _, ln := range snap.NPCs {
						if int(ln.NPCIdx) == i {
							nx, nz = ln.X, ln.Z
							break
						}
					}
					ndx, ndz := p.X-nx, p.Z-nz
					if d2 := ndx*ndx + ndz*ndz; d2 <= bestNPCDistSq {
						bestNPCDistSq = d2
						vm.interactKind = 1
						vm.interactNode = npc.YarnNode
						vm.npcPrompt = a.pressPrompt("interact", npcInteractPrompts[i])
					}
				}
				// Check proximity to any unopened Overworld Treasure Chest.
				if vm.interactKind == 0 {
					for i, ch := range world.Chests {
						if hasProf && prof.OpenedChestMask&(1<<uint(i)) != 0 {
							continue
						}
						cdx, cdz := p.X-ch.X, p.Z-ch.Z
						if cdx*cdx+cdz*cdz <= 4.2*4.2 {
							vm.interactKind = 2
							vm.interactIdx = i
							vm.npcPrompt = a.pressPrompt("interact", chestInteractPrompts[i])
							break
						}
					}
				}
				// Check proximity to the 3 Hub Dungeon Portals so E opens the Dungeon Challenge panel.
				if vm.interactKind == 0 {
					for wi, pt := range hubPortalPromptDefs {
						pdx, pdz := p.X-pt.x, p.Z-pt.z
						if pdx*pdx+pdz*pdz <= 4.8*4.8 {
							vm.interactKind = 3
							vm.interactIdx = wi
							vm.npcPrompt = a.pressPrompt("interact", pt.prompt)
							break
						}
					}
				}
				// Check proximity to Overworld Gathering Nodes so E harvests directly in 3D world.
				if vm.interactKind == 0 {
					var gMask uint16
					if a.hasLastProfile && a.lastProfile.Professions != nil {
						gMask = a.lastProfile.Professions.GatheredMask
					}
					for gi, gn := range world.GatherNodes {
						if gMask&(1<<uint(gi)) != 0 {
							continue
						}
						gdx, gdz := p.X-gn.X, p.Z-gn.Z
						if gdx*gdx+gdz*gdz <= 4.2*4.2 {
							vm.interactKind = 5
							vm.interactIdx = gi
							vm.npcPrompt = a.pressPrompt("interact", gatherInteractPrompts[gi])
							break
						}
					}
				}
				if we := snap.WorldEvent; we != nil && we.Active {
					weIdx := uint8(min(int(we.EventIdx), len(progression.WorldEventCatalog)-1))
					weDef := progression.WorldEventCatalog[weIdx]
					wdx, wdz := p.X-we.X, p.Z-we.Z
					dist := math.Sqrt(float64(wdx*wdx + wdz*wdz))
					vm.weActive = true
					vm.weIdx = weIdx
					vm.weProgress = we.Progress
					vm.weGoal = we.Goal
					vm.weTimeLeft = we.TimeLeftSec
					vm.weCompleted = we.Completed
					vm.weDist = int(math.Round(dist))
					if vm.interactKind == 0 && !we.Completed && dist <= float64(we.Radius+2.0) {
						vm.interactKind = 6
						vm.npcPrompt = a.pressPrompt("interact", fmt.Sprintf("净化/共鸣 · %s (%d/%d)", weDef.Name, we.Progress, we.Goal))
					}
				}
			}
		}
		vm.partyMembers = append(vm.partyMembers, partyMemberVM{
			peer:        p.PeerID,
			name:        zhName(p.Name),
			classIdx:    p.Class,
			hp:          p.HP,
			maxHP:       p.MaxHP,
			shield:      p.Shield,
			threat:      p.Threat,
			threatPct:   p.ThreatPct,
			hasAggro:    p.CombatFlags&protocol.CombatFlagHasAggro != 0,
			damage:      p.DamageDone,
			healing:     p.HealingDone,
			damageTaken: p.DamageTaken,
			overhealing: p.Overhealing,
			critHits:    p.CritHits,
			totalHits:   p.TotalHits,
			selected:    p.PeerID == a.allyTarget,
			shielded:    p.Flags&protocol.PlayerFlagShielded != 0,
			cursed:      p.Flags&protocol.PlayerFlagCursed != 0,
			down:        p.Flags&protocol.PlayerFlagDown != 0,
		})
	}
	var targetEntity uint32
	if localTargetID != 0 {
		for _, add := range snap.Adds {
			if add.EntityID == localTargetID && add.HP > 0 {
				targetEntity = add.EntityID
				adx, adz := add.X-localX, add.Z-localZ
				vm.targetName = zhName(add.Name)
				vm.targetLevel = add.Level
				vm.targetHP = add.HP
				vm.targetMaxHP = add.MaxHP
				vm.targetElement = add.Element
				vm.targetDist = float32(math.Sqrt(float64(adx*adx + adz*adz)))
				break
			}
		}
	}
	if vm.targetName == "" && snap.Zone == protocol.ZoneHub {
		bestDistSq := float32(30.0 * 30.0)
		bestIdx := -1
		for i := range snap.Adds {
			add := &snap.Adds[i]
			if add.HP <= 0 {
				continue
			}
			adx, adz := add.X-localX, add.Z-localZ
			d2 := adx*adx + adz*adz
			if d2 < bestDistSq {
				bestDistSq = d2
				bestIdx = i
			}
		}
		if bestIdx >= 0 {
			add := &snap.Adds[bestIdx]
			targetEntity = add.EntityID
			vm.targetName = zhName(add.Name)
			vm.targetLevel = add.Level
			vm.targetHP = add.HP
			vm.targetMaxHP = add.MaxHP
			vm.targetElement = add.Element
			vm.targetDist = float32(math.Sqrt(float64(bestDistSq)))
		}
	}
	fillTargetOfTarget(&vm, snap, targetEntity, localPeer)

	if snap.EncounterState == protocol.EncounterVictory {
		vm.bannerLine = fmt.Sprintf("副本通关 [%s]  %.1f秒  ·  伤害 %d  ·  治疗 %d", zhDifficultyByID(snap.Difficulty), snap.EncounterSec, totalDmg, totalHeal)
	}
	if a.connLostBanner != "" {
		vm.bannerLine = a.connLostBanner
	}
	if zt, moving := a.session.Transferring(); moving {
		vm.transferLine = zoneTransferLine(zt)
	}
	if !a.phaseBannerUntil.IsZero() && time.Now().Before(a.phaseBannerUntil) {
		vm.phaseBanner = a.phaseBannerText
	}
	if a.noticeToastText != "" && time.Now().Before(a.noticeToastUntil) {
		vm.noticeToast = a.noticeToastText
	}
	return vm
}

var (
	npcInteractPrompts = func() []string {
		out := make([]string, len(world.TownNPCs))
		for i, npc := range world.TownNPCs {
			out[i] = "与 " + npc.Name + " 对话"
		}
		return out
	}()
	chestInteractPrompts = func() []string {
		out := make([]string, len(world.Chests))
		for i, ch := range world.Chests {
			out[i] = "开启 " + ch.Name
		}
		return out
	}()
	gatherInteractPrompts = func() []string {
		out := make([]string, len(world.GatherNodes))
		for i, gn := range world.GatherNodes {
			out[i] = "采集 " + gn.Name
		}
		return out
	}()
	hubPortalPromptDefs = [3]struct {
		x, z   float32
		prompt string
	}{
		{sim.HubPortalX, sim.HubPortalZ, "打开「潮汐神殿 · 以太尖塔」秘境面板"},
		{sim.FrostPortalX, sim.FrostPortalZ, "打开「寒霜圣殿」秘境面板"},
		{sim.AstralPortalX, sim.AstralPortalZ, "打开「星陨圣殿」秘境面板"},
	}
)

func buildChatItems(log []protocol.ChatMessage) []chatLineItem {
	if len(log) == 0 {
		return nil
	}
	start := 0
	if len(log) > 8 {
		start = len(log) - 8
	}
	out := make([]chatLineItem, 0, len(log)-start)
	for _, m := range log[start:] {
		if m.System {
			out = append(out, chatLineItem{kind: 0, text: zhChatText(m.Text, true)})
		} else {
			out = append(out, chatLineItem{kind: 1, channel: m.Channel, sender: chatSenderLabel(m), text: m.Text})
		}
	}
	return out
}

// mergeLocalSystemChat appends the client's local system lines (server notices, see showServerNotice) to the server chat items, skipping a local line whose text a server system line already shows: many chat commands (/trade, /accept) both reply in chat and set the same text as their notice, and either may arrive first.
func mergeLocalSystemChat(server, local []chatLineItem) []chatLineItem {
	if len(local) == 0 {
		return server
	}
	shown := make(map[string]bool, len(server))
	for _, it := range server {
		if it.kind == 0 {
			shown[it.text] = true
		}
	}
	out := server
	for _, it := range local {
		if it.kind == 0 && shown[it.text] {
			continue
		}
		out = append(out, it)
	}
	return out
}

func formatChatFeed(log []protocol.ChatMessage) string {
	if len(log) == 0 {
		return ""
	}
	start := 0
	if len(log) > 5 {
		start = len(log) - 5
	}
	lines := make([]string, 0, len(log)-start)
	for _, m := range log[start:] {
		if m.System {
			lines = append(lines, "[系统] "+zhChatText(m.Text, true))
		} else {
			lines = append(lines, fmt.Sprintf("%s：%s", chatSenderLabel(m), m.Text))
		}
	}
	return strings.Join(lines, "\n")
}

// fillTargetOfTarget resolves the player the targeted add or monster is attacking from the server's ExtTagAddTargets snapshot field. It leaves the frame empty when the target attacks nobody or that player is not in the snapshot.
func fillTargetOfTarget(vm *hudViewModel, snap protocol.Snapshot, targetEntity uint32, localPeer netplay.PeerID) {
	if targetEntity == 0 {
		return
	}
	payload, ok := protocol.ExtGet(snap.Ext, protocol.ExtTagAddTargets)
	if !ok {
		return
	}
	peer, ok := protocol.AddTargetOf(payload, targetEntity)
	if !ok {
		return
	}
	for _, p := range snap.Players {
		if uint32(p.PeerID) == peer {
			vm.totName = zhName(p.Name)
			vm.totHP, vm.totMaxHP = p.HP, p.MaxHP
			vm.totSelf = p.PeerID == localPeer
			return
		}
	}
}

func buildQuestTrackerVM(prof protocol.ProfileUpdate, questKey string) (mainTitle, mainLine string, tracked [maxTrackedQuests]trackedQuestRow, trackedCount int, readyCount int) {
	mainTitle = "以太主线"
	for _, q := range prof.Quests {
		if q.State == protocol.QuestStateReadyClaim {
			readyCount++
		}
		if q.Category == uint8(data.QuestCatMain) && mainLine == "" &&
			(q.State == protocol.QuestStateActive || q.State == protocol.QuestStateReadyClaim) {
			mainTitle = zhQuestTitle(q.Title)
			mainLine = zhQuestSummary(q.Summary)
		}
	}
	if mainLine == "" {
		mainClaimed, mainTotal := 0, 0
		for _, q := range prof.Quests {
			if q.Category == uint8(data.QuestCatMain) {
				mainTotal++
				if q.State == protocol.QuestStateClaimed {
					mainClaimed++
				}
			}
		}
		if mainTotal > 0 && mainClaimed == mainTotal {
			mainTitle = "主线全章达成"
			mainLine = fmt.Sprintf("已完成全部 %d 章主线 · 按 %s 查看委托", mainTotal, questKey)
		} else {
			mainLine = "前往晨曦港推进主线 · 按 " + questKey + " 查看"
		}
	}

	// Pick up to maxTrackedQuests live non-main quests to show beneath Main Story. Priority: 1) ReadyClaim, 2) Tracked Active, 3) Any Active Daily/Weekly/World/Side.
	used := make(map[string]bool)
	addRow := func(q protocol.QuestView) {
		if trackedCount >= maxTrackedQuests || used[q.ID] {
			return
		}
		used[q.ID] = true
		prog := compactQuestProgress(q)
		tracked[trackedCount] = trackedQuestRow{
			cat:      q.Category,
			title:    zhQuestTitle(q.Title),
			progress: prog,
			ready:    q.State == protocol.QuestStateReadyClaim,
		}
		trackedCount++
	}
	for _, q := range prof.Quests {
		if q.Category != uint8(data.QuestCatMain) && q.State == protocol.QuestStateReadyClaim {
			addRow(q)
		}
	}
	for _, q := range prof.Quests {
		if q.Category != uint8(data.QuestCatMain) && q.State == protocol.QuestStateActive && q.Tracked {
			addRow(q)
		}
	}
	for _, q := range prof.Quests {
		if q.Category != uint8(data.QuestCatMain) && q.State == protocol.QuestStateActive {
			addRow(q)
		}
	}
	return mainTitle, mainLine, tracked, trackedCount, readyCount
}

func compactQuestProgress(q protocol.QuestView) string {
	if q.State == protocol.QuestStateReadyClaim {
		return "可领奖!"
	}
	if q.State == protocol.QuestStateClaimed {
		return "已完成 ✓"
	}
	// Extract the first "(x/y)" progress token if present for crisp right-aligned readout.
	s := q.Summary
	if l := strings.IndexByte(s, '('); l >= 0 {
		if r := strings.IndexByte(s[l:], ')'); r > 1 {
			return s[l+1 : l+r]
		}
	}
	return "进行中"
}

func (a *clientApp) onMouseDown(ev core.MouseButtonEvent) {
	if a.winStack.Dragging() || a.winStack.ContainsPoint(ev.PagePosition) {
		return
	}
	if !a.inLobby.Get() && !a.chatOpen.Get() {
		a.focusWorldRoot()
	}
	if ev.Button == core.MouseButtonLeft {
		a.dragging = true
		a.dragMoved = false
		a.dragStart = ev.Position
		a.lastMouse = ev.Position
	}
}

func (a *clientApp) onMouseMove(ev core.MouseEvent) {
	if a.winStack.Dragging() {
		return
	}
	if cur := a.hoveredItem.Get(); cur.kind != hoverNone {
		cur.pos = ev.PagePosition
		a.setHoveredItem(cur)
	}
	if a.dragging && ev.PressedButton != core.MouseButtonLeft {
		a.dragging = false
	}
	if a.dragging {
		if math.Hypot(float64(ev.Position.X-a.dragStart.X), float64(ev.Position.Y-a.dragStart.Y)) > 5 {
			a.dragMoved = true
		}
		if a.inLobby.Get() {
			a.lobbyOrbitYaw -= float32(ev.Position.X-a.lastMouse.X) * dragTurnRate * 1.4
		} else {
			yawRate, pitchRate := mouseLookRates(a.settingsSnapshot())
			a.camYaw -= float32(ev.Position.X-a.lastMouse.X) * yawRate
			a.camPitch += float32(ev.Position.Y-a.lastMouse.Y) * pitchRate
			if a.camPitch < 0.18 {
				a.camPitch = 0.18
			}
			if a.camPitch > 1.05 {
				a.camPitch = 1.05
			}
		}
		a.lastMouse = ev.Position
	}
}

func (a *clientApp) onMouseUp(ev core.MouseButtonEvent) {
	if ev.Button == core.MouseButtonLeft {
		// Quick left-click on the 3D world fires basic attack (action-RPG LMB combat feel).
		if a.dragging && !a.dragMoved && !a.inLobby.Get() && !a.anyModalOpen() && !a.chatOpen.Get() {
			a.pendingCastSlot = 1
		}
		a.dragging = false
	}
}

func (a *clientApp) onWheel(ev core.WheelEvent) bool {
	if a.inLobby.Get() {
		if ev.Delta.Y < -2 {
			a.lobbyCloseup.Set(true)
		} else if ev.Delta.Y > 2 {
			a.lobbyCloseup.Set(false)
		}
		return true
	}
	if a.winStack.ContainsPoint(ev.Position) || a.anyModalOpen() {
		return true
	}
	a.camDist += float32(ev.Delta.Y) * 0.02
	if a.camDist < 6.5 {
		a.camDist = 6.5
	}
	if a.camDist > 18.0 {
		a.camDist = 18.0
	}
	return true
}

func (a *clientApp) view(cx *core.Scope) core.Node {
	fill := core.Style{
		Position: core.Absolute,
		Top:      core.Pt(0),
		Right:    core.Pt(0),
		Bottom:   core.Pt(0),
		Left:     core.Pt(0),
	}

	root := core.View{
		Ref:       a.rootRef,
		TestID:    "aether-root",
		Focusable: func() bool { return true },
		OnKeyDown: a.onRootKeyDown,
		Style:     core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Background: core.RGB(0x090812), Overflow: core.Hidden},
		OnLayout: func(b core.Bounds) {
			if b.Size.Width > 0 && b.Size.Height > 0 {
				a.viewportSize = b.Size
				a.winStack.SetViewport(b.Size)
				if a.touch != nil {
					a.touch.Resize(b.Size, core.Untracked(cx, cx.Env().SafeArea))
				}
			}
		},
		OnTouch:     a.onRootTouch,
		OnMouseMove: a.onMouseMove,
		OnMouseUp: func(ev core.MouseButtonEvent) {
			if ev.Button == core.MouseButtonLeft {
				a.dragging = false
			}
		},
		Children: []core.Node{
			core.View{
				Style:       fill,
				OnMouseDown: a.onMouseDown,
				OnMouseUp:   a.onMouseUp,
				OnWheel:     a.onWheel,
				OnTouch:     a.onWorldTouch,
				Children: []core.Node{
					gpu.View(cx, gpu.ViewProps{
						TestID:          "aether-gpu",
						DepthFormat:     gpu.FormatDepth24Plus,
						RetainResources: true,
						PipelineCache:   a.pipelineCache,
						Style:           fill,
						OnReady: func(dev *gpu.Device) {
							if err := a.renderer.setup(cx, dev, a.opts.avatarPath); err != nil {
								a.gpuStatus.Set(fmt.Sprintf("GPU setup failed: %v", err))
								return
							}
							a.gpuStatus.Set("")
						},
						OnFrame: func(frame *gpu.Frame) {
							now := time.Now()
							if a.renderer.frames > 0 {
								minGap := 14 * time.Millisecond
								if !a.inLobby.Get() && a.charOpen.Get() {
									// Character Window runs its own 4x MSAA 3D Metal view; pace background world
									// smoothly to ~35fps so dragging/hovering never feels choppy or stalls Metal.
									minGap = 28 * time.Millisecond
								}
								if now.Sub(a.lastWorldFrameAt) < minGap {
									return
								}
							}
							a.lastWorldFrameAt = now
							a.renderer.lobbyViewport = a.activeViewport()
							a.renderer.activePresetIdx = int(a.lobbyClass.Get() % uint8(len(aeloriaClasses)))
							if a.inLobby.Get() {
								// Painted entry screens cover the scene. Keep the device and
								// uploaded models ready, but skip the hidden world passes.
								if a.entryStage.Get() != entryChars {
									if err := a.renderer.syncHero(now); err != nil {
										a.gpuStatus.Set(fmt.Sprintf("GPU setup failed: %v", err))
									}
									return
								}
								if a.lobbyCreating.Get() {
									a.renderer.sceneMode = sceneCharCreate
								} else {
									a.renderer.sceneMode = sceneCharSelect
								}
								if !a.lobbyCreating.Get() && a.hasLobbyEquipped {
									a.renderer.localEquipped = a.lobbyEquipped
									a.renderer.hasLocalEquipped = true
								} else {
									a.renderer.hasLocalEquipped = false
								}
								preview := a.previewSnapshot(now)
								dist := float32(lobbyCameraDist)
								if a.lobbyCloseup.Get() {
									dist = lobbyCloseupDist
								}
								if err := a.renderer.draw(frame, preview, 1, 0, a.lobbyOrbitYaw, lobbyCameraPitch, dist, 0, 1, 0, nil, now, true, 0, false); err != nil {
									a.gpuStatus.Set(fmt.Sprintf("GPU draw failed: %v", err))
								}
								return
							}
							if a.worldMapOpen.Get() {
								a.renderer.sceneMode = sceneMap
							} else if a.dlgState.Get().open {
								a.renderer.sceneMode = sceneDialogue
							} else {
								a.renderer.sceneMode = sceneWorld
							}
							peerID := netplay.PeerID(0)
							snap := a.lastSnap
							if a.session != nil {
								peerID = a.session.PeerID()
								if a.session.InterpolatedSnapshotInto(&a.interpSnap, now) {
									snap = a.interpSnap
								}
							}
							var chestMask, wpMask, skyseedMask, gatherMask uint16
							if prof := a.profileSig.Get(); prof != nil {
								chestMask = prof.OpenedChestMask
								wpMask = prof.WaypointMask
								skyseedMask = prof.SkyseedMask
								if prof.Professions != nil {
									gatherMask = prof.Professions.GatheredMask
								}
							}
							a.renderer.gatherMask = gatherMask
							shakeAmt := float32(0)
							if now.Before(a.shakeUntil) {
								rem := float32(a.shakeUntil.Sub(now).Seconds()) / 0.18
								shakeAmt = a.shakeMag * min(1.0, rem)
							}
							ap := a.a11yParams()
							shakeAmt *= ap.ShakeScale
							if eq := a.activeEquipped(); eq != nil {
								a.renderer.localEquipped = *eq
								a.renderer.hasLocalEquipped = true
							} else {
								a.renderer.hasLocalEquipped = false
							}
							// Reduced flashing suppresses the full-arena boss hit flash.
							bossFlash := now.Before(a.bossHitFlashUntil) && ap.FlashIntensity >= 1
							if err := a.renderer.draw(frame, snap, peerID, a.allyTarget, a.camYaw, a.camPitch, a.camDist, chestMask, wpMask, skyseedMask, a.vfx, now, false, shakeAmt, bossFlash); err != nil {
								a.gpuStatus.Set(fmt.Sprintf("GPU draw failed: %v", err))
							} else if step := a.renderer.stepSound; step.Volume > 0 {
								a.sfx.Play(step.Cue, step.Volume, step.Rate)
							}
						},
						OnError: func(err gpu.Error) {
							a.gpuStatus.Set(fmt.Sprintf("GPU error: %v", err))
						},
					}),
				},
			},
			core.Show{
				When: func() bool {
					if a.inLobby.Get() {
						return false
					}
					if a.worldMapOpen.Get() {
						return false
					}
					if st := a.dlgState.Get(); st != nil && st.open {
						return false
					}
					return true
				},
				Then: func(*core.Scope) core.Node { return a.floatingTextLayer() },
			},
			core.Show{
				When: func() bool { return a.inLobby.Get() },
				Then: func(*core.Scope) core.Node { return a.entryFlowOverlay() },
				Else: func(sc *core.Scope) core.Node {
					return core.Show{
						When: func() bool {
							if a.worldMapOpen.Get() {
								return false
							}
							if st := a.dlgState.Get(); st != nil && st.open {
								return false
							}
							return true
						},
						Then: func(sc2 *core.Scope) core.Node { return a.hudOverlay(sc2) },
					}
				},
			},
			// HUD-level party loot rolls and the inspect shortcut for the selected player sit under every modal window.
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.lootRollPanelVisible() },
				Then: func(*core.Scope) core.Node { return a.lootRollPanel() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() },
				Then: func(*core.Scope) core.Node { return a.inspectTargetButton() },
			},
			// Press shields under the visible touch controls, so a tap on a control does not also press the HUD element beneath it (e.g. the raid meter under the attack button).
			core.Show{
				When: func() bool { return a.touch != nil },
				Then: func(*core.Scope) core.Node { return a.touchShieldLayer() },
			},
			// On-screen touch controls: drawn above the HUD but transparent to hit tests; the root view routes touches to them.
			core.Show{
				When: func() bool { return a.touch != nil },
				Then: func(*core.Scope) core.Node {
					return core.Canvas{
						TestID: "touch-controls",
						Label:  "触控操作",
						Style: core.Style{
							Position:      core.Absolute,
							Top:           core.Pt(0),
							Right:         core.Pt(0),
							Bottom:        core.Pt(0),
							Left:          core.Pt(0),
							PointerEvents: core.PointerEventsNone,
						},
						Draw: func(d *core.Drawing, _ core.Size) { a.drawTouchControls(d) },
					}
				},
			},
			// Separate floating windows from the live world without stealing dock input.
			core.Show{
				When: func() bool {
					if a.inLobby.Get() || a.worldMapOpen.Get() || a.teleportOpen.Get() {
						return false
					}
					if st := a.dlgState.Get(); st != nil && st.open {
						return false
					}
					return a.anyModalOpen()
				},
				Then: func(*core.Scope) core.Node {
					s := aeFill()
					s.Background = aeInk.Faded(.58)
					return core.View{TestID: "window-scrim", PointerEvents: core.PointerEventsNone, Style: s}
				},
			},
			// Invisible top-edge drag handle when the system titlebar is hidden (allows dragging windowed mode without showing a chrome bar).
			core.Show{
				When: func() bool { return desktop.TitleBar(cx).Top > 0 },
				Then: func(*core.Scope) core.Node {
					return core.View{
						Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOn},
						StyleFunc: func() core.Style {
							tb := desktop.TitleBar(cx)
							return core.Style{
								Position: core.Absolute,
								Top:      core.Pt(0),
								Left:     core.Pt(tb.Left),
								Right:    core.Pt(tb.Right),
								Height:   core.Pt(tb.Top),
							}
						},
					}
				},
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.bagOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.bagModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.charOpen.Get() },
				Then: func(sc *core.Scope) core.Node { return a.characterModal(sc) },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.questOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.questModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.worldMapOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.pad.scopeView("worldmap", a.worldMapModal()) },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.skillOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.skillModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.trainerOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.trainerModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.talentOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.talentModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.shopOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.shopModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.meterOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.meterModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.combatUI.logOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.combatLogModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() },
				Then: func(*core.Scope) core.Node { return a.deathPrompt() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.socialOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.socialModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.guildOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.guildModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.partyOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.partyModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.auctionOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.auctionModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.profOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.professionsModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.petOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.petModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.achOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.achievementModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.eventOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.eventModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.addonOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.addonModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.opsOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.opsModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.realmOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.realmModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.lfgOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.lfgModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.mountOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.mountModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.settingsOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.settingsModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.help.open.Get() },
				Then: func(*core.Scope) core.Node { return a.helpModal() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.pad.menuOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.padMenuModal() },
			},
			core.Show{
				When: func() bool {
					if a.inLobby.Get() {
						return false
					}
					q := a.activeQueue()
					return q != nil && q.State == protocol.QueueStateReady
				},
				Then: func(*core.Scope) core.Node { return a.readyCheckOverlay() },
			},
			core.Show{
				When: func() bool { return !a.inLobby.Get() && a.inspectSig.Get() != nil },
				Then: func(*core.Scope) core.Node { return a.inspectPanel() },
			},
			core.Show{
				When: func() bool {
					st := a.dlgState.Get()
					return !a.inLobby.Get() && st != nil && st.open
				},
				Then: func(*core.Scope) core.Node { return a.dialogueOverlay() },
			},
			a.itemTooltipOverlay(),
			a.buffTooltipOverlay(),
			a.padFocusRingOverlay(),
			// Topmost: the reconnect overlay blocks the world while the client redials.
			a.reconnectOverlay(),
		},
	}
	a.pad.devices.Attach(&root)
	if a.touch != nil {
		a.touch.Attach(&root)
		// The claim Attach makes only keeps scroll views around root still, and there are none, but NSGo cancels every press under a claim, such as a tap on the map button while a thumb holds the stick. This can go once NSGo lets a claim keep the press: https://github.com/nsgo-dev/nsgo/issues/7300
		root.Responder = nil
	}
	return root
}
