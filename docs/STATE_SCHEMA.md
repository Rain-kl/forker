# `.fork/` 状态模型规范

Forker 采用 **Git 原生、可 diff、可 PR 审查** 的状态目录 `.fork/` 来持久化 AI 无法自行重新推导的关键事实。

```text
target-fork-repo/
├── AGENTS.md
└── .fork/
    ├── manifest.yaml                 # 定制补丁清单（人工+Agent 维护，随 PR 审查）
    ├── ledger.yaml                   # 上游同步台账（追加为主，记录同步历史与审查结果）
    ├── gates.yaml                    # 验证门禁配置（阈值、命令、超时）
    ├── reviews/                      # 变更、语义和退出审查模板
    └── contracts/
        └── <feature-id>.md           # 定制功能行为契约（输入/输出、不变量、边界条件）
```

> 所有文件应提交到 Fork 仓库版本控制中，严禁包含 API Key、Token、密码等机密信息。临时会话/断点文件可放在 `.git/fork/`（Git 自动忽略，不提交）。

---

## 1. `.fork/manifest.yaml`

记录「这个 Fork 相对上游究竟有哪些定制、为什么存在、侵入多深、依赖上游什么、哪些规矩不能破、什么时候能删除」。

### 顶层字段

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `schema_version` | `int` | 是 | 固定为 `2`（兼容读取说明见 §5） |
| `fork.upstream_remote` | `str` | 是 | 上游 remote 名（默认 `upstream`） |
| `fork.upstream_branch` | `str` | 是 | 上游追踪分支（默认 `main`） |
| `fork.base_ref` | `str` | 否 | 初始定位用的 Tag 或 SHA。init 填入推断出的完整共同祖先，不能充当已验收记录 |
| `fork.extension_root` | `str` | 否 | 推荐定制代码隔离目录（如 `fork/`、`extensions/`） |
| `patches` | `list[Patch]` | 是 | 定制补丁列表 |

### `Patch` 字段

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | `str` | 是 | 唯一短横线标识（如 `sso-enforcement`） |
| `title` | `str` | 是 | 简短中文/英文标题 |
| `kind` | `enum` | 推荐 | `feature \| workaround \| bugfix \| ops`（区分目标新功能与临时修复/绕过，便于同步时决定是否优先切回上游） |
| `solves` | `str` | 推荐 | 一句话写明原本要解决的用户体验或故障问题（同步时优先对账问题是否仍存在，而非死守旧实现） |
| `level` | `enum` | 是 | 侵入等级：`L0 \| L1 \| L2 \| L3 \| L4 \| L5` |
| `extension_point` | `enum` | 否 | `config \| plugin \| hook \| middleware \| adapter \| wrapper \| seam \| core_patch \| rewrite` |
| `status` | `enum` | 是 | `active \| candidate_retire \| upstreamed \| retired` |
| `load_bearing` | `bool` | 是 | 是否为关键业务/安全/合规补丁（严禁静默丢失） |
| `owner` | `str` | 否 | 负责团队或个人 |
| `origin` | `str` | 推荐 | 来源提交、补丁链接或 local |
| `forwarded` | `str` | 推荐 | pending、not-needed 或已提交的上游 PR 链接 |
| `applied_upstream` | `str` | 推荐 | 已包含该能力的上游提交或首个版本，独立于本地状态 |
| `tickets` | `list[str]` | 否 | 关联需求/工单/Issue 编号 |
| `rationale` | `str` | 是 | 为什么必须做这个定制；若为 `L4`/`L5`，必须写明为何 L0–L3 不可行 |
| `contract` | `str` | 活跃 L4/L5 必填 | 对应契约文件路径（如 `.fork/contracts/sso-enforcement.md`） |
| `touches.files` | `list[str]` | 是 | glob 模式数组，声明该补丁涉及的隔离文件及上游文件（用于 `delta` 覆盖检查与冲突匹配） |
| `touches.upstream_files` | `list[str]` | 否 | 明确区分其中属于「被修改的上游文件」，便于严格审计侵入范围 |
| `seams` | `list[Seam]` | L3 必填 | 上游最小接入点记录：`{file, symbol, kind, note}` |
| `entrypoints` | `list[str]` | 推荐 | 用户入口或路由文件的路径或 glob，只用于提示复核 |
| `upstream_deps` | `list[UpstreamDep]` | 推荐 | 显式声明依赖的上游接口/符号/配置/行为契约：`{target, kind, expectation}` |
| `constraints` | `list[Constraint]` | 是 | 不可违背的规则列表：`{rule: MUST\|MUST_NOT, text, pattern?}` |
| `verification` | `list[str]` | 活跃 L4/L5 必填 | 验证命令或测试路径 |
| `retirement_criteria` | `str` | 活跃 L5 必填 | 什么情况下（上游版本/PR/特性）可以评估降级或移除该补丁 |

L4/L5 活跃补丁需真实审批、契约和验证步骤。CLI 校验 `approval.approved_by`、`contract` 文件和 `verification`。审批时间、理由、证据和行为等价性由审查者核实。关键补丁缺少验证步骤会告警。

- `active`、`candidate_retire` 继续参与覆盖与验证。上游 PR 合并只更新来源字段。支持线已包含、验证等价且本地补丁已移除才能标 `upstreamed`。因需求撤销或其他替代方案移除时用 `retired`。两种终态都保留历史。
- `upstream_deps` 各项需 `target`、`kind`、`expectation`。用 `src/login.go:Login` 或 `src/auth/**` 表示仓库相对路径。`sync-plan` 取首个冒号前的路径，与 `entrypoints`、`seams[].file`、`touches.files`、`touches.upstream_files` 一起匹配上游净差异的改名前后路径。纯符号、动态调用和新增入口仍需人工审查。
- `pattern` 是区分大小写的字面量。对每个活跃补丁的 touches 文件集合，`MUST` 至少命中一个文件，`MUST_NOT` 不得命中任何文件。范围含未改动的已跟踪文件和未忽略的新文件，跳过清单自身、非普通文件、含 NUL 或非 UTF-8 的内容。无 pattern 的规则由契约测试和语义审查覆盖。

---

## 2. `.fork/ledger.yaml`

记录「我们和上游对齐到哪了、每次同步怎么处理每个 commit/单元、做过哪些语义审查与验证」。

### 顶层字段

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `schema_version` | `int` | 是 | 新台账为 `3`，兼容读取 `2` |
| `upstream_branch` | `str` | 是 | 追踪的上游分支 |
| `last_synced_sha` | `str` | 否 | 最近一次完整通过门禁的上游 SHA |
| `last_synced_tag` | `str` | 否 | 最近一次对齐的上游 Tag（如有） |
| `sync_runs` | `list[SyncRun]` | 是 | 按时间追加的同步记录 |

### 同步基线如何推进

`sync-plan` 默认目标为配置的本地远程跟踪分支，可用 `--target` 指定版本。起点依次为显式 `--from`、最近完整验收点、`fork.base_ref`、唯一共同祖先。起点须同时存在于 HEAD 和目标历史。`--pick` 独立取单父提交及其父提交。`target_in_head` 只描述祖先关系，不能识别等价的 cherry-pick。

每轮 `id` 唯一，`method` 为 `merge / rebase / cherry-pick`。按时间追加 `sync_runs`，同一轮可由 `planned` 进入 `in_progress`，遇阻用 `paused`，确定终止用 `abandoned`。仅最近完成的 merge/rebase 推进 `last_synced_sha`，同步更新或清空标签。回补不推进全量基线。

### v3 完成记录

参照[可填写的台账模板](../templates/.fork/ledger.yaml)。以下要求用于 `completed`，证据不足时先保留断点。

| 字段 | 记录要求 |
|---|---|
| `from_sha`、`target_sha`、`fork_before_sha`、`fork_after_sha` | 上游起止版本、原 Fork 和实际验证过的候选提交，均使用完整 SHA |
| `units`（兼容 `commits`） | 至少一项，处理完毕记 `processed`，`validation` 和 `semantic_review` 均为 `passed`。仅无定制且 `CLEAN` 可将语义检查记 `not_needed` |
| `strategy` | `CLEAN` 无冲突，`BLEND` 融合，`KEEP_OURS / ACCEPT_UPSTREAM / MANUAL_REVIEW` 涉及选择。非 CLEAN 记录 `conflicts` 路径、`root_cause` 和 `prevention` |
| `checks` | `custom / upstream / new_features / coexistence` 各填 `status: passed` 和可回查的 `evidence`。确无新增可对新功能填 `not_needed`，无定制可对定制和共存填 `not_needed`，仍须说明依据 |
| `features` | 同步前每个活跃或待退出能力一项，无定制写 `[]`。记录 `id`、覆盖程度 `coverage`（`none / partial / full / extension`）、处置 `action`、`reason`、入口与结果 `reachability`、回归 `evidence` |
| `action` | 保留 `keep`、收缩 `shrink`、降低侵入 `downgrade`、变更 `change`、由上游替代 `upstreamed` 或其他退出 `retired`。上游替代要求 `full`、对应的清单终态及已进入候选提交的 `applied_upstream` |
| `decision` | 单元标记 `tradeoff: true` 或采用后三种选择策略时必填。能力处置非 `keep` 也必填。记录真实的 `approved_by`、`choice` 和 `reference`，引用已有决定即可 |

`check-diff --strict` 检查台账一致性、未完成状态和可解析的上游共同祖先是否偏离验收点。同步验收另用 `--sync-plan <执行前的 JSON>` 核对本轮、提交、原能力清单及当前清单。验收时已测试提交与当前工作树只允许台账有差异。`keep` 不能停用原功能、取消关键标记、改变契约路径、约束或验证步骤。检查无法判断实际行为是否等价、认证决策人或证明测试已经运行，须由 Agent、CI 和审查者核对原始证据。

## 3. `.fork/gates.yaml`

CLI 读取 `delta_policy`。`gates`、`timeout_seconds` 和 `attempt_budget` 供 Agent 或项目 CI 编排使用，CLI 不执行其中的命令。体量阈值用于提示审查，按项目历史校准。隔离目录未登记文件会告警，治理文件不计入批量阈值。

```yaml
schema_version: 2
attempt_budget: 3
delta_policy:
  max_untracked_upstream_files: 0       # 未登记上游修改文件容忍上限
  warn_upstream_file_changed_lines: 30  # 单个上游文件改动超过此行数时告警，提示复查是否越级 L3 -> L4
  warn_bulk_modified_files: 20          # 单次 diff 修改文件过多时提示排查无关重构/格式化
  extension_roots:
    - fork/
    - extensions/
    - .fork/
    - .agents/skills/
    - AGENTS.md
    - agents.md
    - .cursor/rules/forker.mdc
gates:
  - name: syntax        # 冲突标记检查 + 语言语法解析检查
  - name: manifest      # manifest.yaml 结构与字段校验
  - name: delta         # 未登记上游差异与孤儿条目检查
  - name: constraints   # MUST / MUST_NOT 字面量检查
  - name: tests         # 项目与定制回归测试命令
    command: ""         # 在目标项目中填入，如 pytest / npm test
    timeout_seconds: 600
```

---

## 4. `.fork/contracts/<feature-id>.md`

面向人类和 AI 共同阅读的行为契约，重点写**代码 diff 无法表达的业务不变量**。模板见 [templates/.fork/contracts/feature-contract.template.md](../templates/.fork/contracts/feature-contract.template.md)。

必须覆盖 6 个维度：
1. **业务目标与范围（Goal & Non-Goals）**
2. **必须保留的不变量（Invariants / MUST & MUST_NOT）**
3. **输入/输出与边界行为（Contract & Edge Cases）**
4. **依赖的上游契约（Upstream Dependencies）**
5. **回归验证方法（Verification）**
6. **退出或降级条件（Retirement Trigger）**

## 5. 已有项目升级

1. 在独立分支检查现有状态，先保留本地定制。v1 清单仍可读取并产生告警。迁到 v2 时按实际行为补齐等级、依赖、接入点和验证步骤，再改版本号。不要为通过校验虚构审批人。
2. 核对 `fork.upstream_remote`、`fork.upstream_branch`、`fork.extension_root` 与 `gates.yaml` 的 `extension_roots`。旧版自定义隔离目录和 Cursor 文件可能未反映在门禁中。按项目实际配置调整，避免直接豁免整个上游代码目录。
3. 旧版初始化曾把短共同祖先写入 `last_synced_sha`。没有完整验收记录时，保留原文件的历史，把推断值核实后作为 `fork.base_ref`，清空无依据的验收指针。历史记录缺少验证证据时先复核，保留原记录和更正说明。旧短 SHA 可通过 `git rev-parse --verify <sha>^{commit}` 解析后核对。
4. 清单和门禁继续使用 v2。旧 v2 台账可保留历史并在新轮同时填写 `checks` 和 `features`，新轮按增强规则检查。若最近完成轮缺少这两组证据，严格模式会阻断。旧轮涉及取舍仍须有真实决定出处。仅当全部已完成记录满足新要求时才切换台账版本号，不得补造证据。
5. 运行 `forker validate-manifest`、`forker delta`、`forker check-diff --strict` 和 `forker sync-plan --json`。核对每个新错误及告警，再决定是否执行同步。升级技能和重新初始化均不会自动迁移台账。

清单和门禁支持 YAML 子集及 JSON，台账使用 `.fork/ledger.yaml`。YAML 使用空格缩进，避免锚点、别名、内联对象和重复字段。以星号开头的 glob、可能被解析为数字或布尔值的字符串需加引号。
