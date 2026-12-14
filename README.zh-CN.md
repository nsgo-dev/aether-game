# Aether

基于 [NSGo](https://github.com/nsgo-dev/nsgo) 与 [NSGo Game](https://github.com/nsgo-dev/game) 构建的纯 Go 卡通渲染 3D 副本 MMORPG Monorepo，一套代码覆盖 macOS、Windows、Linux、iOS、Android 与 WebAssembly。

## 当前垂直切片能力

- **单机与联机同源权威架构**：不传 `-ws` 时，客户端自动在进程内通过 `netplay` Loopback 拉起同一套 `pkg/server` + `pkg/sim` 权威服；传入 `-ws` 即可直连独立专用服。
- **大世界分线与按队伍独立的副本实例**：专用服默认开启 `-hub`，玩家快速加入人数上限为 `-hub-size`（默认 50）的大世界分线，每个副本或团队副本都在独立的实例房间里运行（人数上限 `-instance-size`，默认 10）。走进副本传送门会把整个队伍转移到新实例，离开时回到大世界分线。带标签的房间（`-room <标签>`）仍是独立房间，整房一起在大世界与副本之间切换。
- **动作战斗 × 铁三角 MMO 6 槽技能系统（18 个 YAML 驱动技能、3 段连击、AoE 与奥义爆发）**：
  - **圣盾先锋（坦克，`-class 0`）**：`圣盾猛击`（3 段连击）、`怒吼嘲讽`、`圣佑壁垒`、`破法重击`（打断）、`风陨震击`（风元素 AoE）、`苍穹圣域`（100 充能火属性奥义爆发 + 全队护盾）
  - **晨曦牧师（治疗，`-class 1`）**：`圣光矢`（3 段连击）、`神圣愈合`、`净化脉冲`（驱散）、`圣域庇护`、`圣泉绽放`（冰元素范围群疗 + 寒霜伤害）、`星辉降临`（100 充能风元素大招群疗 + 全驱散）
  - **星穹秘术师（输出，`-class 2`）**：`奥术飞弹`（3 段连击）、`炽阳灼烧`、`法术反制`（打断）、`星辰坠落`、`雷霆新星`（雷元素 AoE）、`天星陨落`（100 充能必暴火陨石爆发）
  - **技能书与强化面板（`V` 键）**：消耗金币与以太碎片将任意技能从 `Lv.1` 升至 `Lv.5`（每级 `+12%` 效果），6 槽技能栏实时显示元素能量（`0..100`）与 3 段连击进度。
- **640 m × 640 m 四生态大世界与大地图（`M` 键）**：8×8 分块地形 + 着色器四地貌混合，贯通 **风起草原与晨曦港主城**、**龙脊雪原**、**琥珀峡谷** 与 **翡翠湖泽（大湖与沉没神庙）**；分布 **8 座以太方尖碑/传送锚点**、**16 个宝箱**、**12 颗灵种（每颗永久 `+10` 体力上限）**、**6 处风场**、**16 个采集点** 及 **33 处野外魔物营地 + 2 只世界首领**，以及 **五座带围墙的异域风景区**（烟雨水巷、千灯山寺、松雪谷、日轮古城、蓝穹湾），屋顶、桥梁与水巷栈道均可行走。`M` 打开等高线大陆地图，支持拖拽平移、滚轮缩放（0.8×–3.0×）、区域迷雾、点击传送、风景区快速传送与自定义追踪标点（同步显示在顶部罗盘）。
- **元素反应、暴击与 3D 飘字**：技能附着火/冰/雷/风元素，触发 **蒸爆**、**闪燃**、**脆雷（破防易伤）** 与 **风散** 反应，配合暴击与 3D 坐标投影的伤害/治疗飘字。
- **副本、团队副本与四档难度**：
  - **三座 5 人副本 + 三位 10 人团队首领（`data/encounters.yaml`）**：`以太尖塔`（以太守卫）、`霜塔圣殿`（冰霜君主）、`苍穹圣殿`（天穹裁决者），以及星穹深渊圣殿团队副本（深渊守门者·墨洛克、霜焰双子、蚀星主宰·阿斯特拉）。每位首领都有专属招牌技能，第 2 阶段技能轮换由数据驱动的机制原语组成（点名圈、打断读条、分摊、坦克重击、月环、爆炸法球、召唤小怪）。
  - **四档难度**：普通（1.0× 血量）、英雄（1.5×）、史诗（2.2×）与史诗秘境（2.8× 血量，含钥石层数与轮换词缀），奖励倍率随难度提升。
  - **18 个职业天赋（`N` 键）**：每个职业 6 个可投点天赋，分属 2 条专精分支（每级获得 1 点天赋点，支持一键重置）。
  - **装备强化（`+0..+10`）、快捷药剂（`Q` / `7`）与行商商店**：共 127 种物品（`data/items.yaml`）与 11 个锻造配方（`data/recipes.yaml`）；消耗金币与以太碎片强化装备槽位，在行商·莉奥拉处购买药剂与装备，战斗中一键喝药。
  - **58 个任务**：主线、支线（含横跨龙脊雪原、琥珀峡谷与翡翠湖泽的三段大陆远征任务链）、日常与周常委托（含星穹深渊圣殿团队周常）及世界悬赏。
  - **Yarn Spinner 分支 NPC 对话（`E` 键）**：共 10 位 NPC，主城六位（铸星工匠、星谕使者、行商、副本向导、职业导师、圣殿巡逻队长），四个地貌前哨各有一位任务官，基于 `pkg/dialogue.Runner`（`data/npc.yarn`）驱动。
- **MMO 社交层**：所有房间共享的服务端 `SocialHub` 提供在线状态、公会（职阶、天赋、商店、公会频道）、好友（申请、赠礼、黑名单）、私聊、跨房间队伍查找与 PvP 匹配、排行榜、上架物品托管至售出或退回的拍卖行，以及能把信件送达任意房间或离线角色的邮件投递。运营功能（公告、举报、持久化的封禁与禁言、反作弊告警）由 `LiveOpsHub` 与需要令牌的 `/admin/*` HTTP 接口提供。
- **账号系统**：`pkg/auth` 实现账号注册与登录（bcrypt 密码哈希、HMAC 签名会话令牌、按 IP 限流并支持可信反向代理、每个账号最多 8 个角色），并签发游戏服校验的入场令牌。连接专用服时客户端显示登录界面；`-auth-url` 可覆盖账号接口地址（默认是服务器主机的 8445 端口），`-auth-token` 可用预先签发的令牌直接进入。
- **完整图形化中文 MMO 界面**：雷达小地图 + 大地图（`M`）、角色与装备（`C`）、48 格背包/强化/锻造（`B`）、任务日志（`L`）、DPS/HPS 统计（`P`）、好友（`O`）、队伍（`[`）、公会（`]`）、拍卖行（`Y`）、队伍查找器（`I`）、专业工坊（`K`），支持斜杠命令的聊天频道（`/roll`、`/ready`、`/help`、`/friend add`）、服务端房间列表（`MsgRoomList`）、覆盖所有战斗事件的程序化音效与无缝循环的主城/副本/首领 BGM（`pkg/sfx`；副本首领进入战斗时客户端切换到首领战曲）、默认最大化启动、星翼徽章 Logo 与本地自动存档。
- **卡通渲染管线 + 手绘美术与自定义 `.glb` 角色**：实时 **3×3 PCF 太阳方向阴影**、空气透视雾、草木顶点风摆、内嵌天空全景、草地/石砖/屋瓦/木构贴图、职业立绘、副本横幅与背包图（`apps/client/assets/art/`），手绘物品与技能图标及地形、建筑、植被贴图在登录后下载（`apps/client/resources/zones/`），下载完成前物品与技能图标由 Go 代码绘制为矢量图（`apps/client/icons_gen.go`）、半分辨率泛光 + FXAA 后处理（`PostStack3D`，SSAO 关闭）、6 部件 16 骨骼二次元角色（`pkg/toonchar`）配合 `anim3d.SpringBones` 发丝/披风物理、支持 **`-avatar <model.glb>`** 导入自定义 glTF/VRM 角色、左键普攻 + 命中震屏 + 12 粒子元素迸发与首领阶段/元素反应横幅。
- **无头联机压测 CLI**：`cmd/loadtest` 通过 WebSocket 模拟多房间并发玩家。

## 快速开始

### 单人直接启动（内置权威服 + AI 铁三角队友）

```sh
make dev-client
```

基础操作（各输入设备、职业、副本与系统的完整说明见[玩家指南](docs/player-guide.zh-CN.md)）：
- 鼠标：左键轻点普通攻击，左键拖拽旋转与俯仰镜头，滚轮缩放。移动会打断当前读条。
- `1`–`6`（或点击 6 槽技能栏）：`1`/左键 3 段连击、`2`–`4` 核心技能、`5` 秘法战技 AoE、`6` 100 充能奥义爆发。`Space` 跳跃，空中再按展开滑翔翼（风场内可乘上升气流）；`Shift` 为带无敌帧的闪避冲刺。
- 导入自定义角色：`cd apps/client && go tool nsgo dev -- -avatar /path/to/hero.glb`
- 手柄（标准布局）：左摇杆移动、右摇杆镜头、`X`/方块普攻、`LB` `RB` `LT` `RT` 释放 2–5 号技能、按下右摇杆释放 6 号技能、`A` 跳跃、`B` 闪避、`Y` 交互、十字键喝药 / 切换目标 / 拾取、`Start` 菜单、`Back` 地图。
- 触屏（iOS、Android、移动端网页）：左侧浮动摇杆移动，右侧为普攻 / 跳跃 / 闪避 / 交互 / 2–6 号技能 / 药水 / 目标按钮，单指在场景上拖动旋转镜头。触屏按钮在第一次触摸时出现，使用键盘或手柄后自动隐藏。
- 存档：原生客户端把角色存在系统配置目录下的 SQLite 中，网页版存在浏览器本地存储中；两者都无法打开时，大厅会提示进度只保存在内存里。

键盘共有 56 个默认按键，每个按键只对应一个操作；除移动、选目标、跳跃、闪避、聊天与 `Esc` 外都可以在 UI 插件面板中改键。下表由 `apps/client/ui_addons.go` 生成：

<details>
<summary>默认键位</summary>

<!-- generated:keys begin (internal/docscheck) -->
| 按键 | 操作 | 可改键 |
|---|---|---|
| `A` / `←` | 左移 | 否 |
| `D` / `→` | 右移 | 否 |
| `W` / `↑` | 前进 | 否 |
| `S` / `↓` | 后退 | 否 |
| `Tab` | 切换目标 | 否 |
| `F1` | 选择队友 1 | 否 |
| `F2` | 选择队友 2 | 否 |
| `F3` | 选择队友 3 | 否 |
| `Space` | 跳跃 / 滑翔 | 否 |
| `Shift` | 冲刺闪避 | 否 |
| `Enter` | 聊天 | 否 |
| `Esc` | 取消 / 菜单 | 否 |
| `1` | 技能槽 1（普攻连招） | 是 |
| `2` | 技能槽 2（核心战技） | 是 |
| `3` | 技能槽 3（护盾/减伤） | 是 |
| `4` | 技能槽 4（打断/控制） | 是 |
| `5` | 技能槽 5（秘法战技） | 是 |
| `6` | 技能槽 6（奥义爆发） | 是 |
| `Q` | 生命药水 | 是 |
| `7` | 法力药水 | 是 |
| `R` | 重新挑战副本 | 是 |
| `Z` | 召唤 / 收起坐骑 | 是 |
| `E` | 互动 / 对话 / 采集 | 是 |
| `F` | 拾取战利品 | 是 |
| `G` | 飞行 / 降落切换 | 是 |
| `X` | 飞行下降（按住） | 是 |
| `` ` `` | 自动奔跑 | 是 |
| `/` | 步行 / 奔跑切换 | 是 |
| `T` | 传送锚点 | 是 |
| `8` | 一键换上更好装备 | 是 |
| `9` | 快速锻造 | 是 |
| `H` | 主城 / 副本切换 | 是 |
| `J` | 切换副本区域 | 是 |
| `.` | 设为 / 清除焦点目标 | 是 |
| `C` | 角色面板 | 是 |
| `B` | 背包与强化 | 是 |
| `V` | 技能书 | 是 |
| `N` | 天赋 | 是 |
| `L` | 任务日志 | 是 |
| `M` | 世界大地图 | 是 |
| `P` | 伤害统计 | 是 |
| `,` | 战斗记录 | 是 |
| `O` | 好友 | 是 |
| `[` | 队伍 | 是 |
| `]` | 公会 | 是 |
| `Y` | 拍卖行 | 是 |
| `I` | 队伍查找器 | 是 |
| `U` | 商城 | 是 |
| `K` | 专业工坊 | 是 |
| `F4` | 伙伴与召唤中心 | 是 |
| `F5` | 成就与称号殿堂 | 是 |
| `F6` | 活动与赛季中心 | 是 |
| `F7` | UI 插件与快捷键 | 是 |
| `F8` | 运营与安全中心 | 是 |
| `F9` | 荣耀殿堂（PvP/声望/庄园/排行/图鉴） | 是 |
| `F10` | 帮助与指南 | 是 |
<!-- generated:keys end -->

</details>

### 多人联机（连接本机专用服）

终端 1 在本机回环地址上启动不带账号的权威服：

```sh
make run-server
```

终端 2+ 启动客户端（不带 `-room` 进入大世界分线，带 `-room` 进入同一个标签房间）：

```sh
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -name Vanguard -class 0
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -name Cleric -class 1
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -room spire-01 -name Arcanist -class 2
```

## 部署专用服

`cmd/server` 是单个静态二进制（`make build-server`，`CGO_ENABLED=0`）。不安全的公网配置会直接拒绝启动：非回环的 `-ws`、`-udp` 或 `-auth-addr` 必须设置 `-auth-secret`（或仅供开发的 `-allow-anonymous`），`-gm-users` 需要 `-auth-secret`，公网且带账号的 `-ws` 需要 `-allowed-origins`，非回环的 `-metrics` 需要 `-admin-token`，非回环的 WebSocket、账号接口或 metrics 监听必须配置 TLS（`-tls-cert`/`-tls-key`）或声明 `-behind-proxy`。收到 `SIGTERM` 或 `SIGINT` 时，服务端停止接受登录，向在线玩家广播 `-shutdown-countdown` 倒计时，随后停止房间、写完所有存档再退出。

存档写入 `<save-dir>/aether.db`（纯 Go SQLite，WAL 模式），`-db` 可指定其他 SQLite 路径。`pkg/progression` 能识别 `postgres://` DSN，但官方二进制没有注册 PostgreSQL 驱动，使用这类 DSN 会启动失败。两者都为空时存档只在内存中。当前存档结构版本 71，启动时会把旧数据库逐级迁移上来。

### 监听端口与参数

`aether-server` 的全部参数如下（此表由 `aether-server -h` 生成，与 `cmd/server/main.go` 的参数定义不一致时 `internal/docscheck` 会失败；说明文字沿用代码里的英文）：

<!-- generated:server-flags begin (internal/docscheck) -->
| Flag | Default | Purpose |
|---|---|---|
| `-admin-token` | `""` | required bearer/X-Admin-Token for /admin/* endpoints (empty denies all /admin/* requests; required when -metrics is not loopback, then at least 32 bytes). Prefer -admin-token-file or AETHER_ADMIN_TOKEN: command-line arguments are visible to every local user |
| `-admin-token-file` | `""` | read -admin-token from this file (surrounding whitespace trimmed) |
| `-afk-kick-after` | `0s` | save and disconnect a player idle this long (0: 5 minutes after -afk-timeout) |
| `-afk-timeout` | `15m0s` | flag a player idle this long as AFK: out of the group finders, no World Boss or PvP credit |
| `-allow-anonymous` | `false` | development only: allow joining without accounts on non-loopback addresses when -auth-secret is empty |
| `-allow-any-origin` | `false` | development only: accept WebSockets from any web page on a public authenticated -ws without -allowed-origins |
| `-allowed-origins` | `""` | comma-separated browser Origins (scheme://host) allowed to open WebSockets and call the account API cross-origin; required for a public authenticated -ws unless -allow-any-origin |
| `-auth-addr` | `":8445"` | HTTP listen address for the account API: POST /auth/register, /auth/login, /auth/password, GET/POST /auth/characters, POST /auth/characters/delete and /auth/characters/restore (empty disables) |
| `-auth-secret` | `""` | HMAC-SHA256 secret for account sessions and signed MsgJoin tokens; required on non-loopback addresses unless -allow-anonymous, then at least 32 bytes. Prefer -auth-secret-file or AETHER_AUTH_SECRET: command-line arguments are visible to every local user |
| `-auth-secret-file` | `""` | read -auth-secret from this file (surrounding whitespace trimmed) |
| `-backup-dir` | `""` | directory for online SQLite backups taken by -backup-interval and POST /admin/backup (empty disables backups) |
| `-backup-interval` | `0s` | take a scheduled backup into -backup-dir this often (0 disables the schedule) |
| `-backup-keep` | `14` | number of newest backups to keep in -backup-dir |
| `-bcrypt-cost` | `10` | bcrypt work factor for new password hashes (10..31) |
| `-behind-proxy` | `false` | the WebSocket, account and metrics listeners sit behind a TLS-terminating reverse proxy: allow plaintext on non-loopback addresses (without it, or -tls-cert/-tls-key, the server refuses to start) |
| `-bots` | `true` | fill missing Tank/Healer/DPS roles with AI party companions |
| `-cheat-lockout` | `10m0s` | how long a character kicked by the anti-cheat escalation may not log in |
| `-cheat-strikes` | `5` | anti-cheat strikes within -cheat-window that kick a player |
| `-cheat-window` | `1m0s` | window in which -cheat-strikes anti-cheat strikes escalate to a temporary kick |
| `-db` | `""` | database DSN or SQLite path (e.g. ./saves/aether.db, sqlite://..., or postgres://...) |
| `-gm-users` | `""` | comma-separated list of authorized GM character names (default: none) |
| `-heartbeat-timeout` | `15s` | drop a WebSocket or UDP connection that answers no heartbeat ping for this long (3s..30s; the server pings every third of it) |
| `-hub` | `true` | quick-join large open-world hub shards and run every dungeon in its own per-party instance room (false: legacy dungeon-only rooms) |
| `-hub-size` | `50` | maximum players per open-world hub shard (with -hub) |
| `-idle` | `2m0s` | stop an empty room's encounter after this duration |
| `-instance-size` | `10` | maximum players per dungeon/raid instance room (with -hub) |
| `-log-json` | `false` | write logs as JSON lines instead of text |
| `-log-level` | `"info"` | minimum log level: debug, info, warn or error |
| `-max-instance-rooms` | `0` | maximum concurrent dungeon/raid instance rooms, counted separately from -max-rooms; parties entering while it is reached wait in a queue (0: instances are limited by -max-rooms only) |
| `-max-rooms` | `64` | maximum concurrent active rooms (DoS protection) |
| `-metrics` | `"127.0.0.1:8081"` | HTTP listen address for /healthz, /readyz, /metrics, and /admin/* (empty disables) |
| `-min-client-version` | `2` | oldest client protocol version accepted (this server speaks v3; clients without a version field count as v2) |
| `-motd-file` | `""` | JSON file with the login message and version notes ({"text":{"zh-CN":…,"en":…},"notes":{…},"version":…}), applied at startup; POST /admin/motd edits it live |
| `-rate` | `30` | fixed authoritative simulation tick rate in Hz (10..120) |
| `-register-limit` | `20` | account registrations allowed per client IP per hour |
| `-room-size` | `5` | maximum players per tagged (private lobby) room |
| `-save-dir` | `"./saves"` | directory for default SQLite DB (empty uses in-memory store unless -db is set) |
| `-shutdown-countdown` | `10s` | on SIGTERM/SIGINT, refuse new logins and broadcast a shutdown countdown to online players for this long before the rooms stop and every save is flushed |
| `-tls-cert` | `""` | PEM certificate for wss:// and https:// on the WebSocket, account and non-loopback metrics listeners (requires -tls-key) |
| `-tls-key` | `""` | PEM private key matching -tls-cert |
| `-token-prefix` | `""` | optional required handshake token prefix |
| `-trusted-proxies` | `""` | comma-separated CIDRs or IPs of reverse proxies in front of the account API; only their X-Forwarded-For names the client for login throttling |
| `-udp` | `":8444"` | UDP listen address (empty disables UDP; UDP sessions are always encrypted) |
| `-ws` | `":8443"` | WebSocket listen address (empty disables WebSocket) |
<!-- generated:server-flags end -->

### TLS 与反向代理

可以用 `-tls-cert`/`-tls-key` 在服务端直接终止 TLS，也可以让服务端只监听内网地址，由反向代理（nginx、Caddy、云负载均衡）终止 TLS，并给服务端加上 `-behind-proxy`：

```text
                       +---------------------------+        +-------------------------------+
 browser / client ---> | reverse proxy (TLS, :443) | -----> | aether-server                 |
   wss://play.example.com/      -> ws://10.0.0.5:8443        |  -ws 10.0.0.5:8443            |
   https://play.example.com/auth/ -> http://10.0.0.5:8445    |  -auth-addr 10.0.0.5:8445     |
                       +---------------------------+        |  -metrics 127.0.0.1:8081      |
 native client --------- UDP :8444 (netplay encrypts every session) --> -udp :8444          |
                                                            +-------------------------------+
```

- `wss://play.example.com/` → `ws://10.0.0.5:8443`（透传 WebSocket 升级头）。
- `https://play.example.com/auth/` → `http://10.0.0.5:8445`（把代理地址写进 `-trusted-proxies`，登录限流才能看到真实客户端 IP）。
- UDP `:8444` 直连服务端；netplay 对每个 UDP 会话都加密，不需要经过代理。
- `-metrics` 保持在回环或内网地址上抓取；只有同时配置 `-admin-token` 与 TLS 时才对外开放，且不要把 `/admin/*` 挂到公网代理上。

代理在 10.0.0.2 时的典型启动方式：

```sh
# AETHER_AUTH_SECRET 与 AETHER_ADMIN_TOKEN（各至少 32 字节随机值）从环境变量读取；也可用 -auth-secret-file / -admin-token-file 从文件读取。
aether-server -behind-proxy \
  -allowed-origins https://play.example.com -trusted-proxies 10.0.0.2 \
  -ws 10.0.0.5:8443 -auth-addr 10.0.0.5:8445 -save-dir /var/lib/aether
```

客户端用 `-ws wss://play.example.com` 连接，账号接口默认在同一主机的 8445 端口，可用 `-auth-url https://play.example.com` 覆盖。代理在 443 端口上提供账号接口时（如上面的布局和 `deploy/Caddyfile`），要加 `-auth-url https://play.example.com`。

### Docker、Compose 与 systemd

根目录的 `Dockerfile` 是多阶段构建：`golang` 阶段编译 `CGO_ENABLED=0` 的静态二进制，运行阶段是 `gcr.io/distroless/static-debian12:nonroot`（没有 shell，以非 root 用户 65532 运行，约 21 MB）。存档与备份在 `/data` 卷上；`docker stop` 发送 `SIGTERM`，服务端会走完关服倒计时并写完存档，停止超时要比 `-shutdown-countdown` 长。CI 运行的 `scripts/container-check.sh` 会构建镜像，并在镜像达到 40 MB、以 root 运行、缺少 `/data` 卷或收到 `SIGTERM` 后不能正常退出时失败。

```sh
docker build -t aether-server .
docker run --stop-timeout 60 -p 8443:8443 -p 8444:8444/udp -p 8445:8445 \
  -e AETHER_AUTH_SECRET -v aether-data:/data -v /etc/aether/tls:/tls:ro aether-server \
  -tls-cert /tls/fullchain.pem -tls-key /tls/privkey.pem \
  -allowed-origins https://play.example.com
```

`deploy/` 下提交了两套完整部署：

- `deploy/docker-compose.yml` 加 `deploy/Caddyfile`：Caddy 自动申请证书并终止 TLS，把 `/auth/*` 与所有 WebSocket 升级请求转发给只在 compose 网络内监听、带 `-behind-proxy` 运行的服务端；只有 UDP `8444` 直接对外，metrics/管理接口只发布在宿主机回环地址（`127.0.0.1:8081`）上。在 `deploy/.env` 里设置 `AETHER_DOMAIN`、`AETHER_AUTH_SECRET` 与 `AETHER_ADMIN_TOKEN`，然后 `docker compose -f deploy/docker-compose.yml up -d`。客户端用 `-ws wss://<域名> -auth-url https://<域名>` 连接。服务设置了 40 秒的 `stop_grace_period`，足够走完默认倒计时并写完最后的存档。
- `deploy/aether-server.service`：适用于物理机或虚拟机、前面同机部署 nginx 或 Caddy 的加固版 systemd 单元。以 `aether` 用户运行，存档在 `/var/lib/aether`，密钥读自 `/etc/aether/aether.env`，WebSocket、账号接口与 metrics 都只监听回环地址，每 6 小时备份一次，停止时发送 `SIGTERM` 并倒计时 30 秒。

### 备份

所有持久化数据（角色、账号、公会、拍卖行、邮件、好友、封禁）都在同一个数据库里。SQLite 可以在服务运行时用 `sqlite3 /data/aether.db ".backup '/backups/aether-$(date +%F).db'"` 在线备份（WAL 模式下安全），或在停服后把 `aether.db`、`aether.db-wal`、`aether.db-shm` 三个文件一起复制。恢复时先停服，再用备份替换 `aether.db`。

## 命名规范

Aether 是原创世界观，游戏中的地名、角色、元素、反应、物品与系统名称都由我们自己命名，不得借用其他游戏的专有名称：

- 元素：火 `Ember`、冰 `Frost`、雷 `Storm`、风 `Gale`、水 `Tide`。反应：蒸爆 `Steamburst`（火 + 冰）、闪燃 `Flashfire`（火 + 雷）、脆雷 `Brittlecharge`（冰 + 雷）、风散 `Galespread`（风 + 任意）。
- 世界：圣殿主城所在的风起（`Windrise`）草原、作为传送锚点的以太方尖碑、提升体力上限的收集物灵种（`Skyseed`）、滑翔用的风场上升气流。
- 系统：史诗秘境（`Mythic Ascent`）与秘境钥石、技能槽中的秘法战技与奥义爆发、回城道具圣殿归乡石。

`internal/repocheck` 的禁用词测试会在代码、数据、资源或文档中出现其他游戏的专有名称时失败。旧存档里被改名的 ID 在读档时自动迁移（`data/items.yaml` 的 `renamed:` 段与 `pkg/progression/legacy_ids.go`），只有这两处允许出现旧拼写。

## 测试与检查

```sh
make test          # data / protocol / sim / server / cmd 单元测试与联机集成测试 (-race)
make test-headless # headless 客户端玩法与 3D Toon 渲染像素测试
make vet-all       # 跨平台 vet（本机 / Linux / Windows / WebAssembly）
make build-server  # 构建零 cgo 的独立专用服二进制
make docs-check    # README / ARCHITECTURE / AGENTS / 玩家指南中的数量、参数表与键位表对照代码检查
make fuzz-protocol # 对 pkg/protocol 每个解码函数各模糊测试 FUZZTIME（默认 30s）
make loadtest-smoke # 真实服务端 + 24 个 WebSocket 机器人，结束时检查 SIGTERM 正常退出
make web-size      # 按 25 MB 登录预算检查 js/wasm 构建的 gzip 体积
make container-check # Docker 镜像：distroless、非 root、/data 卷、小于 40 MB、SIGTERM 正常退出
```

CI（`.github/workflows/ci.yml`）在每次 push 与 pull request 上运行除 `make web-size` 以外的以上全部检查（目前所有模型都内嵌在 wasm 里，网页版 gzip 后约 33 MB，这项预算暂未强制），另外运行 `gofmt -l`，以及针对本机、`linux`、`windows`、`darwin`、`js/wasm`、`android`、`ios` 的 `go vet`。修改游戏数据、服务端参数或默认键位后，用 `AETHER_WRITE_DOCS=1 go test ./internal/docscheck` 重新生成文档里的生成段落。

详细架构与后续路线见 [ARCHITECTURE.md](ARCHITECTURE.md)。
