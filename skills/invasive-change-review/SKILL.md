---
name: invasive-change-review
description: 审查 Fork 仓库中的单次改动或 PR diff 是否违反非侵入式开发原则（L0–L5 越级、上游文件改动过大、混入无关重构/格式漂移、未登记 manifest 或丢失约束）。在编写完定制代码准备提交/合入前或做 Code Review 时使用。
---

# invasive-change-review — 侵入式变更审查

## 何时使用

- AI 或开发者刚完成一项定制功能，准备 commit 或开 PR 之前。
- 审查他人或 AI 提交的 Fork 变更，怀疑存在过度改造或“顺手重构”时。
- 在准备上游同步前，对近期新增本地提交做一次卫生检查。

## 执行步骤

1. **运行确定性 diff 检查**：
   ```bash
   forker check-diff --base <pr-base-or-upstream>
   ```
   单个 PR 使用目标分支作基准，长期差异使用上游。若两者不同，两份报告分别标注。另看 `git diff --cached`、`git diff` 和未跟踪文件，部分暂存时以实际待提交快照复核。
   记录工具报告的：冲突标记、修改的上游文件数、单文件改动行数告警、批量修改告警、未登记差异。
2. **逐文件审阅实际 `git diff`**（优先看上游文件改动，再看隔离目录）：
   ```bash
   git diff --stat <upstream-or-base-ref>...HEAD
   git diff <upstream-or-base-ref>...HEAD -- <upstream-files>
   ```
3. **对照 6 项审查维度逐条判定**：
   - **越级检查（`FRK-001`）**：标称 L2/L3 的改动是否实际修改了核心逻辑？是否存在本可用配置/插件/Hook（L0/L1）完成的改动？
   - **隔离检查（`FRK-002`）**：新增定制业务是否放在隔离目录，而不是散落在上游目录树？
   - **Minimal Seam 检查（`FRK-003`）**：每个上游文件改动是否仅为薄接入点（调用转发/注册/导出/开关），没有塞入复杂分支与 I/O？
   - **无关变更检查（`FRK-004`）**：是否混入了无关重构、重命名、批量格式化、import 排序、依赖升级或注释大改？
   - **契约一致性检查（`FRK-005` / `FRK-006`）**：`.fork/manifest.yaml`（及必要的 `contracts/<id>.md`）是否同步更新？`seams` 与 `upstream_deps` 是否匹配真实代码？
   - **审批合规检查（L4/L5）**：若确属 L4/L5，是否已记录人工确认/批准与低等级不可行论证？
4. **给出明确审查结论（三选一）**：
   - `PASS`：符合所声明等级与全部 `FRK` 约束，可进入 `fork-regression-test`。
   - `CHANGES_REQUESTED`：存在可收敛问题（如混入格式化、逻辑未抽离隔离模块、缺 manifest 登记），列出**逐行/逐文件**整改清单。
   - `ESCALATE_APPROVAL`：确实需要 L4/L5 侵入改动且尚无人工批准，暂停合入并提交决策摘要。

## 护栏与禁止项

- 不要仅看改动总行数少就放行：改了 3 行上游核心鉴权返回值语义仍是 L4，不是 L3。
- 不要因为功能测试跑通就忽略无关格式化或目录重构——它们会在下一次上游同步时造成灾难性冲突。

## 输出模板

参考目标仓库的 `.fork/reviews/invasive-change-review.template.md` 输出审查报告，并附上实际执行的 `check-diff` 输出关键摘录。

## 退出条件

- 已给出明确结论（`PASS` / `CHANGES_REQUESTED` / `ESCALATE_APPROVAL`），每条阻断意见均指明具体文件、违反的 `FRK` 规则与可执行的最小整改方式。
