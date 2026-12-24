# 侵入式变更审查单：<PR / Commit / Feature>

- **审查基准**：`<base-ref>`
- **目标范围**：`<HEAD / PR# / branch>`
- **声明等级**：`L0 | L1 | L2 | L3 | L4 | L5`
- **最终结论**：`PASS | CHANGES_REQUESTED | ESCALATE_APPROVAL`

---

## 1. 自动化检查摘要

- `forker check-diff`：<粘贴关键摘要>
- 隔离目录改动：<文件数 / +x -y>
- 上游目录改动：<文件数 / +x -y>

## 2. 逐项检查表

| 维度 | 对应规则 | 结果 | 证据 / 备注 |
|---|---|---|---|
| 最低侵入评估（是否可降到 L0–L2） | `FRK-001` | PASS / FAIL / N/A | |
| 定制代码是否已隔离 | `FRK-002` | PASS / FAIL | |
| 上游接入点是否为 Minimal Seam | `FRK-003` | PASS / FAIL / N/A | |
| 是否无顺手重构 / 格式漂移 / 无关依赖改动 | `FRK-004` | PASS / FAIL | |
| `manifest.yaml` 与契约是否同步更新 | `FRK-005` / `FRK-006` | PASS / FAIL | |
| L4/L5 是否具备人工确认/批准 | L4/L5 门禁 | PASS / FAIL / N/A | |

## 3. 阻断问题与最小整改清单

1. `<file:line>` — 违反 `<FRK-XXX>`：<问题说明> → 建议整改：<最小改动方式>

## 4. 非阻断建议

- <可选改进，如未来可提给上游的通用扩展点>
