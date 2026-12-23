# frp-console

便携式 **frp + 饥荒（Don't Starve Together）管理面板**：单个可执行文件、零安装、双击即用。

- frp 官方 dashboard 只管“看”，本工具补上“管”——实例生命周期、配置向导、
  `verify` 校验、热重载、日志与状态。
- 同一个面板也管 DST 服务端：集群接入 / 新建、分片启停、常用配置、Steam 工坊 Mods、steamcmd 更新。
- 产物文件名是 `dstlauncher`（历史命名，功能已覆盖 frp 与 DST）。

> 建实例、启停、dashboard、升级、排障等**分步操作**见 [USAGE.md](USAGE.md)。

## 特性一览

| 方向 | 能力 |
|---|---|
| 分发 | 单 exe；frpc/frps 构建时嵌入、首次运行释放到 `data/bin/`（已存在则不覆盖，可自行换版本） |
| frp 实例 | 创建 / 启动 / 停止 / 重启 / 删除；表单编辑常用参数，**或导入已有 TOML**（按顶层键判定 frpc/frps，缺 `webServer` 可自动补），配置页直接改 TOML，保存前跑 `verify`，通过后热重载运行中的 frpc |
| frp 观测 | 一键打开 frp 原生 dashboard；子进程日志（去 ANSI）；frpc `/api/status`、frps `/api/v2/proxies` |
| DST | 指定集群目录即自动识别 `Master`/`Caves`；或新建集群（`cluster.ini` / `cluster_token.txt`，名称与目录冲突自动进位）；停止发 `c_shutdown()`；**日志页内置游戏内控制台终端**（向分片 stdin 写 Lua 指令并回显输出）；只读写常用配置项，不动其它键 |
| Mods | 免 Key 搜索 Steam 工坊（支持中文）→ 写 `dedicated_server_mods_setup.lua` 下载；按分片勾选启用写 `modoverrides.lua`（保留 `configuration_options` 并备份）；支持批量启用/禁用；自动判定是否已下载 |
| 服务端更新 | **steamcmd 目录默认 `data/steamcmd`**（未配置时自动使用）；一键下载 SteamCMD 并执行 `app_update 343050 validate`；**首次会先跑一轮引导让 SteamCMD 自我更新，再按磁盘结果自动续跑**，进度按轮次显示、`\r` 进度行逐条可见 |
| 桌面体验 | Windows GUI 构建无黑框，托盘菜单；实例进程均无窗口启动；重复双击只打开已运行的面板；单条关闭流程（停全部实例 → 退出） |
| Minecraft /<br>Terraria | **多游戏扩展**：左侧导航切到 Minecraft / Terraria，创建时可选 Java 路径（版本隔离）、目录留空用面板同级默认；启停 / 日志 / 控制台 / 配置编辑 全部复用 DST 已有的面板模式 |
| 开机自启 | 只注册**一条**系统启动项（Windows 当前用户注册表 Run / Linux systemd 系统或用户单元），再按实例勾选的 `autoStart` 逐个拉起 |
| 端口冲突 | 新建表单对照已有 DST 端口，重复时标红提示但**不阻止创建** |

面板默认只监听 `127.0.0.1`。

## 数据布局

所有状态集中在 exe 同级的 `data/`，删掉即恢复初始状态：

```text
dstlauncher(.exe)
data/
├── panel.json                  # 监听地址 / 是否自动开浏览器 / steamcmd 目录
├── bin/{frpc,frps}             # 首次运行从 exe 释放，可手工替换
├── games/<id>/                  # 游戏实例（Minecraft / Terraria）
│   │   ├── meta.json                 # 实例名称/类型/游戏目录/Java 路径
│   │   └── configs/                  # 面板生成的配置文件副本（eula.txt / server.properties / serverconfig.txt）
│   └── steamcmd/                   # SteamCMD 与 DST 服务端的默认目录（未设置时用它）
├── profiles/<id>/              # frp 实例：meta.json + frpc.toml|frps.toml（真实配置，可直接改）
│   └── frpc.store.json         # dashboard 表单编辑代理时生成
├── dst/<id>/meta.json          # DST 实例：指向外部集群目录 + 生成的启动参数
└── logs/                       # <id>.log、dst-<id>.log、panel.log（GUI 构建唯一启动日志）
```

## 快速开始

```bash
./dstlauncher                    # Linux：起面板并自动开浏览器
# Windows：双击 dstlauncher.exe → 托盘图标 + 浏览器，无控制台
```

| 参数 | 说明 |
|---|---|
| `-data <dir>` | 覆盖根目录（状态写入 `<dir>/data/`），环境变量 `FRP_CONSOLE_HOME` 等价 |
| `-listen <addr>` | 覆盖 `data/panel.json` 的监听地址 |
| `-no-open` | 不自动打开浏览器 |
| `-version` | 打印版本 |

## 构建

```bash
go build -o dstlauncher .        # 开发构建：不嵌入 frp，读取 data/bin/ 或 PATH
./build.sh                       # 发布构建：linux/amd64、windows/amd64、linux/arm64、linux/armv7l
```

`build.sh` 按 `FRP_VERSION`（默认 0.71.1）下载对应平台发布包，gzip 后嵌入；产物在
`dist/dstlauncher_<os>_<label>/`，解压缓存 `dist/.cache/frp_<ver>_<os>_<arch>/`（已存在则不联网）。

常用开关：`VERSION`、`FRP_VERSION`、`FRP_MIRROR`（直连 GitHub 失败时的镜像前缀，置空关闭）、
`WINDOWS_CONSOLE=1`（构建带控制台的 Windows 版便于调试）。
完全离线：手动把官方发布包解压进上述缓存目录再构建；macOS 需自行往 `TARGETS` 加 `"darwin arm64"`。

## 发布（GitHub Actions）

`.github/workflows/build.yml`：push `main` 跑 `go vet` + `go test` + 构建并上传 artifacts；
push `v*` tag 额外创建/更新 Release（四个平台产物 + `LICENSE-frp.txt`）。

```bash
git tag v0.8.6 && git push origin v0.8.6     # 约 2-4 分钟后见 Releases
```

## 安全

- 面板无登录、绑定回环地址，**不要**反代到公网；`POST /api/quit` 同样仅回环可达。
- frp dashboard 使用配置里的 Basic Auth（默认用户 `admin`，密码创建时生成，可在 TOML 中改）。
- 生成的 `webServer` 与 `store.path` 只写本机回环地址。

## 架构

```text
main.go                便携布局、HTTP 启动、单实例探测、浏览器打开
internal/app           路径 / 全局设置 / 原子写 / 二进制查找 / 旧布局迁移
internal/store         frp 与 DST 实例的元数据存储
internal/frpx          TOML 生成、verify、dashboard 认证解析、admin API
internal/dst           集群识别、INI 读写、mods 文件、steamcmd 与服务端定位、启动参数
internal/unit          子进程监管：日志、状态、输出环形缓冲（控制台终端）、优雅停止 → 强杀、进程树终止
internal/autostart     开机自启（Windows 注册表 / Linux systemd）
internal/web           JSON API + 内嵌静态页
internal/embedfs       构建时嵌入的 frp 二进制（gzip）
web/                   单页 UI（无构建步骤）
tray_windows.go        Windows 托盘（仅 Windows 编译）
notify_windows.go      GUI 构建下的致命错误对话框
```

`internal/unit` 是通用底座：一个 Unit = 命令 + 工作目录 + 日志 + 停止策略，
frpc/frps 与 DST 的 master/caves 都只是它的 adapter。

## 当前边界

已实现：frp / DST 两类实例的全生命周期、TOML 编辑 + 校验 + 热重载、**导入已有 TOML**、
日志与状态、dashboard 跳转、DST 集群接入与新建、**DST 游戏内控制台终端**、
Mods 管理与批量启停、steamcmd 更新（默认装在 `data/steamcmd`，首次自动引导+续跑）、
**Minecraft / Terraria 服务端管理**（创建/启停/日志/控制台/配置编辑、Java 路径版本隔离）、
开机自启、单文件分发、Windows 托盘 / 单实例 / 统一退出。

暂未支持：实例级崩溃自动重启与退避、启动前端口占用预检（仅表单提示）、
远程 agent、面板登录鉴权。
