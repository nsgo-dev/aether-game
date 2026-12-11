# Aether

基于 [NSGo](https://github.com/nsgo-dev/nsgo) 与 [NSGo Game](https://github.com/nsgo-dev/game) 构建的纯 Go 卡通渲染 3D 副本 MMORPG Monorepo，一套代码覆盖 macOS、Windows、Linux、iOS、Android 与 WebAssembly。

## 当前垂直切片能力

- **单机与联机同源权威架构**：不传 `-ws` 时，客户端自动在进程内通过 `netplay` Loopback 拉起同一套 `pkg/server` + `pkg/sim` 权威服；传入 `-ws` 即可直连独立专用服。
- **大世界分线与按队伍独立的副本实例**：专用服默认开启 `-hub`，玩家快速加入人数上限为 `-hub-size`（默认 50）的大世界分线，每个副本或团队副本都在独立的实例房间里运行（人数上限 `-instance-size`，默认 10）。走进副本传送门会把整个队伍转移到新实例，离开时回到大世界分线。带标签的房间（`-room <标签>`）仍是独立房间，整房一起在大世界与副本之间切换。
- **动作战斗 × 铁三角 MMO 6 槽深度技能系统（18 个 YAML 驱动技能、三段连击、秘法战技 AoE、100 充能奥义爆发与 Lv.1-Lv.5 技能强化）**：
  - **圣盾先锋（坦克，`-class 0`）**：`圣盾猛击`（三段连击）、`怒吼嘲讽`、`圣佑壁垒`、`破法重击`（打断）、`风陨震击`（风元素 AoE）、`苍穹圣域`（100 充能火属性奥义爆发 + 全队护盾）
  - **晨曦牧师（治疗，`-class 1`）**：`圣光矢`（三段连击）、`神圣愈合`、`净化脉冲`、`圣域庇护`、`圣泉绽放`（冰元素范围群疗 + 寒霜伤害）、`星辉降临`（100 充能风元素大招群疗 + 全驱散）
  - **星穹秘术师（输出，`-class 2`）**：`奥术飞弹`（三段连击）、`炽阳灼烧`、`法术反制`（打断）、`星辰坠落`、`雷霆新星`（雷元素 AoE）、`天星陨落`（100 充能必暴火陨石爆发）
  - **技能书与强化面板（`V` 键）**：消耗金币与以太碎片将任意技能升至 Lv.5（每级 +12% 效果），技能栏实时显示元素能量（`0..100`）与三段连击进度。
- **640 m × 640 m 四生态大世界与大地图（`M` 键）**：8×8 分块地形 + 着色器四地貌混合，贯通 **风起草原与晨曦港主城**、**龙脊雪原**、**琥珀峡谷** 与 **翡翠湖泽（大湖与沉没神庙）**；分布 **8 座以太方尖碑/传送锚点**、**16 个宝箱**、**12 颗灵种（每颗永久 +10 体力上限）**、**6 处风场**、**12 个采集点** 及 **27 处野外魔物营地 + 2 只世界首领**。`M` 打开等高线大陆地图，支持拖拽平移、滚轮缩放（0.8×–3.0×）、区域迷雾、点击传送与自定义追踪标点（同步显示在顶部罗盘）。
- **元素反应、暴击与 3D 飘字**：技能附着火/冰/雷/风元素，触发 **蒸爆**、**闪燃**、**脆雷（破防易伤）** 与 **风散** 反应，配合暴击与 3D 坐标投影的伤害/治疗飘字。
- **副本、团队副本与四档难度**：
  - **三座五人副本 + 三位十人团队首领（`data/encounters.yaml`）**：`以太尖塔`（以太守卫）、`霜塔圣殿`（冰霜君主）、`苍穹圣殿`（天穹裁决者），以及星穹深渊圣殿团队副本（深渊守门者·墨洛克、霜焰双子、蚀星主宰·阿斯特拉）。每位首领都有专属招牌技能，二阶段技能轮换由数据驱动的机制原语组成（点名圈、打断读条、分摊、坦克重击、月环、爆炸法球、召唤小怪）。
  - **四档难度**：普通（1.0× 血量）、英雄（1.5×）、史诗（2.2×）与史诗秘境（2.8× 血量，含钥石层数与轮换词缀），奖励倍率随难度提升。
  - **18 节点双专精职业天赋树（`N` 键）**：每级获得 1 点天赋点，支持一键重置。
  - **装备强化（`+0..+10`）、快捷药剂（`Q` / `7`）与行商商店**：消耗金币与以太碎片强化装备槽位，在行商·莉奥拉处购买药剂与装备，战斗中一键喝药。
  - **24 个任务**：主线、支线（含横跨龙脊雪原、琥珀峡谷与翡翠湖泽的三段大陆远征任务链）、日常与周常委托（含星穹深渊圣殿团队周常）及世界悬赏。
  - **Yarn Spinner 分支 NPC 对话（`E` 键）**：6 位主城 NPC（铸星工匠、星谕使者、行商、副本向导、职业导师、圣殿巡逻队长）基于 `pkg/dialogue.Runner`（`data/npc.yarn`）驱动。
- **MMO 社交层**：所有房间共享的服务端 `SocialHub` 提供在线状态、公会（职阶、天赋、商店、公会频道）、好友（申请、赠礼、黑名单）、私聊、跨房间队伍查找与 PvP 匹配、排行榜、上架物品托管至售出或退回的拍卖行，以及能把信件送达任意房间或离线角色的邮件投递。运营功能（公告、举报、持久化的封禁与禁言、反作弊告警）由 `LiveOpsHub` 与需要令牌的 `/admin/*` HTTP 接口提供。
- **账号系统**：`pkg/auth` 实现账号注册与登录（bcrypt 密码哈希、HMAC 签名会话令牌、按 IP 限流并支持可信反向代理、每个账号最多 8 个角色），并签发游戏服校验的入场令牌。连接专用服时客户端显示登录界面；`-auth-url` 可覆盖账号接口地址（默认是服务器主机的 8445 端口），`-auth-token` 可用预先签发的令牌直接进入。
- **完整图形化中文 MMO 界面**：雷达小地图 + 大地图（`M`）、角色与装备（`C`）、48 格背包/强化/锻造（`B`）、任务日志（`L`）、DPS/HPS 统计（`P`）、好友（`O`）、队伍（`[`）、公会（`]`）、拍卖行（`Y`）、队伍查找器（`I`）、专业工坊（`K`），支持斜杠命令的聊天频道（`/roll`、`/ready`、`/help`、`/friend add`）、服务端房间列表（`MsgRoomList`）、覆盖所有战斗事件的程序化音效与无缝循环的主城/副本/首领 BGM（`pkg/sfx`；客户端目前在主城与副本两首之间切换）、默认最大化启动、星翼徽章 Logo 与本地自动存档。
- **卡通渲染管线 + 手绘美术与自定义 `.glb` 角色**：实时 **3×3 PCF 太阳方向阴影**、空气透视雾、草木顶点风摆、内嵌手绘天空全景、草地与石砖贴图、职业立绘与装备图标（`apps/client/assets/art/`）、半分辨率泛光 + FXAA 后处理（`PostStack3D`，SSAO 关闭）、6 部件 16 骨骼二次元角色（`pkg/toonchar`）配合 `anim3d.SpringBones` 发丝/披风物理、支持 **`-avatar <model.glb>`** 导入自定义 glTF/VRM 角色、左键普攻 + 命中震屏 + 12 粒子元素迸发与首领阶段/元素反应横幅。
- **无头联机压测 CLI**：`cmd/loadtest` 通过 WebSocket 模拟多房间并发玩家。

## 快速开始

### 单人直接启动（内置权威服 + AI 铁三角队友）

```sh
make dev-client
```

基础操作：
- `WASD` / 方向键：移动（移动会打断当前读条）
- 鼠标左键轻点：普通攻击 · 鼠标左键拖拽：旋转镜头 · 鼠标滚轮：缩放镜头
- `Space`：跳跃 / 空中展开滑翔翼滑翔（风场内可乘上升气流） · `Shift`：无敌帧闪避冲刺
- `1`–`6`（或点击 6 槽技能栏）：`1`/左键三段连击、`2`–`4` 核心技能、`5` 秘法战技 AoE、`6` 100 充能奥义爆发 · `V`：技能书与强化 · `Q` / `7`：生命 / 法力药水 · `Tab`：切换目标 · `F1`–`F3`：选中队友
- 导入自定义角色：`cd apps/client && go tool nsgo dev -- -avatar /path/to/hero.glb`
- `C`：角色与装备 · `B`：48 格背包、强化与锻造 · `L`：任务日志 · `M`：大地图 · `K`：专业工坊 · `O`：好友 · `[` / `]`：队伍 / 公会 · `Y`：拍卖行 · `I`：队伍查找器
- `E`：与主城 NPC 对话或采集 · `F`：拾取战利品 · `Z`：坐骑 · `G`：飞行切换（按住 `X` 下降） · `T`：传送锚点 · `8`：一键换装 · `9`：快速锻造 · `` ` ``：自动奔跑
- `Enter`：聊天（支持 `/roll`） · `H`：主城/副本切换 · `J`：切换副本区域 · `R`：重新挑战副本
- 除移动、`Tab`、`F1`–`F3`、`Space`、`Shift`、`Enter` 与 `Esc` 外，所有按键都可在 UI 插件面板（`F7`）中改键。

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

`cmd/server` 是单个静态二进制（`make build-server`，`CGO_ENABLED=0`）。不安全的公网配置会直接拒绝启动：非回环的 `-ws`、`-udp` 或 `-auth-addr` 必须设置 `-auth-secret`（或仅供开发的 `-allow-anonymous`），`-gm-users` 需要 `-auth-secret`，非回环的 `-metrics` 需要 `-admin-token`。

### 监听端口与参数

| 参数 | 默认值 | 作用 |
|---|---|---|
| `-ws` | `:8443` | 游戏 WebSocket（配置 `-tls-cert`/`-tls-key` 后为 `wss://`），留空关闭 |
| `-udp` | `:8444` | 原生客户端使用的 UDP 传输，留空关闭 |
| `-auth-addr` | `:8445` | 账号接口：`POST /auth/register`、`POST /auth/login`、`GET/POST /auth/characters`、`POST /auth/characters/delete`、`GET /auth/info`，留空关闭 |
| `-metrics` | `127.0.0.1:8081` | `/healthz`、`/readyz`（房间循环卡住或数据库无响应时失败）、`/metrics`（Prometheus 文本格式，含存档队列与社交队列积压）以及 `/admin/*` 运营接口 |
| `-auth-secret` | 空 | 会话令牌与入场令牌的 HMAC-SHA256 密钥；重启时保持不变，否则所有会话失效 |
| `-admin-token` | 空 | `/admin/ops`、`/admin/announce`、`/admin/ban`、`/admin/unban` 所需的令牌（`Authorization: Bearer …` 或 `X-Admin-Token`），留空则拒绝所有运营请求 |
| `-allowed-origins` | 空（允许任意） | 允许建立 WebSocket 与调用账号接口的浏览器来源，逗号分隔（如 `https://play.example.com`）。设置了 `-auth-secret` 而此项为空且 `-ws` 不是回环地址时，服务端会打印 WARNING |
| `-trusted-proxies` | 空 | 反向代理的 CIDR/IP，只有它们的 `X-Forwarded-For` 会用于登录限流 |
| `-tls-cert` / `-tls-key` | 空 | WebSocket、账号接口及非回环 metrics 监听共用的 PEM 证书与私钥 |
| `-hub` | `true` | 大世界分线 + 按队伍独立副本（`false` 为旧版纯副本房间） |
| `-hub-size` / `-instance-size` | `50` / `10` | 每条大世界分线与每个副本实例的人数上限 |
| `-room-size` / `-max-rooms` | `5` / `64` | 标签房间人数上限与同时活跃房间上限 |
| `-gm-users` | 空 | GM 角色名，逗号分隔 |
| `-save-dir` / `-db` | `./saves` / 空 | 存档写入 `<save-dir>/aether.db`（纯 Go SQLite，WAL 模式），`-db` 可指定其他 SQLite 路径。`pkg/progression` 能识别 `postgres://` DSN，但官方二进制没有注册 PostgreSQL 驱动，使用这类 DSN 会启动失败。两者都为空时存档只在内存中 |
| `-bots` / `-rate` / `-idle` | `true` / 30 Hz / `2m` | AI 补位队友、模拟帧率、空房间战斗超时 |

### TLS 与反向代理

可以用 `-tls-cert`/`-tls-key` 在服务端直接终止 TLS，也可以让服务端只监听内网地址，由反向代理（nginx、Caddy、云负载均衡）终止 TLS 并转发：

- `wss://play.example.com/` → `ws://10.0.0.5:8443`（透传 WebSocket 升级头）
- `https://play.example.com/auth/` → `http://10.0.0.5:8445`（把代理地址写进 `-trusted-proxies`，登录限流才能看到真实客户端 IP）
- `-metrics` 保持在回环或内网地址上抓取；只有同时配置 `-admin-token` 与 TLS 时才对公网开放。

典型的公网启动方式：

```sh
aether-server -auth-secret "$AETHER_AUTH_SECRET" -admin-token "$AETHER_ADMIN_TOKEN" \
  -allowed-origins https://play.example.com -trusted-proxies 10.0.0.2 \
  -save-dir /var/lib/aether
```

客户端用 `-ws wss://play.example.com` 连接，账号接口默认在同一主机的 8445 端口，可用 `-auth-url https://play.example.com` 覆盖。

### Docker

仓库根目录提供了专用服的多阶段 `Dockerfile`（静态二进制，distroless 非 root 镜像，存档在 `/data`）：

```sh
docker build -t aether-server .
docker run -p 8443:8443 -p 8444:8444/udp -p 8445:8445 -v aether-data:/data aether-server \
  -auth-secret "$AETHER_AUTH_SECRET" -allowed-origins https://play.example.com
```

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
```

详细架构与后续路线见 [ARCHITECTURE.md](ARCHITECTURE.md)。
