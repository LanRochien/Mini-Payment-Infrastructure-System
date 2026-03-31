# Skills 管理规范（项目级）

本规范用于管理 `minifinance` 项目的 AI Agent Skills，目标是确保技能来源可信、版本可追踪、使用可复现。

## 1. 目录约定
- 项目级 skills 放置在 `.github/skills/<skill-name>/`。
- 每个 skill 至少包含：`SKILL.md`（说明）、可选模板/脚本文件。
- 根目录维护统一说明：`.github/skills/README.md`。

## 2. 来源与准入
- 优先选择可信来源：`microsoft`、`vercel-labs`、`anthropics` 等官方/高信誉组织。
- 准入建议：安装量优先 >= 1K；低于 100 的技能默认不纳入项目标准栈，仅可试验。
- 新增 skill 前需记录：来源、用途、安装命令、风险说明。

## 3. 安装与版本策略
- 使用 Skills CLI：`npx skills add <owner/repo@skill> -g -y`。
- 项目文档记录“技能标识 + 安装时间 + 适用场景”。
- 每月执行一次巡检：`npx skills check`，必要时 `npx skills update`。

## 4. 变更流程
1. 提交者在 PR 中说明新增/升级 skill 的业务价值。
2. 更新 `.github/skills/README.md` 的“已启用技能”表格。
3. 记录是否影响生成代码风格、测试流程或交付规范。
4. 合并后在迭代日志中登记。

## 5. 风险控制
- 禁止直接引入来源不明且低安装量的生产技能。
- 对高权限操作技能（部署、数据库、密钥）进行单独评审。
- 技能仅作为辅助，不替代人工代码审查与测试验证。

## 6. 当前项目执行
- 已启用：`find-skills`（本地项目内置）。
- 本次已完成外部检索，候选技能清单见：`doc/skills_catalog.md`。
