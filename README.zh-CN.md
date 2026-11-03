# fleetd

[English](README.md) · [使用文档](https://weiyi0.github.io/fleetd/zh/)

自己部署的服务器、软路由统一管理工具：一个服务端，每台机器装一个小客户端，在网页后台查看监控、接收告警、执行命令、打开终端。

![机器总览](docs/screenshots/overview-zh.png)

fleetd 最核心的设计：**服务端被攻破，也无法在你的机器上执行命令。**每条命令都在你的浏览器里用私钥签名，服务端拿不到这个私钥；每台机器允许做什么，也由它自己的配置决定。

## 功能

- **监控**：CPU、内存、负载、硬盘、网速、失败的 systemd 服务、Docker 容器、WireGuard 对端，保留 7 天历史。
- **告警**：离线、CPU 或内存持续过高、硬盘快满、服务失败、容器异常、WireGuard 握手超时，可选邮件通知。
- **命令和终端**：一次在多台机器上执行命令，或在浏览器里打开终端。都必须有你的签名，其他命令一律拒绝。
- **按机器分配权限**：`monitor`（只监控）、`allowlist`（只能执行预先定义的动作）、`full`（完全开放），写在客户端自己的配置里。
- **客户端主动连接**：被管理的机器不用开放任何端口，NAT 后面的软路由也能用；通信用 Noise 端到端加密（和 WireGuard 同一套密码学）。
- **一键安装**：支持 systemd 系统和 OpenWrt / iStoreOS；客户端支持**签名的远程更新**。
- 单文件程序，服务端用 Go 写，数据存 PostgreSQL。
- 后台支持中文和英文；告警和邮件的语言在服务端配置 `language: zh`。

## 截图

| 机器详情 | 在多台机器上执行签名命令 |
|---|---|
| ![机器详情](docs/screenshots/machine.png) | ![命令](docs/screenshots/commands.png) |

## 和其他工具的区别

| | fleetd | 哪吒 | Zabbix | Ansible |
|---|---|---|---|---|
| NAT 后面的机器 | 支持 | 支持 | 支持 | 不支持（要 SSH 连进去） |
| 远程命令 | 浏览器签名 | 信任面板 | 可开启，不签名 | 走 SSH |
| 服务端被攻破能否执行命令 | **不能** | 能 | 开启了就能 | 不适用 |
| 客户端体积 | 一个 7 MB 程序 | 一个程序 | 客户端 + 很重的服务端 | 机器上不装东西 |

## 快速试用（Docker）

```sh
git clone https://github.com/weiyi0/fleetd && cd fleetd
docker compose up -d
docker compose run --rm fleetd admin-add admin   # 设置密码；加 -totp 开启两步验证
```

打开 <http://localhost:8480>。正式使用请放在 HTTPS 后面。

## 正式部署

步骤和 [README.md](README.md#production-setup) 一致：

1. 在自己电脑上生成发布私钥：`go run ./server/cmd/fleetd-release keygen -key release.key`，私钥离线保存并备份。
2. `VERSION=0.1.0 deploy/build.sh` 编译，按 README 安装服务端，前面放一个支持 WebSocket 的 HTTPS 反向代理。
3. 在后台「设置」上传 `bin/fleetd-agent-<版本>-<架构>.release`。
4. 在「设置」里为这个浏览器生成签名密钥，之后新装的机器会自动信任它。
5. 在「设置」复制安装命令，到每台机器上以 root 执行。机器出现在「等待批准」后，核对指纹一致再批准。

## 开发

```sh
cd web && npm install && npm run dev     # 前端开发服务器，/api 代理到 127.0.0.1:8480
go test ./...                            # 单元测试
FLEETD_TEST_DB=postgres://user:pass@localhost/postgres?sslmode=disable go test ./...   # 含端到端测试
```

架构和安全设计见 [docs/design.md](docs/design.md)。

## 安全

漏洞报告方式和加固清单见 [SECURITY.md](SECURITY.md)。

## 协议

[MIT](LICENSE)
