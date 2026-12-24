# AGENTS.md — Fork 非侵入式开发约束

> 本仓库是上游开源项目的长期维护 Fork。为降低未来同步上游的成本，所有 AI Agent 在修改代码前必须遵守以下规则。
> 配套全生命周期操作规程位于 `.agents/skills/`（如使用 `--minimal` 初始化，可按需挂载 Forker 的 `skills/`）。

- **上游基准**：`upstream/main`（请按本项目实际 remote/branch 修改）
- **定制隔离根目录**：`fork/`（请按本项目实际约定修改）
- **治理状态目录**：`.fork/`（`manifest.yaml`、`ledger.yaml`、`gates.yaml`、`contracts/`）

## 1. 侵入等级优先级（L0–L5）

每次实现新需求或修改定制功能时，必须自下而上选择满足需求的**最低等级**：

- **L0 配置层**（零源码修改）：配置项、环境变量、CLI 参数、部署编排 —— **默认允许**
- **L1 扩展接口层**：官方插件、Hook、Middleware、Provider/Registry —— **默认允许**
- **L2 隔离模块层**：在 `fork/` 新增独立模块、Adapter、Wrapper —— **默认允许**
- **L3 最小接入层**：主体在 `fork/`，上游仅留极薄胶水接入点（Seam） —— **默认允许，须登记 `manifest.yaml` 与 `seams`**
- **L4 局部侵入层**：直接修改上游核心逻辑或公共 API 语义 —— **须给出 L0–L3 不可行论证并获人工确认**
- **L5 架构重写层**：重写上游模块或架构 —— **强制人工审批并制定退出计划**

## 2. 必须遵守的硬性规则

1. **FRK-001 最低侵入优先**：禁止跳过 L0–L2 直接改上游核心文件；L4/L5 必须暂停请求人工确认。
2. **FRK-002 定制代码隔离**：新业务逻辑放在 `fork/`，避免与上游文件混写。
3. **FRK-003 最小接入点**：上游文件仅允许薄转发/注册/导出/开关，禁止塞入复杂分支与 I/O。
4. **FRK-004 禁止无关重构**：禁止顺手重命名上游符号、重构目录、批量格式化、改 import 顺序或升级无关依赖。
5. **FRK-005 契约先行**：L2–L5 变更须同步登记 `.fork/manifest.yaml`；L3–L5 推荐维护 `.fork/contracts/<id>.md`。
6. **FRK-006 显式上游依赖**：所有依赖的上游签名、默认值、执行顺序须写入 `upstream_deps`。
7. **FRK-007 差异审计可闭环**：同步前运行 `forker delta` 检查未登记上游差异与孤儿条目。
8. **FRK-008 同步不丢契约**：合并/变基上游时不得为了消冲突而静默丢弃 `load_bearing: true` 的定制约束。
9. **FRK-009 严防静默语义冲突**：Git 零冲突不等于安全；凡上游改动触及 `upstream_deps` 须逐项做语义核查。
10. **FRK-010 补丁退出评估**：上游新增同类能力或扩展点时，评估降级（L4→L1）或标为 `candidate_retire`。
11. **FRK-011 验证先于完成**：未实际运行检查和测试前，不得声称已完成或已兼容上游；未执行项须诚实标为 `SKIPPED`。
12. **FRK-012 遇阻暂停升级**：硬约束冲突、重试超预算或影响面不明时，禁止静默 `--skip`，必须停下升级人工。

## 3. 任务与 Skill 路由

| 场景 | 使用的 Skill |
|---|---|
| 分析上游架构与扩展点 | `.agents/skills/upstream-analysis/SKILL.md` |
| 设计 L0–L5 低侵入实现方案 | `.agents/skills/extension-design/SKILL.md` |
| 登记/维护功能契约与 Manifest | `.agents/skills/feature-contract/SKILL.md` |
| 审查改动是否越级或混入无关重构 | `.agents/skills/invasive-change-review/SKILL.md` |
| 审计 Fork 相对上游的全量差异 | `.agents/skills/fork-delta-audit/SKILL.md` |
| 规划与执行上游同步 | `.agents/skills/upstream-sync/SKILL.md` |
| 排查无 Git 冲突标记的静默语义冲突 | `.agents/skills/semantic-conflict-review/SKILL.md` |
| 执行回归与契约验证门禁 | `.agents/skills/fork-regression-test/SKILL.md` |
| 评估上游是否已覆盖并退出本地补丁 | `.agents/skills/patch-retirement/SKILL.md` |

## 4. 常用本地命令

```bash
# 校验 .fork/manifest.yaml
forker validate-manifest
# 审查当前 diff 是否存在冲突标记、越级改动或未登记修改
forker check-diff
# 全量审计 Fork 与上游差异
forker delta
# 查看 Fork 健康摘要
forker status
```
