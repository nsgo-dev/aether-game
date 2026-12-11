// Package server hosts authoritative dungeon encounter rooms over any
// gameserver.Transport (WebSocket, UDP, or in-process Loopback).
package server

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/progression"
	"github.com/nsgo-dev/aether-game/pkg/protocol"
	"github.com/nsgo-dev/aether-game/pkg/sim"
	"github.com/nsgo-dev/game/pkg/online/gameserver"
	"github.com/nsgo-dev/game/pkg/online/netplay"
)

// Config configures an authoritative Server instance.
type Config struct {
	RoomCapacity  int
	MaxRooms      int
	TickRate      int
	FillBots      bool
	StartInHub    bool
	Store         progression.Store
	Ops           *sim.LiveOpsHub
	GMNames       []string
	RequireAuth   bool
	AuthVerify    func(name, token string) error
	IdleTimeout   time.Duration
	EmptyTimeout  time.Duration
	HostStep      time.Duration
	Guard         *gameserver.Guard
	Health        *gameserver.Health
	TransportName string
	OnMatchStart  func(roomID uint64)
	OnMatchStop   func(roomID uint64)
}

// DefaultGuard enforces per-peer packet and payload limits against abuse.
func DefaultGuard() *gameserver.Guard {
	return &gameserver.Guard{
		Policy: gameserver.LimitDisconnect,
		Limits: gameserver.Limits{
			PacketsPerSecond: 240,
			BytesPerSecond:   32768,
			MaxMessageSize:   512,
		},
	}
}

type peerProfile struct {
	name       string
	class      uint8
	gender     uint8
	appearance protocol.Appearance
}

// Server manages dungeon rooms and runs one authoritative sim.World per active room.
type Server struct {
	Host  *gameserver.Host
	Rooms *gameserver.Rooms
	Ops   *sim.LiveOpsHub

	cfg          Config
	mu           sync.Mutex
	tagged       map[string]uint64
	roomTag      map[uint64]string
	stoppedEpoch map[uint64]uint64
	profiles     map[netplay.PeerID]peerProfile
	activeNames  map[string]netplay.PeerID
	peerNames    map[netplay.PeerID]string
	started      atomic.Int64
	stopped      atomic.Int64
	roomSent     atomic.Int64
	bytesIn      atomic.Uint64
	bytesOut     atomic.Uint64
}

// New constructs a Server driving transport with cfg.
func New(transport gameserver.Transport, cfg Config) *Server {
	if cfg.RoomCapacity <= 0 {
		cfg.RoomCapacity = 5
	}
	if cfg.MaxRooms <= 0 {
		cfg.MaxRooms = 64
	}
	if cfg.TickRate <= 0 {
		cfg.TickRate = sim.DefaultTickRate
	}
	if cfg.EmptyTimeout <= 0 {
		cfg.EmptyTimeout = 2 * time.Minute
	}
	guard := cfg.Guard
	if guard == nil {
		guard = DefaultGuard()
	}

	rooms := gameserver.NewRooms()
	rooms.EmptyTimeout = cfg.EmptyTimeout

	opsHub := cfg.Ops
	if opsHub == nil {
		opsHub = sim.NewLiveOpsHub()
	}
	if len(cfg.GMNames) > 0 {
		opsHub.SetGMNames(cfg.GMNames...)
	}

	s := &Server{
		Rooms:        rooms,
		Ops:          opsHub,
		cfg:          cfg,
		tagged:       make(map[string]uint64),
		roomTag:      make(map[uint64]string),
		stoppedEpoch: make(map[uint64]uint64),
		profiles:     make(map[netplay.PeerID]peerProfile),
		activeNames:  make(map[string]netplay.PeerID),
		peerNames:    make(map[netplay.PeerID]string),
	}

	runner := &gameserver.Runner{}
	if cfg.Health != nil {
		runner.Health = cfg.Health
		runner.OnOverrun = cfg.Health.OnOverrun(nil)
		cfg.Health.AddCollector(gameserver.GuardCollector(guard))
		if rep, ok := transport.(netplay.InboxReporter); ok {
			name := cfg.TransportName
			if name == "" {
				name = "aether"
			}
			cfg.Health.AddCollector(gameserver.InboxCollector(name, rep))
		}
	}

	s.Host = &gameserver.Host{
		Transport:   transport,
		Guard:       guard,
		Rooms:       rooms,
		Runner:      runner,
		IdleTimeout: cfg.IdleTimeout,
		Step:        cfg.HostStep,
		OnEvent:     s.onEvent,
		Route:       s.route,
		NewMatch:    s.newMatch,
	}
	return s
}

// Run starts the underlying gameserver.Host loop until ctx is canceled.
func (s *Server) Run(ctx context.Context) error { return s.Host.Run(ctx) }

// Metrics returns live peer, room, and byte counters.
func (s *Server) Metrics() gameserver.Metrics {
	return gameserver.Metrics{
		Peers:    len(s.Host.Transport.Peers()),
		Rooms:    len(s.Rooms.List()),
		BytesIn:  s.bytesIn.Load(),
		BytesOut: s.bytesOut.Load(),
	}
}

// SnapshotsSent reports the total number of snapshot packets sent across all rooms.
func (s *Server) SnapshotsSent() int64 { return s.roomSent.Load() }

func (s *Server) onEvent(ev netplay.PeerEvent) {
	if ev.Kind == netplay.PeerLeft || ev.Kind == netplay.PeerDropped {
		s.mu.Lock()
		delete(s.profiles, ev.Peer)
		if norm, ok := s.peerNames[ev.Peer]; ok {
			delete(s.peerNames, ev.Peer)
			if s.activeNames[norm] == ev.Peer {
				delete(s.activeNames, norm)
			}
		}
		s.mu.Unlock()
		s.pruneClosedTags()
	}
}

func (s *Server) sendReject(peer netplay.PeerID, text string) {
	raw := protocol.EncodeChat(protocol.ChatMessage{
		Sender: "反作弊与运营系统",
		Text:   text,
		System: true,
	})
	if err := sendControl(s.Host.Transport, peer, raw); err == nil {
		s.bytesOut.Add(uint64(len(raw)))
	}
}

func (s *Server) route(room *gameserver.Room, packet netplay.Packet) *gameserver.Room {
	if len(packet.Payload) == 0 {
		return nil
	}
	s.bytesIn.Add(uint64(len(packet.Payload)))

	switch packet.Payload[0] {
	case protocol.MsgJoin:
		req, err := protocol.DecodeJoin(packet.Payload)
		if err != nil {
			return nil
		}
		name := strings.TrimSpace(req.Name)
		if name == "" {
			s.sendReject(packet.From, "登录被拒绝：角色名不能为空")
			return nil
		}
		if s.cfg.RequireAuth && s.cfg.AuthVerify == nil {
			s.sendReject(packet.From, "登录被拒绝：服务器未配置账号认证校验")
			return nil
		}
		if s.cfg.AuthVerify != nil {
			if err := s.cfg.AuthVerify(name, req.AuthToken); err != nil {
				s.sendReject(packet.From, "登录被拒绝：账号凭证验证失败（"+err.Error()+"）")
				return nil
			}
		}
		if reason, banned := s.Ops.IsBanned(name); banned {
			s.sendReject(packet.From, "登录被拒绝：账号已封禁（"+reason+"）")
			return nil
		}
		if s.cfg.Store != nil {
			snap, ok, loadErr := s.cfg.Store.Load(name)
			if loadErr != nil {
				s.sendReject(packet.From, "登录被拒绝：角色存档读取失败，已阻止登录以防止覆盖存档")
				return nil
			}
			if ok {
				if _, migErr := progression.MigrateSnapshot(snap); migErr != nil {
					s.sendReject(packet.From, "登录被拒绝：角色存档版本不受支持或已损坏，已阻止登录以保护存档")
					return nil
				}
			}
		}
		norm := strings.ToLower(name)
		s.mu.Lock()
		if owner, exists := s.activeNames[norm]; exists && owner != packet.From {
			s.mu.Unlock()
			s.sendReject(packet.From, "登录被拒绝：角色名已在线，请勿重复登录")
			return nil
		}
		if prev, had := s.peerNames[packet.From]; had && prev != norm {
			if s.activeNames[prev] == packet.From {
				delete(s.activeNames, prev)
			}
		}
		s.activeNames[norm] = packet.From
		s.peerNames[packet.From] = norm
		s.profiles[packet.From] = peerProfile{
			name:       name,
			class:      req.Class,
			gender:     req.Gender % 2,
			appearance: req.Appearance.Normalize(),
		}
		s.mu.Unlock()

		joined, err := s.seatPeer(packet.From, req.Room, room)
		if err != nil {
			s.mu.Lock()
			delete(s.profiles, packet.From)
			if s.peerNames[packet.From] == norm {
				delete(s.peerNames, packet.From)
			}
			if s.activeNames[norm] == packet.From {
				delete(s.activeNames, norm)
			}
			s.mu.Unlock()
			s.sendReject(packet.From, "登录被拒绝：加入房间失败（"+err.Error()+"）")
			return nil
		}
		welcome := protocol.EncodeWelcome(protocol.Welcome{
			RoomID:      joined.ID(),
			PeerID:      packet.From,
			TickRate:    uint16(s.cfg.TickRate),
			ArenaRadius: sim.DefaultArenaRadius,
		})
		if err := sendControl(s.Host.Transport, packet.From, welcome); err == nil {
			s.bytesOut.Add(uint64(len(welcome)))
		}
		return nil

	case protocol.MsgInput:
		if _, err := protocol.DecodeInput(packet.Payload); err != nil {
			return nil
		}
		return room

	case protocol.MsgCommand:
		if _, err := protocol.DecodeCommand(packet.Payload); err != nil {
			return nil
		}
		return room

	case protocol.MsgChat:
		if _, err := protocol.DecodeChat(packet.Payload); err != nil {
			return nil
		}
		return room

	case protocol.MsgRoomList:
		list := s.roomSummaries()
		raw := protocol.EncodeRoomList(list)
		if err := sendControl(s.Host.Transport, packet.From, raw); err == nil {
			s.bytesOut.Add(uint64(len(raw)))
		}
		return nil

	default:
		return nil
	}
}

func (s *Server) seatPeer(peer netplay.PeerID, tag string, current *gameserver.Room) (*gameserver.Room, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if current != nil {
		if s.roomTag[current.ID()] == tag {
			_ = s.ensureRunningLocked(current)
			return current, nil
		}
		s.Rooms.Leave(current.ID(), peer)
	}

	var room *gameserver.Room
	var err error
	if tag != "" {
		room, err = s.joinTaggedLocked(tag, peer)
	} else {
		room, err = s.joinQuickLocked(peer)
	}
	if err != nil {
		return nil, err
	}
	if err := s.ensureRunningLocked(room); err != nil {
		return nil, err
	}
	return room, nil
}

func (s *Server) ensureRunningLocked(room *gameserver.Room) error {
	state := room.State()
	if state == gameserver.RoomWaiting {
		return room.Start()
	}
	if state == gameserver.RoomRunning {
		if stopped, ok := s.stoppedEpoch[room.ID()]; ok && stopped == room.Epoch() {
			return room.Start()
		}
	}
	return nil
}

func (s *Server) joinTaggedLocked(tag string, peer netplay.PeerID) (*gameserver.Room, error) {
	if id, ok := s.tagged[tag]; ok {
		existing, exists := s.Rooms.Get(id)
		if exists && existing.State() != gameserver.RoomEnded {
			join, err := s.Rooms.Join(id, peer)
			if err == nil {
				return join.Room, nil
			}
		} else {
			delete(s.roomTag, id)
		}
		delete(s.tagged, tag)
	}
	if s.cfg.MaxRooms > 0 && len(s.Rooms.List()) >= s.cfg.MaxRooms {
		return nil, fmt.Errorf("server room limit reached (%d)", s.cfg.MaxRooms)
	}
	room, err := s.Rooms.Create(s.cfg.RoomCapacity, false)
	if err != nil {
		return nil, err
	}
	room.SetLabel(map[string]string{"tag": tag})
	s.tagged[tag] = room.ID()
	s.roomTag[room.ID()] = tag
	join, err := s.Rooms.Join(room.ID(), peer)
	if err != nil {
		return nil, err
	}
	return join.Room, nil
}

func (s *Server) joinQuickLocked(peer netplay.PeerID) (*gameserver.Room, error) {
	for _, info := range s.Rooms.List() {
		if info.Private || info.HasPassword || info.State == gameserver.RoomEnded {
			continue
		}
		if info.Label["tag"] != "" || info.Members >= info.Capacity {
			continue
		}
		join, err := s.Rooms.Join(info.ID, peer)
		if err == nil {
			return join.Room, nil
		}
	}
	if s.cfg.MaxRooms > 0 && len(s.Rooms.List()) >= s.cfg.MaxRooms {
		return nil, fmt.Errorf("server room limit reached (%d)", s.cfg.MaxRooms)
	}
	room, err := s.Rooms.Create(s.cfg.RoomCapacity, false)
	if err != nil {
		return nil, err
	}
	join, err := s.Rooms.Join(room.ID(), peer)
	if err != nil {
		return nil, err
	}
	return join.Room, nil
}

func (s *Server) pruneClosedTags() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for tag, id := range s.tagged {
		if _, ok := s.Rooms.Get(id); !ok {
			delete(s.tagged, tag)
		}
	}
	for id := range s.roomTag {
		if _, ok := s.Rooms.Get(id); !ok {
			delete(s.roomTag, id)
		}
	}
	for id := range s.stoppedEpoch {
		if _, ok := s.Rooms.Get(id); !ok {
			delete(s.stoppedEpoch, id)
		}
	}
}

func (s *Server) roomSummaries() []protocol.RoomSummary {
	infos := s.Rooms.List()
	out := make([]protocol.RoomSummary, 0, len(infos))
	for _, info := range infos {
		if info.Private || info.State == gameserver.RoomEnded {
			continue
		}
		out = append(out, protocol.RoomSummary{
			RoomID:   info.ID,
			Tag:      info.Label["tag"],
			Members:  uint8(info.Members),
			Capacity: uint8(info.Capacity),
		})
	}
	return out
}

func (s *Server) profileFor(peer netplay.PeerID) peerProfile {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.profiles[peer]
}

func (s *Server) newMatch(room *gameserver.Room) *gameserver.Match {
	roomID := room.ID()
	epoch := room.Epoch()
	world, err := sim.NewWorld(roomID, s.cfg.TickRate)
	if err != nil {
		panic(fmt.Errorf("server: init room %d world: %w", roomID, err))
	}
	if s.cfg.Store != nil {
		world.SetStore(s.cfg.Store)
	}
	world.SetLiveOpsHub(s.Ops)
	world.SetStartInHub(s.cfg.StartInHub)
	world.SetFillBots(s.cfg.FillBots)

	s.started.Add(1)
	if s.cfg.OnMatchStart != nil {
		s.cfg.OnMatchStart(roomID)
	}

	seated := make(map[netplay.PeerID]struct{})
	active := make(map[netplay.PeerID]struct{}, s.cfg.RoomCapacity)
	hubAOI := sim.NewHubAOI(32.0, 2) // 160m world partitioned in 32m cells for large hubs
	var snapBuf []byte
	var profBuf []byte
	var aoiPlayers []protocol.PlayerSnapshot
	var fullSnap protocol.Snapshot

	return &gameserver.Match{
		Name: fmt.Sprintf("dungeon-%d", roomID),
		Rate: s.cfg.TickRate,
		Update: func(time.Duration) {
			members := room.Members()
			clear(active)
			for _, m := range members {
				active[m] = struct{}{}
				if _, exists := seated[m]; !exists {
					prof := s.profileFor(m)
					if err := world.AddPlayerWithAppearance(m, prof.name, prof.class, prof.gender, prof.appearance); err != nil {
						s.sendReject(m, "进入世界失败：角色存档加载异常，已阻止写入以保护存档")
						s.Rooms.Leave(roomID, m)
						s.mu.Lock()
						delete(s.profiles, m)
						if norm, ok := s.peerNames[m]; ok {
							delete(s.peerNames, m)
							if s.activeNames[norm] == m {
								delete(s.activeNames, norm)
							}
						}
						s.mu.Unlock()
						continue
					}
					seated[m] = struct{}{}
				}
				for {
					pkt, ok := room.Recv(m)
					if !ok {
						break
					}
					if len(pkt.Payload) == 0 {
						continue
					}
					switch pkt.Payload[0] {
					case protocol.MsgInput:
						if in, err := protocol.DecodeInput(pkt.Payload); err == nil {
							world.ApplyInput(m, in)
						}
					case protocol.MsgCommand:
						if cmd, err := protocol.DecodeCommand(pkt.Payload); err == nil {
							world.ApplyCommand(m, cmd)
						}
					case protocol.MsgChat:
						if chat, err := protocol.DecodeChat(pkt.Payload); err == nil {
							if out, ok := world.HandleChat(m, chat); ok {
								raw := protocol.EncodeChat(out)
								for _, dst := range members {
									if err := sendControl(s.Host.Transport, dst, raw); err == nil {
										s.bytesOut.Add(uint64(len(raw)))
									}
								}
							}
						}
					}
				}
			}
			for m := range seated {
				if _, ok := active[m]; !ok {
					world.RemovePlayer(m)
					delete(seated, m)
				}
			}

			world.Step()
			room.Advance()

			if updates := world.DrainProfileUpdates(); len(updates) > 0 {
				for peer, prof := range updates {
					profBuf = protocol.EncodeProfileAppend(profBuf[:0], prof)
					if err := sendControl(s.Host.Transport, peer, profBuf); err == nil {
						s.bytesOut.Add(uint64(len(profBuf)))
					}
				}
			}

			if len(members) == 0 {
				return
			}
			world.FillSnapshot(&fullSnap)
			// In large Sanctuary Hub / Overworld populations (>12 players), apply
			// netplay.GridInterest spatial AOI filtering per observer unless all peers
			// are mutually visible (in which case one shared broadcast encoding suffices).
			if fullSnap.Zone == protocol.ZoneHub && len(fullSnap.Players) > 12 {
				hubAOI.PreparePlayers(fullSnap.Players)
				if !hubAOI.AllMutuallyVisible() {
					for _, m := range members {
						peerSnap := fullSnap
						aoiPlayers = hubAOI.FilterPlayersInto(aoiPlayers[:0], m, fullSnap.Players)
						peerSnap.Players = aoiPlayers
						snapBuf = protocol.EncodeSnapshotAppend(snapBuf[:0], peerSnap)
						if err := s.Host.Transport.Send(m, netplay.ChannelUnreliable, snapBuf); err == nil {
							s.roomSent.Add(1)
							s.bytesOut.Add(uint64(len(snapBuf)))
						}
					}
					return
				}
			}
			snapBuf = protocol.EncodeSnapshotAppend(snapBuf[:0], fullSnap)
			for _, m := range members {
				if err := s.Host.Transport.Send(m, netplay.ChannelUnreliable, snapBuf); err == nil {
					s.roomSent.Add(1)
					s.bytesOut.Add(uint64(len(snapBuf)))
				}
			}
		},
		OnStop: func() {
			s.mu.Lock()
			s.stoppedEpoch[roomID] = epoch
			s.mu.Unlock()
			s.stopped.Add(1)
			if s.cfg.OnMatchStop != nil {
				s.cfg.OnMatchStop(roomID)
			}
		},
	}
}

func sendControl(tr netplay.Transport, to netplay.PeerID, payload []byte) error {
	return tr.Send(to, netplay.ChannelReliableOrdered, payload)
}
