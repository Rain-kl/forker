---
name: feature-contract
description: 为 Fork 定制功能编写并维护 .fork/manifest.yaml 条目与 .fork/contracts/<feature-id>.md 行为契约，显式记录侵入等级、Minimal Seam、上游依赖、不可违背约束与退出条件。在方案定稿准备实现前、补充存量 Fork 契约或变更现有定制范围时使用。
---

# feature-contract — 定制功能契约与 Manifest 记录

## 何时使用

- `extension-design` 确定了 L2–L5 定制方案，准备动手实现前（`FRK-005` 契约先行）。
- 对存量失同步 Fork 做 `fork-delta-audit` 后，发现有未登记的上游改动需要补录契约时。
- 已有定制功能的行为约束、涉及文件、上游依赖或审批状态发生变化时。

## 前置检查

1. 检查目标仓库是否存在 `.fork/manifest.yaml`。如果不存在，先运行：
   ```bash
   forker init
   ```
   （参考 Forker 的 `docs/STATE_SCHEMA.md` 了解完整字段定义。）
2. 若是补录存量补丁，先读取该补丁涉及的真实 `git diff`，确保记录与实际代码一致。

## 执行步骤

1. **生成唯一 `id`**：使用简短 kebab-case（如 `sso-enforcement`、`custom-webhook-retry`）。
2. **填写 `.fork/manifest.yaml` 条目**：
   - `level`：与 `extension-design` 一致（`L0`–`L5`）。
   - `extension_point`：`config | plugin | hook | middleware | adapter | wrapper | seam | core_patch | rewrite`。
   - `status`：`active`（新功能默认）。
   - `load_bearing`：涉及安全、合规、核心业务或不可静默丢失的行为设为 `true`。
   - `rationale`：解释**为什么必须存在**（而不是只复述代码做了什么）；L4/L5 写明低等级不可行原因。
   - `touches.files`：列出所有涉及的隔离文件与上游文件 glob。
   - `touches.upstream_files`：单独列出被修改的上游文件 glob，便于审计工具精确计算侵入面。
   - `seams`（L3 必填）：记录每个上游接入点的 `file`、`symbol`、`kind` 与简短 `note`。
   - `upstream_deps`（`FRK-006`）：显式写清依赖的上游函数签名、默认返回值、事件顺序、配置项或错误码。
   - `constraints`：至少写 1 条 `MUST` 或 `MUST_NOT`；能用静态字面量/正则检测的 `MUST_NOT` 可附带 `pattern`。
   - `verification`：填写实际能执行的测试路径或命令。
   - `retirement_criteria`：写清上游出现什么特性/扩展点时应重新评估退出或降级。
   - `approval`（L4/L5）：记录人工批准人、时间与原因。
3. **创建/更新 `.fork/contracts/<feature-id>.md`**（L3–L5 强烈推荐，L4/L5 强制）：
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
- L3–L5 变更已建立对应 `.fork/contracts/<feature-id>.md`（或说明为何仅在 manifest 记录即可）。
