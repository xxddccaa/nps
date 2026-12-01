# nps

内网穿透服务端 `nps` + 客户端 `npc`，支持 TCP/UDP 转发、域名代理、HTTP/SOCKS5 代理、P2P，带 Web 管理端。

本仓库是 [yisier/nps](https://github.com/yisier/nps) 的维护分支，基线为 0.26.38（提交 `e974cfb`），与上游的主要差异：

- 重写 mux 接收队列：修复连接关闭后读协程空转占满 CPU、协程和缓冲区无法回收的问题。
- 读超时返回标准超时错误，且不再永久关闭连接。
- `update` 命令从本仓库下载，Linux ARM 按 GOARM 选择 v5/v6/v7 包。
- 合入上游 0.26.38 之后的 6 个 bug 修复：P2P 并发崩溃与端口占用、SOCKS5 UDP 地址、Web 面板证书路径与验证码、回退转发流量统计。

协议核心版本仍为 0.26.0，可与上游同核心版本的 nps/npc 互连。

## 下载

从 [Releases](https://github.com/xxddccaa/nps/releases) 下载对应平台的压缩包，服务端和客户端分开打包。`SHA256SUMS` 可用于校验。

## 服务端

```shell
./nps -server        # 交互菜单：安装 / 卸载 / 更新 / 启动 / 停止
```

首次启动会生成 `conf/nps.conf`，其中 Web 密码、`auth_key`、`auth_crypt_key` 为随机值，可在启动日志或配置文件中查看。

默认端口：

| 端口 | 用途 |
| --- | --- |
| 8081 | Web 管理端（用户名 `admin`） |
| 8024 | 客户端连接（网桥） |
| 8025 | 客户端 TLS 连接 |
| 80 / 443 | 域名代理 |

## 客户端

在 Web 管理端复制客户端的启动命令，或直接运行：

```shell
./npc -server=ip:8024 -vkey=xxx                   # 普通连接
./npc -server=ip:8025 -vkey=xxx -tls_enable=true  # TLS 连接
./npc -server=ip:8024 -vkey=vkey1,vkey2           # 多个客户端
./npc                                             # 交互菜单：注册系统服务、启停、更新
```

隧道和域名在 Web 管理端配置。完整用法见上游文档：<https://yisier.github.io/nps>。

## 构建与发布

见 [RELEASE.md](RELEASE.md)。

## 许可证

GPL-3.0。源自 [ehang-io/nps](https://github.com/ehang-io/nps) 和 [yisier/nps](https://github.com/yisier/nps)，保留原版权声明。
