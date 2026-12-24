# Forker 工作流指南

从决定是否 Fork 开始，按支持线管理定制开发、同步验收、交付、回滚和最终退出。失同步项目先按文末的存量接管流程盘点。

---

## 全生命周期总览

```mermaid
flowchart LR
    K["建立或接管<br/>fork-lifecycle"] --> A
    A["1. 分析上游<br/>upstream-analysis"] --> B["2. 方案分级<br/>extension-design"]
    B --> C["3. 契约登记<br/>feature-contract"]
    C --> D["4. 隔离实现<br/>AGENTS.md 约束"]
    D --> E["5. 侵入审查<br/>invasive-change-review"]
    E --> F["6. 回归验证<br/>fork-regression-test"]
    F --> R["发布与回滚验证"] --> G["长期运行 / 差异审计<br/>fork-delta-audit"]
    G --> H["7. 同步上游<br/>upstream-sync"]
    H --> I["8. 语义冲突审查<br/>semantic-conflict-review"]
    I --> F
    H --> J["9. 补丁退出评估<br/>patch-retirement"]
    J --> F
    G --> Z["评估迁回、替代或停止维护"]
```

---

## 工作流 0　是否需要维护 Fork

用 [fork-lifecycle](../skills/fork-lifecycle/SKILL.md) 核对使用者、需求差距、维护人和版本约束。若上游配置或独立插件足够，直接采用。通用修复优先设计可回馈的小改动。需要先行交付时可临时携带补丁，记录来源、预计移除版本和等待上游的期间由谁回补。

确定长期维护后，为每条支持线记录上游来源、维护分支、已部署版本、关注的公告渠道、例行检查周期、紧急响应责任与退出条件。核对许可、来源标识、再分发及贡献约定。执行 `forker init --dry-run` 检查与现有规则的关系，再按需初始化。初次推断出的基线要用原有版本和行为验证。

## 工作流 A：新增定制功能（预防侵入的核心闭环）

适用场景：Fork 了一个开源项目，需要增加原本不存在的个性化功能或定制规则。

```mermaid
flowchart TD
    Start["提出定制需求"] --> S1["upstream-analysis<br/>梳理上游架构、配置项与扩展点"]
    S1 --> S2["extension-design<br/>L0 -> L5 阶梯评估"]
    S2 --> Gate{"最高等级 <= L3 ?"}
    Gate -- "否 (L4 / L5)" --> Human["暂停：提交不可行论证<br/>等待人工确认/审批"]
    Human -->|"批准"| S3
    Human -->|"驳回/改方案"| S2
    Gate -- "是 (L0-L3)" --> S3["feature-contract<br/>写入 .fork/manifest.yaml & contract"]
    S3 --> S4["隔离实现<br/>主体放入 fork/，上游只留最小接入点"]
    S4 --> S5["invasive-change-review<br/>运行 forker check-diff & 人工/Agent 审查"]
    S5 --> Pass{"是否存在越级或无关重构?"}
    Pass -- "是" --> S4
    Pass -- "否" --> S6["fork-regression-test<br/>验证定制行为与上游原有测试"]
    S6 --> Done["合入 PR（代码 + .fork/ 同步更新）"]
```

### 阶段清单与产物

| 步骤 | 执行者/Skill | 关键动作 | 交付产物 / 门禁 |
|---|---|---|---|
| 1 | `upstream-analysis` | 识别上游配置机制、官方插件/Hook、模块边界、耦合热点与基准版本 | 上游扩展点地图 |
| 2 | `extension-design` | 从 L0 逐级试探到 L5，设计隔离布局与 Minimal Seam | 方案设计 + 侵入等级判定 + 风险说明 |
| 3 | `feature-contract` | 登记 `manifest.yaml`（`upstream_deps`、`constraints`、`retirement_criteria`），L3 建议、L4/L5 必须新建契约文档 | `.fork/manifest.yaml` + `.fork/contracts/<id>.md` |
| 4 | 编码 Agent | 遵守 `AGENTS.md`（`FRK-001`~`FRK-006`）最小修改实现 | 隔离模块代码 + 最小接入点 diff |
| 5 | `invasive-change-review` | 执行 `forker check-diff --base upstream/main` + 审查是否混入无关重构 | 侵入式变更审查单（通过 / 退回） |
| 6 | `fork-regression-test` | 执行语法、约束、上游测试及定制契约回归测试 | 测试输出证据 + 合入 PR |

---

## 工作流 B：PR 变更审查与定期差异审计

适用场景：每次提交定制 PR、每周/每发版前体检，防止 Fork 差异悄悄膨胀。

1. **单次变更审查（`invasive-change-review`）**：
   - 运行 `forker check-diff --base <PR目标分支> --strict`。在干净检出上核验 PR 实际内容。
   - 检查是否触及上游核心文件、是否存在大范围格式化/重命名、是否缺失 `manifest.yaml` 同步更新。
   - 输出基于 [templates/reviews/invasive-change-review.template.md](../templates/reviews/invasive-change-review.template.md) 的审查结论。
2. **全局差异审计（`fork-delta-audit`）**：
   - 运行 `forker delta --base <upstream-ref>` 与 `forker validate-manifest`。
   - 产出四张清单：
     - **已登记且活跃的补丁**（按 L0–L5 统计数量与改动行数）
     - **未登记的上游改动（Untracked Delta）**（高风险，须补登记或回滚）
     - **孤儿/过期条目（Stale Manifest Entries）**（声明涉及的文件已不存在或已无差异）
     - **高耦合/可降级热点**（长期停留在 L4/L5 或反复冲突的文件，优先规划重构为 L3/L1）

---

## 工作流 C：上游同步与静默语义冲突治理

适用场景：跟进上游新 Release、安全修复或主分支定期同步。结合了**状态台账/分批单元思想**与 **Cohere `vllm-skills` 的检测→变基→验证收敛循环**。

```mermaid
flowchart TD
    Start["触发上游同步"] --> Base["1. 基准识别与 fetch<br/>确认 last_synced_sha 与 target_sha"]
    Base --> Audit["2. fork-delta-audit<br/>先确保本地差异可解释、无未登记脏改动"]
    Audit --> Plan["3. 变更影响面与补丁退出预检<br/>对比 upstream_deps & patch-retirement 初筛"]
    Plan --> Units["4. 分解同步单元<br/>按 PR/Tag/文件簇分批，避免一次性吞数百 commit"]
    Units --> Sync["5. 执行 merge / rebase / cherry-pick<br/>遇冲突按契约融合，严禁静默丢弃"]
    Sync --> Semantic["6. semantic-conflict-review<br/>检查无冲突标记但契约/依赖/默认值变化的代码"]
    Semantic --> Retire{"上游已覆盖某本地补丁?"}
    Retire -- "是" --> PRetire["标记 candidate_retire<br/>交由工作流 D 处理"]
    Retire -- "否" --> Test["7. fork-regression-test<br/>语法 + 约束 + 定制契约 + 上游新特性测试"]
    PRetire --> Test
    Test --> OK{"全部通过?"}
    OK -- "否" --> Fix["修复或回退当前单元<br/>超预算则暂停并升级人工"]
    Fix --> Test
    OK -- "是" --> Record["8. 填写候选台账并对照原计划验收"]
    Record --> Gate{"严格检查通过?"}
    Gate -- "否" --> Pause["保留原基线，暂停并记录缺口"]
    Gate -- "是" --> Done["单独提交台账"]
```

### 先固定区间，再执行

1. **合并前保留事实**。按 [upstream-sync](../skills/upstream-sync/SKILL.md) 核实原 Fork、已验收的上游和目标版本。收集全部定制的入口、契约和基线结果。只做评估不改分支或台账。要执行时在干净工作树保存完整计划到仓库外，单项回补改用 `--pick <sha>`。

   ```bash
   plan=$(mktemp)
   forker sync-plan --json > "$plan"
   ```

2. **按意图修复**。在独立分支或 worktree 集成固定的目标 SHA。逐处对比基准与双方原意，优先在稳定接口接入定制。对历史热点记录根因与下次如何减少冲突。保留上游修复和本地约束，不能批量选择某一侧。即使无冲突也要从所有新旧入口检查定制是否可达、上游原有和新增行为是否被改变。
3. **主动找替代，遇取舍先问**。逐个审查 `features`，`impacts` 只决定顺序。按工作流 D 处理同类能力。会改变用户行为、舍弃某方功能、迁移数据或调整定制范围时，先说明影响、选项、推荐与回退点，等明确决定再执行。参见[如何向用户提问](../skills/upstream-sync/SKILL.md#报表导出案例)。
4. **先验代码，再记台账**。提交候选代码、清单和测试。对照原 Fork 与纯上游目标实测定制、上游原有行为、新功能及双方共存。把命令、结果和用户选择的出处写入[台账](STATE_SCHEMA.md#同步基线如何推进)，用已测试的代码提交作 `fork_after_sha`。之后只改台账。完整同步才更新 `last_synced_sha`，单项回补只记来源与落点。

   ```bash
   forker check-diff --strict --sync-plan "$plan"
   ```

5. **通过后单独提交台账**。若缺证据、存在未决事项或检查失败，保持 `paused` 并保留原完整基线。修改代码后重测。中断时将 Git 操作、原 HEAD、目标、已完成单元及失败证据保留在工作树之外，恢复时逐项核对。只中止自己启动的未完成操作，已进入共享历史的变更用独立提交回退并另审数据。

### 同步策略选择建议

| 情况 | 推荐 Git 策略 | 说明 |
|---|---|---|
| 允许重写的私有补丁分支 | `git rebase`（按小批次 Tag/阶段） | 用 `git range-diff` 比较重放前后序列，合并提交另审 |
| 团队多人协作且不想强推主干 | `git merge --no-ff`（开独立同步分支 PR） | 安全可控，回滚方便，PR 可完整展示冲突与语义审查结论 |
| 只要上游某个安全补丁/单项修复 | `git cherry-pick -x` | 记录来源 SHA，并在 `ledger.yaml` 标记防止后续全量同步重复应用 |

> **关键铁律（FRK-008 / FRK-009 / FRK-012）**：
> - 一个同步单元失败且超出修复重试预算时，**必须暂停**，绝不能为了推进队列而默默 `git rebase --skip` 丢掉上游提交。
> - 遇到 Git **没有报错**但上游修改了 `upstream_deps` 相关文件的场景，**必须**执行 `semantic-conflict-review`。

---

## 工作流 D：补丁退出与上游化

适用场景：上游发布了新版本、新配置或新扩展点，疑似覆盖或部分覆盖了本地定制补丁。

1. 触发 `patch-retirement` Skill，逐项对照 `.fork/contracts/<id>.md` 的行为不变量与上游新实现。
2. 判定四选一结论：
   - **完全替代（Retire）**：先记录 `applied_upstream`。确认支持线已实际包含上游能力，禁用本地路径验证等价。待第 3 步通过再移除并更新状态。
   - **降级替代（Downgrade）**：上游新增了插件点/配置，虽不完全内置功能，但可把 L4 降级为 L1/L2 → 按工作流 A 新建低侵入实现并移除旧补丁。
   - **部分覆盖（Partial Shrink）**：仅保留差异部分，缩小定制范围与 `touches.files`。
   - **暂不退出（Keep Active）**：上游方案存在关键缺口或破坏不变量 → 在 `manifest.yaml` 记录具体缺口原因和下次复审版本。
3. 执行契约及用户配置、数据迁移回归，人工确认后移除旧代码并复测。上游已采纳且当前支持线已替代时标 `upstreamed`，其他退出标 `retired`。未完成替代前保留 `active` 或 `candidate_retire`。保留历史与回退证据。

## 工作流 E　交付、回滚与整体退出

按支持线维护一条可查证的发布记录，沿用项目现有发布单即可。

| 阶段 | 记录 | 放行条件 |
|---|---|---|
| 候选 | 目标上游 SHA、Fork SHA、产物标识、包含的回补和已知风险 | 契约与上游测试、全新安装、已有版本升级的结果满足项目门槛 |
| 发布 | 环境、实际部署的产物、观察窗口、关键指标与责任人 | 有发布授权，已验证上一版本或可恢复的数据快照。发布后核验真实版本和关键路径 |
| 回滚 | 触发指标、回退版本、数据恢复或前向修复方案 | 复测确认恢复，写明仍受影响的用户和后续任务 |
| 整体退出 | 剩余补丁与替代方案、停更时间、用户迁移和历史归档位置 | 上游或替代方案完成等价、数据迁移及回退演练。迁移验收后再停止维护任务 |

安全修复按各支持线的实际暴露范围和时限独立处置，可先做最小回补再计划完整同步。上游停更时重新评估接管、迁移或终止支持。卸载工具后仍需核实运行中的 Fork 是否已迁移。

---

## 专项指南：如何抢救「已经失同步很久」的存量 Fork

不要上来就 `git rebase upstream/latest`！按 5 步渐进治理：

1. **止血冻结**：立即接入 `AGENTS.md`，冻结一切新的 L4/L5 侵入改动；后续新需求强制走隔离模块。
2. **盘点基线**：用 `git merge-base --all HEAD upstream/main` 核实共同祖先，运行 `forker delta --base upstream/main` 生成全量差异清单。
3. **逆向补录契约**：把历史差异按业务目的聚类，逆向补齐 `.fork/manifest.yaml` 与关键 `.fork/contracts/`（先只补 `load_bearing: true` 的核心定制）。
4. **先减法再同步**：对目标上游版本做一次 `patch-retirement` 预检，列出待验证的退出候选。在实际支持线上验证等价前保留补丁与契约。
5. **阶梯式同步**：按上游主要版本（如 `v1.8 → v1.9 → v2.0`）或 PR 簇逐段同步，每段执行 `semantic-conflict-review` + `fork-regression-test` + 更新 `ledger.yaml` 检查点；遇到语义模糊或高风险核心修改，立即暂停交人工裁决。
