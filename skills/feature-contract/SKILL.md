---
name: feature-contract
description: 为 Fork 定制功能编写并维护 .fork/manifest.yaml 条目与 .fork/contracts/ 下的行为契约，显式记录侵入等级、Minimal Seam、上游依赖、不可违背约束与退出条件。在方案定稿准备实现前、补充存量 Fork 契约或变更现有定制范围时使用。
---

# feature-contract — 定制功能契约与 Manifest 记录

## 何时使用

- `extension-design` 确定了 L2–L5 定制方案，准备动手实现前（`FRK-005` 契约先行）。
- 对存量失同步 Fork 做 `fork-delta-audit` 后，发现有未登记的上游改动需要补录契约时。
- 已有定制功能的行为约束、涉及文件、上游依赖或审批状态发生变化时。

## 前置检查

1. 查找现有清单、契约、项目规则与决策记录。只做评估时用现有证据给出草案，未经授权不初始化。已获准接入且无清单时先预览 `forker init --dry-run`，核实上游和现有规则再初始化。
2. 补录存量补丁时，对照差异、历史需求和真实入口。把「当前效果」「明确承诺」与「待确认」分开，已有缺陷不能自动成为契约。即使只改配置，关键的 L0/L1 行为也要有可追溯的验收用例。
3. 每项能力先写一句可被反例推翻的约定。例如「开启品牌时两种导出标题都恰好有一次前缀，预览不变」。记录不能影响的上游行为、如何触发和如何观察。保留旧版预期，不能在合并中改写契约来迁就新结果。

## 执行步骤

1. **生成唯一 `id`**：使用简短 kebab-case（如 `sso-enforcement`、`custom-webhook-retry`）。
2. **填写 `.fork/manifest.yaml` 条目**：
   - `level`：与 `extension-design` 一致（`L0`–`L5`）。
   - `extension_point`：`config | plugin | hook | middleware | adapter | wrapper | seam | core_patch | rewrite`。
   - `status`：`active`（新功能默认）。记录 `origin`、`forwarded` 和 `applied_upstream`，区分私有差异、已提 PR 和已进入目标版本。
   - `load_bearing`：涉及安全、合规、核心业务或不可静默丢失的行为设为 `true`。
   - `rationale`：解释**为什么必须存在**（而不是只复述代码做了什么）；L4/L5 写明低等级不可行原因。
   - `entrypoints`：列出真实入口或路由文件的相对路径或 glob。它们只触发审查。记录用户如何触发、如何观察结果，以及绕过该接入点会怎样失败。
   - `touches.files`：列出所有涉及的隔离文件与上游文件 glob。
   - `touches.upstream_files`：单独列出被修改的上游文件 glob，便于审计工具精确计算侵入面。
   - `seams`（L3 必填）：记录每个上游接入点的 `file`、`symbol`、`kind` 与简短 `note`。
   - `upstream_deps`（`FRK-006`）：每项填写 `target`（仓库相对路径或 glob，可追加 `:符号`）、`kind` 和 `expectation`。显式写清依赖的上游函数签名、默认返回值、事件顺序、配置项或错误码。
   - `constraints`：至少写 1 条 `MUST` 或 `MUST_NOT`；可附加大小写敏感的 `pattern` 字面量。`MUST` 在补丁文件集合至少出现一次，`MUST_NOT` 在集合内不得出现。行为约束依靠契约测试。
   - `verification`：填写实际能执行的测试路径或命令。
   - `retirement_criteria`：写清上游出现什么特性/扩展点时应重新评估退出或降级。
   - `approval`（L4/L5）：记录人工批准人、时间与原因。
3. **创建/更新 `.fork/contracts/<feature-id>.md`**（L3 推荐，L4/L5 强制）：
   - 参考 `.fork/contracts/feature-contract.template.md`，补齐目标与非目标、核心不变量、输入/输出与边界行为、上游依赖契约、验证方法与退出条件。
4. **校验 Manifest 格式与合法性**：
   ```bash
   forker validate-manifest
   ```

## 护栏与禁止项

- 严禁把 API Key、Token、密码或真实内部敏感数据写入 `manifest.yaml` 或 `contracts/`。
- 严禁填写模糊空话约束（例如「保持正常」「不要出 bug」）；每条约束必须可被人类评审、可被同步时的 AI 核对。
- 严禁跳过 `validate-manifest` 直接宣称登记完成。

## 退出条件

- `.fork/manifest.yaml` 已包含该定制功能的完整条目且通过 `validate-manifest` 校验。
- L4/L5 已建立真实契约文件、记录审批与验证步骤。L5 另附退出或长期维护计划。
