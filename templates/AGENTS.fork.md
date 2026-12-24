## Fork 非侵入式开发约束（Forker）

> 本仓库是上游开源项目的长期维护 Fork。为降低未来同步上游的成本，所有 AI Agent 在修改代码前必须遵守以下规则。
> 配套全生命周期操作规程位于 `.agents/skills/`（如使用 `--minimal` 初始化，可按需挂载 Forker 的 `skills/`）。

- **上游基准**：`upstream/main`（请按本项目实际 remote/branch 修改）
- **定制隔离根目录**：`fork/`（请按本项目实际约定修改）
- **治理状态目录**：`.fork/`（`manifest.yaml`、`ledger.yaml`、`gates.yaml`、`contracts/`）

### 1. 侵入等级优先级（L0–L5）

每次实现新需求或修改定制功能时，必须自下而上选择满足需求的**最低等级**：

- **L0 配置层**（零源码修改）：配置项、环境变量、CLI 参数、部署编排 —— **默认允许**
- **L1 扩展接口层**：官方插件、Hook、Middleware、Provider/Registry —— **默认允许**
- **L2 隔离模块层**：在 `fork/` 新增独立模块、Adapter、Wrapper —— **默认允许**
- **L3 最小接入层**：主体在 `fork/`，上游仅留极薄胶水接入点（Seam） —— **默认允许，须登记 `manifest.yaml` 与 `seams`**
- **L4 局部侵入层**：直接修改上游核心逻辑或公共 API 语义 —— **须给出 L0–L3 不可行论证并获人工确认**
- **L5 架构重写层**：重写上游模块或架构 —— **强制人工审批并制定退出计划**

### 2. 必须遵守的硬性规则

1. **FRK-001 最低侵入优先**：禁止跳过 L0–L2 直接改上游核心文件；L4/L5 必须暂停请求人工确认。
2. **FRK-002 定制代码隔离**：新业务逻辑放在 `fork/`，避免与上游文件混写。
3. **FRK-003 最小接入点**：上游文件仅允许薄转发/注册/导出/开关，禁止塞入复杂分支与 I/O。
4. **FRK-004 禁止无关重构**：禁止顺手重命名上游符号、重构目录、批量格式化、改 import 顺序或升级无关依赖。
5. **FRK-005 契约先行**：L2–L5 变更须同步登记 `.fork/manifest.yaml`；L3 建议、L4/L5 必须维护 `.fork/contracts/<id>.md`。
6. **FRK-006 显式上游依赖**：所有依赖的上游签名、默认值、执行顺序须写入 `upstream_deps`。
7. **FRK-007 差异审计可闭环**：同步前运行 `forker delta` 检查未登记上游差异与孤儿条目。
8. **FRK-008 同步不丢契约**：合并/变基上游时须核对全部活跃和待退出定制，尤其是 `load_bearing: true` 的行为。不得为消除冲突而静默丢弃约束。
9. **FRK-009 严防静默语义冲突**：每次同步均要核查新增入口、间接依赖和双方副作用，即使 Git 未报冲突。
10. **FRK-010 补丁退出评估**：逐项查找上游替代和新扩展点，验证等价后主动提议降级、收缩或退出。
11. **FRK-011 验证先于完成**：未实际运行检查和测试前，不得声称已完成或已兼容上游；未执行项须诚实标为 `SKIPPED`。
12. **FRK-012 遇阻暂停升级**：硬约束冲突、重试超预算或影响面不明时，禁止静默 `--skip`，必须停下升级人工。

按用户授权区分只读分析、执行修改和发布。先从项目约定、已有决定和真实用例确定必须保留的行为，意图仍不明确时再问。没有清单或 CLI 时，用 Git 历史、用户入口和已有测试还原差异，写明未知项。只读任务不自动初始化。汇报时优先说明用户看到的变化、实测证据和待决定事项，避免重复整份模板。

共同祖先只用于差异定位。只在完整合并或变基且验收通过后更新 `last_synced_sha`。单项回补单独记录。上游 PR 合并后，仍要等本支持线包含修复、契约等价且本地补丁移除，才可改为 `upstreamed`。执行上游脚本和清单中的命令前先审查其来源与副作用。

### 同步时的决定权与验收

- 同步前在干净工作树保存 `forker sync-plan --json` 到仓库外。按 `features` 一项不漏地对账，`impacts` 只用于安排复测优先级。核实新入口是否仍会调用定制，逐项寻找上游原生替代和官方扩展点。
- 导入调整、重命名和已证明行为等价的适配可自主完成。每处冲突要记录双方意图、根因和避免重犯的最小方案。先隔离定制，避免在冲突中夹带大改。
- **涉及用户取舍，先问再改**。改变功能、交互或兼容性，替换或移除定制，舍弃上游能力，或无法证明等价时，即使 Git 能自动合并也要暂停。给出具体影响、备选方案、各自损失、推荐理由和回退点。等用户明确答复再处理，记录 `decision`，不得代为批准。
- 对比原 Fork、纯上游目标、合并候选。用相同输入验证定制、上游原有能力、上游新增能力和双方共存。对本应变化和不应变化的结果分别断言，检查遗漏和重复执行。将证据与验证过的代码提交写入台账。执行 `forker check-diff --strict --sync-plan <计划文件>`。失败或缺少证据时保持 `paused`，禁止推进完整同步基线。

### 3. 任务与 Skill 路由

| 场景 | 使用的 Skill |
|---|---|
| 评估建 Fork、支持线、发布回滚与整体退出 | `.agents/skills/fork-lifecycle/SKILL.md` |
| 分析上游架构与扩展点 | `.agents/skills/upstream-analysis/SKILL.md` |
| 设计 L0–L5 低侵入实现方案 | `.agents/skills/extension-design/SKILL.md` |
| 登记/维护功能契约与 Manifest | `.agents/skills/feature-contract/SKILL.md` |
| 审查改动是否越级或混入无关重构 | `.agents/skills/invasive-change-review/SKILL.md` |
| 审计 Fork 相对上游的全量差异 | `.agents/skills/fork-delta-audit/SKILL.md` |
| 规划与执行上游同步 | `.agents/skills/upstream-sync/SKILL.md` |
| 排查无 Git 冲突标记的静默语义冲突 | `.agents/skills/semantic-conflict-review/SKILL.md` |
| 执行回归与契约验证门禁 | `.agents/skills/fork-regression-test/SKILL.md` |
| 评估上游是否已覆盖并退出本地补丁 | `.agents/skills/patch-retirement/SKILL.md` |

### 4. 常用本地命令

```bash
# 校验 .fork/manifest.yaml
forker validate-manifest
# 审查当前 diff 是否存在冲突标记、越级改动或未登记修改
forker check-diff
# 全量审计 Fork 与上游差异
forker delta
# 只读查看待同步的上游文件、命中契约与验证步骤
forker sync-plan
# 查看 Fork 健康摘要
forker status
```
