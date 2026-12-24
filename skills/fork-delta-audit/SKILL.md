---
name: fork-delta-audit
description: 全量审计当前 Fork 仓库相对上游基线的代码差异、.fork/manifest.yaml 覆盖率、未登记的上游改动、孤儿/过期条目及高风险侵入热点。在接手存量 Fork、执行上游同步前或定期健康检查时使用。
---

# fork-delta-audit — Fork 差异审计

## 何时使用

- 上游同步前的必选健康检查（`FRK-007`）。
- 刚接手一个历史悠久、缺乏文档的 Fork 项目，想摸清“到底改了上游哪些东西”。
- 定期治理（如每月/每季度），排查 Fork 差异膨胀与 L4/L5 技术债。

## 执行步骤

1. **确认审计基准**：确定要对比的上游引用（`upstream/main`、`upstream/release-x` 或 `git merge-base HEAD upstream/main`）。
   ```bash
   git fetch upstream --tags   # 仅在允许联网且用户需要最新基准时执行
   git merge-base HEAD upstream/main
   ```
2. **执行自动化差异与 Manifest 审计**：
   ```bash
   forker validate-manifest
   forker delta --base <base-ref>
   forker status --base <base-ref>
   ```
3. **分类梳理四张核心清单**：
   - **已登记活跃补丁**：按 `L0`–`L5` 统计补丁数量、对应文件数与总增删行数。
   - **未登记的上游改动（Untracked Delta）**：存在相对上游的 diff，但未被任何 `manifest.yaml` 条目 `touches.files` 覆盖——按风险从高到低排序（核心逻辑 > 配置/依赖 > 测试/文档）。
   - **孤儿/过期条目（Stale Entries）**：`manifest.yaml` 状态仍为 `active`，但声明的 `touches.files` 相对上游已无差异或路径已不存在（提示可能已被上游吸收、重命名或漏更状态）。
   - **高侵入与高频冲突热点**：同时满足「L4/L5 或上游改动行数大」且「上游同期频繁修改该文件」的交集——标注为优先重构降级（L4→L3/L1）或评估退出的目标。
4. **提出治理优先级建议**（不直接改代码，除非用户要求修复）：
   - P0：补充 `load_bearing: true` 的未登记改动到 `manifest.yaml`（调用 `feature-contract`）。
   - P1：清理纯格式化/无关重构造成的噪声差异；处理已失真的孤儿条目。
   - P2：规划高频冲突热点的降级重构或触发 `patch-retirement`。

## 护栏与禁止项

- 本 Skill 以**审计与报告**为主，不要未经确认擅自删除未登记改动（可能是遗漏记录的关键业务补丁）。
- 若无法连接上游网络获取最新 commit，须明确说明当前使用的本地基准 SHA/Tag 与可能的时效滞后。

## 输出格式

```markdown
## Fork 差异审计报告

- **审计基准**：`<base-ref>`（merge-base: `<sha>`）
- **Fork 状态**：ahead `<N>` / behind `<M>` commits
- **总改动**：新增 `<A>` / 修改 `<M>` / 删除 `<D>` 文件（隔离目录 `<X>` / 上游目录 `<Y>`）

### 1. 补丁等级分布
- L0: `<n>` | L1: `<n>` | L2: `<n>` | L3: `<n>` | L4: `<n>` | L5: `<n>`

### 2. 未登记差异（Untracked Delta）
- `<file>`（`+x / -y`）：初步判断 & 建议动作（补登记 / 核查来源 / 移除噪声）

### 3. 孤儿/过期条目（Stale Entries）
- `<patch-id>`：<原因与建议状态流转>

### 4. 高风险热点与降级候选
- `<file>`（涉及 `<patch-ids>`）：<风险说明与降级建议>

### 5. 行动优先级（P0 / P1 / P2）
```

## 退出条件

- `delta` 与 `validate-manifest` 均已实际执行，四张清单数据与工具输出一致，并给出清晰的 P0/P1/P2 下一步建议。
