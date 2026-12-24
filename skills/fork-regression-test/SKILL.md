---
name: fork-regression-test
description: 执行 Fork 综合验证门禁：冲突标记与语法检查、manifest 合法性、差异审计、机械约束检查、定制功能契约测试及上游新旧功能共存验证。在新增定制功能完成后或上游同步完成后用于最终验真。
---

# fork-regression-test — Fork 回归与契约验证

## 何时使用

- 新增定制功能通过 `invasive-change-review` 准备合入前。
- `upstream-sync` 与 `semantic-conflict-review` 完成后，准备声明同步成功前。
- `patch-retirement` 移除旧补丁后，验证上游原生实现与既有业务兼容性时。

## 验证金字塔（自下而上，逐层实测）

1. **Gate 1 — 语法与冲突标记**：无 `<<<<<<<` / `=======` / `>>>>>>>`，语言编译/解析通过。
2. **Gate 2 — Manifest 与差异检查**：`validate-manifest` 通过，`delta` 无新增未解释上游改动。
3. **Gate 3 — 机械约束检查**：对照 `.fork/manifest.yaml` 中带 `pattern` 的 `MUST_NOT` / `MUST` 约束做扫描。
4. **Gate 4 — 定制功能回归**：运行 `.fork/manifest.yaml` 中受影响补丁声明的 `verification` 测试命令，覆盖 `.fork/contracts/<id>.md` 的边界条件。
5. **Gate 5 — 上游回归与共存测试**：运行上游项目原有测试套件（或受影响模块测试），确保定制代码没有破坏上游核心行为或新功能。

## 执行步骤

1. **读取 `.fork/gates.yaml`**（若存在），确认项目配置的验证命令与超时。
2. **执行 Forker 本地门禁命令**：
   ```bash
   forker validate-manifest
   forker check-diff --base <base-ref>
   ```
   （如适用，同时检查机械 `pattern` 约束或运行项目配置的 linter/compiler/test 命令。）
3. **执行项目与定制测试**：
   - 运行受影响补丁的 `verification` 命令（重点测试 `load_bearing: true` 的不变量）。
   - 运行上游受影响模块的测试或 CI 等价命令。
   - 若同步新增了上游入口（例如 V2 API），确认是否有对应测试用例覆盖本地契约在该新入口上同样生效。
4. **收集真实输出证据**：记录每条命令、退出码、通过/失败/跳过数量。
5. **处理失败与跳过**：
   - 失败：定位根因属于「定制代码回归」「上游改动不兼容」「测试环境问题」三类之一；不要通过删除/弱化断言来“修绿”测试。
   - 缺失测试环境或无法执行（如缺 GPU/外部凭据/依赖未装）：**诚实标注 `SKIPPED (原因)` 与未验证风险**，严禁虚报 `PASS`（`FRK-011`）。

## 护栏与禁止项

- 严禁只验证“无冲突标记”就宣称回归通过。
- 严禁为了通过测试而悄悄放宽 `manifest.yaml` 约束或注释掉失败用例。
- 若关键 `load_bearing: true` 补丁没有自动化测试覆盖，应在报告中明确标记为覆盖缺口并建议补测。

## 输出格式

```markdown
## Fork 回归验证报告

- **验证范围**：<feature-id 或 sync-run-id>
- **对比基准**：`<base-ref>`

| 门禁 | 命令 / 检查项 | 结果 | 关键摘要 |
|---|---|---|---|
| 1. 语法/冲突标记 | `check-diff` | PASS / FAIL | ... |
| 2. Manifest/差异 | `validate-manifest` / `delta` | PASS / FAIL | ... |
| 3. 机械约束 | `MUST_NOT` pattern 扫描 | PASS / FAIL / N/A | ... |
| 4. 定制契约测试 | `<command>` | PASS / FAIL / SKIPPED | ... |
| 5. 上游回归测试 | `<command>` | PASS / FAIL / SKIPPED | ... |

### 覆盖缺口与未验证风险
- <如无可写“无”；若有必须诚实列出>

### 总结论
- `PASS` / `FAIL` / `PARTIAL (需人工确认未验证风险)`
```

## 退出条件

- 所有门禁均有真实执行结果或明确 `SKIPPED` 理由；若存在 `FAIL`，已给出明确根因分类与修复方向。
