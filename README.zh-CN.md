# Aether

基于 [NSGo](https://github.com/nsgo-dev/nsgo) 与 [NSGo Game](https://github.com/nsgo-dev/game) 构建的纯 Go 卡通渲染 3D 副本 MMORPG Monorepo，一套代码覆盖 macOS、Windows、Linux、iOS、Android 与 WebAssembly。

## 快速开始

### 单人直接启动（内置同进程权威服）

开发和单人试玩无需先开服务端，客户端默认通过 `netplay` Loopback 在进程内拉起完整的权威服务端：

```sh
make dev-client
```

基础操作：
- `WASD` / 方向键：移动（移动会打断当前读条）
- 鼠标左键拖拽：旋转轨道镜头
- `1`–`4`：释放技能（奥术飞弹 / 阳炎灼烧 / 圣盾庇护 / 光辉愈合）
- `Tab`：锁定副本 Boss

### 多人联机（连接独立专用服）

终端 1 启动独立权威服务端：

```sh
make run-server
```

终端 2+ 启动多个客户端进入同一副本房间：

```sh
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -room spire-01 -name Vanguard -class 0
cd apps/client && go tool nsgo dev -- -ws ws://127.0.0.1:8443 -room spire-01 -name Arcanist -class 2
```

### 测试与检查

```sh
make test          # 运行 data / protocol / sim / server / cmd 单元测试与联机集成测试 (-race)
make test-headless # 运行 headless NSGo 客户端端到端测试
make vet-all       # 跨平台 vet（本机 / Linux / Windows / WebAssembly）
make build-server  # 构建零 cgo 的独立专用服二进制
```

详细架构与扩展路线见 [ARCHITECTURE.md](ARCHITECTURE.md)。
