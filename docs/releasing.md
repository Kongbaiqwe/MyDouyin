# MyDouyin 自动发版

1. 在 fork 的 GitHub 仓库打开 **Settings → Secrets and variables → Actions → New repository secret**。Name 填 `MYGO_UPDATER_PRIVATE_KEY`，Secret 填现有 `mygo-update.key` 的完整内容，然后点 **Add secret**。工作流直接将 Secret 注入打包步骤的环境，MyGo 读取时会去掉首尾空白，文件原有的末尾换行可以保留。
2. 将发版工作流合入 fork 的 `main`。从包含工作流的已审核提交发版。选择一个严格递增且未占用的版本，更新 `mygo.json` 的 `version` 和 `CHANGELOG.md`，提交并将该版本合入远端 `main`。
3. 确认 `origin` 指向 fork。运行 `git fetch origin main --tags`，检查 `origin/main` 对应刚审核的版本，然后运行 `git tag v<版本> origin/main` 和 `git push origin refs/tags/v<版本>`，将 `<版本>` 替换为实际版本号。

Actions 会先校验标签和更新仓库，再用 Go 1.27.4 构建 Windows x64 安装器、Apple Silicon DMG、Intel DMG，以及各平台的 Ed25519 签名全量归档和更新清单。有可用的历史归档时，MyGo 还可能生成增量包。发布任务汇总同一提交的产物，先干跑验签，再创建 GitHub 草稿。上传顺序为归档、安装器、校验和，最后是三份清单。

macOS 包没有 Apple Developer ID 发行签名和公证，MyGo 对 `.app` 使用 ad hoc 签名。Gatekeeper 可能提示或阻止首次启动。更新器使用应用内置公钥独立验证归档的 Ed25519 签名，Apple 公证并非更新验签条件。

在 Actions 完成后，到 GitHub **Releases** 核对草稿中的附件、校验和与版本说明，测试安装后由仓库所有者手动公开为 Latest。若上传中断，先在草稿中核对已上传附件，再按需用 `scripts/publish-release.sh` 上传完整的本地发版目录。脚本拒绝覆盖现有同名附件，重传前须由所有者处理冲突。
