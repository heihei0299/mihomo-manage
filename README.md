# mihomo-manager

mihomo（Clash Meta）代理管理工具，支持安装、订阅更新、服务管理和 TUI。

## 支持平台

- Linux amd64、arm64（需要 systemd）
- Windows amd64、arm64（Windows 10 / Server 2016 或更新版本）

macOS 不受支持。各平台二进制和安装包见 [Releases](https://github.com/heihei0299/mihomo-manage/releases)。

## 安装

### Linux

下载对应架构的二进制并安装：

```bash
sudo install -m 0755 mihomo-manager-linux-amd64 /usr/local/bin/mihomo-manager
```

arm64 用户请将文件名换成 `mihomo-manager-linux-arm64`。也可按发行版选择 Release 安装包：

```bash
# Debian / Ubuntu
sudo dpkg -i mihomo-manager_*_amd64.deb

# Arch Linux
sudo pacman -U mihomo-manager-*-x86_64.pkg.tar.zst
```

Debian/Ubuntu arm64 请使用文件名中的 `arm64` 包。

### Windows

在管理员 PowerShell 中将下载的程序放到固定位置并安装：

```powershell
New-Item -ItemType Directory -Force "$env:ProgramFiles\mihomo-manager"
Copy-Item .\mihomo-manager-windows-amd64.exe "$env:ProgramFiles\mihomo-manager\mihomo-manager.exe"
& "$env:ProgramFiles\mihomo-manager\mihomo-manager.exe" install
$manager = "$env:ProgramFiles\mihomo-manager\mihomo-manager.exe"
& $manager subscription set '订阅 URL 或配置内容'
& $manager subscription sync
```

arm64 请使用 `mihomo-manager-windows-arm64.exe`。安装后服务会使用该程序路径，请保留文件；管理命令和 TUI 请在管理员终端运行。

## 快速开始（Linux）

```bash
# 安装 mihomo 核心（需要 root）
sudo mihomo-manager install

# 设置订阅；只有应用配置这一步需要 root
mihomo-manager subscription set '订阅 URL 或配置内容'
sudo mihomo-manager subscription sync

# 查看状态；不带命令启动 TUI
mihomo-manager status
mihomo-manager
```

## 权限模型（Linux）

- 需要 root 的命令集合由 `--help` 的 Elevation 一节按命令列出；该节由 `cli.NeedsElevation` 渲染，和实际行为同一来源。
- `/opt/mihomo`、`/opt/mihomo-manager` 整棵树、`/run/mihomo-manager` 以及 manager 注册的 systemd 单元都归调用者，安装目录不需要 root 即可编辑。代价是该用户可以替换服务以 root 运行的 mihomo 二进制。
- 由 root 直接发起的任务（例如 systemd 定时订阅更新）读取 `/opt/mihomo-manager/state/owner`，仍把新文件交给记录下来的用户。
- 从旧版本升级后，用新二进制的绝对路径执行一次 `sudo <新二进制> status`，它会交还历史 root 文件并清理中断 apply 留下的 staging 目录。`sudo mihomo-manager` 可能命中 `/usr/bin` 下没有这套逻辑的旧构建。

## 常用命令

```text
mihomo-manager --help
```

`--help` 列出全部命令、参数、环境变量，以及每条命令是否需要 root。

## 覆写文件语义

`override.yaml` 以订阅数据为 base、本地内容为 overlay 合并：映射递归深合并，标量覆盖，`!replace` / `!delete` 指令在任意层级生效，`proxies`、`proxy-groups` 按 `name` 对齐，provider 按映射键对齐，`rules` 插入兜底规则之前。

完整语义与每个错误条件见 [ADR-0013](doc/adr/0013-override-directives-and-identity-arrays.md)，由 `internal/configmerge/merge_test.go` 等测试固定。

升级提示：旧覆写文件中的嵌套指令现在会真正生效；同名节点/策略组/provider 由重复追加变为覆盖；用户规则由订阅 `MATCH` 之后前移到之前。升级后建议先运行 `mihomo-manager config preview` 检查输出变化。

## 代码结构

- `main.go` 只做参数入口、平台门禁和依赖装配。
- `internal/cli`、`internal/tui` 是两种调用界面，只依赖 `internal/manager` 的角色接口。
- `internal/manager` 承载配置、生命周期、服务控制、定时任务编排；`internal/configmerge`、`internal/service`、`internal/scheduler`、`internal/release`、`internal/system`、`internal/lock`、`internal/platform`、`internal/ownership` 是单职责机制包。
- 包间允许的依赖边记录在 [architecture_test.go](architecture_test.go)，测试会拒绝未登记的新包和未登记的内部依赖。

## 许可

GNU GPLv3-or-later
