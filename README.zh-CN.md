# D2R Offline Farming Bot

> 语言：[Deutsch](README.md) · 简体中文

一个 Windows 桌面应用，用于在**离线**模式下刷取《暗黑破坏神 II：重制版》（Diablo II: Resurrected）。Go 负责读取游戏进程、构建世界模型（World Model）并控制键盘与鼠标；Electron 负责展示队列、路线、Pickit 与历史记录。不涉及、也未实现 Battle.net（战网）在线功能。

个人案例研究：架构与验收由我完成，代码借助 AI 编写。这不是产品，也不鼓励规避暴雪的 EULA。

English: a Windows desktop app (Go core, Electron UI) for repeatable **offline** D2R farming. Personal AI-assisted engineering case study, not an online cheat and not affiliated with Blizzard.

## 职业与流派

死灵法师与锤丁已可游玩。暴风雪女巫即将加入。

![死灵法师骨矛与圣骑士神圣之锤已可游玩，女巫暴风雪开发中](docs/assets/classes/roster.jpg)

<table>
  <tr>
    <td align="center" valign="top" width="33%">
      <img src="docs/assets/classes/necromancer-badge.jpg" width="96" alt="骨矛" /><br />
      <strong>死灵法师</strong><br />
      骨矛 · 已支持
    </td>
    <td align="center" valign="top" width="33%">
      <img src="docs/assets/classes/paladin-badge.jpg" width="96" alt="神圣之锤" /><br />
      <strong>圣骑士</strong><br />
      神圣之锤 · 已支持
    </td>
    <td align="center" valign="top" width="33%">
      <img src="docs/assets/classes/sorceress-badge.jpg" width="96" alt="暴风雪" /><br />
      <strong>女巫</strong><br />
      暴风雪 · 开发中
    </td>
  </tr>
</table>

## 功能特性

- 刷取目标：女伯爵（Countess）、墨菲斯托（Mephisto）、召唤者（Summoner）、尼拉塞克（Nihlathak）、奶牛关（Cow Level）、下层库拉斯特超级箱子（Lower Kurast）
- 战斗流派：死灵法师骨矛、锤丁（神圣之锤圣骑士），均可搭配雇佣兵；暴风雪女巫随后加入
- 自行录制的路线，基于内存世界模型进行回放
- Pickit 配置、城镇功能（鉴定、出售、仓库）、会话队列与有限的路线执行恢复（Run-Recovery）
- 桌面 UI 支持德语、英语与简体中文，并提供 Windows 安装程序

支持分辨率：1280×720 与 1920×1080，根据已绑定窗口的实际客户区自动识别。D2R 由使用者自行启动。1080p 坐标是按 1.5 倍推导的初始值，需在真实 1080p 客户端上校准；相关 UI 锚点（Play、难度对话框、角色选择画面）需在 1080p 客户端重新采集（`configs/ui-1080/`），投影参数（`pathing.projection`）也应调整到 1080p 推荐值。

## 界面

**仪表盘。** 正在地狱难度运行的会话：队列 下层库拉斯特 → 女伯爵 → 墨菲斯托，女伯爵正在塔地下室执行，录制与会话进度、关键指标与最近几次执行。

![仪表盘，含正在执行的女伯爵路线、队列与会话统计](docs/screenshots/dashboard.png)

**录制路线。** 下层库拉斯特的录制：目标（高级符文、宝石）、已满足的前置条件、起点与终点区域、简短指引与参考图，以及用于结束的热键。

![下层库拉斯特的路线录制，含前置条件、路径与参考图](docs/screenshots/route-recording.png)

**Pickit。** 配置工作区：左侧为库，右侧为规则构建。此处为「Countess Standard（女伯爵标准）」，含快速过滤、插槽规则与有序的保留列表。

![Pickit 编辑器，含配置库、规则构建与女伯爵标准规则](docs/screenshots/pickit.png)

## 架构

```
D2R.exe  →  process  →  memory snapshot  →  world model
                                              ↓
Electron UI  ←  loopback API  ←  app  ←  tasks / profile / town / loot
                                              ↓
                                           input (SendInput)
```

寻路（Pathing）、掉落（Loot）与城镇（Town）依赖世界模型，而非原始字节。UI 仅通过 localhost 上的 `internal/api` 通信。输入仅在显式选择加入（Opt-in）后才生效，并始终可通过热键中断。

## 构建方式

分阶段计划、fail-closed 门禁、特性文档，以及每次发布前的更新日志。以游戏内实际验收为准，而不只是测试通过。Agent 的工作规则：[`AGENTS.md`](AGENTS.md)。阶段计划：[`docs/plans/`](docs/plans/)。

当前的工作量/质量评估（v0.24，2026-08-23）：[仓库工作量评估](docs/reviews/repo-effort-evaluation-2026-08-23.md)。第 24 阶段补充了有限的路线执行恢复与起始行为归一化。七月快照（v0.16，四个 Run）保留在 [docs/reviews/](docs/reviews/) 作为对比。

## 许可与边界

[`LICENSE`](LICENSE)：可以查看源码并从中学习。不可以：Battle.net、作为产品销售、与暴雪产生关联。

《暗黑破坏神 II：重制版》是 Blizzard Entertainment, Inc. 的商标。本项目为非官方项目。

## 安装程序与开发

Windows 10/11 x64，未签名的 NSIS 安装程序。SmartScreen 可能会警告。数据目录：`%LOCALAPPDATA%\D2ROfflineFarmingBot\`。

```powershell
powershell -ExecutionPolicy Bypass -File scripts/build-release.ps1 -Version 0.26.0
```

结果：`dist/release/D2R-Offline-Farming-Bot-0.26.0-Setup.exe` 及 SHA-256。安装说明：[`docs/INSTALLATION.md`](docs/INSTALLATION.md)。

本地开发：Windows、Go 1.26+、Node/pnpm。执行 `Copy-Item configs\config.example.yaml configs\config.yaml`，然后 `go test ./...`。UI 位于 `web/`。特性文档：[`docs/features/README.md`](docs/features/README.md)。更新日志：[`docs/CHANGELOG.md`](docs/CHANGELOG.md)。

```
cmd/d2rbot/     入口
internal/       process、memory、world、pathing、input、tasks、profile、town、loot、api
web/            Electron 与 React
configs/        YAML、Pickit、路线
docs/           特性、计划、更新日志
scripts/        发布构建
```
