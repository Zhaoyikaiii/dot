---
description: Testing Organization, Table-Driven Conventions & Review Clarity Rules
globs: ["**/*_test.go", "frontend/**/*.test.ts", "frontend/**/*.test.tsx"]
---

# 测试组织与评审规则

适用于 Go 测试与前端 Vitest 组件测试的新增、补充与重构。

## 1. 优先扩展已有 Table-Driven 测试

- 新增或补充测试采用 **table-driven** 形式（Go 使用 `[]struct{ ... }` 配合 `t.Run`；前端多场景分支可使用 `test.each` 或用例数组）。
- 动笔前先查找同一被测行为已有的测试函数，优先通过增加用例扩展现有用例表，复用测试准备与断言逻辑。
- 能在已有 table-driven 测试中表达的场景，不另建测试函数。只有缺少对应测试，或场景确实需要独立的准备与断言逻辑时，才新增测试函数；不为每个分支、错误类型或边界条件各写一个孤立函数。

## 2. 面向人类 Reviewer 的命名与注释

- 使用清楚、表达业务语义的用例名称，避免 `case1`、`test_err` 等模糊命名。
- 编写足够的中文注释，说明测试目的、关键数据构造和预期结果的依据，让人类 reviewer 直接理解用例意图。
- 注释解释业务规则和不直观的准备过程（例如为什么必须在同一 SQLite 连接上查 PRAGMA、为什么要在 Windows 下验证文件句柄释放），不逐行复述代码。

## 3. 真实行为优先，禁止造假与防御性测试

- 测试验证实际要求的行为、失败路径和真实边界，不为无需求的限制或多余防御分支提供存在理由。
- 禁止测试中的造假及仅为通过测试的欺骗性 workaround；业务实现也不得为测试开后门。

## 4. 本仓测试边界

- **Go 后端测试**：直接使用真实的 `internal/database.Open` 与 `t.TempDir()` 临时 SQLite 文件，验证真实持久化、PRAGMA 与取消清理；严禁指向用户数据目录，不手写假的数据库 mock。
- **前端组件测试**：只 mock MyGo 生成的 IPC 边界（`@/api/generated`），通过真实 TanStack Query / Zustand / DOM 交互验证用户流程；依赖 `frontend/src/test/setup.ts` 在每个用例后统一清理 DOM、mock 与 Zustand 状态，避免用例间互相污染。
