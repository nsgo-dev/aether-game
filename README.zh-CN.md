# Aether

基于 [NSGo](https://github.com/nsgo-dev/nsgo) 与 [NSGo Game](https://github.com/nsgo-dev/game) 构建的纯 Go 卡通渲染 3D 副本 MMORPG Monorepo，一套代码覆盖 macOS、Windows、Linux、iOS、Android 与 WebAssembly。

## 当前垂直切片能力

- **单机与联机同源权威架构**：不传 `-ws` 时，客户端自动在进程内通过 `netplay` Loopback 拉起同一套 `pkg/server` + `pkg/sim` 权威服；传入 `-ws` 即可直连独立专用服。
- **战法牧铁三角（12 个 YAML 驱动专属技能）**：
  - **Vanguard（坦克，`-class 0`）**：`Shield Slam`（盾击高仇恨）、`Taunt Roar`（强嘲讽）、`Aegis Ward`（50% 减伤护盾）、`Disrupt Bash`（近战打断）
  - **Cleric（治疗，`-class 1`）**：`Radiant Bolt`（圣光箭）、`Holy Mend`（单体/智能治疗队友）、`Purify Pulse`（驱散诅咒 + 回复）、`Sanctuary`（全队护盾与持续回血）
  - **Arcanist（输出，`-class 2`）**：`Arcane Bolt`（奥术飞弹）、`Solar Burn`（3 层灼烧 DoT）、`Counterspell`（远程打断）、`Starfall`（高爆发星落）
- **160m × 160m 开放大世界（风起原野）与原神风立体机动**：基于 `world3d.Heightmap` 服务端与客户端共享地形高度场，包含蒙德风格圣殿主城（木筋石屋、喷泉广场、旋转风车、主城路灯、石板小道）、风起高崖、翡翠湖木栈道与东侧古代遗迹柱廊，并内置 **3 处服务端权威风场上升气流** 助玩家展翼升空；支持真实 3D 重力、**跳跃（`Space`）**、**空中展开风之翼滑翔（空中按 `Space`）**、**无敌帧闪避冲刺（`Shift`）** 与体力条；大世界分布 **6 个可开启宝箱**、**3 个可解锁传送锚点** 与 **10 只巡逻野外魔物**（风/火/冰史莱姆、遗迹巡逻兵、深渊法师、精英守卫），随时开战并掉落金币/经验/碎片。
- **原神元素反应、暴击与 3D 屏幕空间飘字**：技能附着火/冰/雷/风元素，触发 **融化**、**超载**、**超导（破防易伤）** 与 **扩散** 反应，配合暴击与 3D 坐标实时投影的伤害/治疗/打断飘字特效。
- **魔兽风三翼多难度副本、18 天赋树、装备强化与行商系统**：
  - **三大副本翼 + 普通/英雄/史诗三档难度**：`以太尖塔`（以太守卫）、`霜塔圣殿`（冰霜君主 + 寒冰晶柱）、`苍穹圣殿`（天穹裁决者 + 星穹法球），支持 1.0×/1.5×/2.2× 血量与伤害梯度及额外碎片/金币奖励。
  - **18 节点双专精职业天赋树（`N` 键）**：每级获得 1 点天赋点，随时研习与一键重置。
  - **装备槽位强化（`+0..+10`）、快捷药剂（`Q`/`6`）与行商商店**：消耗金币与以太碎片强化三槽装备，在行商处购买红蓝药剂与精良装备，战斗中一键喝药回血回蓝。
  - **Yarn Spinner 分支 NPC 对话（`E` 键）**：4 位主城二次元 NPC（铸星工匠·瓦格纳、星谕使者·琴、行商·凯瑟琳、副本向导·迪卢克）基于 `pkg/dialogue` 驱动真实分支剧情与系统入口。
- **完整图形化中文 MMO 界面与联机基础设施**：默认最大化启动、定制星翼徽章矢量 Logo、右上角实时圆形雷达小地图 + **交互式大世界地图（`M` 键点击锚点直接传送）**、**角色/装备/强化/16 格背包与 5 配方锻造台（`B` 键）**、**6 任务日志（`L` 键）**、**DPS/HPS 战斗统计（`P` 键）**、小队聊天（`/roll`/`/ready`/`/help`）、服务端房间列表（`MsgRoomList`）与大主城 `HubAOI` 空间视野裁剪、纯 Go 合成战斗音效与无缝循环主城/副本 BGM、以及桌面单机自动持久化存档。
- **原神风 3D 卡通渲染管线 + 手绘美术资源与自定义 `.glb` 角色**：实时 **3×3 PCF 太阳方向阴影贴图**、天蓝色空气透视雾、草木顶点风摆、内嵌手绘晴空/草地/石砖/木屋/屋瓦贴图与二次元职业立绘/装备药水图标（`apps/client/assets/art/`）、`PostStack3D`（SSAO + 泛光）、6 部件 16 骨骼蒙皮二次元角色（`pkg/toonchar`）配合脸部 SDF 与 `anim3d.SpringBones` 双马尾/披风物理、支持 **`-avatar <model.glb>`** 导入自定义 glTF/VRM 高模角色、鼠标左键普攻 + 命中微震屏 + 12 粒子元素爆发与 Boss 阶段/元素反应横幅。
- **无头多人联机压测 CLI**：内置 `cmd/loadtest` 支持模拟多房间并发客户端连接专用服测试快照吞吐与延迟。

## 快速开始

### 单人直接启动（内置权威服 + AI 铁三角队友）

```sh
make dev-client
```

基础操作：
- `WASD` / 方向键：移动（移动会打断当前读条）
- 鼠标左键轻点：普通攻击 · 鼠标左键拖拽：旋转轨道与俯仰镜头 · 鼠标滚轮：缩放镜头远近
- `Space`：跳跃 / 空中展开风之翼滑翔（进入青翠风场可乘上升气流飞升） · `Shift`：无敌帧闪避冲刺
- `1`–`4`（或点击技能栏）：释放职业技能 · `Q`/`6`：快捷红蓝药剂 · `Tab`：切换 Boss / 召唤物 · `F1`–`F3`（或点击队友血条）：选中队友
- 导入自定义高模角色：`cd apps/client && go tool nsgo dev -- -avatar /path/to/hero.glb`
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
