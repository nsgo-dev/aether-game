# Aether

基于 [NSGo](https://github.com/nsgo-dev/nsgo) 与 [NSGo Game](https://github.com/nsgo-dev/game) 构建的纯 Go 卡通渲染 3D 副本 MMORPG Monorepo，一套代码覆盖 macOS、Windows、Linux、iOS、Android 与 WebAssembly。

## 当前垂直切片能力

- **单机与联机同源权威架构**：不传 `-ws` 时，客户端自动在进程内通过 `netplay` Loopback 拉起同一套 `pkg/server` + `pkg/sim` 权威服；传入 `-ws` 即可直连独立专用服。
- **战法牧铁三角（12 个 YAML 驱动专属技能）**：
  - **Vanguard（坦克，`-class 0`）**：`Shield Slam`（盾击高仇恨）、`Taunt Roar`（强嘲讽）、`Aegis Ward`（50% 减伤护盾）、`Disrupt Bash`（近战打断）
  - **Cleric（治疗，`-class 1`）**：`Radiant Bolt`（圣光箭）、`Holy Mend`（单体/智能治疗队友）、`Purify Pulse`（驱散诅咒 + 回复）、`Sanctuary`（全队护盾与持续回血）
  - **Arcanist（输出，`-class 2`）**：`Arcane Bolt`（奥术飞弹）、`Solar Burn`（3 层灼烧 DoT）、`Counterspell`（远程打断）、`Starfall`（高爆发星落）
- **YAML 驱动的双翼副本（`data/encounters.yaml`）**：
  - **以太尖塔（Aether Sentinel）**：仇恨追击普攻、红色躲避圈 `Solar Nova`、可打断读条 `Void Bolt`（打断挂易伤，漏断挂可驱散诅咒）、二阶段金青分摊圈 `Aether Convergence`。
  - **霜塔圣殿（Glacial Sovereign）**：雪原冰晶主题，全团可打断诅咒 `Cryo Resonance`，二阶段召唤 2 枚 **Frost Crystal 冰晶 Add** 给 Boss 提供 50% 护盾减伤，必须按 `Tab` 切目标转火击碎冰晶破盾，掉落专属冰霜传说装备。
- **AI 队友自动补位**：单人或双人进本时自动补齐缺失的坦/奶/输出角色（自动躲红圈、进分摊圈、优先转火冰晶 Add、嘲讽、驱散、治疗和打断）；真人加入对应职业时自动让位。
- **保底掉宝、碎片锻造、任务链与持久化存档**：击败 Boss 通过 `pkg/loot` 触发带 5★ 软/硬保底的掉落表，装备与 `Aether Shard` 进入 `pkg/inventory` 16 格背包与三槽装备，支持按 `K` 消耗碎片在 `data/recipes.yaml` 中保底锻造史诗/5★ 圣遗武器，同步推进 `pkg/quest` 主线并通过 `progression.FileStore` 原子落盘存档。
- **3D 选角登录大厅、小队聊天 `/roll` 与纯 Go 合成音效**：启动进入 3D 实时旋转选角大厅（加 `-quick` 可跳过直接进本），内置小队房间聊天与魔兽风 `/roll` 掷骰指令（`Enter` 呼出），以及基于 `pkg/sound.Mixer` 的零外部资源纯 Go 战斗/治疗/打断/掉宝合成音效（`pkg/sfx`）。
- **蒙德风主城圣殿广场、双副本传送门与 AOI**：广场外围环绕起伏草坡地形与二次元圣殿树，按 `H` 回主城，走进北侧两座发光传送门（或按 `J` 快速切换副本翼）即可开荒；内置基于 `netplay.GridInterest` 的 `sim.HubAOI` 空间视野裁剪。
- **3D 二次元卡通渲染 + 原生 MMO HUD**：16 骨骼蒙皮二次元角色（`pkg/toonchar`），内置暖桃色明暗交界 1D Ramp、二次元脸部 SDF 阴影贴图与五官纹理、`anim3d.SpringBones` 双马尾与披风弹簧骨物理、屏幕等宽蒙皮描边、渐变晴空 Skybox、3D 技能弹道/火花散射特效与客户端快照插值，配合 NSGo 原生小队框架、Boss/冰晶目标框与动态职业技能冷却栏。
- **无头多人联机压测 CLI**：内置 `cmd/loadtest` 支持模拟多房间并发客户端连接专用服测试快照吞吐与延迟。

## 快速开始

### 单人直接启动（内置权威服 + AI 铁三角队友）

```sh
make dev-client
```

基础操作：
- `WASD` / 方向键：移动（移动会打断当前读条）
- 鼠标左键拖拽：旋转轨道镜头
- `1`–`4`：释放当前职业专属技能
- `Tab`：锁定 Boss · `F1`–`F3`：选中队友（治疗/驱散目标）
- `B`：开关角色/装备/背包面板 · `G`：一键穿戴最强装备 · `K`：消耗碎片锻造装备
- `Enter`：打开小队聊天（支持 `/roll`） · `H`：主城/副本切换 · `J`：切换副本翼 · `R`：重置副本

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
