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
	"github.com/nsgo-dev/game/pkg/online/netplay"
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
		"elem.冰":              "Cryo",
		"elem.风":              "Anemo",
		"elem.雷":              "Electro",
	})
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
		<-a.localDone
		a.cancelLocal = nil
		a.localDone = nil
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
		srv := server.New(lb, server.Config{
			RoomCapacity: 5,
			TickRate:     sim.DefaultTickRate,
			FillBots:     a.opts.fillBots,
			StartInHub:   startInHub,
			Store:        a.localStore,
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

func (a *clientApp) lobbyOverlay() core.Node {
	inputStyle := core.Style{
		FlexGrow:     1,
		Background:   core.RGBA(0xffffff, 0.06),
		BorderWidth:  1,
		BorderColor:  core.RGBA(0xf3d48a, 0.50),
		Color:        aeIvory,
		CornerRadius: 10,
		Padding:      core.Symmetric(8, 12),
		FontSize:     14,
	}

	noticeAndError := func() []core.Node {
		return []core.Node{
			core.Show{
				When: func() bool { return a.lobbyNotice.Get() != "" },
				Then: func(*core.Scope) core.Node {
					return core.Text{
						TestID:      "lobby-notice",
						ContentFunc: func() string { return a.lobbyNotice.Get() },
						Style:       core.Style{Color: aeGreen, FontSize: 11.5, FontWeight: core.FontWeightSemibold},
					}
				},
			},
			core.Show{
				When: func() bool { return a.lobbyError.Get() != "" },
				Then: func(*core.Scope) core.Node {
					return core.Text{
						TestID:      "lobby-error",
						ContentFunc: func() string { return a.lobbyError.Get() },
						Style:       core.Style{Color: aeCoral, FontSize: 11.5, FontWeight: core.FontWeightSemibold},
					}
				},
			},
		}
	}

	roundBack := func(testID string, onPress func()) core.Node {
		return base.Button{
			TestID:  testID,
			OnPress: func(core.PressEvent) { onPress() },
			Style: core.Style{
				Width:          core.Pt(44),
				Height:         core.Pt(44),
				CornerRadius:   22,
				Background:     core.RGBA(0x0e152c, 0.58),
				BorderWidth:    1,
				BorderColor:    core.RGBA(0xf3d48a, 0.60),
				JustifyContent: core.JustifyCenter,
				AlignItems:     core.AlignCenter,
			},
			Children: []core.Node{
				core.Icon{SVG: lucide.ChevronLeft(), Style: core.Style{Width: core.Pt(20), Height: core.Pt(20), Color: aeGoldText}},
			},
		}
	}

	// =========================================================================
	// 04 选角 (s-chars): Top Header + Left Hero Info Card + Center Gold Enter CTA + Right Roster Panel
	// =========================================================================
	characterSelectScreen := func() core.Node {
		slotRow := func(idx int) core.Node {
			return core.Show{
				When: func() bool { return idx < len(a.savedChars.Get().items) },
				Then: func(*core.Scope) core.Node {
					return base.Button{
						TestID: fmt.Sprintf("lobby-saved-%d", idx),
						OnPress: func(core.PressEvent) {
							list := a.savedChars.Get().items
							if idx < len(list) {
								a.selectSavedCharacter(list[idx])
							}
						},
						StyleFunc: func() core.Style {
							list := a.savedChars.Get().items
							active := idx < len(list) && list[idx].Name == strings.TrimSpace(a.lobbyName.Get())
							bg := core.RGBA(0xffffff, 0.05)
							border := core.RGBA(0xffffff, 0.12)
							if active {
								bg = core.RGBA(0xf3d48a, 0.16)
								border = aeGoldText
							}
							return core.Style{
								Direction:    core.Row,
								AlignItems:   core.AlignCenter,
								Gap:          12,
								Background:   bg,
								BorderWidth:  1,
								BorderColor:  border,
								CornerRadius: 14,
								Padding:      core.Symmetric(11, 13),
							}
						},
						Children: []core.Node{
							core.Image{
								SourceFunc: func() core.ImageSource {
									list := a.savedChars.Get().items
									if idx >= len(list) {
										return classPortraitSourceForGender(2, 0)
									}
									return classPortraitSourceForGender(list[idx].Class, list[idx].Gender)
								},
								Style: core.Style{
									Width:        core.Pt(48),
									Height:       core.Pt(48),
									CornerRadius: 24,
									BorderWidth:  1.8,
									BorderColor:  aeGoldText,
									Overflow:     core.Hidden,
								},
							},
							core.View{
								Style: core.Style{FlexGrow: 1, Gap: 2},
								Children: []core.Node{
									core.View{
										Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string {
													list := a.savedChars.Get().items
													if idx >= len(list) {
														return ""
													}
													return list[idx].Name
												},
												Style: core.Style{Color: aeIvory, FontSize: 15, FontWeight: core.FontWeightBold},
											},
											core.Text{
												ContentFunc: func() string {
													list := a.savedChars.Get().items
													if idx >= len(list) {
														return ""
													}
													return fmt.Sprintf("Lv.%d", max(1, list[idx].Level))
												},
												Style: core.Style{Color: aeGoldText, FontSize: 12, FontWeight: core.FontWeightBold},
											},
										},
									},
									core.Text{
										TestID: fmt.Sprintf("lobby-saved-%d-class", idx),
										ContentFunc: func() string {
											e, ok := a.rosterEntry(idx)
											if !ok {
												return ""
											}
											_ = a.locale.Get()
											return rosterClassLine(a.bundle, e.Class)
										},
										Style: core.Style{Color: aeViolet, FontSize: 11.5, FontWeight: core.FontWeightSemibold},
									},
									core.Text{
										TestID: fmt.Sprintf("lobby-saved-%d-zone", idx),
										ContentFunc: func() string {
											e, ok := a.rosterEntry(idx)
											if !ok {
												return ""
											}
											_ = a.locale.Get()
											return rosterZoneText(e.LastZone)
										},
										Style: core.Style{Color: aeMuted, FontSize: 11},
									},
								},
							},
						},
					}
				},
			}
		}

		rightPanelChildren := []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.Text{Content: "我的角色", Style: core.Style{Color: aeIvory, FontSize: 15, FontWeight: core.FontWeightBold}},
					core.Text{
						ContentFunc: func() string { return fmt.Sprintf("%d / %d", len(a.savedChars.Get().items), maxRosterRows) },
						Style:       core.Style{Color: aeMuted, FontSize: 12.5},
					},
				},
			},
			core.Scroll{
				Style: core.Style{FlexGrow: 1},
				Children: []core.Node{
					core.View{
						TestID: "lobby-saved-roster",
						Style:  core.Style{Gap: 9},
						Children: func() []core.Node {
							rows := make([]core.Node, maxRosterRows)
							for i := range rows {
								rows[i] = slotRow(i)
							}
							return rows
						}(),
					},
				},
			},
		}
		rightPanelChildren = append(rightPanelChildren, noticeAndError()...)
		rightPanelChildren = append(rightPanelChildren,
			base.Button{
				TestID:  "lobby-new-char",
				OnPress: func(core.PressEvent) { a.startNewCharacter() },
				Style: core.Style{
					Height:         core.Pt(46),
					Background:     core.RGBA(0x000000, 0),
					BorderWidth:    1,
					BorderColor:    aeGoldText,
					CornerRadius:   999,
					JustifyContent: core.JustifyCenter,
					AlignItems:     core.AlignCenter,
				},
				Children: []core.Node{
					core.Text{Content: "+  创建新角色", Style: core.Style{Color: aeGoldText, FontSize: 14, FontWeight: core.FontWeightBold}},
				},
			},
			base.Button{
				TestID:  "lobby-delete-char",
				OnPress: func(core.PressEvent) { a.pressDeleteCharacter() },
				Style: core.Style{
					Height:         core.Pt(40),
					Background:     core.RGBA(0x000000, 0),
					BorderWidth:    1,
					BorderColor:    core.RGBA(0xffffff, 0.25),
					CornerRadius:   999,
					JustifyContent: core.JustifyCenter,
					AlignItems:     core.AlignCenter,
				},
				Children: []core.Node{
					core.Text{TestID: "lobby-delete-char-label", ContentFunc: a.deleteCharacterLabel, Style: core.Style{Color: core.RGB(0xc9d2e6), FontSize: 13, FontWeight: core.FontWeightSemibold}},
				},
			},
		)

		return core.View{
			TestID:        "lobby-select-panel",
			PointerEvents: core.PointerEventsBoxNone,
			Style: core.Style{
				FlexGrow:       1,
				JustifyContent: core.JustifySpaceBetween,
				Gap:            14,
			},
			Children: []core.Node{
				// Top Header Bar
				core.View{
					Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 16},
							Children: []core.Node{
								roundBack("lobby-back-servers", func() { a.entryStage.Set(entryServers) }),
								core.View{
									Style: core.Style{
										Background:   aeHudDarkLite,
										BorderWidth:  1,
										BorderColor:  aeHudGoldBorder,
										CornerRadius: 14,
										Padding:      core.Symmetric(6, 14),
										Gap:          2,
									},
									Children: []core.Node{
										core.View{
											Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
											Children: []core.Node{
												core.Text{Content: "选择角色", Style: core.Style{Color: aeIvory, FontSize: 24, FontWeight: core.FontWeightBold}},
												core.Text{TestID: "lobby-title", Content: "艾洛利亚", Style: core.Style{Color: aeGoldText, FontSize: 13, FontWeight: core.FontWeightBold}},
											},
										},
										core.Text{
											ContentFunc: func() string {
												return a.serverLabel()
											},
											Style: core.Style{Color: aeSoft, FontSize: 11.5},
										},
									},
								},
							},
						},
						logoMark(38, "lobby-logo"),
					},
				},
				// Main 3-Zone Body: Left Hero Info Card | Center Enter Button below 3D Hero | Right Roster Panel
				core.View{
					PointerEvents: core.PointerEventsBoxNone,
					Style:         core.Style{FlexGrow: 1, Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignStretch, Gap: 16},
					Children: []core.Node{
						// Left Floating .dark-lite Hero Info Card
						core.View{
							PointerEvents: core.PointerEventsBoxNone,
							Style:         core.Style{Width: core.Pt(270), JustifyContent: core.JustifyStart, Padding: core.Edges{Top: 18}},
							Children: []core.Node{
								core.View{
									Style: core.Style{
										Background:   aeHudDarkLite,
										CornerRadius: 14,
										Padding:      core.Symmetric(16, 20),
										Gap:          6,
									},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string {
												n := strings.TrimSpace(a.lobbyName.Get())
												if n == "" {
													return "星澜"
												}
												return n
											},
											Style: core.Style{Color: aeNavyIvory, FontSize: 32, FontWeight: core.FontWeightBold},
										},
										core.Text{
											TestID: "lobby-hero-level",
											ContentFunc: func() string {
												_ = a.locale.Get()
												level := 1
												if e, ok := a.selectedRosterEntry(); ok {
													level = max(1, e.Level)
												}
												return fmt.Sprintf("Lv.%d", level)
											},
											Style: core.Style{Color: aeIvory, FontSize: 13.5, FontWeight: core.FontWeightBold},
										},
										core.Text{
											TestID: "lobby-hero-class",
											ContentFunc: func() string {
												_ = a.locale.Get()
												return rosterClassLine(a.bundle, uint8(a.lobbyClass.Get()))
											},
											Style: core.Style{Color: aeViolet, FontSize: 12.5, FontWeight: core.FontWeightSemibold},
										},
										core.View{Style: core.Style{Height: core.Pt(1), Background: core.RGBA(0xf3d48a, 0.25), Margin: core.Symmetric(4, 0)}},
										core.Text{ContentFunc: func() string { return a.tr("lobby.location") }, Style: core.Style{Color: aeMuted, FontSize: 11.5}},
										core.Text{
											TestID: "lobby-hero-zone",
											ContentFunc: func() string {
												_ = a.locale.Get()
												if e, ok := a.selectedRosterEntry(); ok {
													return rosterZoneText(e.LastZone)
												}
												return rosterZoneText("")
											},
											Style: core.Style{Color: aeIvory, FontSize: 13},
										},
									},
								},
							},
						},
						// Center bottom gold CTA positioned beneath the 3D VRM hero on pedestal
						core.View{
							PointerEvents: core.PointerEventsBoxNone,
							Style:         core.Style{FlexGrow: 1, JustifyContent: core.JustifyEnd, AlignItems: core.AlignCenter, Padding: core.Edges{Bottom: 8}, Gap: 8},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, Gap: 10},
									Children: []core.Node{
										base.Button{
											TestID: "lobby-enter-hub",
											OnPress: func(core.PressEvent) {
												if a.opts.startAtLauncher {
													a.beginWorldLoading(true)
												} else {
													a.connect(true)
												}
											},
											Style: core.Style{
												Width:          core.Pt(250),
												Height:         core.Pt(50),
												Background:     aeGold,
												CornerRadius:   999,
												JustifyContent: core.JustifyCenter,
												AlignItems:     core.AlignCenter,
											},
											Children: []core.Node{
												core.Text{Content: "进 入 游 戏", Style: core.Style{Color: aeGoldBtnText, FontSize: 17, FontWeight: core.FontWeightBold}},
											},
										},
										base.Button{
											TestID: "lobby-quick-dungeon",
											OnPress: func(core.PressEvent) {
												if a.opts.startAtLauncher {
													a.beginWorldLoading(false)
												} else {
													a.connect(false)
												}
											},
											Style: core.Style{
												Height:         core.Pt(50),
												Background:     core.RGBA(0x0e152c, 0.72),
												BorderWidth:    1,
												BorderColor:    aeHudGoldStrong,
												CornerRadius:   999,
												Padding:        core.Symmetric(0, 18),
												JustifyContent: core.JustifyCenter,
												AlignItems:     core.AlignCenter,
											},
											Children: []core.Node{
												core.Text{Content: "速通副本", Style: core.Style{Color: aeGoldText, FontSize: 13.5, FontWeight: core.FontWeightBold}},
											},
										},
									},
								},
							},
						},
						// Right Full-Height .dark Roster Panel
						core.View{
							Style: core.Style{
								Width:        core.Pt(360),
								Background:   aeHudDark,
								BorderWidth:  1,
								BorderColor:  aeHudGoldBorder,
								CornerRadius: 16,
								Padding:      core.All(18),
								Gap:          10,
							},
							Children: rightPanelChildren,
						},
					},
				},
			},
		}
	}

	// =========================================================================
	// 05 创角 (s-create): 3-Column Studio (Left Class | Center Hero + Spin | Right Details/Swatches/Name)
	// =========================================================================
	characterCreateScreen := func() core.Node {
		stepPill := func(txt string, active bool) core.Node {
			bg := core.RGBA(0x0e152c, 0.52)
			col := core.RGB(0xc9d2e6)
			if active {
				bg = core.RGBA(0x0e152c, 0.78)
				col = aeNavyIvory
			}
			return core.View{
				Style:    core.Style{Background: bg, CornerRadius: 999, Padding: core.Symmetric(5, 12)},
				Children: []core.Node{core.Text{Content: txt, Style: core.Style{Color: col, FontSize: 11.5, FontWeight: core.FontWeightSemibold}}},
			}
		}

		// One tile per playable class in data/classes.yaml; lobby-class-N selects protocol class N.
		classTiles := make([]core.Node, len(aeloriaClasses))
		for ci, cls := range aeloriaClasses {
			protoCls := uint8(ci)
			def := a.bundle.ClassByIndex(protoCls)
			classTiles[ci] = base.Button{
				TestID:   fmt.Sprintf("lobby-class-%d", ci),
				Selected: func() bool { return a.lobbyClass.Get() == protoCls },
				OnPress:  func(core.PressEvent) { a.lobbyClass.Set(protoCls) },
				StyleFunc: func() core.Style {
					sel := a.lobbyClass.Get() == protoCls
					bg := core.RGBA(0x0e152c, 0.72)
					border := core.RGBA(0xffffff, 0.14)
					if sel {
						bg = core.RGBA(0xf3d48a, 0.18)
						border = aeGoldText
					}
					return core.Style{
						FlexGrow:       1,
						FlexBasis:      core.Pt(0),
						Height:         core.Pt(84),
						Background:     bg,
						BorderWidth:    1,
						BorderColor:    border,
						CornerRadius:   10,
						JustifyContent: core.JustifyCenter,
						AlignItems:     core.AlignCenter,
						Gap:            4,
					}
				},
				Children: []core.Node{
					core.Icon{SVG: aeloriaClassSVG(cls.iconKind), Style: core.Style{Width: core.Pt(22), Height: core.Pt(22), Color: core.RGB(cls.elemHex)}},
					core.Text{Content: zhClass(def), Style: core.Style{Color: aeIvory, FontSize: 12, FontWeight: core.FontWeightSemibold}},
					core.Text{Content: zhRole(def.Role), Style: core.Style{Color: aeMuted, FontSize: 10.5}},
				},
			}
		}
		createClass := func() (aeloriaClass, data.ClassDef) {
			idx := a.lobbyClass.Get() % uint8(len(aeloriaClasses))
			return aeloriaClasses[idx], a.bundle.ClassByIndex(idx)
		}

		hairSwatches := make([]core.Node, len(aeloriaHairSwatches))
		for hi, sw := range aeloriaHairSwatches {
			idx := uint8(hi)
			hex := sw.hex
			hairSwatches[hi] = base.Button{
				TestID: fmt.Sprintf("create-hair-%d", hi),
				OnPress: func(core.PressEvent) {
					ap := a.lobbyAppearance.Get()
					ap.HairColor = idx
					a.lobbyAppearance.Set(ap.Normalize())
				},
				StyleFunc: func() core.Style {
					sel := a.lobbyAppearance.Get().HairColor == idx
					bdr := core.RGBA(0xffffff, 0.28)
					bw := core.Points(1.6)
					if sel {
						bdr = aeGoldText
						bw = 2.6
					}
					return core.Style{Width: core.Pt(34), Height: core.Pt(34), CornerRadius: 17, Background: core.RGB(hex), BorderWidth: bw, BorderColor: bdr}
				},
			}
		}

		eyeSwatches := make([]core.Node, len(aeloriaEyeSwatches))
		for ei, sw := range aeloriaEyeSwatches {
			idx := uint8(ei)
			hex := sw.hex
			eyeSwatches[ei] = base.Button{
				TestID: fmt.Sprintf("create-eye-%d", ei),
				OnPress: func(core.PressEvent) {
					ap := a.lobbyAppearance.Get()
					ap.EyeColor = idx
					a.lobbyAppearance.Set(ap.Normalize())
				},
				StyleFunc: func() core.Style {
					sel := a.lobbyAppearance.Get().EyeColor == idx
					bdr := core.RGBA(0xffffff, 0.28)
					bw := core.Points(1.6)
					if sel {
						bdr = aeGoldText
						bw = 2.6
					}
					return core.Style{Width: core.Pt(34), Height: core.Pt(34), CornerRadius: 17, Background: core.RGB(hex), BorderWidth: bw, BorderColor: bdr}
				},
			}
		}

		headerLeftBack := core.Show{
			When: func() bool { return len(a.savedChars.Get().items) > 0 },
			Then: func(*core.Scope) core.Node {
				return roundBack("lobby-back-select", func() { a.cancelNewCharacter() })
			},
			Else: func(*core.Scope) core.Node {
				return roundBack("lobby-back-servers", func() { a.entryStage.Set(entryServers) })
			},
		}

		rightColChildren := []core.Node{
			// Class Title + Element Pill
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.Text{
						TestID:      "lobby-class-name",
						ContentFunc: func() string { _, def := createClass(); return zhClass(def) },
						Style:       core.Style{Color: aeIvory, FontSize: 26, FontWeight: core.FontWeightBold},
					},
					core.View{
						StyleFunc: func() core.Style {
							c, _ := createClass()
							return core.Style{
								Direction:    core.Row,
								AlignItems:   core.AlignCenter,
								Gap:          5,
								BorderWidth:  1,
								BorderColor:  core.RGB(c.elemHex),
								CornerRadius: 999,
								Padding:      core.Symmetric(3, 10),
							}
						},
						Children: []core.Node{
							core.View{
								StyleFunc: func() core.Style {
									c, _ := createClass()
									return core.Style{Width: core.Pt(7), Height: core.Pt(7), CornerRadius: 3.5, Background: core.RGB(c.elemHex)}
								},
							},
							core.Text{
								ContentFunc: func() string { c, _ := createClass(); return c.elem + "元素" },
								StyleFunc: func() core.Style {
									c, _ := createClass()
									return core.Style{Color: core.RGB(c.elemHex), FontSize: 11.5, FontWeight: core.FontWeightBold}
								},
							},
						},
					},
				},
			},
			// Role + Difficulty Stars
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.Text{
						ContentFunc: func() string { _, def := createClass(); return zhRole(def.Role) },
						Style:       core.Style{Color: aeIvory, FontSize: 12, FontWeight: core.FontWeightSemibold},
					},
					core.Text{
						ContentFunc: func() string {
							c, _ := createClass()
							return "上手难度 " + strings.Repeat("★", c.diff) + strings.Repeat("☆", 3-c.diff)
						},
						Style: core.Style{Color: aeGoldText, FontSize: 12, FontWeight: core.FontWeightBold},
					},
				},
			},
			core.Text{
				ContentFunc: func() string { c, _ := createClass(); return c.desc },
				Style:       core.Style{Color: aeSoft, FontSize: 12, NumberOfLines: 3},
			},
			core.Text{
				TestID: "lobby-skills-preview",
				ContentFunc: func() string {
					_, def := createClass()
					names := make([]string, len(def.Skills))
					for i, sk := range def.Skills {
						names[i] = zhSkill(sk)
					}
					return strings.Join(names, "  ·  ")
				},
				Style: core.Style{Color: aeNavyIvory, FontSize: 11.5, FontWeight: core.FontWeightSemibold},
			},
			core.View{Style: core.Style{Height: core.Pt(1), Background: core.RGBA(0xf3d48a, 0.25)}},
			core.View{
				Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
				Children: []core.Node{
					core.Text{Content: "发色", Style: core.Style{Color: aeMuted, FontSize: 12}},
					core.View{
						Style: core.Style{Direction: core.Row, Gap: 6},
						Children: []core.Node{
							base.Button{
								TestID:   "lobby-gender-0",
								Selected: func() bool { return a.lobbyGender.Get()%2 == 0 },
								OnPress:  func(core.PressEvent) { a.lobbyGender.Set(0) },
								StyleFunc: func() core.Style {
									bg := core.RGBA(0xffffff, 0.06)
									bdr := core.RGBA(0xffffff, 0.14)
									if a.lobbyGender.Get()%2 == 0 {
										bg = core.RGBA(0xf3d48a, 0.20)
										bdr = aeGoldText
									}
									return core.Style{Background: bg, BorderWidth: 1, BorderColor: bdr, CornerRadius: 999, Padding: core.Symmetric(2, 9)}
								},
								Children: []core.Node{core.Text{Content: "女", Style: core.Style{Color: aeIvory, FontSize: 11, FontWeight: core.FontWeightBold}}},
							},
							base.Button{
								TestID:   "lobby-gender-1",
								Selected: func() bool { return a.lobbyGender.Get()%2 == 1 },
								OnPress:  func(core.PressEvent) { a.lobbyGender.Set(1) },
								StyleFunc: func() core.Style {
									bg := core.RGBA(0xffffff, 0.06)
									bdr := core.RGBA(0xffffff, 0.14)
									if a.lobbyGender.Get()%2 == 1 {
										bg = core.RGBA(0xf3d48a, 0.20)
										bdr = aeGoldText
									}
									return core.Style{Background: bg, BorderWidth: 1, BorderColor: bdr, CornerRadius: 999, Padding: core.Symmetric(2, 9)}
								},
								Children: []core.Node{core.Text{Content: "男", Style: core.Style{Color: aeIvory, FontSize: 11, FontWeight: core.FontWeightBold}}},
							},
							base.Button{
								TestID:   "lobby-customize-toggle",
								Selected: func() bool { return a.lobbyCustomizeOpen.Get() },
								OnPress: func(core.PressEvent) {
									next := !a.lobbyCustomizeOpen.Get()
									a.lobbyCustomizeOpen.Set(next)
									a.lobbyCloseup.Set(next)
								},
								StyleFunc: func() core.Style {
									bg := core.RGBA(0xffffff, 0.06)
									bdr := aeHudGoldStrong
									if a.lobbyCustomizeOpen.Get() {
										bg = aeGold
										bdr = aeGold
									}
									return core.Style{Background: bg, BorderWidth: 1, BorderColor: bdr, CornerRadius: 999, Padding: core.Symmetric(2, 9)}
								},
								Children: []core.Node{
									core.Text{
										Content: "精细捏脸",
										StyleFunc: func() core.Style {
											col := aeGoldText
											if a.lobbyCustomizeOpen.Get() {
												col = aeGoldBtnText
											}
											return core.Style{Color: col, FontSize: 11, FontWeight: core.FontWeightBold}
										},
									},
								},
							},
						},
					},
				},
			},
			core.View{Style: core.Style{Direction: core.Row, Gap: 9}, Children: hairSwatches},
			core.Text{Content: "瞳色", Style: core.Style{Color: aeMuted, FontSize: 12}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 9}, Children: eyeSwatches},
			core.View{Style: core.Style{FlexGrow: 1}},
			core.Text{Content: "角色名（2–8 个字）", Style: core.Style{Color: aeMuted, FontSize: 12}},
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 8},
				Children: []core.Node{
					base.Input{
						TestID:      "lobby-name",
						Value:       func() string { return a.lobbyName.Get() },
						Placeholder: "输入角色名",
						MaxLength:   protocol.MaxNameLen,
						Style:       inputStyle,
						OnChange:    func(v string) { a.lobbyName.Set(v) },
					},
					base.Button{
						TestID: "create-rand-name",
						OnPress: func(core.PressEvent) {
							nm := aeloriaRandomNameA[rand.IntN(len(aeloriaRandomNameA))] + aeloriaRandomNameB[rand.IntN(len(aeloriaRandomNameB))]
							a.lobbyName.Set(nm)
						},
						Style: core.Style{
							Width:          core.Pt(42),
							Height:         core.Pt(42),
							Background:     aeHudDark,
							BorderWidth:    1,
							BorderColor:    aeHudGoldStrong,
							CornerRadius:   10,
							JustifyContent: core.JustifyCenter,
							AlignItems:     core.AlignCenter,
						},
						Children: []core.Node{
							core.Icon{SVG: lucide.Dices(), Style: core.Style{Width: core.Pt(18), Height: core.Pt(18), Color: aeGoldText}},
						},
					},
				},
			},
		}
		rightColChildren = append(rightColChildren, noticeAndError()...)
		rightColChildren = append(rightColChildren,
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 8},
				Children: []core.Node{
					base.Button{
						TestID:  "lobby-save-char",
						OnPress: func(core.PressEvent) { _ = a.createLobbyCharacter(true) },
						Style: core.Style{
							Height:         core.Pt(46),
							Background:     core.RGBA(0x0a1024, 0.72),
							BorderWidth:    1,
							BorderColor:    aeHudGoldStrong,
							CornerRadius:   999,
							Padding:        core.Symmetric(0, 14),
							JustifyContent: core.JustifyCenter,
							AlignItems:     core.AlignCenter,
						},
						Children: []core.Node{core.Text{Content: "保存", Style: core.Style{Color: aeIvory, FontSize: 13.5, FontWeight: core.FontWeightBold}}},
					},
					base.Button{
						TestID: "lobby-enter-hub",
						OnPress: func(core.PressEvent) {
							if a.opts.startAtLauncher {
								a.beginWorldLoading(true)
							} else {
								a.connect(true)
							}
						},
						Style: core.Style{
							FlexGrow:       1,
							Height:         core.Pt(46),
							Background:     aeGold,
							CornerRadius:   999,
							JustifyContent: core.JustifyCenter,
							AlignItems:     core.AlignCenter,
						},
						Children: []core.Node{core.Text{Content: "创 建 角 色", Style: core.Style{Color: aeGoldBtnText, FontSize: 16, FontWeight: core.FontWeightBold}}},
					},
				},
			},
		)

		return core.View{
			TestID:        "lobby-create-panel",
			PointerEvents: core.PointerEventsBoxNone,
			Style: core.Style{
				FlexGrow:       1,
				JustifyContent: core.JustifySpaceBetween,
				Gap:            14,
			},
			Children: []core.Node{
				// Top Header Bar
				core.View{
					Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 16},
							Children: []core.Node{
								headerLeftBack,
								core.View{
									Style: core.Style{
										Background:   aeHudDarkLite,
										BorderWidth:  1,
										BorderColor:  aeHudGoldBorder,
										CornerRadius: 14,
										Padding:      core.Symmetric(6, 14),
										Gap:          2,
									},
									Children: []core.Node{
										core.View{
											Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
											Children: []core.Node{
												core.Text{Content: "创建角色", Style: core.Style{Color: aeIvory, FontSize: 24, FontWeight: core.FontWeightBold}},
												core.Text{TestID: "lobby-title", Content: "艾洛利亚", Style: core.Style{Color: aeGoldText, FontSize: 13, FontWeight: core.FontWeightBold}},
											},
										},
										core.Text{
											ContentFunc: func() string {
												return a.serverLabel()
											},
											Style: core.Style{Color: aeSoft, FontSize: 11.5},
										},
									},
								},
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
							Children: []core.Node{
								stepPill("1 职业", true),
								stepPill("2 外观与命名", false),
								logoMark(34, "lobby-logo"),
							},
						},
					},
				},
				// 3-Column Studio Body
				core.View{
					PointerEvents: core.PointerEventsBoxNone,
					Style:         core.Style{FlexGrow: 1, Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignStretch, Gap: 16},
					Children: []core.Node{
						// Left .dark Panel: the playable classes
						core.View{
							Style: core.Style{
								Width:        core.Pt(330),
								Background:   aeHudDark,
								BorderWidth:  1,
								BorderColor:  aeHudGoldBorder,
								CornerRadius: 16,
								Padding:      core.All(16),
								Gap:          9,
							},
							Children: []core.Node{
								core.Text{Content: "职业", Style: core.Style{Color: aeMuted, FontSize: 12}},
								core.View{Style: core.Style{Direction: core.Row, Gap: 6}, Children: classTiles},
							},
						},
						// Center: Open 3D Stage + Bottom Rotate Controls
						core.View{
							PointerEvents: core.PointerEventsBoxNone,
							Style:         core.Style{FlexGrow: 1, JustifyContent: core.JustifyEnd, AlignItems: core.AlignCenter, Padding: core.Edges{Bottom: 8}},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 14},
									Children: []core.Node{
										base.Button{
											TestID:  "create-spin-left",
											OnPress: func(core.PressEvent) { a.lobbyOrbitYaw -= 0.55 },
											Style: core.Style{
												Width: core.Pt(42), Height: core.Pt(42), CornerRadius: 21,
												Background: core.RGBA(0x0e152c, 0.58), BorderWidth: 1, BorderColor: core.RGBA(0xf3d48a, 0.60),
												JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter,
											},
											Children: []core.Node{core.Icon{SVG: lucide.RotateCcw(), Style: core.Style{Width: core.Pt(18), Height: core.Pt(18), Color: aeGoldText}}},
										},
										core.View{
											Style: core.Style{
												Background:   aeHudDark,
												BorderWidth:  1,
												BorderColor:  aeHudGoldBorder,
												CornerRadius: 999,
												Padding:      core.Symmetric(7, 20),
											},
											Children: []core.Node{
												core.Text{
													ContentFunc: func() string {
														_, def := createClass()
														return zhClass(def) + "  ·  " + zhRole(def.Role)
													},
													Style: core.Style{Color: aeIvory, FontSize: 18, FontWeight: core.FontWeightBold},
												},
											},
										},
										base.Button{
											TestID:  "create-spin-right",
											OnPress: func(core.PressEvent) { a.lobbyOrbitYaw += 0.55 },
											Style: core.Style{
												Width: core.Pt(42), Height: core.Pt(42), CornerRadius: 21,
												Background: core.RGBA(0x0e152c, 0.58), BorderWidth: 1, BorderColor: core.RGBA(0xf3d48a, 0.60),
												JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter,
											},
											Children: []core.Node{core.Icon{SVG: lucide.RotateCw(), Style: core.Style{Width: core.Pt(18), Height: core.Pt(18), Color: aeGoldText}}},
										},
									},
								},
							},
						},
						// Right .dark Panel: Class Info + Swatches + Name + Create CTA (or Fine Customize panel)
						core.Show{
							When: func() bool { return a.lobbyCustomizeOpen.Get() },
							Then: func(*core.Scope) core.Node { return a.customizePanel() },
							Else: func(*core.Scope) core.Node {
								return core.View{
									Style: core.Style{
										Width:        core.Pt(340),
										Background:   aeHudDark,
										BorderWidth:  1,
										BorderColor:  aeHudGoldBorder,
										CornerRadius: 16,
										Padding:      core.All(18),
										Gap:          9,
									},
									Children: rightColChildren,
								}
							},
						},
					},
				},
			},
		}
	}

	return core.View{
		TestID:        "lobby-overlay",
		PointerEvents: core.PointerEventsBoxNone,
		Style: core.Style{
			Position:   core.Absolute,
			Top:        core.Pt(0),
			Right:      core.Pt(0),
			Bottom:     core.Pt(0),
			Left:       core.Pt(0),
			Padding:    core.Edges{Top: 42, Left: 40, Right: 40, Bottom: 30},
			PaddingEnv: core.EnvAll(core.EnvSafeArea),
		},
		Children: []core.Node{
			core.Show{
				When: func() bool { return a.lobbyCreating.Get() },
				Then: func(*core.Scope) core.Node { return characterCreateScreen() },
				Else: func(*core.Scope) core.Node { return characterSelectScreen() },
			},
			a.saveWarningBanner(),
		},
	}
}

// saveWarningBanner stays on the lobby while saves cannot be kept on disk or in browser storage.
func (a *clientApp) saveWarningBanner() core.Node {
	return core.Show{
		When: func() bool { return a.saveWarning.Get() != "" },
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
								ContentFunc: func() string { return a.saveWarning.Get() },
								Style:       core.Style{Color: core.RGB(0xfff1f2), FontSize: 12, FontWeight: core.FontWeightSemibold, FlexShrink: core.Shrink(1)},
							},
						},
					},
				},
			}
		},
	}
}
