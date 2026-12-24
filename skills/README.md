# Forker Skills 技能集

本目录包含覆盖 Fork 全生命周期的 **10 个标准 Agent Skills**（遵循通用 `SKILL.md` 格式，兼容 Claude Code、Codex、OpenCode、Antigravity 等）。

## 如何使用

先读项目规则和用户目标，按任务选入口。分析阶段用现有证据，执行阶段按授权修改。一个 Skill 已得到的原始版本、契约、用户决定和测试结果直接传给下一个，避免重复调查或堆叠报告。任务结束只汇报影响、证据、未验证项和需要用户决定的事。

- 无清单的存量 Fork 先从历史提交和用户入口还原能力，列出假设与缺口。只读审查不自动初始化仓库。
- 无 CLI 时可通过 Git 比较版本，用项目测试和既有评审记录核验行为。明确哪些工具检查尚未执行。项目要求的检查缺失时保留未验状态。
- 遇到合并冲突或发现同类功能时，按 [upstream-sync 的案例](upstream-sync/SKILL.md#报表导出案例) 区分可自行解决的技术问题与需要用户决定的行为取舍。

## 技能总览

| 生命周期阶段 | Skill | 核心职责 | 主要输入 | 主要输出 |
|---|---|---|---|---|
| 项目决策与交付 | [fork-lifecycle](fork-lifecycle/SKILL.md) | 是否长期维护、支持线、安全回补、发布回滚、迁回或退役 | 运行版本、上游策略、发布证据 | 按支持线给出的维护或退出决策 |
| 开发前调研 | [upstream-analysis](upstream-analysis/SKILL.md) | 分析上游架构、版本基线、官方扩展点与耦合热点 | 目标仓库、拟开发需求 | 上游扩展点地图 & 风险热点 |
| 方案设计 | [extension-design](extension-design/SKILL.md) | 按 L0–L5 阶梯设计低耦合、非侵入式实现与 Minimal Seam | 扩展点地图、定制需求 | 推荐方案、侵入等级判定与升级论证 |
| 契约登记 | [feature-contract](feature-contract/SKILL.md) | 记录定制功能行为契约、上游依赖、约束与退出条件 | 选定方案、受影响文件 | `.fork/manifest.yaml` & `.fork/contracts/<id>.md` |
| 变更审查 | [invasive-change-review](invasive-change-review/SKILL.md) | 审查 diff 是否越级、混入无关重构或缺少登记 | 工作区/PR diff、上游基准 | 侵入式变更审查单（通过 / 退回 / 需审批） |
| 全局审计 | [fork-delta-audit](fork-delta-audit/SKILL.md) | 审计 Fork 相对上游基线的全部差异、覆盖率与漂移 | 上游基准、`.fork/manifest.yaml` | 差异审计报告（未登记/孤儿/热点清单） |
| 上游同步 | [upstream-sync](upstream-sync/SKILL.md) | 识别基线、分批同步、记录台账、遇硬约束冲突暂停升级 | 上游远端/目标版本、`.fork/` | 更新后的分支 + `.fork/ledger.yaml` |
| 静默冲突审查 | [semantic-conflict-review](semantic-conflict-review/SKILL.md) | 排查无 Git 冲突标记但因依赖/语义/顺序变化导致的破坏 | 同步前后 diff、`upstream_deps` | 静默语义冲突审查报告 |
| 回归验证 | [fork-regression-test](fork-regression-test/SKILL.md) | 执行语法、契约、差异、上游与定制回归测试门禁 | 当前仓库、`.fork/gates.yaml` | 带真实命令输出的验证结论 |
| 补丁退出 | [patch-retirement](patch-retirement/SKILL.md) | 评估上游新能力是否覆盖本地补丁，规划降级或安全移除 | 上游更新内容、`manifest.yaml` | 补丁退出评估单与迁移/清理计划 |

## 推荐组合链

- **新增功能**：`upstream-analysis` → `extension-design` → `feature-contract` → （实现） → `invasive-change-review` → `fork-regression-test`
- **PR / 代码评审**：`invasive-change-review`（必要时加 `fork-delta-audit`）
- **常规上游同步**：`fork-delta-audit` → `upstream-sync`（含 `patch-retirement` 预审） → `semantic-conflict-review` → 复核替代方案与用户决定 → `fork-regression-test` → 同步验收
- **接手失同步存量 Fork**：`fork-delta-audit` → `feature-contract`（回填核心契约） → `patch-retirement`（先做减法） → `upstream-sync`（分批） → `semantic-conflict-review` → `fork-regression-test`
