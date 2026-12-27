# frp-console 操作手册

面向实际使用的分步操作。架构与构建说明见 [README.md](README.md)。

## 1. 启动

### Windows

界面：左侧导航切换 **frp 实例 / DST 服务器**，中间是实例列表，右侧显示配置、
日志与状态；DST 页顶部横栏配置 steamcmd 目录并更新服务端。

1. 把 `dstlauncher.exe` 放到任意目录（建议空目录，如 `D:\dstlauncher\`）。
2. 双击。**不会出现控制台窗口**，托盘出现图标，浏览器自动打开
   `http://127.0.0.1:7600/`。
3. 托盘右键菜单：打开面板 / 打开数据目录 / 退出。
4. 再次双击 exe 只会打开已运行的面板，不会起第二个进程。

启动异常时看 `data\logs\panel.log`（GUI 程序没有控制台可看）。

### Linux

```bash
./dstlauncher            # 控制台运行，日志同时写 data/logs/panel.log
./dstlauncher -no-open   # 不自动开浏览器
```

Ctrl+C 会停止所有实例并退出。

### 首次运行生成

```text
data/panel.json            监听地址、是否自动开浏览器、steamcmd 目录
data/bin/frpc, data/bin/frps         从 exe 内释放，可手工替换
data/profiles/<id>/             每个实例的配置与元数据
data/steamcmd/                  steamcmd 未配置时的默认目录（点“下载 steamcmd”时创建）
data/logs/<id>.log              实例输出
data/logs/panel.log             面板自身日志
```

面板默认只监听 `127.0.0.1:7600`；改端口编辑 `data/panel.json` 的 `listen`，
或用 `-listen 127.0.0.1:7600` 临时覆盖。

## 2. 创建 frpc 实例（客户端）

“新建实例”表单，类型选 **frpc 客户端**：

| 字段 | 填写 |
|---|---|
| 名称 | 显示名，同时生成目录 id（重名自动加 `-2`） |
| serverAddr / serverPort | frps 的地址和 bindPort（默认 7000） |
| token | 与 frps 的 `auth.token` 一致；都没配就留空 |
| 面板端口 | 该实例的 dashboard 端口，默认 7400；多实例不能重复 |
| 面板密码 | dashboard 的 Basic Auth；默认随机生成，写入 TOML 明文 |
| 代理 | 点“+ 添加代理”，逐个填写 |

代理按类型填写：

| 类型 | 必填 | 说明 |
|---|---|---|
| tcp / udp | 名称、localPort、remotePort | remotePort 必须在 frps 的 `allowPorts` 内 |
| http / https | 名称、localPort、域名 | 多个域名逗号分隔；无域名可填 subDomain |
| stcp / xtcp / sudp | 名称、localPort、secretKey | 访问端需相同 secretKey |
| tcpmux | 名称、localPort、域名 | 同 http |

示例：把 Windows 上 DST 的 UDP 端口映射出去（取 frps `allowPorts` 内的两个）：

| 名称 | 类型 | localIP | localPort | remotePort |
|---|---|---|---|---|
| dst-master | udp | 127.0.0.1 | 10999 | 10999 |
| dst-caves | udp | 127.0.0.1 | 10998 | 10998 |

若还要映射 10888 这类端口，先确认它在 frps 的 `allowPorts` 内，否则会被拒绝。

点“创建”：服务端先跑 `frpc verify`，通过才落盘并打开详情页；失败不会留下半成品。

## 3. 创建 frps 实例（服务端）

类型选 **frps 服务端**：

| 字段 | 说明 |
|---|---|
| bindPort | 客户端接入端口，默认 7000 |
| token | 与客户端一致 |
| 面板端口 / 密码 | frps dashboard 与 API，默认 7500 |
| allowPorts | 允许客户端申请的 remotePort，如 `80,10000-12000`；留空不限制 |

> 本机已有一个系统级 frps 在跑（7000 端口、`/opt/frp_0.71.1_linux_amd64`）时，
> 面板里再建 frps 实例必须换 bindPort，或先停掉系统实例再由面板接管。

### 导入已有 TOML

已经手写好 `frpc.toml` / `frps.toml`（或从别处拷来）时，不必照表单重填：

1. “新建 frp 实例”顶部切到 **导入已有 TOML**；
2. 选 **类型**（frpc / frps），点“TOML 文件”选本地文件（内容读进下方文本框，
   **不会改动原文件**），或直接把内容粘进文本框；
3. 名称可留空：依次取 **文件名**（`frpc-dst.toml` → `frpc-dst`）、
   `导入 frpc N` / `导入 frps N`；
4. “缺少 webServer 时自动补充”默认勾选：若原配置没有 `webServer.port`，
   会在**第一个表头之前**插入

   ```toml
   # added by frp-console on import (dashboard + status API)
   webServer.addr = "127.0.0.1"
   webServer.port = 7400        # frps 默认 7500，都会跳过已占用/被占端口
   webServer.user = "admin"
   webServer.password = "<随机>"
   store.path = "./frpc.store.json"   # 仅 frpc
   ```

   取消勾选则原样导入（但面板就打不开该实例的 dashboard、也读不到状态，会给出提示）；
5. 点“创建”：先按顶层键判定类型（把 frps 文件选成 frpc 会直接说明该切哪个类型），
   再跑 `frpc|frps verify`，**校验失败不留半成品**（目录回滚）。

提示：导入的 `webServer.password` 会显示在创建后的提示条与配置页 TOML 里，可随时改。

## 4. 创建 DST 服务器

左侧切到 **DST 服务器**。顶部横栏的 **steamcmd 目录** 已经填好默认值
`<数据目录>/steamcmd`（想放到别处再改，改完点“保存”），右侧是“新建 DST 服务器”。

创建 DST 服务器有两种模式：

- **添加已有集群**：填名称 + 集群目录（必须含 `cluster.ini`，内有 Master/Caves）；
- **创建新集群**：可以**什么都不改直接点创建**——
  - 名称留空 → 自动取第一个没被占用的 `服务器N`（服务器1、服务器2 依次递进）；
  - 集群根目录留空 → 默认 `<面板数据目录>/DoNotStarveTogether`
    （输入框占位符会显示这个默认值）；
  - 集群文件夹名默认 `Cluster_2`，若该目录已存在则自动进位为 `Cluster_3`、`Cluster_4`…
    所以连续点几次“新建”不会报“目录已存在”；
  - 其余可选项：游戏模式、最大玩家、PVP、房间密码、token、是否启用洞穴、三个端口。
- **端口重复**：表单会拉取 `/api/dst/ports`（已有各 DST 实例的分片 `server_port`
  与 `cluster.ini` 的 `master_port`），出现重复时：
  - 对应输入框描红 + 下方红字写明「Master 端口 10999 已被『服务器1 · Master』使用」
    或「Master 端口 与 Caves 端口 都是 10999」；
  - **仅提示，不阻止创建**（取消勾选洞穴后洞穴端口不再参与判定）；
  - 端口超出 1-65535 仍会拒绝，因为那样生成的配置本身无效。

### Mods

- **右上角 Mods**（DST 视图）管理下载列表：
  - 搜索 Steam 工坊（**中英文关键词都支持**，如 `小地图`、`伤害显示`）
    或直接添加工坊 ID/链接；
  - **无需 Steam API Key、无需登录**：关键词搜索走 Steam 社区官方镜像
    （`community.steamstatic.com`、`community.akamai.steamstatic.com`，
    主域 `steamcommunity.com` 被 DNS 污染时依旧可用，会自动切换可用镜像）；
  - **数字 ID** 走公开的 `GetPublishedFileDetails`；结果的大小 / 订阅数
    也由该接口批量补齐，限流时仅显示网页解析到的标题与缩略图；
  - 结果里的“添加”会写入游戏安装目录
    `mods/dedicated_server_mods_setup.lua`；
  - “移出”从下载列表删除；
  - 服务器下次启动时自动下载这些 Mod。
- **详情 → Mods** 控制启用：
  - 每个 Mod 有 Master / Caves 复选框，可逐个切换；
  - 顶部工具条支持**批量操作**：勾选“全选”或用每行的选择框挑几个，
    选“Master + Caves / 仅 Master / 仅 Caves”，点“启用所选 / 禁用所选”，
    一次请求写完（每个分片文件只写一次，不再一个个点）；
  - 批量范围会自动收敛到该集群真实存在的分片；
  - 勾选写入对应分片的 `modoverrides.lua`，已有配置项原样保留；
  - 修改前自动备份 `.bak-时间`，改完需重启服务器。
- **从存档同步 Mod**（把存档里记录的 Mod 自动加到服务器，不用手抄 ID）：
  - 面板把集群目录当成 Mod 来源，读两处记录：每个分片的 `modoverrides.lua`，
    以及世界存档保存世界时写下的 `<分片>/save/session/<会话>/<分片>/modindex`
    （每行/每个字符串 `workshop-<id>`）；
  - 同步动作：**该分片还没列出的**存档 Mod 会被补进它的 `modoverrides.lua`
    并设为启用；整个集群出现过的所有 Mod 都会补进下载列表
    `dedicated_server_mods_setup.lua`（已存在的不重复写，`configuration_options` 原样保留）；
  - **不会反手改你的选择**：已经存在且 `enabled = false` 的条目只补下载、不启用；
  - 触发时机：**接入已有集群时**和**每次启动 / 重启服务器前**自动执行；
    也可以点 Mods 页工具条的“从存档同步 Mod”立刻执行
    （`POST /api/dst/{id}/mods/sync`，返回 `found` / `addedSetup` / `addedOverrides`，
    之后按返回里的 `mods` 刷新列表）；
  - 每次写入同样留 `.bak-时间` 备份；自动同步会在实例启动日志里留一行
    `[panel] … 已从存档同步 Mod：下载列表 +N…`（详情 → 日志可见）。
- **“已下载”判定**：以下位置都会查，避免“实际能用却显示未下载”：
  安装目录 `mods/workshop-<id>`（含符号链接）、配置的 steamcmd 目录、
  从安装目录反推的 `steamapps`、`libraryfolders.vdf` 登记的其它 Steam 库、
  以及系统常见 Steam 前缀（Linux 含 steamcmd 真正写入的 `~/Steam/steamapps`）；
  目录需含 `modinfo.lua` 或至少一个文件才算下好。
- 结果显示大小、订阅数（元数据接口限流时可能只有标题）；搜索失败会提示网络问题。
- 下载仍走官方机制：写入 `dedicated_server_mods_setup.lua`，服务器下次启动时下载。

### 游戏内控制台（详情 → 日志）

DST 专用服务端从**标准输入**读 Lua 指令，面板复用了“停止”用的那条 stdin 管道，
在详情 → **日志** 页下方提供一个小终端窗口：

| 元素 | 说明 |
|---|---|
| 分片下拉 | 选 Master / Caves；留空默认 Master（没有 Master 就用唯一的分片） |
| 常用指令 | `c_save()`、`c_isclear()`、`c_shutdown(true)`、`c_shutdown(false)`；含 `c_shutdown` 的先二次确认 |
| 输入框 | Enter 发送，↑ / ↓ 翻历史；一次只接受一条指令（含换行会被拒绝），上限 512 字符 |
| 输出区 | 每 1.5s 增量拉取该分片的输出（内存环形缓冲保留最近 400 行），发送的指令以 `>` 回显 |
| 清屏 | 只清窗口，不动日志文件 |

要点：

- 只有**该分片正在运行**才能发指令：停止时 POST 返回「Master 未在运行」，
  轮询用的 GET 返回 `running:false` 加原因，窗口不会报错刷屏；
- 指令等价于在服务器控制台里敲（`c_save()` 立即存档；`c_shutdown(true)` 存档并退出，
  与点“停止”同一条路径，`c_shutdown(false)` 不存档）；
- 输出取自该分片子进程的 stdout/stderr，与“启动日志”同源但独立游标，
  切换分片或重启实例都会重置；
- 面板只监听 `127.0.0.1`，这个终端因此也只限本机使用。

### 全局设置（左下角）

侧栏底部「全局设置」集中了跨实例的常用项：

| 项目 | 说明 |
| --- | --- |
| 面板监听地址 | 写入 `data/panel.json`；改成 `0.0.0.0:7500` 可局域网访问，**重启面板后生效**（会校验地址格式） |
| 启动面板时自动打开浏览器 | 对应 `autoOpen` |
| steamcmd 目录 | 与 DST 顶部横栏同一份配置；留空即用默认 `<数据目录>/steamcmd` |
| 随系统启动面板 | 注册/注销**一条**系统启动项 |
| 自启动的服务 | 逐个实例勾选，决定面板启动时拉起哪些 frpc / frps / DST 服务器 |

开机自启动的机制：

- **只注册一条系统启动项**，实例清单存在各自的 `meta.json`（`autoStart` 字段），
  所以随时增删改都不用再碰系统配置；
- Windows：写当前用户的注册表 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`，
  不需要管理员权限；
- Linux：root 身份写 `/etc/systemd/system/frp-console.service`（`multi-user.target`），
  普通用户写 `~/.config/systemd/user/frp-console.service`；生成后用
  `systemd-analyze verify` 可检查通过，`Restart=on-failure` 会在崩溃后 5 秒重试；
- 启动命令固定带 `--no-open`（开机不弹浏览器）与 `--data <数据目录>`；
- 面板启动时会把勾选的实例逐个拉起，结果写进面板日志：
  `auto-started: <名称>` / `auto-start failed: <名称>: <原因>`，不会因某个实例失败而中断；
- 若系统里没有 `systemctl`（或 macOS），对话框会显示“当前系统不支持自动配置”，
  开关置灰，可手动把面板加入该系统的自启方式；
- 面板会回读系统真实状态：如果手动删了注册表项 / unit 文件，`autoLaunch` 会自动校正为关闭。

### steamcmd 更新服务端

DST 顶部横栏：

1. 直接点“下载 steamcmd”即可——未填目录时默认用 `<数据目录>/steamcmd`
   （输入框提示会显示具体路径），下载后“保存”可改到别处；
   目录里已有 `steamcmd.exe` / `steamcmd.sh` 则不会重复下载；
2. 点“更新服务端”。面板直接开始下载/校验：
   `+login anonymous +app_update 343050 validate +quit`；
   SteamCMD 第一次运行会更新自己并重启进程，输出管道可能断开，面板因此**按磁盘结果**判定是否装好；
3. 结束后**按磁盘结果判定**：目录里能检测到服务端就算成功
   （哪怕 `Success!` 那行丢在了被重启的旧进程里）；检测不到就
   **自动接着跑下一轮**（steamcmd 断点续传，已下载部分不会重来），
   首次安装最多 3 轮，已装过的常规更新只跑 1 轮；
4. 状态栏会显示当前阶段：`第 1/3 轮 下载/校验中… Ns` →
   `更新完成，服务端已就绪`；下方小日志实时滚动，进度条那些只用 `\r`
   结尾的行现在也会逐条显示（最多保留 600 行、界面回看最近 200 行），
   往上滚动即可停住细看，滚回底部继续跟随；
5. 完整输出始终追加写进 `data/logs/steamcmd.log`。

服务端装到哪儿了（面板按磁盘结果找它，不用手填路径）：

- Linux 上 `steamcmd.sh` 无论放在哪里，`+app_update 343050` 都把内容写进
  `~/Steam/steamapps/common/Don't Starve Together Dedicated Server`；
  Windows 才是写在 `<steamcmd 目录>/steamapps/common`；
- 面板会依次检查 `<steamcmd 目录>/steamapps/common`、它上一级的 `steamapps/common`、
  `~/Steam/steamapps/common`、`~/.steam/steam` 与 `~/.local/share/Steam`，
  以及 `libraryfolders.vdf` 里登记的其它 Steam 库；仍找不到时错误信息会列出
  **实际查过的目录**；
- 可执行文件优先用 64 位（Linux `bin64/dontstarve_dedicated_server_nullrenderer_x64`，
  Windows `bin64/..._x64.exe`），找不到才退回 32 位的 `bin/...nullrenderer`。

同一时间只允许一个更新任务；每轮下载有 40 分钟上限，
超时或中途退出面板都会结束当前轮，再点一次即从断点继续。

### 配置（详情 → 配置）

只读取、只改常用键，不重建文件：

- `cluster.ini`：房间名、密码、描述、语言、游戏模式、最大玩家、PVP、空服暂停、
  `master_port`、`cluster_key`、`shard_enabled`、`console_enabled`；
- 各世界 `server.ini`：`server_port`、`is_master`、`master_server_port`、
  `authentication_port`；
- `cluster_token.txt`、`adminlist.txt`。

保存只替换这些键，注释、未知键、键顺序和 CRLF 换行保留。

## 5. 实例生命周期

| 按钮 | 行为 |
|---|---|
| 启动 | `frpc/frps -c data/profiles/<id>/<config>`，工作目录为该 profile |
| 停止 | frpc 先调 `/api/stop` 优雅退出，3s 未退再强杀；frps 直接终止 |
| 重启 | 停止后立即启动（改完配置最稳妥的方式） |
| 删除 | 先停进程，再删 `data/profiles/<id>/` 和 `data/logs/<id>.log`，需二次确认 |
| 配置 | 打开详情页（配置 / 日志 / 状态） |

启动后卡片绿点变亮，显示 pid 与 dashboard 端口；Windows 下不会弹控制台窗口。

## 6. 配置编辑

“配置”页是实例的真实 TOML 文件，表单覆盖不到的字段都在这里改。

1. 编辑文本。
2. 点“保存并校验”：先写临时文件跑 `frpc verify`（或 `frps verify`），
   失败则旧文件不动，错误原文显示在顶部横幅。
3. 校验通过后原子替换；若实例正在运行且是 frpc，自动调 `/api/reload` 热加载。
   frps 没有热重载接口，需要“重启”实例。

DST 的“配置”页不是原始文件编辑器，而是常用项表单：加载现有 `cluster.ini` /
`server.ini` / `cluster_token.txt` / `adminlist.txt`，保存时只替换表单对应的键，
其它内容原样保留（详见第 4 节）。

注意：frpc 有两份配置来源——这里的 TOML，和 dashboard 表单写入的
`frpc.store.json`。两者启动时合并；在 dashboard 里改代理不会出现在 TOML 中。

## 7. 使用 frp 原生 dashboard

实例详情右上角“打开 dashboard”，或直接访问：

```text
http://127.0.0.1:<面板端口>/static/
```

- 用户名/密码 = 创建时填的 `webServer.user/password`（TOML 里可见，默认 admin）。
- frpc dashboard 支持查看代理状态、改 TOML 并 Update & Reload、表单增删代理（写 store）。
- frps dashboard 可看客户端/代理/流量。

## 8. 日志与状态

- **日志**：frp 写 `data/logs/<id>.log`，DST 写 `data/logs/dst-<id>.log`；页面每 1.5s
  增量拉取，已去除 ANSI 颜色，保留最近 5000 行，自动滚到底部。
- **状态**：进程 running/pid/启动时间/最后错误；frpc 额外展示 `/api/status`
  （每个代理 running/error），frps 展示 `/api/v2/proxies`。
  面板端口或密码不对时显示 `adminError`。DST 只显示进程状态与工作目录/命令。
- **DST 额外有游戏内控制台**：就在日志页下方，见上文「游戏内控制台（详情 → 日志）」。

## 9. 退出与单实例

- 托盘“退出”、页面右上角“退出”、`POST /api/quit` 三处等价：
  停止所有实例 → 关闭面板 → 进程退出。
- 退出接口只绑定回环地址，不要反代到公网。
- Windows 关闭浏览器不会退出面板；需要托盘退出或页面退出。

## 10. 升级 frp 二进制

`data/bin/frpc(.exe)`、`data/bin/frps(.exe)` 首次运行从 exe 内解压；已存在则跳过。
要换版本：停掉相关实例 → 覆盖 `data/bin/` 下的文件 → 重新启动实例。
面板不会覆盖你手工放入的二进制。

## 11. 构建与打包

```bash
# 开发构建（不嵌入 frp，读 data/bin/ 或 PATH）
go build -o dstlauncher .

# 发布构建：linux/amd64 + windows/amd64
./build.sh

# 需要控制台窗口调试 Windows 版
WINDOWS_CONSOLE=1 ./build.sh

# 指定版本号
VERSION=0.2.1 ./build.sh
```

- 产物：`dist/dstlauncher_<os>_<label>/dstlauncher(.exe)`；`linux_arm64`（64 位 ARM，
  树莓派 64 位系统 / ARM 云服务器）与 `linux_armv7l`（32 位 ARM，`GOARM=7`）。
- ARM 版只能用于 frp 面板管理：SteamCMD 与 DST 服务端只有 x86/x86-64 发布包，
  ARM 机器上“下载 steamcmd / 启动 DST 服务器”不可用（需要 box86 之类转译层）。
- frp 发布包缓存在 `dist/.cache/frp_<ver>_<os>_<arch>/`，存在则不联网。
- 直连 GitHub 失败会自动尝试 `FRP_MIRROR`（默认 `https://ghfast.top/`）。
- 首次构建需要 Go 模块网络（托盘依赖）；离线时提前 `GOOS=windows go mod download`。
- macOS：把 `frp_0.71.1_darwin_arm64.zip` 解压进缓存，并在 `TARGETS` 加 `"darwin arm64"`。

## 12. 故障排查

| 现象 | 原因 / 处理 |
|---|---|
| Windows 启停实例弹黑框 | 0.2.0 及更早的 bug；升级 0.2.1。若仍出现，先结束残留的旧 `dstlauncher.exe`/`frpc.exe` |
| 双击后什么都没发生 | 看 `data/logs/panel.log`；若面板已在运行，第二次只打开已有面板，属正常 |
| DST 启动报“集群目录不存在/没有 cluster.ini” | 选到 `Cluster_2` 这一层，不要选 `DoNotStarveTogether` 或 `bin64` |
| 启动报“未设置 steamcmd 目录” | 在 DST 顶部横栏填目录并保存 |
| 启动报“未找到服务器，请先点击‘更新服务端’…” | 先点“更新服务端”装 343050。面板会查 `<steamcmd 目录>/steamapps/common`、Linux 上 steamcmd 真正写入的 `~/Steam/steamapps/common`、`~/.steam/steam`、`~/.local/share/Steam` 及 `libraryfolders.vdf` 里的其它库；错误信息里会列出实际查过的目录，装在别处就移进其中之一（或把 steamcmd 目录指到那个 Steam 根目录）。服务端实际装在 `<Steam 根>/steamapps/common/Don't Starve Together Dedicated Server` |
| 更新状态长期“更新中” | steamcmd 可能在校验/下载；看下方日志，每轮超过 40 分钟会超时 |
| 更新报 `cannot execute: required file not found`（退出码 127） | SteamCMD 是 32 位程序，宿主缺少 32 位运行库。安装：Ubuntu/Debian `sudo dpkg --add-architecture i386 && sudo apt-get update && sudo apt-get install -y libc6:i386 libstdc++6:i386`；Fedora/RHEL `sudo dnf install -y glibc.i686 libstdc++.i686`；Arch `sudo pacman -S lib32-glibc lib32-gcc-libs`（面板会按发行版直接给出该命令） |
| DST 没识别到世界 | 世界目录里缺少 `server.ini`；面板只认带该文件的一级子目录 |
| DST 停止后还有进程 | 发送 `c_shutdown()` 后 10s 仍存活会杀进程树；若分片不读 stdin，直接走强杀 |
| 日志 `databundles/*.zip skipped` 且 `main.lua` 加载失败 | 工作目录必须是对应 `bin`/`bin64`（0.5.2 起已按 exe 所在目录启动） |
| 启动报“UDP 端口已被占用” | 旧服务器/其它程序占着端口；先在任务管理器结束旧的 DST 进程 |
| 日志出现 `CFileWriterThread` Assertion | 通常是进程提前退出后的次生错误；先看日志更上面的配置/路径错误，并确认端口未被占用 |
| 面板端口被其他程序占用 | 弹错误对话框；改 `data/panel.json` 的 `listen` 或加 `-listen` 换端口 |
| 代理状态 `port not allowed` | 该 remotePort 不在 frps 的 `allowPorts` 内 |
| dashboard 401 | 用 TOML 里的 `webServer.user/password`；默认 admin |
| `config rejected by frpc` | 按提示修正；未知字段会被严格模式拒绝 |
| `frpc not found` | `data/bin/` 和 exe 同级都没有；删掉 `data/bin/` 让内置版本重新解压，或手工放入 |
| 托盘没有图标 | 远程会话/锁屏下可能注册失败；面板照常可用，退出用页面按钮或任务管理器 |
| 改了配置但没生效 | 运行中的 frpc 会自动 reload；frps 需要重启；dashboard 表单改的是 store.json |
| 日志乱码/带颜色码 | 面板返回日志时已去 ANSI；直接看 `logs/*.log` 可能仍带颜色，属正常 |
| 首次“更新服务端”日志像断在中间 | 已由面板处理：直接按磁盘结果判定并自动续跑；仍中断时再点一次即从断点继续（完整输出见 `data/logs/steamcmd.log`） |
| 更新结束却没写 Success! | 只要目录里检测到 Dedicated Server 就算成功；确实没装上则提示“继续第 N 轮”，可手动再点 |

## 13. 安全

- 面板与 dashboard 都只绑定 `127.0.0.1`；不要做公网反向代理。
- dashboard 密码明文存在 `data/profiles/<id>/frpc.toml`，注意本机权限。
- `POST /api/quit` 无鉴权，但仅回环可达；它等价于“停止一切并退出”。
- `POST /api/dst/{id}/console` 会在游戏服务端里执行 Lua，同样仅回环可达：
  能打开本机面板的人就等于拥有服务器控制台。
- 导入 TOML 不改你选的原始文件，只在 `data/profiles/<id>/` 下另存副本；
  若原配置的 `webServer.addr` 是非回环地址、或干脆没写（frp 默认监听所有网卡），
  创建时会给出提示。
