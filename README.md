# Forker

**面向长期 Fork 维护的 AI 编程约束与指导框架。**

Forker 帮助 AI 维护与上游共享 Git 历史的长期分支。**先明确用户依赖什么行为，再决定改哪里、如何跟进上游、何时删除本地实现。** [方法论](docs/METHODOLOGY.md) 给出判断原则，[10 个 Skills](skills/README.md) 把原则落实到具体任务。Go CLI 用于分发规则、整理差异和核对记录。

---

## 它解决什么问题

当你看上一个开源项目、只缺一两个功能而将其 Fork 并交给 AI 编程工具二次开发时，最常见的问题是：

1. **侵入式改造失控**：AI 为了实现一个小功能改遍上游核心文件，还顺手重构、统一格式化。
2. **依赖漂移不明**：不清楚上游改动是否破坏了定制逻辑所依赖的接口、默认值或执行顺序。
3. **上游已原生实现**：上游新版本已覆盖需求，Fork 里却还背着沉重的旧补丁。
4. **同步冲突代价高**：失同步越久，每次 merge/rebase 越像重写一遍。
5. **静默语义回归**：Git 没报冲突，但定制业务规则已经被悄悄绕过或覆盖。

先用 [fork-lifecycle](skills/fork-lifecycle/SKILL.md) 判断是否需要长期分叉。对每项定制记录目的、上游依赖、验证步骤和退出条件。按支持线跟踪同步、发布、回滚和迁回上游。跨仓库快照导入或无共同祖先的项目需要另行建立可追溯的来源关系。

---

## 如何让 AI 处理一次同步

可直接给 Agent 这段任务，先看它如何判断。

> 分析目标版本对这个 Fork 的影响，先别改代码。从现有用户入口列出必须保留的行为，检查新增入口是否绕过定制，找出上游已有的等价功能。说明冲突双方各自要解决的问题、最小修复、下一次如何避免和验证办法。涉及功能增减、兼容性或数据迁移的选择，给出方案和影响，等我决定。

合格的回答要能区分下面四种情况。详见 [AI 决策方法](docs/METHODOLOGY.md#一次同步中的判断顺序) 和 [报表导出案例](skills/upstream-sync/SKILL.md#报表导出案例)。

| 现场 | Agent 应该做什么 |
|---|---|
| 本地和上游反复改同一函数 | 查双方意图和历史冲突，在稳定边界保留最小接入，验证两边行为 |
| 合并干净，新增入口绕过了定制 | 从用户入口复现差异，阻断验收，检查旧入口、新入口和关闭定制时的表现 |
| 上游新增了同类功能 | 在隔离环境只用上游实现复测，主动提出可删除和仍需保留的部分 |
| 修复会改变默认行为或放弃一项能力 | 说明谁受影响、可选结果、推荐理由和回退办法，先问用户再改 |

可直接阅读 Skills，使用 Git、项目测试和现有评审记录开展分析。没有 CLI 时照样说明证据和缺口。采用 Forker 台账验收的仓库需另外完成下方检查。

## 安装与本地检查

### 1. 一键安装

推送到 GitHub 后，CI 会对 `main` 分支的每一次提交执行集成校验并自动发布新构建（版本号直接取 12 位 commit hash，无需打版本 Tag，统一更新滚动 `latest` Release）：

```sh
curl -fsSL https://raw.githubusercontent.com/rain-kl/forker/main/install.sh | sh
```

自定义安装目录：

```sh
curl -fsSL https://raw.githubusercontent.com/rain-kl/forker/main/install.sh | INSTALL_DIR=/usr/local/bin sh
```

> 脚本会自动识别 `linux`/`darwin`、`amd64`/`arm64`，校验 SHA-256 并原子替换安装；如需指定其他仓库或镜像，可传 `FORKER_REPO=<owner>/<repo>` 或 `FORKER_BASE_URL`。

### 2. 从源码编译安装

```bash
make              # 编译并安装到 ~/.local/bin/forker（版本号为最新 commit hash）
make update       # 若已关联远端分支，先 git pull --ff-only 再重装
make uninstall    # 卸载已安装的二进制
```

也可自定义安装目录或直接用 Go 命令：

```bash
make INSTALL_DIR=/usr/local/bin install
# 或：
go install ./cmd/forker
```

### 3. 在你的 Fork 项目里一条命令初始化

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
│   ├── version.json                 # 已安装的 Forker 版本、选项与托管文件校验清单
│   ├── reviews/                     # 侵入审查、语义核查和补丁退出评估模板
│   └── contracts/
│       └── feature-contract.template.md
└── .agents/
    └── skills/                      # 10 个标准 SKILL.md（Codex / OpenCode / Antigravity 开箱即用）
```

常用可选参数：

```bash
forker init --cursor                 # 额外生成 .cursor/rules/forker.mdc
forker init --all-agents             # 启用额外工具适配文件（目前含 Cursor 规则）
forker init --minimal                # 仅写入 AGENTS.md 区块与 .fork/（不往目标仓库写入 skills/）
forker init --extension-root custom/ # 自定义定制代码隔离目录（默认 fork/）
forker init --upstream upstream/main # 显式指定上游基准（默认自动探测 upstream remote）
forker init --no-commit              # 跳过初始化后的自动 Git 提交
forker init --dry-run                # 仅预览，不写入磁盘
forker init --update-skills --dry-run # 预览仅刷新 .agents/skills/ 同名内置技能
```

> - Claude Code、Codex、OpenCode、Antigravity 统一使用默认的 `AGENTS.md` 和 `.agents/skills/`，不会单独生成 `CLAUDE.md` 或 `.claude/`。
> - `AGENTS.md`（若项目已有则复用现有 `AGENTS.md`/`agents.md`）使用 `<!-- forker:start -->` / `<!-- forker:end -->` 标记包裹，**不会覆盖项目原有内容**；传 `--force` 也仅更新标记区块内部。
> - 在 Git 仓库中执行 `forker init` 时，会自动写入 `.fork/version.json` 并仅暂存/提交 Forker 写入的文件（提交包含 `Forker-Version` Trailer；若暂存区已有其他未提交改动会中止提交以免混入）。
> - `forker init` 不会误把 `origin` 当成 `upstream`（因为 Fork 项目的 `origin` 通常是你自己的仓库）。若未配置 `upstream`，请先核实仓库地址、跟踪分支和本地引用。

### 4. 升级已有 Fork 项目中的工作流

当本机 `forker` CLI 升级后，进入目标 Fork 项目运行：

```bash
forker upgrade --dry-run             # 预览将删除的旧版托管文件与写入的新版内容
forker upgrade                       # 依据 .fork/version.json 与旧版本提交删除旧工作流、重装新版并自动提交
forker upgrade --force               # 同版本强制重装，或覆盖已被本地修改的托管文件
forker upgrade --no-commit           # 仅更新文件，不自动提交
```

升级规则：
- 读取 `.fork/version.json` 中的旧版本与安装选项，并结合 `Forker-Version` Trailer 定位当时提交记录，清除旧版安装的全部托管工作流文件（包括新版中已重命名或删除的 Skill/模板）和旧标记区块，再写入当前版本。
- **始终保留**用户治理状态（`.fork/manifest.yaml`、`.fork/ledger.yaml`、`.fork/gates.yaml`、自定义契约与审查记录）以及 `AGENTS.md` 中标记区块外的所有内容。若旧版本曾生成过 `CLAUDE.md` 标记区块或 `.claude/skills/`，升级时会自动清理并迁移到统一的 `AGENTS.md` 与 `.agents/skills/`。
- 若检测到旧版托管文件被本地改动，默认中止升级以免覆盖，确认后可传 `--force`。

### 5. 安全卸载 / 移除

```bash
forker remove --dry-run              # 预览将删除和修改的内容
forker remove                        # 移除标记区块、Forker Skills 与未写入数据的 .fork/
forker remove --keep-state           # 始终保留 .fork/ 目录
forker remove --purge                # 连同包含定制记录的 .fork/ 一并删除
```

`forker remove` 只删除 `<!-- forker:start -->` 与 `<!-- forker:end -->` 之间的内容（保留项目原有 `AGENTS.md` 内容；若移除后为空文件则一并删除），只移除与当前内置版本一致的技能入口和 Cursor 规则。若旧版本曾安装 `CLAUDE.md` 标记区块或 `.claude/skills/`，也会一并安全清理。自定义文件、已修改的模板和无法按默认配置重建的 `.fork/` 会保留。

### 6. 日常本地校验命令

```bash
forker skills                        # 查看内置 10 个全生命周期 Skills
forker validate-manifest             # 校验 .fork/manifest.yaml 结构与 L0–L5 规则
forker delta                         # 审计相对上游基准的全量差异、未登记修改与孤儿条目
forker check-diff                    # 工作树差异、清单与台账、冲突标记和字面量约束
forker sync-plan                     # 只读列出上游区间、命中的补丁与待执行验证
forker sync-plan --target v2.0 --json # 固定待合入版本，保留执行前的审查范围
forker sync-plan --pick <sha>        # 只分析某个单父提交
forker check-diff --strict           # 严格模式：告警也返回非零退出码（适合 CI / pre-push）
forker status                        # 一眼查看 Fork 健康摘要
```

所有检查命令均支持 `--json` 输出。在目标仓库根目录运行，或传 `--repo <根目录>`。使用本地 Git 引用，需要最新版本时先自行核对并 fetch 上游。

| 要回答的问题 | 用哪个命令 | 如何解读 |
|---|---|---|
| 我们携带了哪些差异 | `delta` | 共同祖先 → HEAD。另列未提交路径，不把它们计入已提交统计 |
| 这次 PR 带来了什么 | `check-diff --base <PR目标分支> --strict` | 共同祖先 → 当前工作树，涵盖暂存、未暂存及未忽略的新文件。部分暂存需另审索引，CI 用干净检出 |
| 本轮上游更新会影响哪些契约 | `sync-plan` | 上次完整验收点 → 上游目标。尚未验收时明确标注推断起点。列出全部定制、优先复测项、冲突历史和退出候选 |
| 能否交付 | [工作流](docs/WORKFLOWS.md) | 对比同步前后真实测试、升级与回滚证据。静态检查通过不能证明运行行为或发布结果 |

`check-diff` 在基准无法解析、配置无效、未登记上游文件超限或字面量约束失败时返回非零。`--strict` 也阻断告警。`delta`、`status` 和 `sync-plan` 供分析使用。Forker 不自动执行仓库配置中的命令，不合并、不推送。

### 同步前后如何验收

```bash
# 在干净工作树中生成，原文件留在仓库外，供本轮验收使用
plan=$(mktemp)
forker sync-plan --json > "$plan"
# 按计划的固定 SHA 集成，先提交代码、测试和清单
# 实测候选提交，按结果只修改 .fork/ledger.yaml
forker check-diff --strict --sync-plan "$plan"
```

- 同步时逐个核对 `features` 的用户入口、行为和上游替代方案。`impacts` 用于安排优先级。即使 Git 零冲突，也要实测定制、上游原有功能、新增功能和双方共存。
- 冲突修复要记录根因和下次如何避免。涉及舍弃、缩减、替换功能或改变兼容性时，Agent 需先说明影响和选项，等用户决定再改。
- 普通 `--strict` 检查上游基线和台账。同步验收加 `--sync-plan` 核对原计划、逐项处置和已测试的代码版本。CLI 无法认证决策人或测试输出，需审查原始证据。具体步骤见[同步工作流](docs/WORKFLOWS.md#先固定区间再执行)。

### 已有项目升级

先查看 [状态兼容说明](docs/STATE_SCHEMA.md#5-已有项目升级)。`forker init --update-skills` 会覆盖同名内置技能入口，请先检查本地定制。它保留其他文件和规则区块。`init --force` 会刷新托管规则区块、同名技能及模板，保留已有 manifest、ledger 和 gates。升级后对照项目的真实上游和隔离目录核对这些文件。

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

## 内置 10 个全生命周期 Skills

| Skill | 职责 |
|---|---|
| [fork-lifecycle](skills/fork-lifecycle/SKILL.md) | 评估是否建 Fork、支持线、安全回补、发布回滚和整体退出 |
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
│   ├── cli/                         # init / skills / validate-manifest / delta / check-diff / sync-plan / status
│   ├── gitutil/                     # 只读 Git 检测与差异统计
│   ├── guard/                       # Glob 匹配、差异审计与 check-diff 规则引擎
│   ├── manifest/                    # 清单、台账和门禁配置校验
│   └── miniyaml/                    # 纯 Go 标准库 YAML 子集解析器
├── skills/                          # 10 个全生命周期 SKILL.md（单一事实来源）
├── templates/                       # AGENTS.fork.md、.fork/* 与审查单模板（单一事实来源）
├── docs/
│   ├── METHODOLOGY.md               # L0–L5 模型、FRK-001~012 规则与生态取舍
│   ├── WORKFLOWS.md                 # 开发、审查、同步、退出与失同步抢救工作流
│   ├── STATE_SCHEMA.md              # 清单及门禁 v2、台账 v3 与迁移说明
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
