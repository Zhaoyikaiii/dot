# Zed Leader Keymap Notes

记录时间：2026-12-05

当前 Zed leader 使用 `Space`。这些绑定同步保存在
`resources/config/dotConfig/zed/keymap.json`。

## Scope

主要 leader 绑定配置在 `!Terminal && vim_mode == normal` 和
`VimControl && !menu && vim_mode == normal` 上下文中。

- `Ctrl+Shift+A`: 在编辑器和 Vim 相关上下文中打开/关闭 Agent panel
- `Ctrl+Shift+W`: 在编辑器、Pane 和 Vim 相关上下文中关闭当前 item
- `Space ...` / `g ...` / `t ...`: 在对应的 normal 模式上下文中生效

## Find / Search

- `Space Space`: 文件查找器，`file_finder::Toggle`
- `Space /`: 打开全局项目搜索，`pane::DeploySearch`
- `Space f p`: 打开最近项目，`projects::OpenRecent`

## Panels / Focus

- `Space a`: 打开/关闭 workspace sidebar，
  `multi_workspace::ToggleWorkspaceSidebar`
- `Space b`: tab switcher，`tab_switcher::Toggle`
- `Space e`: 焦点回到代码区/中间 pane，`workspace::FocusCenterPane`
- `Space r`: tab switcher，`tab_switcher::Toggle`
- `Space g`: 打开/聚焦 Git panel，`git_panel::ToggleFocus`
- `Space g b`: 打开最近分支，`branches::OpenRecent`
- `Space p`: 将本地文件夹作为独立项目添加到当前窗口的 Agent/Threads
  项目列表，`workspace::Open`

## Window / Pane

- `Space w e`: 关闭当前 item，`pane::CloseActiveItem`
- `Space w o`: 关闭其他 item，`pane::CloseOtherItems`
- `Space w l`: 关闭左侧 items，`pane::CloseItemsToTheLeft`
- `Space w r`: 关闭右侧 items，`pane::CloseItemsToTheRight`
- `Space w s`: 右侧分屏，`pane::SplitRight`
- `Space w v`: 下方分屏，`pane::SplitDown`
- `Space w n`: 新建窗口，`workspace::NewWindow`

## Existing Related Bindings

- `g a`: 打开/关闭 Agent panel，`agent::Toggle`
- `g d`: 跳转到定义，`editor::GoToDefinition`
- `g Shift+D`: 跳转到声明，`editor::GoToDeclaration`
- `g y`: 跳转到类型定义，`editor::GoToTypeDefinition`
- `g i`: 跳转到实现，`editor::GoToImplementation`
- `g r`: 查找引用，`editor::FindAllReferences`
- `g c i`: 查看调用当前函数的位置，`call_hierarchy::ShowIncomingCalls`
- `g c o`: 查看当前函数调用的函数，`call_hierarchy::ShowOutgoingCalls`
- `g t`: 打开/聚焦 terminal panel，`terminal_panel::ToggleFocus`
- `g Shift+T`: 新建 terminal，`workspace::NewTerminal`
- `g x`: 打开 Extensions，`zed::Extensions`

## Vim Motions

- `w` / `e` / `g e`: subword motions

## Backup Notes

- `keymap.json`: 可直接恢复的当前快捷键配置
- `tasks.json`: 可直接恢复的当前任务配置
- `settings.json`: 脱敏备份，访问令牌类字段不直接提交到知识库
