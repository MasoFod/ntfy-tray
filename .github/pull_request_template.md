## 变更说明

<!-- 简要说明这个 PR 做了什么、为什么这么做；如有关联 Issue 请写 Closes #编号 -->

## 变更类型

- [ ] `feat` 新功能
- [ ] `fix` 缺陷修复
- [ ] `perf` / `refactor` 性能优化 / 重构
- [ ] `docs` 文档变更
- [ ] `test` 测试变更
- [ ] `ci` / `build` / `chore` CI、构建或维护

## 验证方式

<!-- 说明如何验证的，例如运行了哪些测试、在什么 Windows 版本/DPI 下检查过界面 -->

## 提交前检查清单

- [ ] 分支从最新 `main` 拉出，PR 标题符合 Conventional Commits 格式（`<type>: ...`，将作为 Squash 合并后的提交标题）
- [ ] 已执行 `gofmt`（未格式化文件为 0）以及 `go vet -unsafeptr=false ./...`、`go test -count=1 ./...`
- [ ] 未向根 `go.mod` 引入第三方运行时依赖（保持纯 Go 标准库、零 `require`）
- [ ] 跨平台包（`internal/core`、`internal/icon`、`internal/i18n`）未引入 Windows 专属 API
- [ ] 若涉及界面或文案改动，已同时检查简体中文与英文界面，并视情况更新了 README / 文案库
