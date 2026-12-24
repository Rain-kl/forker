# Forker

**面向长期 Fork 维护的 AI 编程约束与指导框架。**

一条命令即可在任意 Fork 出来的开源项目中初始化完整的指导结构。全部规范、模板与 9 个全生命周期 Skills 通过 Go `//go:embed` 内置在单一可执行文件中，开箱即用。

---

## 它解决什么问题

当你看上一个开源项目、只缺一两个功能而将其 Fork 并交给 AI 编程工具二次开发时，最常见的问题是：

1. **侵入式改造失控**：AI 为了实现一个小功能改遍上游核心文件，还顺手重构、统一格式化。
2. **依赖漂移不明**：不清楚上游改动是否破坏了定制逻辑所依赖的接口、默认值或执行顺序。
3. **上游已原生实现**：上游新版本已覆盖需求，Fork 里却还背着沉重的旧补丁。
4. **同步冲突代价高**：失同步越久，每次 merge/rebase 越像重写一遍。
5. **静默语义回归**：Git 没报冲突，但定制业务规则已经被悄悄绕过或覆盖。

Forker 把防线前移到**开发阶段**，并串起**分析 → 设计 → 契约 → 实现约束 → 审查 → 差异审计 → 上游同步 → 静默冲突审查 → 回归验证 → 补丁退出**的完整闭环。

---

## 30 秒上手

### 1. 一键编译安装

```bash
make              # 编译并安装到 ~/.local/bin/forker（自动覆盖更新）
make update       # 若已关联远端分支，先 git pull --ff-only 再重装
make uninstall    # 卸载已安装的二进制
```

也可自定义安装目录或直接用 Go 命令：

```bash
make INSTALL_DIR=/usr/local/bin install
# 或：
go install ./cmd/forker
```

### 2. 在你的 Fork 项目里一条命令初始化

```bash
cd /path/to/your-fork
forker init
```

自动生成：

```text
your-fork/
├── AGENTS.md                        # AI 开发约束（自动填入探测到的 upstream remote/branch）
├── .fork/
│   ├── manifest.yaml                # 定制补丁清单（L0–L5、seams、upstream_deps、constraints）
│   ├── ledger.yaml                  # 上游同步台账
│   ├── gates.yaml                   # 本地差异与检查阈值
│   └── contracts/
│       └── feature-contract.template.md
└── .agents/
    └── skills/                      # 9 个标准 SKILL.md（Codex / OpenCode / Antigravity 开箱即用）
```

常用可选参数：

```bash
forker init --claude                 # 额外生成 CLAUDE.md (@AGENTS.md) 与 .claude/skills/
forker init --cursor                 # 额外生成 .cursor/rules/forker.mdc
forker init --all-agents             # 一次适配 Codex / OpenCode / Antigravity / Claude Code / Cursor
forker init --minimal                # 仅生成 AGENTS.md 与 .fork/（不往目标仓库写入 skills/）
forker init --extension-root custom/ # 自定义定制代码隔离目录（默认 fork/）
forker init --upstream upstream/main # 显式指定上游基准（默认自动探测 upstream remote）
forker init --dry-run                # 仅预览，不写入磁盘
```

> `forker init` 不会误把 `origin` 当成 `upstream`（因为 Fork 项目的 `origin` 通常是你自己的仓库）。若未配置 `upstream` remote，它会给出 `git remote add upstream <地址>` 提示。

### 3. 日常本地校验命令

```bash
forker skills                        # 查看内置 9 个全生命周期 Skills
forker validate-manifest             # 校验 .fork/manifest.yaml 结构与 L0–L5 规则
forker delta                         # 审计相对上游基准的全量差异、未登记修改与孤儿条目
forker check-diff                    # 检查冲突标记、上游改动体量、未登记修改与 MUST_NOT 模式
forker check-diff --strict           # 严格模式：告警也返回非零退出码（适合 CI / pre-push）
forker status                        # 一眼查看 Fork 健康摘要
```

所有检查命令均支持 `--json` 输出。

---

## 核心方法论：L0–L5 侵入等级

所有 AI Agent 在编写任何代码前，必须自下而上选择满足需求的**最低等级**：

| 等级 | 名称 | 做法 | 默认策略 |
|---|---|---|---|
| **L0** | 配置层 | 仅用上游已有配置、环境变量、CLI 参数（零源码改动） | 允许 |
| **L1** | 扩展接口层 | 使用官方插件、Hook、Middleware、Provider/Registry | 允许 |
| **L2** | 隔离模块层 | 在 `fork/` 新增独立模块、适配器、包装层 | 允许 |
| **L3** | 最小接入层 | 主体在 `fork/`，上游仅留最小薄胶水接入点（Seam） | 允许（须登记 `manifest.yaml` 与 `seams`） |
| **L4** | 局部侵入层 | 直接修改上游核心逻辑或公共 API 语义 | 须论证 L0–L3 不可行 + 人工确认 |
| **L5** | 架构重写层 | 重写上游核心模块或架构 | 强制人工审批 + 退出计划 |

完整规则 `FRK-001` ~ `FRK-012` 与反模式清单见 [docs/METHODOLOGY.md](docs/METHODOLOGY.md)。

---

## 内置 9 个全生命周期 Skills

| Skill | 职责 |
|---|---|
| [upstream-analysis](skills/upstream-analysis/SKILL.md) | 分析上游架构、版本基线与官方扩展点 |
| [extension-design](skills/extension-design/SKILL.md) | 按 L0–L5 设计低耦合、非侵入式实现方案 |
| [feature-contract](skills/feature-contract/SKILL.md) | 登记定制功能契约、上游依赖与约束到 `.fork/` |
| [invasive-change-review](skills/invasive-change-review/SKILL.md) | 审查改动是否越级、混入无关重构或漏登记 |
| [fork-delta-audit](skills/fork-delta-audit/SKILL.md) | 审计 Fork 相对上游的全量差异、未登记修改与孤儿条目 |
| [upstream-sync](skills/upstream-sync/SKILL.md) | 识别基线、分批同步上游、记录 `.fork/ledger.yaml` |
| [semantic-conflict-review](skills/semantic-conflict-review/SKILL.md) | 排查无 Git 冲突标记但业务逻辑被静默破坏的隐性冲突 |
| [fork-regression-test](skills/fork-regression-test/SKILL.md) | 执行语法/契约/差异/定制与上游共存回归验证 |
| [patch-retirement](skills/patch-retirement/SKILL.md) | 评估上游是否已覆盖本地补丁，规划降级或安全退出 |

---

## 仓库结构

```text
forker/
├── cmd/forker/main.go               # Go CLI 入口
├── embed.go                         # //go:embed all:skills all:templates
├── go.mod                           # 纯标准库 Go 模块
├── internal/
│   ├── cli/                         # init / skills / validate-manifest / delta / check-diff / status
│   ├── gitutil/                     # 只读 Git 检测与差异统计
│   ├── guard/                       # Glob 匹配、差异审计与 check-diff 规则引擎
│   ├── manifest/                    # .fork/manifest 与 gates 校验
│   └── miniyaml/                    # 纯 Go 标准库 YAML 子集解析器
├── skills/                          # 9 个全生命周期 SKILL.md（单一事实来源）
├── templates/                       # AGENTS.fork.md、.fork/* 与审查单模板（单一事实来源）
├── docs/
│   ├── METHODOLOGY.md               # L0–L5 模型、FRK-001~012 规则与生态取舍
│   ├── WORKFLOWS.md                 # 开发、审查、同步、退出与失同步抢救工作流
│   ├── STATE_SCHEMA.md              # .fork/ v2 状态模型规范
│   └── AGENT_INTEGRATION.md         # 多 Agent 接入说明
└── AGENTS.md                        # 本仓库自身开发约束
```

## 文档导航

- [方法论与 L0–L5 规范](docs/METHODOLOGY.md)
- [端到端工作流指南](docs/WORKFLOWS.md)
- [`.fork/` 状态模型规范](docs/STATE_SCHEMA.md)
- [多 Agent 接入指南](docs/AGENT_INTEGRATION.md)
- [Skills 技能集索引](skills/README.md)

## 开发与测试

```bash
go test -v ./...
go build -o forker ./cmd/forker
```

## 许可

基于 [MIT License](LICENSE) 开源。
