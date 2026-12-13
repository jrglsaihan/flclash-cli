# FlClash CLI

Windows PowerShell 与 macOS 终端的独立客户端。直接使用 [FlClash 分支的 Mihomo 内核](https://github.com/chen08209/Clash.Meta/tree/fea29264f541cba170bb8b7dda84697aa1dbcc3b)。本项目由社区独立开发，与 FlClash 官方无隶属关系。默认仅在终端运行，按需开启本机网页控制台。

> **使用声明**　本软件仅供学习交流，禁止用于任何违法活动。使用者须遵守适用法律，并自行承担使用所产生的责任及法律纠纷。在法律允许的范围内，作者不承担相关责任。

## 下载和启动

在 [Releases](https://github.com/jrglsaihan/flclash-cli/releases) 下载一个匹配的文件。可用 macOS 的 `shasum -a 256 文件名` 或 PowerShell 的 `Get-FileHash 文件名 -Algorithm SHA256` 与同版本 SHA256SUMS 比较。发行包未进行商业代码签名或 Apple 公证。

| 电脑 | 可执行文件 |
|---|---|
| Apple 芯片 Mac | `flclash-cli-darwin-arm64` |
| Intel Mac | `flclash-cli-darwin-amd64` |
| Windows x64 | `flclash-cli-windows-amd64.exe` |
| Windows ARM64 | `flclash-cli-windows-arm64.exe` |

需要自备可信的 Clash/Mihomo YAML 或返回 YAML 的 HTTPS 订阅。程序不提供服务器、订阅或节点。使用 start 时会创建虚拟网卡并修改本机路由，按配置规则为整机分流。Windows 版本内置 Wintun 0.14.1。请先关闭冲突的 VPN，保持终端窗口打开。正常退出时程序关闭虚拟网卡，强制结束进程或系统故障时无法保证清理完成。

### v1.1.0 本机网页与 Windows 系统代理

已经导入配置时，在 Windows 的“准备 >”输入 `ui proxy` 可启用当前用户系统代理并打开浏览器。系统代理模式不启动 TUN，只有遵循系统代理的应用会使用它。请先退出其他代理客户端，避免互相覆盖。Windows 的 PAC 自动代理和受管理的策略可能影响实际行为。

- 在 PowerShell 中运行 `.\flclash-cli-windows-amd64.exe ui proxy`。只需命令行时用 `proxy`。两种用法都可以在末尾加配置编号。
- Windows 管理员终端或 macOS 的 sudo -H 可使用 `ui` 启动 TUN 和网页，等效于先输入 `start`，连接后再输入 `ui`。
- 运行时输入 `ui` 打开或重新打开网页，输入 `ui off` 停止网页服务并作废链接，代理仍会运行。网页支持搜索、选择节点、切换配置与策略组、单项或整组测试、实时速率和操作记录。
- 网页仅监听 127.0.0.1 的随机端口，CLI 显示的临时链接包含本次会话的密钥，请勿转发或截图。不要将控制台通过反向代理对外开放。关闭标签页不会断开连接。
- 输入 `exit` 正常退出。Windows 版仅在用户选择 proxy 时临时更改当前用户的 ProxyEnable 和 ProxyServer，保存待恢复状态到本机配置目录。异常强退可用 `restore` 重试恢复。若其他程序已经改用不同代理地址，程序会保留该地址。
- 诊断时先退出所有代理程序，输入 `probe` 测试缓存配置第一个策略组，不设置系统代理或虚拟网卡。再在相同的配置、策略组下比较 `proxy` 和 `start` 运行期间的 `test` 结果。内核会通过候选项向 https://www.gstatic.com/generate_204 发送 HEAD 请求，单个测试站点的结果不能代表所有应用。诊断只显示错误类别，不打印原始网络错误。

### macOS

在文件所在目录操作。以 Apple 芯片为例，Intel 请将文件名中的 arm64 改成 amd64。用同一权限执行导入、查看和启动，避免读取不同账户的配置库。

```sh
chmod +x ./flclash-cli-darwin-arm64
sudo -H ./flclash-cli-darwin-arm64 import ./config.yaml home
sudo -H ./flclash-cli-darwin-arm64 start
```

### Windows

从 v1.0.1 开始，直接打开 Windows 版 EXE 就会进入命令菜单。Intel 与 AMD 的 64 位电脑都选 **windows-amd64.exe**。请先完整解压，右键 EXE 选择“以管理员身份运行”。看到 `准备 >` 后，可以依次输入 `import "C:\配置文件夹\config.yaml"`、`profiles`、`start`，路径请换成自己的文件。也可用 `import --url` 导入订阅。如果已经导入过，直接输入 `start` 即可。菜单中输入 `exit` 退出。

也可以继续使用 PowerShell，带参数调用与旧版一致。

在文件所在目录使用管理员 PowerShell。以 x64 为例，ARM 电脑请将 amd64 改成 arm64。

```powershell
.\flclash-cli-windows-amd64.exe import .\config.yaml home
.\flclash-cli-windows-amd64.exe start
```

### 网址导入

将上面的 `import ./config.yaml home` 换成 `import --url home`，在隐藏提示中粘贴 HTTPS 地址并按回车。请勿把含密钥的网址作为命令参数或配置名称。可选的名称必须唯一。先导入多份配置再启动，新增配置前先退出运行中的会话。

| 启动前的参数 | 用途 |
|---|---|
| `check 文件路径` | 在临时目录中解析配置，不启用 TUN，不持久化配置 |
| `import 文件路径 [名称]` | 复制、校验并选中本地配置，不改原文件 |
| `import --url [名称]` | 导入 HTTPS 订阅并选中 |
| `profiles` | 查看编号、类型和更新时间 |
| `start [编号]` | 前台连接，省略编号时沿用上次选择 |
| `help`、`version` | 查看帮助、程序及内核版本 |

### 连接中

在同一窗口输入下列命令，编号从 1 开始。

| 命令 | 用途 |
|---|---|
| `status`、`traffic` | 运行时间、当前查看的策略组、节点、即时速率和累计流量 |
| `groups`、`group 2` | 列出策略组、切至第 2 组查看 |
| `nodes`、`use 3` | 显示当前组的候选项、选择第 3 项。选项可能也是策略组 |
| `test`、`test 2` | 测试当前组或第 2 项，最多 6 路并发，单项限时 8 秒 |
| `ui`、`ui off` | 打开本机网页、停止网页服务 |
| `profiles`、`switch 2` | 列出配置、加载第 2 份配置 |
| `update` | 手动刷新当前订阅 |
| `logs` | 本次会话最近 40 条操作提示，不记录访问内容 |
| `exit`、Ctrl+C | 停止连接并退出 |

TUN 已启动表示内核启动了虚拟网卡，不代表所有节点可用。规则决定每条新连接使用的策略组，切换节点不会重写规则或迁移既有连接。负载均衡等组可能不允许手动选择。

## 兼容性及数据

- 支持单份 YAML 配置、HTTPS YAML 订阅（上限 16 MiB）。支持 inline 及使用 HTTPS 的代理和规则提供者。暂不支持整机备份 ZIP、覆写脚本、裸节点列表、加密配置及依赖外部本地文件的规则集。
- 强制规则模式，沿用节点、策略组、规则及 DNS 配置。程序接管 TUN 和 DNS 开关，忽略配置里的入站监听、外部控制器等系统设置。缺少规则时使用第一组，只有节点时创建选择组。没有选组而由规则直接指定节点时，切换 GLOBAL 不会改变这些规则。
- 当前订阅在启动、切换时检查更新时间，每满 24 小时自动刷新。更新失败用已验证缓存，过期后约 1 小时重试。加载失败尝试回退，回退失败停止连接。选择按配置和组名分别保存。
- 仅导入可信来源。解析地理规则可能下载资源，运行时内核会按配置连接 DNS、规则源、代理及测速地址。配置、订阅和密钥保存在本机配置库中，**未做静态加密**。macOS 使用当前运行账户的 `~/Library/Application Support/flclash-cli`（sudo -H 通常为 root），Windows 使用 `%AppData%\flclash-cli`。请勿公开配置库、缓存或终端截图中的敏感信息。

## 从源码构建

使用 go.mod 指定的 Go 工具链和 POSIX shell。在 macOS 或 Windows 执行原生测试，在带 shasum 的构建环境执行跨平台构建。

```sh
CGO_ENABLED=0 go test -trimpath -tags with_gvisor ./...
CGO_ENABLED=0 go test -trimpath -tags with_gvisor -bench . -benchmem
./build.sh
```

四个文件与 SHA256SUMS 写入 dist。CI 在 Windows 和 macOS 运行非特权测试并交叉构建全部版本。测试覆盖解析、模拟 HTTPS 更新、回退、配置隔离、单实例锁及无网卡的内核加载。基准仅对比同一示例的解析成本。真实 TUN 路由、断线清理和吞吐量需在隔离设备上单独验证。

## 许可

项目源码按 [GNU GPL v3](LICENSE) 发布。内核版本和依赖校验值分别见 go.mod、go.sum。Windows 内嵌驱动适用 [Wintun 二进制许可](WINTUN-LICENSE.txt)。
