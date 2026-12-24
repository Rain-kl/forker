# 多 Agent 接入指南

Forker 采用 **单一事实来源 + 一键初始化** 策略：全部 10 个 `SKILL.md` 与模板通过 Go `//go:embed` 直接打入单一 `forker` 二进制，开箱即用。

---

## 1. 在任意 Fork 项目中一键接入

```bash
# 进入你 Fork 出来的开源项目根目录
cd /path/to/your-fork

# 默认：创建 AGENTS.md + .fork/ + .agents/skills/（统一适配 Claude Code / Codex / OpenCode / Antigravity）
forker init

# 如果同时用 Cursor：
forker init --cursor

# 如果不想把 skills/ 复制进目标仓库（例如已全局安装 skills）：
forker init --minimal

# 先预览不落盘：
forker init --dry-run
```

`forker init` 会自动检测目标仓库中的 `upstream` remote、默认分支和 `merge-base` SHA，在 `AGENTS.md` 与 `.fork/manifest.yaml` 写入探测结果，`.fork/ledger.yaml` 的 `last_synced_sha` 初始为空（不会误把 `origin` 当成 `upstream`）。

`AGENTS.md` 以 `<!-- forker:start -->` 和 `<!-- forker:end -->` 标记包裹，已有内容不会被覆盖；不会单独生成 `CLAUDE.md` 或 `.claude/`。`forker init` 会生成 `.fork/version.json` 并仅针对本次写入的文件自动提交（含 `Forker-Version` Trailer，暂存区有其他改动时会中止以防混入，传 `--no-commit` 可跳过）。

当 `forker` 本身更新后，运行 `forker upgrade`（可先 `--dry-run` 预览）：它会根据 `.fork/version.json` 及当时提交记录清理旧版托管的 Skills、模板与旧标记区块（包括旧版曾生成的 `CLAUDE.md` 标记区块与 `.claude/skills/`），再写入新版并自动提交，同时保留 `.fork/manifest.yaml`、`.fork/ledger.yaml`、`.fork/gates.yaml` 及自定义契约记录。

执行 `forker remove` 可移除标记区块与内容一致的内置技能。已修改的状态默认保留，`--purge` 会删除整个 `.fork/`。

---

若只想刷新 `.agents/skills/` 同名技能入口而不更新规则文件、模板或版本记录，可用 `forker init --update-skills --dry-run` 预览。核对宿主实际加载的规则及技能目录。

## 2. 各工具的文件布局

| 工具 | 规则文件 | Skills 目录 | 推荐命令 |
|---|---|---|---|
| **Claude Code** | `AGENTS.md` | `.agents/skills/` | `forker init` |
| **Codex** | `AGENTS.md` | `.agents/skills/` | `forker init` |
| **OpenCode** | `AGENTS.md` | `.agents/skills/` | `forker init` |
| **Antigravity** | `AGENTS.md` | `.agents/skills/` | `forker init` |
| **Cursor** | `.cursor/rules/forker.mdc`（指向 `AGENTS.md`） | `.agents/skills/` | `forker init --cursor` |

> 所有额外生成的规则文件都只写极短的引用指针，真正的规则正文始终只有根目录 `AGENTS.md` 一份，避免多份规则随时间漂移。

---

## 3. 全局挂载 Skills（可选）

如果你不想在每个 Fork 项目里提交 `.agents/skills/`：

1. 将本仓库 `skills/*` 软链到用户级技能目录（如 `~/.agents/skills/`）；
2. 在每个目标 Fork 项目里运行 `forker init --minimal`（仅写入 `AGENTS.md` 与 `.fork/`）。
