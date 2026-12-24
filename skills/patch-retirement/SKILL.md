---
name: patch-retirement
description: 评估上游新版本是否已原生实现、部分覆盖或提供了更低侵入扩展点来替代本地定制补丁，制定验证与安全退出（或 L4->L1 降级）方案。在上游同步发现相关新特性或定期清理技术债时使用。
---

# patch-retirement — 补丁退出与上游化评估

## 何时使用

- `upstream-sync` 发现上游新增了配置项、插件点、Hook 或与本地补丁同类的新功能。
- 定期体检发现长期维护的 L3–L5 补丁成本高昂，想评估能否降级或移除。
- 团队已向官方上游提 PR 并成功合并（status 可转 `upstreamed`）。

## 四类评估结论

| 结论 | 适用条件 | 目标状态 |
|---|---|---|
| **Retire（完全退出）** | 上游原生能力完整覆盖本地 `.fork/contracts/<id>.md` 的全部关键不变量与边界行为 | `upstreamed`（已合入上游）或 `retired`（等价替代/不再需要） |
| **Downgrade（降级迁移）** | 上游新增了配置或插件/Hook 扩展点，可把本地 L4/L5 改写为 L0/L1/L2 | 保留 `id` 或新建替代条目，旧侵入补丁置为 `retired` |
| **Shrink（部分收缩）** | 上游覆盖了大部分逻辑，仅剩极少数差异需保留 | 保持 `active`，缩小 `touches.files` 与 `level` |
| **Keep Active（暂不退出）** | 上游实现缺失关键契约、性能/安全不达标或仍处于不稳定实验态 | 保持 `active`，记录具体缺口与下次复审触发条件 |

## 执行步骤

1. **逐条对照行为契约（而非只看标题）**：
   - 把 `.fork/contracts/<id>.md` 与 `.fork/manifest.yaml` 的每一条 `constraints`（`MUST` / `MUST_NOT`）和边界条件，逐一与上游新实现源码/文档对比。
   - 特别检查：**默认行为、权限/合规边界、错误码、向后兼容既有用户配置与数据迁移**。
2. **评估迁移成本与回退方案**：
   - 如果配置键、数据格式或环境变量变化，写清升级迁移步骤及回滚方案。
3. **出具评估报告**（可参考 Forker 仓库的 `templates/reviews/patch-retirement-eval.template.md`）。
   - 未确认前可先把 `manifest.yaml` 中该条目的 `status` 改为 `candidate_retire`，**不要直接删除代码**。
4. **经人工确认后执行安全退出**：
   - 对 `Retire`：先用上游新实现跑通本地契约回归测试（证明等价）→ 移除定制模块与上游接入点 → 将 `manifest.yaml` 中状态改为 `upstreamed` 或 `retired`（**保留条目和原因便于历史追溯，不静默抹除**）。
   - 对 `Downgrade`：走 `extension-design` → `feature-contract` → 实现低侵入替代 → 验证等价 → 再拆除旧的高侵入补丁。
5. **复核差异收敛**：运行 `forker delta` 确认上游文件差异确实下降。

## 护栏与禁止项

- 严禁仅凭上游 Release Notes 标题相似就擅自删除 `load_bearing: true` 补丁。
- 严禁跳过契约等价验证直接移除定制代码。
- 不要抹除 `manifest.yaml` 里的历史补丁记录——应标记状态为 `upstreamed` / `retired`，防止后人误以为遗漏需求又重复实现。

## 退出条件

- 已完成契约逐项对比矩阵与明确结论（`Retire` / `Downgrade` / `Shrink` / `Keep Active`），并在执行任何移除操作前获得人工确认及等价回归证据。
