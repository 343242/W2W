# W2W — Windows / WSL2 桥接通信

一个轻量级二进制协议桥接工具，用于 Windows 和 WSL2 之间的直接 TCP 通信，绕过微软镜像网络模式的网络限制。

## 为什么需要 W2W

WSL2 运行在拥有独立网络栈的虚拟机中。从 WSL2 访问 Windows 服务（或反过来）经常因 NAT、防火墙规则或动态 IP 而中断。微软的"镜像"网络模式并非总是可用或适合。W2W 通过专用双向桥接彻底解决了这个问题。

## 特性

- **二进制线路协议** — 仅 20 字节帧开销，CRC32 完整性校验
- **HMAC-SHA256 认证** — 共享密钥握手，支持 60 秒时钟偏移容忍
- **双向 RPC** — 双方可同时调用对端方法
- **心跳与断线检测** — 自动存活性监控
- **优雅关闭** — 等待进行中的请求完成后再关闭
- **自动重连** — 指数退避，可配置上限
- **主机发现** — 从 WSL2 内自动检测 Windows 主机 IP
- **平台设置** — Windows 防火墙规则、开机自启快捷方式
- **零依赖** — 仅使用 Go 标准库

## 线路协议

每个帧的格式：

```
[4: frame_length][1: version][3: reserved][4: request_id][2: msg_type][2: flags][N: payload][4: crc32]
```

- 最大载荷：每帧 10 MiB
- CRC32（IEEE）覆盖从 `version` 到 `payload` 的所有数据
- 所有多字节字段为大端序（big-endian）
- `request_id` 采用奇偶分配：WSL 使用奇数，Windows 使用偶数 — 防止双向调用冲突

### 消息类型

| ID     | 名称           | 说明 |
|--------|---------------|------|
| 0x0000 | HEARTBEAT     | 存活探测 |
| 0x0001 | HEARTBEAT_ACK | 心跳确认 |
| 0x0002 | CLOSE         | 优雅关闭 |
| 0x0003 | HANDSHAKE     | 连接握手 |
| 0x0004 | HANDSHAKE_ACK | 握手确认 |
| 0x0010 | CALL          | RPC 请求 |
| 0x0011 | CALL_RESULT   | RPC 响应 |
| 0x0050 | ERROR         | 协议级错误 |

### 握手流程

1. **连接方**发送 `HANDSHAKE` 帧，包含 `{protocol_version, auth_mode, timestamp_ms, token}`
2. **服务方**验证协议版本、认证模式、时钟偏移和 HMAC 令牌
3. 验证通过后，服务方回复 `HANDSHAKE_ACK`

`shared_secret` 认证模式下，令牌为 `base64(HMAC-SHA256(secret, timestamp_ms))`。

## RPC

方法遵循命名空间命名规范：`namespace.method`（如 `system.ping`、`w2w.support`）。

### 内置方法

| 方法 | 版本 | 说明 |
|------|------|------|
| `system.ping` | 1 | 回声 ping，包含 nonce 和服务端时间戳 |
| `w2w.support` | 1 | 查询对端能力、方法和限制 |

### RPC 错误码

| 错误码 | 含义 |
|--------|------|
| `NOT_SUPPORTED` | 方法或版本不存在 |
| `INVALID_ARGUMENT` | 请求载荷无效 |
| `RATE_LIMITED` | 处理器并发数已耗尽 |
| `INTERNAL_ERROR` | 未处理的内部错误 |
| `UNAVAILABLE` | 服务暂不可用 |
| `CONNECTION_CLOSED` | 连接已关闭 |

## 项目结构

```
cmd/w2w/            CLI 入口（serve、connect、setup-windows）
internal/
  config/           YAML 配置加载 + CLI 参数覆盖
  conn/             连接生命周期、握手、心跳、关闭、主机发现
  protocol/         二进制帧编解码、CRC32、分帧器
  rpc/              RPC 客户端、分发器、请求 ID 管理器、方法处理器
  platform/         操作系统特定代码（Windows 防火墙、WSL IP 检测）
  types/            错误类型和脱敏工具
```

## 配置

默认配置路径：`~/.w2w/config.yaml`（两个平台相同）。

```yaml
host: ""                        # 目标主机（空 = 自动发现）
port: 9876                      # TCP 端口
mode: auto                      # auto（自动重连）或 manual（失败退出）
bind_mode: nat                  # nat（0.0.0.0）或 loopback（127.0.0.1）
listen_host: ""                 # 覆盖绑定地址
auth_mode: shared_secret        # shared_secret 或 insecure
secret: ""                      # HMAC 共享密钥（shared_secret 模式必填）
heartbeat_interval: 30s         # 心跳发送间隔
dead_connection_timeout: 90s    # 无帧超时判定为断线
request_timeout: 30s            # RPC 调用超时
reconnect_base_delay: 2s        # 初始重连延迟
reconnect_max_delay: 30s        # 最大重连延迟
max_inflight: 256               # 最大并发在途 RPC 调用
handler_concurrency: 10         # 最大并发处理协程数
allow_insecure: false           # insecure 模式必须设为 true
firewall_scope: auto            # auto、interface 或 private-subnet
```

## 使用方法

### Windows（服务端）

```bash
# 首次设置：生成密钥、创建防火墙规则、可选开机自启
w2w.exe setup-windows -port 9876 -scope interface -auto-start

# 启动监听
w2w.exe serve -config ~/.w2w/config.yaml
```

### WSL2（连接端）

```bash
# 连接到 Windows 主机
w2w connect -port 9876 -mode auto
```

### CLI 参数

```
w2w [command] [flags]

命令:
  serve            以服务模式启动（监听连接）
  connect          以连接模式启动（拨号连接对端）
  setup-windows    Windows 首次设置（防火墙、密钥、开机自启）

参数:
  -version         打印版本号
  -help            打印帮助信息
  -config          配置文件路径
  -host            目标主机（覆盖配置文件）
  -port            目标端口（覆盖配置文件）
  -mode            连接模式：auto 或 manual
  -foreground      保持控制台可见（Windows）
  -debug-console   启用控制台调试输出
```

## 构建

```bash
# 构建当前平台
go build ./cmd/w2w

# 从 Linux 交叉编译 Windows 版本
GOOS=windows GOARCH=amd64 go build -o w2w.exe ./cmd/w2w
```

需要 Go 1.23+，无外部依赖。

## 测试

```bash
# 运行所有测试（含竞态检测）
go test -race ./...

# 运行特定包
go test -v ./internal/protocol/...
go test -v ./internal/conn/...
go test -v ./internal/rpc/...
```

集成测试套件（`internal/conn/integration_test.go`）覆盖完整协议栈：握手、双向 RPC、并发调用、超时处理、重连和错误脱敏 — 全部使用 `net.Pipe` 进行确定性进程内测试。

## 连接状态机

```
listening ──→ handshaking ──→ active ──→ shutting_down ──→ closed
dialing   ──→ handshaking ──→ active ──→ shutting_down ──→ closed
```

- 同一时刻只允许一个活跃连接（活跃时拒绝新连接）
- `auto` 模式：断线后以指数退避自动重连
- `manual` 模式：失败即退出

## 许可证

Apache License 2.0
