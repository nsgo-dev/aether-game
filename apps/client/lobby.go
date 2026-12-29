package main

import (
	"context"
	crand "crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/data"
	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/aether-game/pkg/toonchar"
	"github.com/nsgo-dev/nsgo-game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

// maxRosterRows is how many characters the select screen lists (the account roster cap).
const maxRosterRows = 8

// rosterClassLine is a roster row's class line: role, class and the class element, from the class table.
func rosterClassLine(bundle *data.Bundle, classIdx uint8) string {
	cls := bundle.ClassByIndex(classIdx)
	elem := ""
	if int(classIdx) < len(aeloriaClasses) {
		elem = tr("elem." + aeloriaClasses[classIdx].elem)
	}
	return tr("lobby.classline", zhRole(cls.Role), zhClass(cls), elem)
}

// rosterZoneText is where a saved character was last seen: its biome, the dungeon of an instance key ("instance:<encounterID>"), or a placeholder for a character that never entered the world.
func rosterZoneText(lastZone string) string {
	switch {
	case lastZone == "":
		return tr("lobby.zone.none")
	case strings.HasPrefix(lastZone, "instance:"):
		id := strings.TrimPrefix(lastZone, "instance:")
		if s, ok := lookupLocale("encounter", id); ok {
			return tr("lobby.zone.instance", s)
		}
		return tr("lobby.zone.instance", id)
	default:
		return biomeName(lastZone)
	}
}

// rosterEntry returns the saved character at idx of the roster, subscribing the caller.
func (a *clientApp) rosterEntry(idx int) (progression.ProfileSnapshot, bool) {
	list := a.savedChars.Get().items
	if idx < 0 || idx >= len(list) {
		return progression.ProfileSnapshot{}, false
	}
	return list[idx], true
}

// selectedRosterEntry is the roster entry of the name in the lobby name field, if it is a saved character.
func (a *clientApp) selectedRosterEntry() (progression.ProfileSnapshot, bool) {
	name := strings.TrimSpace(a.lobbyName.Get())
	for _, it := range a.savedChars.Get().items {
		if it.Name == name {
			return it, true
		}
	}
	return progression.ProfileSnapshot{}, false
}

func init() {
	RegisterLocaleStrings(localeZhCN, map[string]string{
		"lobby.classline":     "%s · %s · %s",
		"lobby.zone.none":     "尚未进入大陆",
		"lobby.zone.instance": "副本 · %s",
		"lobby.location":      "所在位置",
		"lobby.newchar":       "新角色",
		"lobby.savepending":   "进度尚未保存，正在重试。请勿退出游戏。",
		"elem.冰":              "冰元素",
		"elem.风":              "风元素",
		"elem.雷":              "雷元素",
	})
	RegisterLocaleStrings(localeEn, map[string]string{
		"lobby.classline":     "%s · %s · %s",
		"lobby.zone.none":     "Not in the world yet",
		"lobby.zone.instance": "Dungeon · %s",
		"lobby.location":      "Location",
		"lobby.newchar":       "New character",
		"lobby.savepending":   "Retrying your save. Keep the game open until it finishes.",
		"elem.冰":              "Frost",
		"elem.风":              "Gale",
		"elem.雷":              "Storm",
	})
}

// A local server can stop while its final write is still pending. Keep the same queue across sessions so an older database row cannot replace that progress.
func (a *clientApp) flushLocalSaves() error {
	if a.localSaves == nil {
		return nil
	}
	err := a.localSaves.Flush()
	a.localSavePending.Set(err != nil)
	return err
}

func (a *clientApp) disconnect() {
	a.reconnect.reset()
	a.hideReconnectOverlay()
	if a.session != nil {
		_ = a.session.Close()
		a.session = nil
	}
	if a.cancelLocal != nil {
		a.cancelLocal()
		if err := <-a.localDone; err != nil {
			a.lobbyError.Set(fmt.Sprintf("本地服务停止异常：%v", err))
		}
		a.cancelLocal = nil
		a.localDone = nil
		a.flushLocalSaves()
	}
	a.hasLastProfile = false
	a.hasLastHUD = false
	a.hasLastMinimap = false
	a.lastMinimapPushAt = time.Time{}
	a.hasLastFloat = false
	a.lastFloatPushAt = time.Time{}
	a.lastWorldFrameAt = time.Time{}
	if a.actions != nil {
		a.actions.Reset()
	}
}

func (a *clientApp) connect(startInHub bool) {
	a.disconnect()

	name := strings.TrimSpace(a.lobbyName.Get())
	if name == "" {
		name = "旅行者"
	}
	room := strings.TrimSpace(a.lobbyRoom.Get())
	wsURL, urlErr := a.gameURL()
	if urlErr != nil {
		a.lobbyError.Set("服务器地址格式不正确")
		return
	}
	classIdx := a.lobbyClass.Get()
	gender := a.lobbyGender.Get() % 2

	clsDef := a.bundle.ClassByIndex(classIdx)
	var defaultSkills [protocol.AbilitySlots]string
	for i := range protocol.AbilitySlots {
		defaultSkills[i] = fmt.Sprintf("%d %s", i+1, zhSkill(clsDef.Skills[i]))
	}

	var (
		tr         netplay.Transport
		serverPeer netplay.PeerID
		authToken  = strings.TrimSpace(a.opts.authToken)
		err        error
	)

	switch {
	case a.opts.transport != nil:
		tr = a.opts.transport
		serverPeer = a.opts.serverPeer
		a.mode = "custom"
	case wsURL != "":
		if a.inLobby.Get() && a.lobbyCreating.Get() {
			if a.accountsEnabled() {
				// The account service creates and binds the character; entering resumes once it answers.
				a.createRemoteCharacter(func() { a.connect(startInHub) })
				return
			}
			if err := a.createLobbyCharacter(false); err != nil {
				return
			}
		}
		if a.joinTokenStale(name, time.Now()) {
			// The join token lapsed while the player sat in the lobby: fetch a fresh one first (an expired session goes back to the login screen).
			a.fetchRemoteRoster(func() { a.connect(startInHub) })
			return
		}
		// A server with accounts rejects a missing or foreign token with its own reason, shown back on character select.
		authToken = a.joinTokenFor(name)
		tr, err = netplay.DialWebSocket(wsURL, nil)
		a.mode = wsURL
	default:
		if err := a.flushLocalSaves(); err != nil {
			return
		}
		if a.inLobby.Get() && a.lobbyCreating.Get() {
			if err := a.createLobbyCharacter(false); err != nil {
				return
			}
		}
		if room == "" {
			// Remote servers default to their open world; the embedded server keeps its single standalone room.
			room = localRoomTag
		}
		var tokBuf [16]byte
		if _, rerr := crand.Read(tokBuf[:]); rerr == nil {
			authToken = hex.EncodeToString(tokBuf[:])
		} else {
			authToken = fmt.Sprintf("local-%d", time.Now().UnixNano())
		}
		expectedTok := authToken
		lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
		if a.localSaves == nil {
			a.localSaves = progression.NewSaveQueue(a.localStore)
		}
		srv := server.New(lb, server.Config{
			RoomCapacity: 5,
			TickRate:     sim.DefaultTickRate,
			FillBots:     a.opts.fillBots,
			StartInHub:   startInHub,
			Store:        a.localSaves,
			GMNames:      []string{name},
			RequireAuth:  true,
			AuthVerify: func(_ string, got string) error {
				if subtle.ConstantTimeCompare([]byte(got), []byte(expectedTok)) != 1 {
					return errors.New("local session token mismatch")
				}
				return nil
			},
			HostStep: 2 * time.Millisecond,
		})
		ctx, cancel := context.WithCancel(context.Background())
		a.cancelLocal = cancel
		a.localDone = make(chan error, 1)
		go func() { a.localDone <- srv.Run(ctx) }()
		tr = lb.Dial()
		serverPeer = lb.LocalID()
		a.mode = "local-server"
	}

	if err != nil {
		a.lobbyError.Set(fmt.Sprintf("连接失败：%v", err))
		a.hud.Set(&hudViewModel{mode: fmt.Sprintf("连接失败：%v", err), skillLabels: defaultSkills})
		return
	}

	ap := a.lobbyAppearance.Get().Normalize()
	opts := client.Options{
		Room:       room,
		Name:       name,
		Class:      classIdx,
		Gender:     gender,
		Appearance: &ap,
		AuthToken:  authToken,
	}
	if a.opts.transport == nil && wsURL != "" {
		// Remember how to redial so a dropped remote session can rejoin with the same identity.
		a.reconnect.url = wsURL
		a.reconnect.serverPeer = serverPeer
		a.reconnect.opts = opts
	}
	a.startSession(tr, serverPeer, opts)
	a.hud.Set(&hudViewModel{
		mode:        zhMode(a.mode),
		className:   zhClass(clsDef),
		skillLabels: defaultSkills,
	})
}

// startSession attaches a fresh client session on tr and resets per-session view state; shared by the initial connect and reconnect attempts.
func (a *clientApp) startSession(tr netplay.Transport, serverPeer netplay.PeerID, opts client.Options) {
	a.lobbyError.Set("")
	a.lobbyNotice.Set("")
	a.connLostBanner = ""
	a.hasSnap = false
	a.seenEventID = 0
	a.lastKnownLevel = 0
	a.combatFeed = nil
	a.vfx = nil
	// A new session's wish sequence starts over; adopt it on the first profile instead of replaying it as a fresh pull.
	a.gacha.synced = false
	a.gacha.pending = false
	a.session = client.NewSession(tr, serverPeer, opts)
	a.hasLastHeroPos = false
	a.lastHeroMotion = time.Time{}
	a.autoRun.Set(false)
	a.inLobby.Set(false)
	a.actions.Reset()
	a.focusWorldRoot()
}

// refreshSavedCharacters reloads the roster: from the remote account service when logged in to a dedicated server (asynchronously), otherwise from the local store. A local List failure is surfaced in the lobby and returned, and the previous roster is kept rather than replaced by an empty one.
func (a *clientApp) refreshSavedCharacters() error {
	if a.accountsEnabled() {
		a.fetchRemoteRoster(nil)
		return nil
	}
	if a.localStore == nil {
		return nil
	}
	// Disconnect just tried to flush. Leave the previous roster intact until the writer catches up.
	if a.localSavePending.Get() {
		return errors.New(a.tr("lobby.savepending"))
	}
	list, err := a.localStore.List()
	if err != nil {
		a.lobbyError.Set(fmt.Sprintf("读取角色列表失败：%v", err))
		return err
	}
	a.applyRoster(list)
	return nil
}

// applyRoster shows list and keeps the current character selected when it is still present.
func (a *clientApp) applyRoster(list []progression.ProfileSnapshot) {
	a.savedChars.Set(&savedCharRoster{items: list})
	if !a.lobbyCreating.Get() && len(list) > 0 {
		curName := strings.TrimSpace(a.lobbyName.Get())
		matched := false
		for _, snap := range list {
			if snap.Name == curName {
				a.selectSavedCharacter(snap)
				matched = true
				break
			}
		}
		if !matched {
			a.selectSavedCharacter(list[0])
		}
	}
}

// createLobbyCharacter saves the lobby's new character: on the account service when logged in to a dedicated server (asynchronously; the roster updates when it answers), otherwise in the local store.
func (a *clientApp) createLobbyCharacter(returnToSelect bool) error {
	if a.accountsEnabled() {
		a.createRemoteCharacter(nil)
		return nil
	}
	if a.localStore == nil {
		return nil
	}
	name := strings.TrimSpace(a.lobbyName.Get())
	if name == "" {
		name = "旅行者"
		a.lobbyName.Set(name)
	}
	if err := a.flushLocalSaves(); err != nil {
		return err
	}
	// A failed Load must block creation: the store's Save upserts, so treating the error as "not found" would overwrite an existing character with a fresh Lv.1 profile.
	_, exists, err := a.localStore.Load(name)
	if err != nil {
		a.lobbyError.Set(fmt.Sprintf("读取存档失败，无法确认角色「%s」是否已存在：%v", name, err))
		return fmt.Errorf("check character %q: %w", name, err)
	}
	if exists {
		a.lobbyError.Set(fmt.Sprintf("角色「%s」已存在，请更换名称", name))
		return fmt.Errorf("character %q already exists", name)
	}
	cls := a.lobbyClass.Get() % 3
	gender := a.lobbyGender.Get() % 2
	ap := a.lobbyAppearance.Get().Normalize()

	prof, err := progression.NewProfile(a.bundle, name, cls)
	if err != nil {
		return err
	}
	prof.Name = name
	prof.Class = cls
	prof.Gender = gender
	prof.Appearance = ap
	if err := a.localStore.Save(prof.Snapshot()); err != nil {
		a.lobbyError.Set(fmt.Sprintf("保存角色失败：%v", err))
		return err
	}
	a.lobbyError.Set("")
	a.lobbyCustomizeOpen.Set(false)
	a.lobbyCloseup.Set(false)
	a.lobbyCreating.Set(false)
	a.refreshSavedCharacters()
	if returnToSelect {
		a.lobbyNotice.Set(fmt.Sprintf("已创建角色「%s」", name))
	}
	return nil
}

func (a *clientApp) startNewCharacter() {
	a.lobbyName.Set("")
	a.lobbyClass.Set(2)
	a.lobbyGender.Set(0)
	a.lobbyAppearance.Set(protocol.DefaultAppearance(2))
	a.lobbyEquipped = [protocol.EquipSlots]string{}
	a.hasLobbyEquipped = false
	a.lobbyCustomizeOpen.Set(false)
	a.lobbyCloseup.Set(false)
	a.lobbyError.Set("")
	a.lobbyNotice.Set("")
	a.lobbyCreating.Set(true)
}

func (a *clientApp) cancelNewCharacter() {
	list := a.savedChars.Get().items
	if len(list) == 0 {
		return
	}
	a.lobbyCustomizeOpen.Set(false)
	a.lobbyCloseup.Set(false)
	a.lobbyError.Set("")
	a.lobbyNotice.Set("")
	a.selectSavedCharacter(list[0])
	a.lobbyCreating.Set(false)
}

func (a *clientApp) selectSavedCharacter(snap progression.ProfileSnapshot) {
	a.lobbyName.Set(snap.Name)
	a.lobbyClass.Set(snap.Class % 3)
	a.lobbyGender.Set(snap.Gender % 2)
	a.lobbyAppearance.Set(snap.Appearance.Normalize())
	a.lobbyEquipped = snap.EquippedIDs()
	a.hasLobbyEquipped = true
	a.lobbyError.Set("")
	a.lobbyNotice.Set("")
}

// confirmWindow is how long the first press of a two-step destructive confirm stays armed.
const confirmWindow = 5 * time.Second

// confirmArm is a two-step confirm for destructive buttons: the first press arms key for confirmWindow, and a second press on the same key inside the window confirms.
type confirmArm struct {
	key   string
	until time.Time
}

// press records a press on key and reports whether it confirms an armed first press.
func (c *confirmArm) press(key string, now time.Time) bool {
	if c.armed(key, now) {
		*c = confirmArm{}
		return true
	}
	c.key, c.until = key, now.Add(confirmWindow)
	return false
}

func (c *confirmArm) armed(key string, now time.Time) bool {
	return c.key != "" && c.key == key && now.Before(c.until)
}

// pressDeleteCharacter is the 删除角色 button: the first press arms, a second press on the same character within confirmWindow deletes it.
func (a *clientApp) pressDeleteCharacter() {
	name := strings.TrimSpace(a.lobbyName.Get())
	if name == "" {
		return
	}
	if a.charDeleteArm.press(name, time.Now()) {
		a.deleteCurrentSavedCharacter()
	}
	a.charDeleteArmVer.Set(a.charDeleteArmVer.Get() + 1)
}

// deleteCharacterLabel is the 删除角色 button label; once armed it names the character a second press deletes.
func (a *clientApp) deleteCharacterLabel() string {
	_ = a.charDeleteArmVer.Get()
	name := strings.TrimSpace(a.lobbyName.Get())
	if name != "" && a.charDeleteArm.armed(name, time.Now()) {
		return "再次点击确认删除「" + name + "」"
	}
	return "删除角色"
}

func (a *clientApp) deleteCurrentSavedCharacter() {
	name := strings.TrimSpace(a.lobbyName.Get())
	if name == "" {
		return
	}
	if a.accountsEnabled() {
		a.deleteRemoteCharacter(name)
		return
	}
	if a.localStore == nil {
		return
	}
	if err := a.flushLocalSaves(); err != nil {
		return
	}
	if err := a.localStore.Delete(name); err != nil {
		a.lobbyError.Set(fmt.Sprintf("删除角色「%s」失败：%v", name, err))
		return
	}
	if err := a.refreshSavedCharacters(); err != nil {
		return
	}
	list := a.savedChars.Get().items
	if len(list) > 0 {
		a.selectSavedCharacter(list[0])
		a.lobbyNotice.Set(fmt.Sprintf("已删除角色「%s」", name))
		return
	}
	a.startNewCharacter()
	a.lobbyNotice.Set(fmt.Sprintf("已删除角色「%s」，请创建新角色", name))
}

func (a *clientApp) previewSnapshot(now time.Time) protocol.Snapshot {
	// Showcase the standing anime hero on Character Select and Character Create;
	// keep Launcher/Login/Servers/Loading pure vista.
	if a.inLobby.Get() && a.entryStage.Get() != entryChars {
		return protocol.Snapshot{Zone: protocol.ZoneHub}
	}
	cls := a.lobbyClass.Get()
	gender := a.lobbyGender.Get() % 2
	ap := a.lobbyAppearance.Get().Normalize()
	name := a.lobbyName.Get()
	var gearVis uint16
	if !a.inLobby.Get() {
		cls = a.activeClassIdx()
		gender = a.activeGender()
		ap = a.activeAppearance()
		name = a.activeHeroName()
		gearVis = a.activeGearVisual()
	} else if !a.lobbyCreating.Get() && a.hasLobbyEquipped {
		gearVis = protocol.GearVisualFromEquipped(a.lobbyEquipped, cls)
	}
	yaw := float32(0.08)
	if !a.lobbyCloseup.Get() {
		yaw = float32(0.08 + 0.16*math.Sin(now.Sub(a.startedAt).Seconds()*0.55))
	}
	return protocol.Snapshot{
		Zone: protocol.ZoneHub,
		Players: []protocol.PlayerSnapshot{
			{
				PeerID:     1,
				Name:       name,
				Class:      cls,
				Gender:     gender,
				Appearance: ap,
				GearVisual: gearVis,
				X:          0,
				Y:          0,
				Z:          0,
				Yaw:        yaw,
				HP:         100,
				MaxHP:      100,
			},
		},
	}
}

func aeloriaClassSVG(kind string) *core.SVG {
	switch kind {
	case "sword":
		return lucide.Sword()
	case "shield":
		return lucide.Shield()
	case "bow":
		return lucide.Compass()
	case "star":
		return lucide.Sparkles()
	case "sun":
		return lucide.Sun()
	case "dagger":
		return lucide.Swords()
	case "leaf":
		return lucide.Leaf()
	default:
		return lucide.Wind()
	}
}

func (a *clientApp) enterFromLobby(hub bool) {
	if a.opts.startAtLauncher {
		a.beginWorldLoading(hub)
	} else {
		a.connect(hub)
	}
}

func (a *clientApp) lobbyMessages() core.Node {
	line := func(id string, s *core.Signal[string], color core.Color) core.Node {
		return core.Show{When: func() bool { return s.Get() != "" }, Then: func(*core.Scope) core.Node {
			return core.Text{TestID: id, ContentFunc: s.Get, Style: core.Style{Color: color, FontSize: 13}}
		}}
	}
	return core.View{Style: core.Style{Gap: 3}, Children: []core.Node{line("lobby-error", a.lobbyError, aeCoral), line("lobby-notice", a.lobbyNotice, aeFoam)}}
}

func (a *clientApp) rosterSheet() core.Node {
	rows := core.Dynamic(func(*core.Scope) core.Node {
		_ = a.locale.Get()
		var list []core.Node
		for i, e := range a.savedChars.Get().items {
			id := fmt.Sprintf("lobby-saved-%d", i)
			list = append(list, core.View{TestID: "lobby-character-" + e.Name, Children: []core.Node{base.Button{TestID: id, Selected: func() bool { return e.Name == strings.TrimSpace(a.lobbyName.Get()) },
				OnPress: func(core.PressEvent) { a.selectSavedCharacter(e) },
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 14, Padding: core.All(9), BorderWidth: 1, BorderColor: aeWhite.Faded(.13), CornerRadius: 6,
					Hover: &core.Style{Background: aeWhite.Faded(.1)}, Selected: &core.Style{Background: aeFoam.Faded(.13), BorderColor: aeFoam}},
				Children: []core.Node{
					core.Image{Source: classPortraitSourceForGender(e.Class, e.Gender), ResizeMode: core.Cover, Style: core.Style{Width: core.Pt(60), Height: core.Pt(68), CornerRadius: 4}},
					core.View{Style: core.Style{Gap: 3, FlexGrow: 1, FlexShrink: core.Shrink(1)}, Children: []core.Node{
						core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 9}, Children: []core.Node{
							core.Text{Content: e.Name, Style: core.Style{Color: aePaper, FontSize: 18, FontWeight: core.FontWeightBold, FlexShrink: core.Shrink(1)}},
							core.Text{Content: fmt.Sprintf("Lv.%d", max(1, e.Level)), Style: core.Style{Color: aeBrass, FontSize: 12}},
						}},
						core.Text{TestID: id + "-class", Content: rosterClassLine(a.bundle, e.Class), Style: core.Style{Color: aeFoam, FontSize: 13}},
						core.Text{TestID: id + "-zone", Content: rosterZoneText(e.LastZone), Style: core.Style{Color: aeSoft, FontSize: 12}},
					}},
				}}}})
		}
		return core.View{TestID: "lobby-saved-roster", Style: core.Style{Gap: 8}, Children: list}
	})
	return core.View{TestID: "lobby-select-panel", Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 8}, Children: []core.Node{
		core.View{Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter}, Children: []core.Node{
			aeDisplay("选择角色", 27),
			core.Text{ContentFunc: func() string { return fmt.Sprintf("%d / %d", len(a.savedChars.Get().items), maxRosterRows) }, Style: core.Style{Color: aeFoam, FontSize: 13}},
		}},
		core.Scroll{Style: core.Style{FlexShrink: core.Shrink(1)}, Children: []core.Node{rows}},
		core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter}, Children: []core.Node{
			aeTextButton("lobby-new-char", "新角色", lucide.Plus(), a.startNewCharacter),
			base.Button{TestID: "lobby-delete-char", OnPress: func(core.PressEvent) { a.pressDeleteCharacter() }, Style: core.Style{Padding: core.All(8)},
				Children: []core.Node{core.Text{TestID: "lobby-delete-char-label", ContentFunc: a.deleteCharacterLabel, Style: core.Style{Color: aeCoral, FontSize: 13}}}},
		}},
		core.View{Style: core.Style{FlexGrow: 1}},
		a.lobbyMessages(),
		aeAction("lobby-enter-hub", func() string { return "进入世界" }, lucide.ArrowRight(), func() { a.enterFromLobby(true) }),
		aeTextButton("lobby-quick-dungeon", "直接进入副本", lucide.Swords(), func() { a.enterFromLobby(false) }),
	}}
}

func (a *clientApp) appearanceRow(title, prefix string, swatches []toonchar.ColorPreset, get func(protocol.Appearance) uint8, set func(*protocol.Appearance, uint8)) core.Node {
	nodes := []core.Node{core.Text{Content: title, Style: core.Style{Width: core.Pt(32), Color: aeSoft, FontSize: 13}}}
	for i, sw := range swatches {
		idx := uint8(i)
		nodes = append(nodes, base.Button{TestID: fmt.Sprintf("create-%s-%d", prefix, i), Label: title + sw.Name,
			Selected: func() bool { return get(a.lobbyAppearance.Get()) == idx }, OnPress: func(core.PressEvent) {
				ap := a.lobbyAppearance.Get()
				set(&ap, idx)
				a.lobbyAppearance.Set(ap.Normalize())
			},
			Style: core.Style{Width: core.Pt(32), Height: core.Pt(32), BorderWidth: 1.5, BorderColor: aeWhite.Faded(.1), CornerRadius: 18, Padding: core.All(3),
				Selected: &core.Style{BorderColor: aePaper}, Hover: &core.Style{BorderColor: aeFoam}},
			Children: []core.Node{core.View{Style: core.Style{Background: core.RGB(sw.Hex), CornerRadius: 14, FlexGrow: 1}}}})
	}
	return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4, Wrap: core.Wrap}, Children: nodes}
}

func (a *clientApp) createSheet() core.Node {
	tiles := make([]core.Node, len(aeloriaClasses))
	for i, cls := range aeloriaClasses {
		idx := uint8(i)
		def := a.bundle.ClassByIndex(idx)
		tiles[i] = base.Button{TestID: fmt.Sprintf("lobby-class-%d", i), Selected: func() bool { return a.lobbyClass.Get() == idx },
			OnPress: func(core.PressEvent) { a.lobbyClass.Set(idx) },
			Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Overflow: core.Hidden, CornerRadius: 6, BorderWidth: 1, BorderColor: aeWhite.Faded(.24),
				Background: aeWhite.Faded(.04), Selected: &core.Style{BorderColor: aeBrass, Background: aeBrass.Faded(.2)}, Hover: &core.Style{Background: aeWhite.Faded(.14)}},
			Children: []core.Node{
				core.Image{SourceFunc: func() core.ImageSource { return classPortraitSourceForGender(idx, a.lobbyGender.Get()) }, ResizeMode: core.Cover, Style: core.Style{Width: core.Pct(100), Height: core.Pt(80)}},
				core.View{Style: core.Style{Direction: core.Row, Gap: 5, Height: core.Pt(33), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, Children: []core.Node{
					aeGlyph(aeloriaClassSVG(cls.iconKind), 14, core.RGB(cls.elemHex)),
					core.Text{Content: zhRole(def.Role), Style: core.Style{Color: aeIvory, FontSize: 13, FontWeight: core.FontWeightSemibold}},
				}},
			}}
	}
	gender := func(i uint8, name string) core.Node {
		return base.Button{TestID: fmt.Sprintf("lobby-gender-%d", i), OnPress: func(core.PressEvent) { a.lobbyGender.Set(i) }, Selected: func() bool { return a.lobbyGender.Get() == i },
			Style: core.Style{Width: core.Pt(52), Height: core.Pt(36), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, CornerRadius: 5, Background: aeWhite.Faded(.08),
				Selected: &core.Style{Background: aeFoam.Faded(.2), BorderWidth: 1, BorderColor: aeFoam}},
			Children: []core.Node{core.Text{Content: name, Style: core.Style{Color: aeIvory, FontSize: 15}}}}
	}
	detail := core.Dynamic(func(*core.Scope) core.Node {
		_ = a.locale.Get()
		idx := a.lobbyClass.Get() % uint8(len(aeloriaClasses))
		c, def := aeloriaClasses[idx], a.bundle.ClassByIndex(idx)
		names := make([]string, len(def.Skills))
		for i, sk := range def.Skills {
			names[i] = zhSkill(sk)
		}
		return core.View{Style: core.Style{Gap: 7}, Children: []core.Node{
			core.View{Style: core.Style{Direction: core.Row, Gap: 10, AlignItems: core.AlignCenter}, Children: []core.Node{
				core.Text{TestID: "lobby-class-name", Content: zhClass(def), Style: core.Style{FontSize: 22, Color: aePaper, FontFamily: aeDisplayFace, FontWeight: core.FontWeightBold}},
				core.Text{Content: tr("elem." + c.elem), Style: core.Style{Color: core.RGB(c.elemHex), FontSize: 13}},
				core.View{Style: core.Style{FlexGrow: 1}},
				core.Text{Content: strings.Repeat("★", c.diff) + strings.Repeat("☆", 3-c.diff), Label: "上手难度", Style: core.Style{Color: aeBrass, FontSize: 13}},
			}},
			core.Text{Content: c.desc, Style: core.Style{Color: aeSoft, FontSize: 13, LineHeight: 19}},
			core.Text{TestID: "lobby-skills-preview", Content: strings.Join(names, "  ·  "), Style: core.Style{Color: aeFoam, FontSize: 12, LineHeight: 18}},
		}}
	})
	return core.View{TestID: "lobby-create-panel", Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 8}, Children: []core.Node{
		core.Scroll{Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1)}, Children: []core.Node{
			core.View{Style: core.Style{Gap: 11}, Children: []core.Node{
				aeDisplay("创建角色", 27),
				core.View{Style: core.Style{Direction: core.Row, Gap: 9}, Children: tiles}, detail,
				core.View{Style: core.Style{Height: core.Pt(1), Background: aeWhite.Faded(.18)}},
				core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 9}, Children: []core.Node{
					gender(0, "女"), gender(1, "男"), core.View{Style: core.Style{FlexGrow: 1}},
					aeTextButton("lobby-customize-toggle", "精细调整", lucide.SlidersHorizontal(), func() { a.lobbyCustomizeOpen.Set(true); a.lobbyCloseup.Set(true) }),
				}},
				a.appearanceRow("发色", "hair", toonchar.HairPalettes[:], func(ap protocol.Appearance) uint8 { return ap.HairColor }, func(ap *protocol.Appearance, n uint8) { ap.HairColor = n }),
				a.appearanceRow("瞳色", "eye", toonchar.EyePalettes[:], func(ap protocol.Appearance) uint8 { return ap.EyeColor }, func(ap *protocol.Appearance, n uint8) { ap.EyeColor = n }),
			}},
		}},
		a.lobbyMessages(),
		core.View{Style: core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter}, Children: []core.Node{
			base.Input{TestID: "lobby-name", Placeholder: "角色名", OnChange: a.lobbyName.Set, Value: a.lobbyName.Get, Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Height: core.Pt(44), CornerRadius: 5, Background: aePaper, Color: aeInk, Padding: core.Symmetric(0, 14), FontSize: 15}},
			aeTextButton("create-rand-name", "随机", lucide.Dices(), func() {
				a.lobbyName.Set(aeloriaRandomNameA[rand.IntN(len(aeloriaRandomNameA))] + aeloriaRandomNameB[rand.IntN(len(aeloriaRandomNameB))])
			}),
		}},
		core.View{Style: core.Style{Direction: core.Row, Gap: 12, AlignItems: core.AlignCenter}, Children: []core.Node{
			aeTextButton("lobby-save-char", "保存", lucide.Save(), func() { _ = a.createLobbyCharacter(true) }),
			core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{aeAction("lobby-enter-hub", func() string { return "创建并进入" }, lucide.ArrowRight(), func() { a.enterFromLobby(true) })}},
		}},
	}}
}

func (a *clientApp) lobbyPreviewTools() core.Node {
	return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, CornerRadius: 7, Background: aeInk.Faded(.87), Padding: core.Symmetric(0, 5)}, Children: []core.Node{
		aeTextButton("create-spin-left", "左转", lucide.RotateCcw(), func() { a.lobbyOrbitYaw -= .55 }),
		core.Dynamic(func(*core.Scope) core.Node {
			label, icon := "近景", lucide.ZoomIn()
			if a.lobbyCloseup.Get() {
				label, icon = "全身", lucide.ZoomOut()
			}
			return aeTextButton("lobby-zoom", label, icon, func() { a.lobbyCloseup.Set(!a.lobbyCloseup.Get()) })
		}),
		aeTextButton("create-spin-right", "右转", lucide.RotateCw(), func() { a.lobbyOrbitYaw += .55 }),
	}}
}

const (
	lobbyStackWidth core.Points = 700
	lobbySheetWidth core.Points = 390
)

func (a *clientApp) lobbyOverlay() core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		window := cx.Env().Window()
		portrait := window.Width < lobbyStackWidth
		root := aeFill()
		root.Direction = core.Row
		root.PaddingEnv = core.EnvAll(core.EnvSafeArea)
		stage := core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyEnd, Padding: core.Symmetric(26, 10)}
		sheet := core.Style{Width: core.Pt(lobbySheetWidth), Padding: core.Symmetric(22, 24), Background: aeInk.Faded(.94), Gap: 15}
		if window.Height < 540 {
			sheet.Padding = core.Symmetric(6, 16)
			sheet.Gap = 3
			stage.Padding = core.Symmetric(5, 4)
		}
		if portrait {
			root.Direction = core.Column
			stage.Padding = core.Symmetric(6, 4)
			sheet.Width = core.Pct(100)
			sheet.Height = core.Pct(55)
			sheet.Padding = core.Symmetric(8, 16)
			sheet.Gap = 6
		}
		return core.View{TestID: "lobby-overlay", PointerEvents: core.PointerEventsBoxNone, Style: root, Children: []core.Node{
			core.View{Style: stage, PointerEvents: core.PointerEventsBoxNone, Children: []core.Node{
				aeShade(0, aeDeepSea.Faded(.56), 0, 0, aeDeepSea.Faded(.19)),
				core.Show{When: func() bool { return !portrait && window.Height >= 540 && !a.lobbyCreating.Get() }, Then: func(*core.Scope) core.Node {
					return core.View{Style: core.Style{Position: core.Absolute, Top: core.Pt(36), Left: core.Pt(20), Gap: 5, Background: aeInk.Faded(.8), CornerRadius: 6, Padding: core.All(13)}, Children: []core.Node{
						core.Text{ContentFunc: a.lobbyName.Get, Style: core.Style{Color: aePaper, FontFamily: aeDisplayFace, FontWeight: core.FontWeightBold, FontSize: 24}},
						core.Text{TestID: "lobby-hero-level", ContentFunc: func() string { e, _ := a.selectedRosterEntry(); return fmt.Sprintf("Lv.%d", max(1, e.Level)) }, Style: core.Style{Color: aeBrass, FontSize: 14}},
						core.Text{TestID: "lobby-hero-class", ContentFunc: func() string { _ = a.locale.Get(); return rosterClassLine(a.bundle, a.lobbyClass.Get()) }, Style: core.Style{Color: aeSoft, FontSize: 13}},
						core.Text{TestID: "lobby-hero-zone", ContentFunc: func() string { _ = a.locale.Get(); e, _ := a.selectedRosterEntry(); return rosterZoneText(e.LastZone) }, Style: core.Style{Color: aeFoam, FontSize: 13}},
					}}
				}},
				a.lobbyPreviewTools(),
			}},
			core.View{Style: sheet, Children: []core.Node{
				core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 9}, Children: []core.Node{
					core.Show{When: func() bool { return a.lobbyCreating.Get() && len(a.savedChars.Get().items) > 0 }, Then: func(*core.Scope) core.Node {
						return aeTextButton("lobby-back-select", "角色列表", lucide.ArrowLeft(), a.cancelNewCharacter)
					}, Else: func(*core.Scope) core.Node {
						return aeTextButton("lobby-back-servers", "世界列表", lucide.ArrowLeft(), func() { a.lobbyCustomizeOpen.Set(false); a.lobbyCloseup.Set(false); a.entryStage.Set(entryServers) })
					}},
					core.View{Style: core.Style{FlexGrow: 1}},
					core.Text{TestID: "lobby-title", Content: "以太之境", Style: core.Style{FontFamily: aeDisplayFace, FontSize: 16, Color: aePaper, LetterSpacing: 2}},
					logoMark(30, "lobby-logo"),
				}},
				core.Show{When: a.lobbyCreating.Get, Then: func(*core.Scope) core.Node {
					return core.Show{When: a.lobbyCustomizeOpen.Get, Then: func(*core.Scope) core.Node {
						return core.Scroll{Style: core.Style{FlexShrink: core.Shrink(1)}, Children: []core.Node{a.customizePanel()}}
					}, Else: func(*core.Scope) core.Node { return a.createSheet() }}
				}, Else: func(*core.Scope) core.Node { return a.rosterSheet() }},
			}},
		}}
	})
}

// saveWarningBanner stays on the lobby while saves cannot be kept on disk or in browser storage.
func (a *clientApp) saveWarningBanner() core.Node {
	return core.Show{
		When: func() bool {
			return a.localSavePending.Get() || (a.entryStage.Get() == entryChars && a.saveWarning.Get() != "")
		},
		Then: func(*core.Scope) core.Node {
			return core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style: core.Style{
					Position:   core.Absolute,
					Top:        core.Pt(6),
					Left:       core.Pt(0),
					Right:      core.Pt(0),
					AlignItems: core.AlignCenter,
				},
				Children: []core.Node{
					core.View{
						TestID: "lobby-save-warning",
						Style: core.Style{
							Direction:    core.Row,
							AlignItems:   core.AlignCenter,
							Gap:          8,
							MaxWidth:     core.Pt(720),
							Background:   core.RGBA(0x7f1d1d, 0.88),
							BorderWidth:  1,
							BorderColor:  core.RGB(0xfca5a5),
							CornerRadius: 10,
							Padding:      core.Symmetric(6, 14),
						},
						Children: []core.Node{
							core.Icon{SVG: lucide.TriangleAlert(), Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: core.RGB(0xfde68a)}},
							core.Text{
								ContentFunc: func() string {
									if a.localSavePending.Get() {
										return a.tr("lobby.savepending")
									}
									return a.saveWarning.Get()
								},
								Style: core.Style{Color: core.RGB(0xfff1f2), FontSize: 12, FontWeight: core.FontWeightSemibold, FlexShrink: core.Shrink(1)},
							},
						},
					},
				},
			}
		},
	}
}
