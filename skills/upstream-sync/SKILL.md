---
name: upstream-sync
description: 规划并执行 Fork 仓库的上游同步工作流，结合基准识别、差异审计、按 PR/Tag 分批单元分解、契约护栏冲突融合、静默冲突与回归门禁以及 .fork/ledger.yaml 台账更新。在同步上游版本、分支或 cherry-pick 上游修复时使用。
---

# upstream-sync — 上游同步规划与执行

## 何时使用

- 需要把 Fork 同步到上游新的 Release Tag、主分支或特定安全修复 Commit。
- 接手失同步较久的 Fork，需要制定分批同步计划并稳步推进。

## 前置检查

1. 确认工作区干净，且已创建独立同步分支（**绝不在唯一主干上直接做高风险同步**）：
   ```bash
   git status
   git switch -c sync/<target-ref-slug>
   ```
2. 执行 `fork-delta-audit`，确认 `.fork/manifest.yaml` 基本可信、已知晓全部 `load_bearing: true` 补丁。
3. 读取 `.fork/ledger.yaml`（如存在）确认 `last_synced_sha`；若不存在，通过 `git merge-base HEAD <upstream-ref>` 确定基线。

## 执行步骤

1. **识别差距与变更规模**：
   ```bash
   git log --oneline <base-sha>..<target-sha> | wc -l
   git diff --stat <base-sha>..<target-sha>
   ```
   - 扫视上游 CHANGELOG、Release Notes 与 commit 标题：
     - 找出触及 `manifest.yaml` 中 `touches.upstream_files` 或 `upstream_deps` 的上游变更；
     - 找出疑似已原生实现本地定制功能的提交（标记给 `patch-retirement`）。
2. **分解为可恢复的同步单元**：
   - 若上游落后很多，**禁止一次性盲合数百个 commit**。
   - 按上游 minor Tag（如 `v1.8 → v1.9 → v2.0`）、关键 PR 或重叠文件簇拆分为有序小批次（单批目标 ≤ 15 个相关 commit 或 1 个独立 Release）。
   - 根据团队协作方式选择策略：
     - `rebase`（历史线性，适合轻补丁/隔离良好）
     - `merge --no-ff`（协作安全，适合 PR 审查）
     - `cherry-pick -x`（仅摘取单项修复）
3. **逐单元执行同步与冲突融合**：
   - 发生 Git 文本冲突时，**严禁盲目 `ours`/`theirs`**：
     - 读取对应补丁的 `.fork/manifest.yaml` 约束与 `.fork/contracts/<id>.md`；
     - 判定融合策略：`BLEND`（采纳上游新架构 + 保留定制不变量）、`ACCEPT_UPSTREAM`（定制已不再需要/被上游完整覆盖）、`KEEP_OURS`（仅在确认上游改动与本地硬约束冲突且不破坏依赖时使用）、`MANUAL_REVIEW`（语义不清或破坏硬约束时暂停升级）。
   - 记录每个冲突或重点单元的 `strategy` 与简短原因。
4. **强制静默冲突检查**：即使本单元**没有任何 Git 冲突标记**，只要上游改动了任意 `upstream_deps` 或 `touches.upstream_files` 周边调用链，立即执行 `semantic-conflict-review`。
5. **强制回归门禁**：执行 `fork-regression-test`。
   - 失败时按门禁报错精准修复并重试（建议单单元最多 3 次，参照 `gates.yaml` 的 `attempt_budget`）。
   - **超出预算或触及硬约束冲突时立即暂停**，保存证据并向人类请求裁决；**严禁为了跑通队列而静默 `git rebase --skip` 丢掉上游提交**（`FRK-012`）。
6. **更新台账与候选退出列表**：
   - 在同步单元通过验证后，更新 `.fork/ledger.yaml`（`last_synced_sha`、本轮 `sync_runs` 条目、每个单元的 `strategy` / `semantic_review` / `validation`）。
   - 对发现上游已覆盖的补丁，在报告中建议转入 `patch-retirement`（不要在未验证前顺手删掉）。

## 护栏与禁止项

- 严禁在未保留原分支或未获确认的情况下 `git push --force`。
- 严禁在存在 `<<<<<<<` / `=======` / `>>>>>>>` 冲突标记时提交或推进下一单元。
- 严禁静默丢弃任何 `load_bearing: true` 补丁的约束（`FRK-008`）。
- 无法判定上游架构变更意图或会影响安全/合规/数据结构时，必须标记 `MANUAL_REVIEW` 并暂停。

## 退出条件

- 当前同步批次无冲突标记，受影响单元均已完成 `semantic-conflict-review` 与 `fork-regression-test`，`.fork/ledger.yaml` 已按真实结果更新；若中断暂停，已清晰说明当前停在哪个 commit/单元、失败原因与可选人工决策。
