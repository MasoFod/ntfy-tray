# 贡献指南与 Git 协作规范

本项目采用 GitHub 上最通用的 [**GitHub Flow**](https://docs.github.com/en/get-started/using-github/github-flow) 协作模型：**受保护的 `main` 主干 + 短生命周期功能分支 + Pull Request 评审 + CI 必过 + Squash 合并 + 在 `main` 上打 Tag 发布**。

## 一、分支模型

| 分支类型 | 说明 | 示例 |
| --- | --- | --- |
| `main` | 唯一长期分支，始终保持可构建、可发布；**禁止直接 push、禁止 force push**，只能通过 PR 合入 | `main` |
| `<type>/<简短描述>` | 日常开发/修复分支，从最新 `main` 拉出，合并后即删除 | `feat/english-localization`、`fix/reconnect-dedup`、`docs/readme` |

分支命名的 `<type>` 与提交规范保持一致，推荐取值：`feat`、`fix`、`perf`、`refactor`、`style`、`docs`、`test`、`ci`、`build`、`chore`、`revert`。描述部分使用小写英文短横线（kebab-case），简短达意即可。

### 为什么不引入 `develop` / `release/*` 长分支（Git Flow）
本项目由主干直接发版、版本发布频率灵活，使用轻量的 GitHub Flow 可以减少长期分支漂移与合并冲突；紧急修复同样从 `main` 拉 `fix/*` 分支走 PR 合入后打补丁版本 Tag（如 `v1.0.1`）即可。

## 二、提交信息规范（Conventional Commits）

沿用仓库现有的提交前缀约定：

```text
<type>(可选 scope): <简明描述>

<可选正文：为什么改、改了什么、需要注意的兼容性>
```

常用 `<type>`：
- `feat`：新功能（如 `feat: add English localization and language selector`）
- `fix`：缺陷修复
- `perf` / `refactor`：性能优化 / 不改变行为的重构
- `style`：纯格式调整（如 `gofmt`）
- `docs`：文档变更
- `test`：测试补充或修正
- `ci` / `build`：CI 配置或构建脚本变更
- `chore`：其他杂项维护
- `revert`：回滚某次提交

由于仓库默认使用 **Squash and Merge**，PR 标题也请遵守同样的 `<type>: ...` 格式，它会直接成为合并到 `main` 上的提交标题（PR 描述会进入提交正文）。

## 三、日常开发流程

### 1. 同步主干并拉分支

```bash
git checkout main
git pull origin main
git checkout -b feat/your-feature-name
```

### 2. 本地开发与自检

环境要求：**Windows 10/11**、**Go 1.22+**（跨平台包 `internal/core`、`internal/icon`、`internal/i18n` 会在 Linux 上额外跑 `-race` 测试，请勿在这三个包里引入 Windows 专属 API 或第三方运行时依赖）。

提交前建议本地执行：

```bash
gofmt -w internal cmd scripts assets
go vet -unsafeptr=false ./...
go test -count=1 ./...
```

也可以直接运行 `build.bat` 一键生成图标与资源、执行 `vet` 与测试并输出 `dist\ntfy-tray.exe`。

> 涉及界面或布局改动时，请同时检查中文与英文两种界面（“设置与工具 → 界面语言”）在不同窗口尺寸/DPI 下的表现。

### 3. 推送分支并创建 Pull Request

```bash
git add -p
git commit -m "feat: your feature summary"
git push -u origin feat/your-feature-name

# 若安装了 GitHub CLI，也可直接：
gh pr create --base main --fill
```

- PR 会自动套用 [.github/pull_request_template.md](.github/pull_request_template.md) 模板，请写清改动内容与验证方式，关联相关 Issue（如 `Closes #12`）。
- 尚未写完、想先跑 CI 讨论时，可以创建 **Draft PR**（草稿 PR 也会运行 CI）。
- 保持分支聚焦单一目标；如果 PR 较大，建议拆分为多个独立可评审的小 PR。
- PR 评审期间如需跟进最新 `main`：

  ```bash
  git fetch origin
  git rebase origin/main
  git push --force-with-lease   # 仅对“自己独有”的功能分支使用；切勿对 main 使用
  ```

### 4. 合并与清理

1. CI 全部通过，合并门禁 **`CI Passed`** 显示为绿色；
2. 评审意见已处理（有协作者参与时至少 1 人 Approve）；
3. 在 GitHub PR 页面点击 **Squash and merge**；
4. 合并后点击 **Delete branch** 删除远端分支（若仓库开启了自动删除则无需手动操作）；
5. 本地清理：

   ```bash
   git checkout main
   git pull --prune origin main
   git branch -d feat/your-feature-name
   ```

## 四、发布流程

正式发布只从 `main` 上已通过 CI 的提交打出语义化版本 Tag（`vMAJOR.MINOR.PATCH`）：

```bash
git checkout main
git pull origin main
git tag -a v1.1.0 -m "ntfy-tray v1.1.0"
git push origin v1.1.0
```

- `.github/workflows/release.yml` 会自动测试、构建 `amd64` 与 `386` 安装包、生成 `SHA256SUMS.txt` 并创建 GitHub Release。
- Release 工作流额外校验了 tag 指向的提交**必须在 `origin/main` 历史上**；若从不属于 `main` 的提交打 tag，发布会直接失败，防止误发未合入主干的内容。
- 若只是想在不发正式 Release 的情况下验证打包流程，可在 GitHub Actions 页面手动运行 `Release`（`workflow_dispatch`），它只会产出 workflow artifacts。

## 五、CI 与 `main` 分支保护配置

`.github/workflows/ci.yml` 在以下情况运行：
- `push` 到 `main`；
- 目标分支为 `main` 的 Pull Request（打开、推送新提交、重新打开、草稿转 Ready）；
- 手动触发（`workflow_dispatch`）。

CI 检查内容：
1. 根 `go.mod` 零第三方运行时依赖、`gofmt` 格式检查；
2. Linux 下跨平台包 `go vet` 与 `go test -race`（Go `1.22.x` 与 `stable` 双版本矩阵）；
3. Windows 下全量 `go vet` 与 `go test`；
4. `amd64` / `386` 可执行文件构建、内嵌图标/清单/版本资源反向校验、ZIP 打包；
5. 汇总门禁 job **`CI Passed`**（`if: always()`，只有全部上游 job 成功才通过）。

### 管理员一次性仓库设置建议（GitHub 网页操作）

1. **Settings → General → Pull Requests**：
   - 只勾选 **Allow squash merging**，取消 Allow merge commits / Allow rebase merging；
   - Default commit message 选 **Pull request title and description**；
   - 勾选 **Automatically delete head branches**。
2. **Settings → Rules → Rulesets → New branch ruleset**（按页面自上而下顺序填写）：
   - 左上角状态下拉：从 `Disabled` 改为 **`Active`**（保持 `Disabled` 时保存后不生效）；
   - **Bypass list**：保持为空（仓库所有者随时可以回到本页面修改规则，不需要把自己加进绕过名单）；
   - **Target branches**：点 `Add target` → **`Include default branch`**（或 `Include by name` 输入 `main`），不要选 `Include all branches`（否则所有功能分支也禁止直接 push 了）；
   - **Branch lifecycle**：
     - 勾 **Restrict deletions**、**Block force pushes**；
     - 可选勾 **Require linear history**（配合 Squash 合并保持线性历史，没有 merge commit）；
     - **不要勾** Restrict creations、**不要勾 Restrict updates**（后者会连正常合并 PR 的用户一起挡住，只允许 Bypass 名单里的人更新 `main`）；
   - **Peer review**：勾 **Require a pull request before merging**，展开子项设置：
     - **Required approvals**：单人维护填 **`0`**（关键：GitHub 不允许作者 approve 自己的 PR，若填 `1` 又不加他人评审，你自己的 PR 将永远无法合并）；多人团队填 `1` 并建议勾 `Dismiss stale pull request approvals when new commits are pushed`；
     - 如果下方出现 **Allowed merge methods** 子选项，只勾 **Squash**（没有这个子选项就在第 1 步 General 里只勾 Allow squash merging）；
   - **Automated verification**：
     - 只勾 **Require status checks to pass**（不要勾 Require deployments to succeed）；
     - 展开后在状态检查输入框里输入并添加固定名称 **`CI Passed`**（支持直接手输回车/点击 Add 添加；等新 CI 在任一 PR 上跑过一次后，下拉候选里也会出现它；不要添加带 Go 版本号/架构矩阵的子 job 名称）；
     - `Require branches to be up to date before merging` 单人维护可不勾（多人频繁并行合并时再勾，减少旧分支合并冲突）；
   - **Security & Quality / Commit metadata**：全部保持不勾（项目未上传 CodeQL/Code coverage 报告、提交未做 GPG 签名，误勾会导致检查永久 Pending 卡住 PR）；
   - 拉到底部点 **`Create`**（或 `Save changes`）保存。

以下命令可供仓库管理员用 GitHub CLI 一次性配置经典分支保护（将 `OWNER` 替换为仓库所有者，如 `MasoFod`）：

```bash
gh api -X PUT repos/OWNER/ntfy-tray/branches/main/protection \
  -f 'required_status_checks[strict]=false' \
  -f 'required_status_checks[contexts][]=CI Passed' \
  -F 'required_pull_request_reviews[required_approving_review_count]=1' \
  -F 'required_pull_request_reviews[dismiss_stale_reviews]=true' \
  -F 'enforce_admins=false' \
  --raw-field 'restrictions=null'
```
