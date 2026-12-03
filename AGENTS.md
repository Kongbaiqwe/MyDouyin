# MyDouyin

## 打包与磁盘占用规则

- 正式/跨平台打包一律走 `./scripts/build-release.sh`（macOS）或 `./scripts/build-windows.ps1`（Windows），不要手工在 `build.noindex/release-*` 里建 `src/` 快照。
- 应用更新由 `Kongbaiqwe/MyDouyin` 的 GitHub Releases 分发。发布时把各平台签名更新包和对应清单附到同一个 Release。
- `build.noindex/release-*` 默认只保留最新 **1** 份（可通过 `KEEP_RELEASES` / `--keep` / `-KeepReleases` 调整），构建失败自动清理半成品目录。
- 发布上传完成后如需进一步释放空间，运行 `./scripts/build-release.sh --prune-only --keep 0`。
- Windows 播放直接使用系统原生 Media Foundation（`mygo/ui/video` + 内存回环代理），无需打包或缓存任何 FFmpeg 可执行文件与 DLL。`updates.deltas` 保持 `1`，每个平台最多为一个历史版本生成增量包。
- 测试和一次性验证脚本使用 `t.TempDir()` 或 `$TMPDIR` 并在结束时清理，不要在 `~/Library/Caches` 下以自定义应用名遗留测试缓存目录。
