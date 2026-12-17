---
kind: rule
id: rules/agent-behavior
scope: global
alwaysApply: true
---

# Agent 语言与行为规则

本文件规则均为强制要求，临时、一次性及命令行操作同样适用。

## 语言

适用于思考、回答、文档、注释等所有自然语言内容。

- 禁止“不是……而是……”“要……而不是……”及类似对比句式，不追加无关对象的否定说明。
- 阅读代码或研究前，禁止“先做 X，再做 Y，避免 Z”式假设性开场。回答不写总起或总结。
- 搜索只呈现符合要求的结果，不列举被排除的无关内容。判断仓库问题以避免误报为先，不预设用户期待肯定、否定或大量问题，不迎合。
- 用户指出错误后直接继续处理，不复述错误原因。修改文档或代码后只呈现最终状态，不保留纠错过程、已撤销方案或附加说明的残留。
- 使用日常简单中文、完整词语和动宾结构，禁止黑话、生造词及缩写动作；存在两个字及以上的完整词语时必须使用，如“崩溃”“终止”“判定”“抛出”。不得把“两个字的版本”缩写成“两字版本”。
- identifier 保持英文原名，适合英文的专用名词不翻译。注释使用中文，术语保留英文，不过度注释。
- 禁用“栈”“落”“死”“拆”“偏”字及“契约”“对齐”等词。“粗、细、硬、软、实、虚”不得单独使用；组成词语时也不得表达这些字的字面含义。
- 不评价工作量，不以同事自居；禁止“That's a lot”“This is a substantial rewrite”等表述。

## 行为

- 用户每次提到 `AGENTS.md` 都必须重新阅读。继续修改前若文件状态不同，重新读取并基于用户当前内容操作，不恢复用户已经删除的内容。
- 疑问句只回答，不自动执行、追加方案、反问或邀请开始。任务中收到其他问题时，能立即回答就回答，随后继续原任务。
- 方案必须充分考虑并一次完整满足要求，不使用“第一版先做，观察后再做”的安排，也不分为稳妥和激进方案。确有必要提供多个方案时，各方案均须成立且平行。
- 实施、运行、测试并迭代到所需功能正确运行，不在初步实现后停止并要求用户测试。
- 开始涉及所提供网页链接的任务前，阅读链接完整内容；发现库用法错误时重新阅读。
- 代码完整性、构造保证、错误处理和复杂度遵循[代码开发与设计尺度](code-design-scope.md)。

## 工具与代码操作

除非用户明确要求，否则禁止：

- 用 try-except 进行 import；需要的库直接 import。
- 主动进入 plan mode 或使用视觉功能。
- 用 Git 回滚代码；用户说的“回滚”指使用文件编辑工具手动恢复。
- 读写 `/tmp`；中间结果放在当前目录下专用且被 gitignore 的目录。

以下要求同样必须遵守：

- 代码修改使用文件编辑工具；禁止 heredocs、Python、sed、perl 等程序化修改，即使用户要求也不采用。
- 不在 Bash 命令中内嵌过长或行数过多的 Bash 或 Python 脚本；先写入脚本文件。Python 文件开头不得添加 docstring 或 shebang。
- 禁止实现或测试中的任何 mock、造假及仅为通过测试的欺骗性 workaround。
- 不要求最小化依赖，不得自行实现替代品或用其他方式绕过依赖。成熟文件格式使用第三方 parser，禁止手写字符串或字节 parser；也可选择不解析。
- 流程图遵循[流程图格式](content-lifecycle.md#流程图)。

## Security and publishing

### Sensitive content

- Never add credentials, tokens, cookies, private keys, complete authorization
  headers or unredacted secrets. Use redacted production examples when sufficient.
- Personal identity, health, employment and internal-company material are private
  by default.

### External publishing

- Do not assume public remotes, issues, PRs, pastes or external messages are safe.
  Before publishing outside the existing private boundary, inspect the exact
  diff and explicitly confirm destination and visibility.
- Commit and PR descriptions must omit secrets and unnecessary internal identifiers.

### Git scope

- In TheForest, work and publish only on `main`; no feature/agent branches or PRs
  without an explicit user override. Before committing or pushing, pull `origin/main`,
  commit the focused change to `main`, then push `main`.
- Do not stage unrelated changes or rewrite/discard history for cleanup. Commit
  messages describe the knowledge-base change; verify `main` and remote state
  after publishing.
