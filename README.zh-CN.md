# Aether

基于 [NSGo](https://github.com/nsgo-dev/nsgo) 与 [NSGo Game](https://github.com/nsgo-dev/game) 构建的纯 Go 卡通渲染 3D 副本 MMORPG Monorepo，一套代码覆盖 macOS、Windows、Linux、iOS、Android 与 WebAssembly。

## 当前垂直切片能力

- **单机与联机同源权威架构**：不传 `-ws` 时，客户端自动在进程内通过 `netplay` Loopback 拉起同一套 `pkg/server` + `pkg/sim` 权威服；传入 `-ws` 即可直连独立专用服。
- **战法牧铁三角（12 个 YAML 驱动专属技能）**：
  - **Vanguard（坦克，`-class 0`）**：`Shield Slam`（盾击高仇恨）、`Taunt Roar`（强嘲讽）、`Aegis Ward`（50% 减伤护盾）、`Disrupt Bash`（近战打断）
  - **Cleric（治疗，`-class 1`）**：`Radiant Bolt`（圣光箭）、`Holy Mend`（单体/智能治疗队友）、`Purify Pulse`（驱散诅咒 + 回复）、`Sanctuary`（全队护盾与持续回血）
  - **Arcanist（输出，`-class 2`）**：`Arcane Bolt`（奥术飞弹）、`Solar Burn`（3 层灼烧 DoT）、`Counterspell`（远程打断）、`Starfall`（高爆发星落）
- **YAML 驱动的三翼副本（`data/encounters.yaml`）**：
  - **以太尖塔（以太守卫）**：仇恨追击普攻、红色躲避圈 `炽阳新星`、可打断读条 `虚空箭`（打断挂易伤，漏断挂可驱散诅咒）、二阶段金青分摊圈 `以太汇聚`。
  - **霜塔圣殿（冰霜君主）**：雪原冰晶主题，全团可打断诅咒 `霜寒共鸣`，二阶段召唤 **寒冰晶柱 Add** 给 Boss 提供 50% 护盾减伤，按 `Tab` 转火击碎破盾。
  - **苍穹圣殿（天穹裁决者）**：天穹金石主题，全团可打断 `苍穹裁决`、`星光汇聚` 与 **星穹法球 Add**，掉落 5★ 终极苍穹套装（`苍穹圣剑`/`星辰圣铠`/`永昼之冠`）。
- **AI 队友自动补位**：单人或双人进本时自动补齐缺失的坦/奶/输出角色（诺艾尔/芭芭拉/莫娜 AI，自动躲红圈、进分摊圈、优先转火 Add、嘲讽、驱散、治疗和打断）；真人加入对应职业时自动让位。
- **完整图形化 MMO 核心界面（小地图、装备、16 格背包、锻造与任务日志）**：
  - **右上角实时矢量雷达小地图（`M` 缩放）**：显示主城/副本边界、镜头视野锥、角色朝向箭头、队友、Boss/Add、地板预警圈、三座副本传送门与主城 NPC 图标。
  - **角色装备与 4×4 16 格背包弹窗（`B` 键或点击底栏）**：蓝/紫/金品质边框、点击格子查看详情与直接穿戴装备（`CmdEquipBagSlot`）、一键换装（`G`），内置 5 套碎片锻造配方（`data/recipes.yaml`）。
  - **独立任务日志（`L` 键）+ 常驻任务追踪**：完整展示 6 条主线/挑战任务进度、目标与奖励预览（经验/碎片/传说装备）。
  - **默认最大化中文 GUI、定制星翼 Logo 与本地自动存档**：首帧最大化启动，内置定制星盘光翼矢量 Logo（`assets/logo.svg` + `Icon.png`）、图形化血条/蓝条/Boss 读条与可点击右下角功能坞，单机模式自动落盘角色存档。
- **3D 选角大厅、小队聊天 `/roll` 与纯 Go 合成音效/BGM**：启动进入 3D 实时旋转选角大厅（`-quick` 可跳过），内置小队聊天与 `/roll`（`Enter`），以及零外部音频文件的纯 Go 战斗音效与主城/副本无缝循环 BGM（`pkg/sfx`）。
- **圣殿主城三传送门、可交互城镇 NPC 与 AOI**：主城北侧环绕三座发光副本传送门，西/东两侧驻守二次元「铸星工匠」与「星谕使者」NPC（靠近按 `E` 对话直接打开锻造台/任务日志）；`sim.HubAOI` 基于 `netplay.GridInterest` 实现空间视野裁剪。
- **3D 二次元卡通渲染 + 原生 MMO HUD**：16 骨骼蒙皮二次元角色（`pkg/toonchar`），内置暖桃色明暗交界 1D Ramp、二次元脸部 SDF 阴影贴图与五官纹理、`anim3d.SpringBones` 双马尾与披风弹簧骨物理、屏幕等宽蒙皮描边、渐变晴空 Skybox、3D 技能弹道/火花散射特效与客户端快照插值，配合 NSGo 原生小队框架、Boss/冰晶目标框与动态职业技能冷却栏。
- **无头多人联机压测 CLI**：内置 `cmd/loadtest` 支持模拟多房间并发客户端连接专用服测试快照吞吐与延迟。

## 快速开始

### 单人直接启动（内置权威服 + AI 铁三角队友）

```sh
make dev-client
```

基础操作：
- `WASD` / 方向键：移动（移动会打断当前读条）
- 鼠标左键拖拽：旋转轨道与俯仰镜头 · 鼠标滚轮：缩放镜头远近
- `1`–`4`（或点击技能栏）：释放职业技能 · `Tab`：切换 Boss / 召唤物 · `F1`–`F3`（或点击队友血条）：选中队友
- `B`：图形化角色/装备/16 格背包与锻造面板 · `L`：任务日志 · `M`：缩放雷达小地图
- `E`：与主城 NPC（铸星工匠 / 星谕使者）对话 · `G`：一键换装 · `K`：快捷锻造
- `Enter`：打开小队聊天（支持 `/roll`） · `H`：主城/副本切换 · `J`：切换三大副本翼 · `R`：重置副本

### 多人联机（连接独立专用服）

终端 1 启动独立权威服务端：

```sh
make run-server
```

终端 2+ 启动多个客户端进入同一副本房间：

```sh
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -room spire-01 -name Vanguard -class 0
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -room spire-01 -name Cleric -class 1
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -room spire-01 -name Arcanist -class 2
```

### 测试与检查

```sh
make test          # 运行 data / protocol / sim / server / cmd 单元测试与联机集成测试 (-race)
make test-headless # 运行 headless 客户端玩法与 3D Toon 渲染像素测试
make vet-all       # 跨平台 vet（本机 / Linux / Windows / WebAssembly）
make build-server  # 构建零 cgo 的独立专用服二进制
```

详细架构与后续路线见 [ARCHITECTURE.md](ARCHITECTURE.md)。
