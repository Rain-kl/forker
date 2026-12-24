---
name: upstream-analysis
description: 分析开源上游项目的架构边界、版本基线、官方配置/插件/Hook/扩展接口与改动热点，为非侵入式 Fork 开发提供扩展点地图。在开始任何 Fork 定制开发、接手陌生上游仓库或评估能否低侵入实现某需求前使用。
---

# upstream-analysis — 上游架构与扩展点分析

## 何时使用

- 刚 Fork 一个开源项目，准备做第一次二次开发前。
- 接到新的定制需求，还不确定上游是否已内置配置、插件或 Hook 机制时。
- 接手一个失同步存量 Fork，需要重新摸清上游模块边界与基线版本时。

## 前置检查

1. 确认当前仓库的 Git remote、分支与上游基线（如存在 `upstream` remote）：
   ```bash
   git remote
   git branch -vv
   git merge-base --all HEAD <upstream-ref>
   ```
   核对上游身份时隐藏 URL 中的凭据。找不到唯一共同祖先时调查浅克隆、历史重写或快照导入。不要把本地最近 Tag 当作上游基线。
2. 检查是否已存在 `.fork/manifest.yaml` 或 `AGENTS.md`，避免重复调研已有结论。

## 执行步骤

1. **定位项目形态与核心入口**：读取 README、配置文档、依赖清单（`package.json` / `pyproject.toml` / `Cargo.toml` / `go.mod` 等）以及顶层目录结构。
2. **排查 L0 零源码改动能力**：查找所有配置项、环境变量、CLI flags、feature flags、部署参数与覆盖机制（overlay/override）。
3. **排查 L1 官方扩展点**：重点搜索：
   - Plugin / Extension / Addon / Module loader
   - Hook / Lifecycle / Event bus / Signal / Callback / Interceptor
   - Middleware / Pipeline / Filter / Decorator
   - Provider / Driver / Strategy / Registry / Factory 抽象接口
   - 主题/模板覆写、动态加载目录
4. **识别 L2/L3 可组合边界**：标出公开导出的 API、SDK、稳定边界函数，以及哪些位置适合包一层 Adapter 或挂一个薄接入点（Seam）。
5. **标记高风险耦合热点（避坑区）**：
   - 经常在上游变更的核心调度/构建/状态机文件（参考 `git log --stat -n 30 upstream/main`）。
   - 未承诺稳定的内部私有符号（如 `_internal`、`internal/`、未导出类）。
   - 容易引发静默语义冲突的隐式契约（全局默认值、注册顺序、异常语义、中间件执行顺序）。
6. **检查近期上游动态（如有权限与历史）**：扫视目标功能关键词是否已出现在上游文档、CHANGELOG、Issue/PR 或 TODO 中——防止重复造轮子（`FRK-010`）。

## 护栏与禁止项

- 本阶段**只做只读分析**，不要直接修改任何上游源码。
- 不要仅凭文件命名猜测某扩展点可用，必须读到真实的加载/注册/调用代码作为证据。
- 不要忽略上游已存在的配置或隐藏 feature flag。

## 输出格式

```markdown
## 上游架构与扩展点地图

- **上游基线**：`<remote>/<branch>` @ `<sha or tag>`
- **需求摘要**：<一句话需求>

### 1. 可用 L0 配置能力
- `<配置项/环境变量>`（证据：`<file:line>`）：<能覆盖什么 / 局限>

### 2. 可用 L1 官方扩展点
- `<扩展点名>`（类型：plugin/hook/middleware/registry，证据：`<file:line>`）：<生命周期位置与限制>

### 3. 可用 L2/L3 组合边界与候选接入点
- `<模块/函数>`（证据：`<file:line>`）：<适合 wrapper / adapter / minimal seam>

### 4. 高风险耦合热点（避免直接改造）
- `<文件/符号>`：<近期频繁变动 / 私有契约 / 执行顺序敏感>

### 5. 上游是否已有相关实现或路线图
- <已覆盖 / 部分覆盖 / 未见迹象 + 证据>

### 6. 下一步建议
- 交由 `extension-design` 基于 L0 -> L5 阶梯评估实现方案。
```

## 退出条件

- 所有列出的扩展点和限制均附带具体文件路径/行号或命令证据，且已明确推荐进入 `extension-design` 评估的候选等级。
