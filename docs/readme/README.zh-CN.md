<h1 align="center">Aether</h1>

<p align="center">
  <a href="../../README.md">English</a> |
  <strong>简体中文</strong>
</p>

<p align="center">
  <a href="../../LICENSE"><img alt="许可证" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
  <a href="https://nsgo.dev"><img alt="官网" src="https://img.shields.io/badge/%E5%AE%98%E7%BD%91-nsgo.dev-0969da"></a>
  <a href="https://nsgo.dev/sponsors/"><img alt="赞助" src="https://img.shields.io/badge/%E8%B5%9E%E5%8A%A9-nsgo.dev-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  基于 <a href="https://github.com/nsgo-dev/nsgo">NSGo</a> 与 <a href="https://github.com/nsgo-dev/nsgo-game">NSGo Game</a> 用纯 Go 编写的卡通渲染 3D 副本 MMORPG，一套代码覆盖 macOS、Windows、Linux、iOS、Android 与网页。
</p>

## 功能

- **同一套权威服务端**：单人游戏在进程内运行专用服的同一套模拟，传入 `-ws` 即连接真实服务器。
- **开放世界**：640 m × 640 m 的四地貌大陆，分布 8 座以太方尖碑、33 处野外魔物营地与 2 只世界首领。
- **动作战斗**：铁三角三职业，6 槽技能栏、3 段连击、元素反应与 18 个职业天赋（`N`）。
- **副本与团队副本**：三座 5 人副本与三位 10 人团队首领，共 4 档难度。
- **成长**：58 个任务、127 种物品、11 个锻造配方、`+0..+10` 装备强化、专业与商店。
- **MMO 社交**：公会、好友、私聊、队伍、队伍查找与 PvP 匹配、拍卖行、邮件与排行榜。
- **账号与运营**：服务端账号（每个账号最多 8 个角色）、封禁、禁言、举报与管理接口。

## 运行

在本地运行内置服务端，由 AI 队友补齐队伍：

```sh
make dev-client
```

连接本地专用服联机：在一个终端启动服务端，再在每个终端各启动一个客户端（不带 `-room` 时进入大世界分线，带上则共享同一个带标签的房间）：

```sh
make run-server
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -name Vanguard -class 0
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -room spire-01 -name Arcanist -class 2
```

用 `cd apps/client && go tool nsgo dev -- -avatar /path/to/hero.glb` 导入自定义 glTF/VRM 角色。

部署公网服务器时，用 `make build-server` 或根目录的 `Dockerfile` 构建静态二进制，并按[运维手册](../operations.md)（英文）操作。不安全的公网配置（没有账号密钥、没有 TLS 或反向代理、没有允许的来源）会直接拒绝启动。存档保存在一个 SQLite 数据库里，当前存档结构版本 71，旧数据库启动时自动迁移。

## 上手

1. 选择职业：`-class 0` 圣盾先锋（坦克）、`-class 1` 晨曦牧师（治疗）或 `-class 2` 星穹秘术师（输出）。
2. `WASD` 移动，鼠标左键或 `1` 攻击，`2`–`6` 释放技能。`Space` 跳跃与滑翔，`Shift` 冲刺闪避。
3. 在圣殿主城按 `E` 与 NPC 对话领取任务，再按 `M` 打开大地图。
4. 组好队伍走进副本传送门，或按 `H` 在大世界与副本之间切换。

键盘共有 56 个默认按键，并支持手柄与触屏。各输入方式、职业、副本与系统的完整说明见[玩家指南](../player-guide.zh-CN.md)。

## 开发

需要 Go（版本见 `go.mod`）；`go tool nsgo` 与 `go tool game` 随模块提供。

```sh
make test            # unit, loopback and WebSocket integration tests with -race
make test-headless   # headless client gameplay and 3D pixel render tests
make vet-all         # go vet for native, Linux, Windows and WebAssembly
make docs-check      # counts, flag and key tables in the docs against the code
make fuzz-protocol   # fuzz every pkg/protocol decoder
make loadtest-smoke  # real server with 24 WebSocket bots and a clean shutdown
make container-check # Docker image size, user, volume and SIGTERM checks
```

修改游戏数据、服务端参数或键位后，用 `AETHER_WRITE_DOCS=1 go test ./internal/docscheck` 重新生成文档中的生成内容。改代码前先读 [ARCHITECTURE.md](../../ARCHITECTURE.md)，协作规则见 [AGENTS.md](../../AGENTS.md)。

## 赞助

<a href="https://blacksmith.sh"><img src="../../.github/sponsors/blacksmith-powered-wob.png" alt="CI powered by Blacksmith" width="300"></a>

## 许可证

Aether 采用 [Apache License 2.0](../../LICENSE) 许可。随附的第三方资源与 Go 模块遵循各自的许可证，列在 [THIRD_PARTY_NOTICES.md](../../THIRD_PARTY_NOTICES.md) 中。
