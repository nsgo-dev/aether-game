package main

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/client"
	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/netplay"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

func (a *clientApp) disconnect() {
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
	wsURL := strings.TrimSpace(a.lobbyWS.Get())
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
		err        error
	)

	switch {
	case a.opts.transport != nil:
		tr = a.opts.transport
		serverPeer = a.opts.serverPeer
		a.mode = "custom"
	case wsURL != "":
		if a.inLobby.Get() && a.lobbyCreating.Get() {
			if err := a.createLobbyCharacter(false); err != nil {
				return
			}
		}
		tr, err = netplay.DialWebSocket(wsURL, nil)
		a.mode = wsURL
	default:
		if a.inLobby.Get() && a.lobbyCreating.Get() {
			if err := a.createLobbyCharacter(false); err != nil {
				return
			}
		}
		lb := server.NewLoopbackTransport(netplay.LoopbackConfig{})
		srv := server.New(lb, server.Config{
			RoomCapacity: 5,
			TickRate:     sim.DefaultTickRate,
			FillBots:     a.opts.fillBots,
			StartInHub:   startInHub,
			Store:        a.localStore,
			HostStep:     2 * time.Millisecond,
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

	a.lobbyError.Set("")
	a.hasSnap = false
	a.seenEventID = 0
	a.lastKnownLevel = 0
	a.combatFeed = nil
	a.vfx = nil
	ap := a.lobbyAppearance.Get().Normalize()
	a.session = client.NewSession(tr, serverPeer, client.Options{
		Room:       room,
		Name:       name,
		Class:      classIdx,
		Gender:     gender,
		Appearance: &ap,
	})
	a.inLobby.Set(false)
	a.actions.Reset()
	a.focusWorldRoot()
	a.hud.Set(&hudViewModel{
		mode:        zhMode(a.mode),
		className:   zhClass(clsDef),
		skillLabels: defaultSkills,
	})
}

func (a *clientApp) refreshSavedCharacters() {
	if a.localStore == nil {
		return
	}
	if list, err := a.localStore.List(); err == nil {
		a.savedChars.Set(&savedCharRoster{items: list})
	}
}

func (a *clientApp) createLobbyCharacter(returnToSelect bool) error {
	if a.localStore == nil {
		return nil
	}
	name := strings.TrimSpace(a.lobbyName.Get())
	if name == "" {
		name = "旅行者"
		a.lobbyName.Set(name)
	}
	if _, exists, err := a.localStore.Load(name); err == nil && exists {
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
	a.refreshSavedCharacters()
	if returnToSelect {
		a.lobbyCreating.Set(false)
		a.lobbyNotice.Set(fmt.Sprintf("已创建角色「%s」", name))
	}
	return nil
}

func (a *clientApp) startNewCharacter() {
	a.lobbyName.Set("")
	a.lobbyClass.Set(2)
	a.lobbyGender.Set(0)
	a.lobbyAppearance.Set(protocol.DefaultAppearance(2))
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
	if snap.HasAppearance {
		a.lobbyAppearance.Set(snap.Appearance.Normalize())
	} else {
		a.lobbyAppearance.Set(protocol.DefaultAppearance(snap.Class % 3))
	}
	a.lobbyError.Set("")
	a.lobbyNotice.Set("")
}

func (a *clientApp) deleteCurrentSavedCharacter() {
	if a.localStore == nil {
		return
	}
	name := strings.TrimSpace(a.lobbyName.Get())
	if name == "" {
		return
	}
	_ = a.localStore.Delete(name)
	a.refreshSavedCharacters()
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
	// Only showcase the standing hero on Character Select/Create; keep Launcher,
	// Login, Server Select, and Loading focused cleanly on the 3D floating plaza.
	if a.inLobby.Get() && a.entryStage.Get() != entryChars {
		return protocol.Snapshot{Zone: protocol.ZoneHub}
	}
	cls := a.lobbyClass.Get()
	gender := a.lobbyGender.Get() % 2
	ap := a.lobbyAppearance.Get().Normalize()
	// Gentle heroic showcase sway keeping the anime hero facing the Lobby camera (still during Face Close-Up).
	yaw := float32(0.16)
	if !a.lobbyCloseup.Get() {
		yaw = float32(0.20 + 0.32*math.Sin(now.Sub(a.startedAt).Seconds()*0.65))
	}
	return protocol.Snapshot{
		Zone: protocol.ZoneHub,
		Players: []protocol.PlayerSnapshot{
			{
				PeerID:     1,
				Name:       a.lobbyName.Get(),
				Class:      cls,
				Gender:     gender,
				Appearance: ap,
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

func (a *clientApp) lobbyOverlay() core.Node {
	inputStyle := core.Style{
		Background:   core.RGBA(0x0a1024, 0.72),
		BorderWidth:  1,
		BorderColor:  aeHudGoldBorder,
		Color:        aeIvory,
		CornerRadius: 10,
		Padding:      core.Symmetric(8, 12),
		FontSize:     13,
	}

	classBtn := func(idx uint8) core.Node {
		cls := a.bundle.ClassByIndex(idx)
		return base.Button{
			TestID: fmt.Sprintf("lobby-class-%d", idx),
			Selected: func() bool {
				return a.lobbyClass.Get() == idx
			},
			OnPress: func(core.PressEvent) {
				prev := a.lobbyClass.Get()
				a.lobbyClass.Set(idx)
				if !a.lobbyCustomizeOpen.Get() && a.lobbyAppearance.Get() == protocol.DefaultAppearance(prev) {
					a.lobbyAppearance.Set(protocol.DefaultAppearance(idx))
				}
			},
			StyleFunc: func() core.Style {
				bg := core.RGBA(0x0a1024, 0.58)
				border := core.RGBA(0xffffff, 0.14)
				if a.lobbyClass.Get() == idx {
					bg = core.RGBA(0xf3d48a, 0.16)
					border = aeGoldText
				}
				return core.Style{
					FlexGrow:     1,
					Background:   bg,
					BorderWidth:  1.1,
					BorderColor:  border,
					CornerRadius: 12,
					Padding:      core.Symmetric(10, 8),
					AlignItems:   core.AlignCenter,
					Gap:          3,
				}
			},
			Children: []core.Node{
				core.Image{
					SourceFunc: func() core.ImageSource {
						return classPortraitSourceForGender(idx, a.lobbyGender.Get())
					},
					Style: core.Style{
						Width:        core.Pt(46),
						Height:       core.Pt(46),
						CornerRadius: 23,
						BorderWidth:  1.4,
						BorderColor:  aeGoldText,
						Overflow:     core.Hidden,
					},
				},
				core.Text{
					Content: zhClass(cls),
					Style:   core.Style{Color: aeIvory, FontSize: 13, FontWeight: core.FontWeightBold},
				},
				core.Text{
					Content: zhRole(cls.Role),
					Style:   core.Style{Color: aeGoldText, FontSize: 10, FontWeight: core.FontWeightSemibold},
				},
			},
		}
	}

	brandHeader := func(subtitle string, right core.Node) core.Node {
		children := []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 11},
				Children: []core.Node{
					logoMark(44, "lobby-logo"),
					core.View{
						Style: core.Style{Gap: 2},
						Children: []core.Node{
							core.Text{
								TestID:  "lobby-title",
								Content: "艾洛利亚",
								Style:   core.Style{Color: aeIvory, FontSize: 20, FontWeight: core.FontWeightBold},
							},
							core.Text{
								ContentFunc: func() string {
									return fmt.Sprintf("%s · %s", subtitle, a.selectedServer().name)
								},
								Style: core.Style{Color: aeGoldText, FontSize: 11, FontWeight: core.FontWeightSemibold},
							},
						},
					},
				},
			},
		}
		if right != nil {
			children = append(children, right)
		}
		return core.View{
			Style:    core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
			Children: children,
		}
	}

	noticeAndError := func() []core.Node {
		return []core.Node{
			core.Show{
				When: func() bool { return a.lobbyNotice.Get() != "" },
				Then: func(*core.Scope) core.Node {
					return core.Text{
						TestID:      "lobby-notice",
						ContentFunc: func() string { return a.lobbyNotice.Get() },
						Style:       core.Style{Color: aeGreen, FontSize: 11, FontWeight: core.FontWeightSemibold},
					}
				},
			},
			core.Show{
				When: func() bool { return a.lobbyError.Get() != "" },
				Then: func(*core.Scope) core.Node {
					return core.Text{
						TestID:      "lobby-error",
						ContentFunc: func() string { return a.lobbyError.Get() },
						Style:       core.Style{Color: aeCoral, FontSize: 11, FontWeight: core.FontWeightSemibold},
					}
				},
			},
		}
	}

	characterSelectPanel := func() core.Node {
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
							bg := core.RGBA(0x0a1024, 0.56)
							border := core.RGBA(0xffffff, 0.14)
							if active {
								bg = core.RGBA(0xf3d48a, 0.16)
								border = aeGoldText
							}
							return core.Style{
								Direction:    core.Row,
								AlignItems:   core.AlignCenter,
								Gap:          10,
								Background:   bg,
								BorderWidth:  1.1,
								BorderColor:  border,
								CornerRadius: 12,
								Padding:      core.Symmetric(8, 10),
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
									Width:        core.Pt(38),
									Height:       core.Pt(38),
									CornerRadius: 19,
									BorderWidth:  1.2,
									BorderColor:  aeGoldText,
									Overflow:     core.Hidden,
								},
							},
							core.View{
								Style: core.Style{FlexGrow: 1, Gap: 2},
								Children: []core.Node{
									core.Text{
										ContentFunc: func() string {
											list := a.savedChars.Get().items
											if idx >= len(list) {
												return ""
											}
											return list[idx].Name
										},
										Style: core.Style{Color: aeIvory, FontSize: 13.5, FontWeight: core.FontWeightBold},
									},
									core.Text{
										ContentFunc: func() string {
											list := a.savedChars.Get().items
											if idx >= len(list) {
												return ""
											}
											s := list[idx]
											gTag := "女"
											if s.Gender%2 == 1 {
												gTag = "男"
											}
											cls := a.bundle.ClassByIndex(s.Class)
											return fmt.Sprintf("Lv.%d · %s · %s", max(1, s.Level), zhClass(cls), gTag)
										},
										Style: core.Style{Color: aeSoft, FontSize: 11, FontWeight: core.FontWeightSemibold},
									},
								},
							},
						},
					}
				},
			}
		}

		backServersBtn := base.Button{
			TestID: "lobby-back-servers",
			OnPress: func(core.PressEvent) {
				a.entryStage.Set(entryServers)
			},
			Style: core.Style{
				Background:   core.RGBA(0x0a1024, 0.62),
				BorderWidth:  1,
				BorderColor:  aeHudGoldStrong,
				CornerRadius: 999,
				Padding:      core.Symmetric(5, 11),
				AlignItems:   core.AlignCenter,
			},
			Children: []core.Node{
				core.Text{Content: "← 换服", Style: core.Style{Color: aeGoldText, FontSize: 11, FontWeight: core.FontWeightBold}},
			},
		}

		children := []core.Node{
			brandHeader("角色选择", backServersBtn),
			core.View{
				TestID:   "lobby-saved-roster",
				Style:    core.Style{Gap: 7},
				Children: []core.Node{slotRow(0), slotRow(1), slotRow(2), slotRow(3), slotRow(4), slotRow(5)},
			},
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 8},
				Children: []core.Node{
					base.Button{
						TestID: "lobby-new-char",
						OnPress: func(core.PressEvent) {
							a.startNewCharacter()
						},
						Style: core.Style{
							FlexGrow:     1,
							Background:   core.RGBA(0xf3d48a, 0.14),
							BorderWidth:  1,
							BorderColor:  aeHudGoldStrong,
							CornerRadius: 999,
							Padding:      core.Symmetric(8, 12),
							AlignItems:   core.AlignCenter,
						},
						Children: []core.Node{
							core.Text{Content: "+ 创建新角色", Style: core.Style{Color: aeGoldText, FontSize: 12, FontWeight: core.FontWeightBold}},
						},
					},
					base.Button{
						TestID: "lobby-delete-char",
						OnPress: func(core.PressEvent) {
							a.deleteCurrentSavedCharacter()
						},
						Style: core.Style{
							Background:   core.RGBA(0xd9534f, 0.18),
							BorderWidth:  1,
							BorderColor:  core.RGBA(0xff9b96, 0.45),
							CornerRadius: 999,
							Padding:      core.Symmetric(8, 14),
							AlignItems:   core.AlignCenter,
						},
						Children: []core.Node{
							core.Text{Content: "删除", Style: core.Style{Color: aeCoral, FontSize: 12, FontWeight: core.FontWeightSemibold}},
						},
					},
				},
			},
			base.Input{
				TestID:      "lobby-room",
				Value:       func() string { return a.lobbyRoom.Get() },
				Placeholder: "房间标签（如 spire-01）",
				MaxLength:   protocol.MaxRoomLen,
				Style:       inputStyle,
				OnChange:    func(v string) { a.lobbyRoom.Set(v) },
			},
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 6},
				Children: []core.Node{
					base.Button{
						OnPress: func(core.PressEvent) { a.lobbyRoom.Set("windrise-01") },
						Style:   core.Style{FlexGrow: 1, Background: core.RGBA(0x0a1024, 0.60), BorderWidth: 1, BorderColor: core.RGBA(0xf3d48a, 0.24), CornerRadius: 999, Padding: core.Symmetric(4, 6), AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{Content: "风鸣主城", Style: core.Style{Color: aeSoft, FontSize: 10.5, FontWeight: core.FontWeightSemibold}},
						},
					},
					base.Button{
						OnPress: func(core.PressEvent) { a.lobbyRoom.Set("spire-01") },
						Style:   core.Style{FlexGrow: 1, Background: core.RGBA(0x0a1024, 0.60), BorderWidth: 1, BorderColor: core.RGBA(0xf3d48a, 0.24), CornerRadius: 999, Padding: core.Symmetric(4, 6), AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{Content: "尖塔开荒", Style: core.Style{Color: aeGoldText, FontSize: 10.5, FontWeight: core.FontWeightSemibold}},
						},
					},
					base.Button{
						OnPress: func(core.PressEvent) { a.lobbyRoom.Set("mythic-01") },
						Style:   core.Style{FlexGrow: 1, Background: core.RGBA(0x0a1024, 0.60), BorderWidth: 1, BorderColor: core.RGBA(0xf3d48a, 0.24), CornerRadius: 999, Padding: core.Symmetric(4, 6), AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.Text{Content: "史诗秘境", Style: core.Style{Color: aeCoral, FontSize: 10.5, FontWeight: core.FontWeightSemibold}},
						},
					},
				},
			},
			base.Input{
				TestID:      "lobby-ws",
				Value:       func() string { return a.lobbyWS.Get() },
				Placeholder: "本地权威服（或填写 ws://host:8443）",
				Style:       inputStyle,
				OnChange:    func(v string) { a.lobbyWS.Set(v) },
			},
		}
		children = append(children, noticeAndError()...)
		children = append(children, core.View{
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
						FlexGrow:     1,
						Background:   aeGold,
						CornerRadius: 999,
						Padding:      core.Symmetric(11, 14),
						AlignItems:   core.AlignCenter,
					},
					Children: []core.Node{
						core.Text{Content: "进入圣殿主城", Style: core.Style{Color: aeGoldBtnText, FontSize: 13.5, FontWeight: core.FontWeightBold}},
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
						FlexGrow:     1,
						Background:   core.RGBA(0x0a1024, 0.68),
						BorderWidth:  1,
						BorderColor:  aeHudGoldStrong,
						CornerRadius: 999,
						Padding:      core.Symmetric(11, 14),
						AlignItems:   core.AlignCenter,
					},
					Children: []core.Node{
						core.Text{Content: "速通副本", Style: core.Style{Color: aeIvory, FontSize: 13, FontWeight: core.FontWeightSemibold}},
					},
				},
			},
		})
		return core.View{
			TestID: "lobby-select-panel",
			Style: core.Style{
				Width:        core.Pt(380),
				Background:   aeHudDark,
				BorderWidth:  1,
				BorderColor:  aeHudGoldBorder,
				CornerRadius: 16,
				Padding:      core.All(18),
				Gap:          11,
			},
			Children: children,
		}
	}

	characterCreatePanel := func() core.Node {
		headerRight := core.Show{
			When: func() bool { return len(a.savedChars.Get().items) > 0 },
			Then: func(*core.Scope) core.Node {
				return base.Button{
					TestID: "lobby-back-select",
					OnPress: func(core.PressEvent) {
						a.cancelNewCharacter()
					},
					Style: core.Style{
						Background:   core.RGBA(0x0a1024, 0.62),
						BorderWidth:  1,
						BorderColor:  aeHudGoldStrong,
						CornerRadius: 999,
						Padding:      core.Symmetric(5, 11),
					},
					Children: []core.Node{
						core.Text{Content: "← 返回列表", Style: core.Style{Color: aeGoldText, FontSize: 11, FontWeight: core.FontWeightBold}},
					},
				}
			},
			Else: func(*core.Scope) core.Node {
				return base.Button{
					TestID: "lobby-back-servers",
					OnPress: func(core.PressEvent) {
						a.entryStage.Set(entryServers)
					},
					Style: core.Style{
						Background:   core.RGBA(0x0a1024, 0.62),
						BorderWidth:  1,
						BorderColor:  aeHudGoldStrong,
						CornerRadius: 999,
						Padding:      core.Symmetric(5, 11),
					},
					Children: []core.Node{
						core.Text{Content: "← 换服", Style: core.Style{Color: aeGoldText, FontSize: 11, FontWeight: core.FontWeightBold}},
					},
				}
			},
		}

		children := []core.Node{
			brandHeader("创建新角色", headerRight),
			// Gender Selector + Face Customization toggle (unified Aeloria gold-selected .opt pills)
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 8},
				Children: []core.Node{
					base.Button{
						TestID:   "lobby-gender-0",
						Selected: func() bool { return a.lobbyGender.Get()%2 == 0 },
						OnPress:  func(core.PressEvent) { a.lobbyGender.Set(0) },
						StyleFunc: func() core.Style {
							bg := core.RGBA(0x0a1024, 0.58)
							border := core.RGBA(0xffffff, 0.14)
							if a.lobbyGender.Get()%2 == 0 {
								bg = core.RGBA(0xf3d48a, 0.18)
								border = aeGoldText
							}
							return core.Style{
								FlexGrow:     1,
								Background:   bg,
								BorderWidth:  1.1,
								BorderColor:  border,
								CornerRadius: 999,
								Padding:      core.Symmetric(7, 10),
								AlignItems:   core.AlignCenter,
							}
						},
						Children: []core.Node{
							core.Text{
								Content: "女性角色",
								StyleFunc: func() core.Style {
									col := aeSoft
									if a.lobbyGender.Get()%2 == 0 {
										col = aeGoldText
									}
									return core.Style{Color: col, FontSize: 12, FontWeight: core.FontWeightBold}
								},
							},
						},
					},
					base.Button{
						TestID:   "lobby-gender-1",
						Selected: func() bool { return a.lobbyGender.Get()%2 == 1 },
						OnPress:  func(core.PressEvent) { a.lobbyGender.Set(1) },
						StyleFunc: func() core.Style {
							bg := core.RGBA(0x0a1024, 0.58)
							border := core.RGBA(0xffffff, 0.14)
							if a.lobbyGender.Get()%2 == 1 {
								bg = core.RGBA(0xf3d48a, 0.18)
								border = aeGoldText
							}
							return core.Style{
								FlexGrow:     1,
								Background:   bg,
								BorderWidth:  1.1,
								BorderColor:  border,
								CornerRadius: 999,
								Padding:      core.Symmetric(7, 10),
								AlignItems:   core.AlignCenter,
							}
						},
						Children: []core.Node{
							core.Text{
								Content: "男性角色",
								StyleFunc: func() core.Style {
									col := aeSoft
									if a.lobbyGender.Get()%2 == 1 {
										col = aeGoldText
									}
									return core.Style{Color: col, FontSize: 12, FontWeight: core.FontWeightBold}
								},
							},
						},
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
							bg := core.RGBA(0x0a1024, 0.58)
							border := aeHudGoldStrong
							if a.lobbyCustomizeOpen.Get() {
								bg = aeGold
								border = aeGold
							}
							return core.Style{
								FlexGrow:     1,
								Background:   bg,
								BorderWidth:  1.1,
								BorderColor:  border,
								CornerRadius: 999,
								Padding:      core.Symmetric(7, 10),
								AlignItems:   core.AlignCenter,
							}
						},
						Children: []core.Node{
							core.Text{
								Content: "捏脸定制",
								StyleFunc: func() core.Style {
									col := aeGoldText
									if a.lobbyCustomizeOpen.Get() {
										col = aeGoldBtnText
									}
									return core.Style{Color: col, FontSize: 12, FontWeight: core.FontWeightBold}
								},
							},
						},
					},
				},
			},
			core.View{
				Style:    core.Style{Direction: core.Row, Gap: 8},
				Children: []core.Node{classBtn(0), classBtn(1), classBtn(2)},
			},
			core.View{
				Style: core.Style{
					Background:   core.RGBA(0x0a1024, 0.58),
					BorderWidth:  1,
					BorderColor:  core.RGBA(0xf3d48a, 0.22),
					CornerRadius: 10,
					Padding:      core.Symmetric(8, 12),
				},
				Children: []core.Node{
					core.Text{
						TestID: "lobby-skills-preview",
						ContentFunc: func() string {
							cls := a.bundle.ClassByIndex(a.lobbyClass.Get())
							parts := make([]string, len(cls.Skills))
							for i, sk := range cls.Skills {
								parts[i] = fmt.Sprintf("%d %s", i+1, zhSkill(sk))
							}
							return strings.Join(parts, "  ·  ")
						},
						Style: core.Style{Color: aeSoft, FontSize: 11, FontWeight: core.FontWeightSemibold},
					},
				},
			},
			base.Input{
				TestID:      "lobby-name",
				Value:       func() string { return a.lobbyName.Get() },
				Placeholder: "请输入角色名称",
				MaxLength:   protocol.MaxNameLen,
				Style:       inputStyle,
				OnChange:    func(v string) { a.lobbyName.Set(v) },
			},
		}
		children = append(children, noticeAndError()...)
		children = append(children, core.View{
			Style: core.Style{Direction: core.Row, Gap: 10},
			Children: []core.Node{
				base.Button{
					TestID: "lobby-save-char",
					OnPress: func(core.PressEvent) {
						_ = a.createLobbyCharacter(true)
					},
					Style: core.Style{
						FlexGrow:     1,
						Background:   core.RGBA(0x0a1024, 0.68),
						BorderWidth:  1,
						BorderColor:  aeHudGoldStrong,
						CornerRadius: 999,
						Padding:      core.Symmetric(11, 14),
						AlignItems:   core.AlignCenter,
					},
					Children: []core.Node{
						core.Text{Content: "创建并保存", Style: core.Style{Color: aeIvory, FontSize: 13, FontWeight: core.FontWeightSemibold}},
					},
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
						FlexGrow:     1,
						Background:   aeGold,
						CornerRadius: 999,
						Padding:      core.Symmetric(11, 14),
						AlignItems:   core.AlignCenter,
					},
					Children: []core.Node{
						core.Text{Content: "创建并进入", Style: core.Style{Color: aeGoldBtnText, FontSize: 13.5, FontWeight: core.FontWeightBold}},
					},
				},
			},
		})
		return core.View{
			TestID: "lobby-create-panel",
			Style: core.Style{
				Width:        core.Pt(380),
				Background:   aeHudDark,
				BorderWidth:  1,
				BorderColor:  aeHudGoldBorder,
				CornerRadius: 16,
				Padding:      core.All(18),
				Gap:          11,
			},
			Children: children,
		}
	}

	return core.View{
		TestID:        "lobby-overlay",
		PointerEvents: core.PointerEventsBoxNone,
		Style: core.Style{
			Position:       core.Absolute,
			Top:            core.Pt(0),
			Right:          core.Pt(0),
			Bottom:         core.Pt(0),
			Left:           core.Pt(0),
			Padding:        core.All(28),
			PaddingEnv:     core.EnvAll(core.EnvSafeArea),
			Direction:      core.Row,
			JustifyContent: core.JustifySpaceBetween,
			AlignItems:     core.AlignCenter,
		},
		Children: []core.Node{
			core.Show{
				When: func() bool { return a.lobbyCreating.Get() },
				Then: func(*core.Scope) core.Node { return characterCreatePanel() },
				Else: func(*core.Scope) core.Node { return characterSelectPanel() },
			},
			core.Show{
				When: func() bool { return a.lobbyCreating.Get() && a.lobbyCustomizeOpen.Get() },
				Then: func(*core.Scope) core.Node { return a.customizePanel() },
			},
		},
	}
}
