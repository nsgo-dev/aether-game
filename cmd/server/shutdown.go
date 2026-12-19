//go:build !js

package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/nsgo-dev/aether-game/pkg/server"
	"github.com/nsgo-dev/nsgo-game/pkg/online/gameserver"
)

// Shutdown notices broadcast to every online player.
const (
	shutdownCountdownNotice = "服务器将在 %d 秒后停机维护，角色进度会自动保存，请尽快结束当前战斗"
	shutdownNowNotice       = "服务器正在停机维护，正在保存角色进度，请稍后重新连接"
)

// drainServers is the first phase of a graceful shutdown: every server refuses new logins, /readyz turns 503 so load balancers stop sending players, and online players get a countdown notice at the start, every 10 s and each of the last 5 s, until countdown has passed or ctx ends. The caller then stops the rooms, which saves every player.
func drainServers(ctx context.Context, servers []*server.Server, health *gameserver.Health, countdown time.Duration, logger *slog.Logger) {
	for _, s := range servers {
		s.BeginDrain()
	}
	health.SetDraining(true)
	logger.Info("shutdown: refusing new logins and counting down", "event", "shutdown.drain", "countdown", countdown.String())
	broadcast := func(text string) {
		reached := 0
		for _, s := range servers {
			reached += s.BroadcastSystem(text)
		}
		logger.Info("shutdown notice", "event", "shutdown.notice", "text", text, "players", reached)
	}
	total := int((countdown + time.Second - 1) / time.Second)
	if total > 0 {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for remaining := total; remaining > 0; remaining-- {
			if remaining == total || remaining <= 5 || remaining%10 == 0 {
				broadcast(fmt.Sprintf(shutdownCountdownNotice, remaining))
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}
	broadcast(shutdownNowNotice)
}
