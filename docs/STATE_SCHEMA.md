# `.fork/` 状态模型规范（schema_version: 2）

Forker 采用 **Git 原生、可 diff、可 PR 审查** 的状态目录 `.fork/` 来持久化 AI 无法自行重新推导的关键事实。

```text
target-fork-repo/
├── AGENTS.md
└── .fork/
    ├── manifest.yaml                 # 定制补丁清单（人工+Agent 维护，随 PR 审查）
    ├── ledger.yaml                   # 上游同步台账（追加为主，记录同步历史与审查结果）
    ├── gates.yaml                    # 验证门禁配置（阈值、命令、超时）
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
| `fork.base_ref` | `str` | 否 | 当前已确认的上游基线 Tag 或 SHA |
| `fork.extension_root` | `str` | 否 | 推荐定制代码隔离目录（如 `fork/`、`extensions/`） |
| `patches` | `list[Patch]` | 是 | 定制补丁列表 |

### `Patch` 字段

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `id` | `str` | 是 | 唯一短横线标识（如 `sso-enforcement`） |
| `title` | `str` | 是 | 简短中文/英文标题 |
| `level` | `enum` | 是 | 侵入等级：`L0 \| L1 \| L2 \| L3 \| L4 \| L5` |
| `extension_point` | `enum` | 否 | `config \| plugin \| hook \| middleware \| adapter \| wrapper \| seam \| core_patch \| rewrite` |
| `status` | `enum` | 是 | `active \| candidate_retire \| upstreamed \| retired` |
| `load_bearing` | `bool` | 是 | 是否为关键业务/安全/合规补丁（严禁静默丢失） |
| `owner` | `str` | 否 | 负责团队或个人 |
| `tickets` | `list[str]` | 否 | 关联需求/工单/Issue 编号 |
| `rationale` | `str` | 是 | 为什么必须做这个定制；若为 `L4`/`L5`，必须写明为何 L0–L3 不可行 |
| `contract` | `str` | 否 | 对应契约文件路径（如 `.fork/contracts/sso-enforcement.md`） |
| `touches.files` | `list[str]` | 是 | glob 模式数组，声明该补丁涉及的隔离文件及上游文件（用于 `delta` 覆盖检查与冲突匹配） |
| `touches.upstream_files` | `list[str]` | 否 | 明确区分其中属于「被修改的上游文件」，便于严格审计侵入范围 |
| `seams` | `list[Seam]` | L3 必填 | 上游最小接入点记录：`{file, symbol, kind, note}` |
| `upstream_deps` | `list[UpstreamDep]` | 推荐 | 显式声明依赖的上游接口/符号/配置/行为契约：`{target, kind, expectation}` |
| `constraints` | `list[Constraint]` | 是 | 不可违背的规则列表：`{rule: MUST\|MUST_NOT, text, pattern?}` |
| `verification` | `list[str]` | 推荐 | 验证命令或测试路径 |
| `retirement_criteria` | `str` | 推荐 | 什么情况下（上游版本/PR/特性）可以评估降级或移除该补丁 |

`approval`（L4/L5 必填推荐）：`{approved_by, approved_at, reason, review_ref?}`。

---

## 2. `.fork/ledger.yaml`

记录「我们和上游对齐到哪了、每次同步怎么处理每个 commit/单元、做过哪些语义审查与验证」。

### 顶层字段

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `schema_version` | `int` | 是 | 固定为 `2` |
| `upstream_branch` | `str` | 是 | 追踪的上游分支 |
| `last_synced_sha` | `str` | 否 | 最近一次完整通过门禁的上游 SHA |
| `last_synced_tag` | `str` | 否 | 最近一次对齐的上游 Tag（如有） |
| `sync_runs` | `list[SyncRun]` | 是 | 同步战役记录 |

### `SyncRun` 关键字段

- `id`：如 `2026-12-v2.9`
- `started` / `completed`：ISO 日期或时间戳
- `from_sha` / `target_sha`：同步起止上游 SHA
- `method`：`rebase | merge | cherry-pick`
- `status`：`planned | in_progress | paused | completed | abandoned`
- `units` 或 `commits`：每个处理单元包含：
  - `ref` / `sha`
  - `status`：`pending | processed | conflicted | skipped`
  - `strategy`：`BLEND | ACCEPT_UPSTREAM | KEEP_OURS | MANUAL_REVIEW`
  - `patches`：受影响的补丁 ID 列表
  - `semantic_review`：`not_needed | pending | passed | flagged`
  - `validation`：`pending | passed | failed`
  - `resolution_commit` / `notes`

---

## 3. `.fork/gates.yaml`

定义本地与 CI 可复用的客观检查门槛。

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
    - .agents/
    - AGENTS.md
gates:
  - name: syntax        # 冲突标记检查 + 语言语法解析检查
  - name: manifest      # manifest.yaml 结构与字段校验
  - name: delta         # 未登记上游差异与孤儿条目检查
  - name: constraints   # 机械可检测的 MUST_NOT pattern 规则检查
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
