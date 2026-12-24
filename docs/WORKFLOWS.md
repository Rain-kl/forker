# Forker 工作流指南

本文档定义长期 Fork 维护的四条核心闭环工作流，以及一条针对「已经失同步很久的存量 Fork」的渐进抢救流程。

---

## 全生命周期总览

```mermaid
flowchart LR
    A["1. 分析上游<br/>upstream-analysis"] --> B["2. 方案分级<br/>extension-design"]
    B --> C["3. 契约登记<br/>feature-contract"]
    C --> D["4. 隔离实现<br/>AGENTS.md 约束"]
    D --> E["5. 侵入审查<br/>invasive-change-review"]
    E --> F["6. 回归验证<br/>fork-regression-test"]
    F --> G["长期运行 / 差异审计<br/>fork-delta-audit"]
    G --> H["7. 同步上游<br/>upstream-sync"]
    H --> I["8. 语义冲突审查<br/>semantic-conflict-review"]
    I --> F
    H --> J["9. 补丁退出评估<br/>patch-retirement"]
    J --> G
```

---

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
| 3 | `feature-contract` | 登记 `manifest.yaml`（`upstream_deps`、`constraints`、`retirement_criteria`），L3–L5 建议新建契约文档 | `.fork/manifest.yaml` + `.fork/contracts/<id>.md` |
| 4 | 编码 Agent | 遵守 `AGENTS.md`（`FRK-001`~`FRK-006`）最小修改实现 | 隔离模块代码 + 最小接入点 diff |
| 5 | `invasive-change-review` | 执行 `forker check-diff --base upstream/main` + 审查是否混入无关重构 | 侵入式变更审查单（通过 / 退回） |
| 6 | `fork-regression-test` | 执行语法、约束、上游测试及定制契约回归测试 | 测试输出证据 + 合入 PR |

---

## 工作流 B：PR 变更审查与定期差异审计

适用场景：每次提交定制 PR、每周/每发版前体检，防止 Fork 差异悄悄膨胀。

1. **单次变更审查（`invasive-change-review`）**：
   - 运行 `forker check-diff --base <base-ref>`。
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
    OK -- "是" --> Record["8. 更新 .fork/ledger.yaml<br/>记录 target_sha、策略与验证证据"]
```

### 同步策略选择建议

| 情况 | 推荐 Git 策略 | 说明 |
|---|---|---|
| 补丁少、隔离好、想保持线性历史 | `git rebase`（按小批次 Tag/阶段） | 历史清晰，便于 `git diff upstream/main` |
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
   - **完全替代（Retire）**：上游能力完整覆盖定制契约 → 添加验证对比测试，删除本地补丁，将 `manifest.yaml` 状态置为 `upstreamed` 或 `retired`（保留历史记录以便追溯）。
   - **降级替代（Downgrade）**：上游新增了插件点/配置，虽不完全内置功能，但可把 L4 降级为 L1/L2 → 按工作流 A 新建低侵入实现并移除旧补丁。
   - **部分覆盖（Partial Shrink）**：仅保留差异部分，缩小定制范围与 `touches.files`。
   - **暂不退出（Keep Active）**：上游方案存在关键缺口或破坏不变量 → 在 `manifest.yaml` 记录具体缺口原因和下次复审版本。
3. 执行完整回归测试验证（包括迁移既有用户配置/数据兼容性的检查），人工确认后再移除代码。

---

## 专项指南：如何抢救「已经失同步很久」的存量 Fork

不要上来就 `git rebase upstream/latest`！按 5 步渐进治理：

1. **止血冻结**：立即接入 `AGENTS.md`，冻结一切新的 L4/L5 侵入改动；后续新需求强制走隔离模块。
2. **盘点基线**：用 `git merge-base HEAD upstream/main` 找到真实分叉起点，运行 `forker delta --base <merge-base>` 生成全量差异清单。
3. **逆向补录契约**：把历史差异按业务目的聚类，逆向补齐 `.fork/manifest.yaml` 与关键 `.fork/contracts/`（先只补 `load_bearing: true` 的核心定制）。
4. **先减法再同步**：对目标上游版本做一次 `patch-retirement` 预检，先确认哪些老补丁根本不需要再搬运，砍掉无效包袱。
5. **阶梯式同步**：按上游主要版本（如 `v1.8 → v1.9 → v2.0`）或 PR 簇逐段同步，每段执行 `semantic-conflict-review` + `fork-regression-test` + 更新 `ledger.yaml` 检查点；遇到语义模糊或高风险核心修改，立即暂停交人工裁决。
