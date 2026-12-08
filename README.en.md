<div align="center">

<p>
  <img src="docs/douyin-icon.png" width="80" height="80" alt="MyDouyin native desktop client icon">
  &nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/hongguo-icon.png" width="80" height="80" alt="MyHongguo short drama mode icon">
  &nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/tiktok-icon.png" width="80" height="80" alt="MyTikTok desktop mode icon">
  &nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/bilibili-icon.png" width="80" height="80" alt="MyBili desktop mode icon">
  &nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/youtube-icon.png" width="80" height="80" alt="MyYouTube desktop mode icon">
  &nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/fanqie-icon.png" width="80" height="80" alt="MyFanqie Novel desktop mode icon">
</p>

# MyDouyin · MyHongguo · MyTikTok · MyBili · MyYouTube

**Open-source native 5-in-1 video desktop client (macOS / Windows)**

**MyDouyin** is a lightweight native desktop application built with Go and [MyGo](https://github.com/egoist/mygo) for **macOS (Apple Silicon / Intel)** and **Windows 10/11 (x64)**. It combines **MyDouyin** (Douyin), **MyHongguo** (Hongguo Short Dramas), **MyTikTok** (TikTok), **MyBili** (bilibili), and **MyYouTube** (YouTube) inside one window without Electron, Android emulators, FFmpeg binaries, or Node/Deno/yt-dlp. Domestic platforms connect directly, and overseas platforms go through a separate proxy.

[简体中文](README.md) · **English**

[![Latest Release](https://img.shields.io/github/v/release/Kongbaiqwe/MyDouyin?style=flat-square&label=latest&color=fe2c55)](https://github.com/Kongbaiqwe/MyDouyin/releases/latest) ![macOS Apple Silicon | Intel](https://img.shields.io/badge/macOS-Apple%20Silicon%20%7C%20Intel-111111?style=flat-square&logo=apple&logoColor=white) ![Windows 10/11 x64](https://img.shields.io/badge/Windows-10%20%7C%2011%20x64-0078d4?style=flat-square) ![Go + MyGo](https://img.shields.io/badge/Go-MyGo%20Native-00add8?style=flat-square&logo=go&logoColor=white) [![Apache-2.0](https://img.shields.io/badge/License-Apache%202.0-2563eb?style=flat-square)](LICENSE)

[![Listed on Awesome MyGo](https://awesomemygo.dev/badge.svg)](https://awesomemygo.dev/apps/mydouyin)

**[Download Latest Release](https://github.com/Kongbaiqwe/MyDouyin/releases/latest)** · [What It Is](#what-is-mydouyin) · [Comparison](#why-use-mydouyin-instead-of-web-electron-or-android-emulators) · [Douyin](#mydouyin-mode-for-you-native-playback-live-rooms-and-comments) · [Hongguo](#myhongguo-mode-desktop-short-dramas-and-animated-dramas-without-login) · [TikTok](#mytiktok-mode-for-you-multilingual-subtitles-live-rooms-and-overseas-proxy) · [bilibili](#mybili-mode-videos-anime-segmented-danmaku-live-rooms-and-qr-sign-in) · [YouTube](#myyoutube-mode-pure-go-sabr-playback-bilingual-subtitles-and-one-click-oauth) · [Benchmarks](#measured-performance-and-resource-usage) · [Install](#installation-and-updates) · [FAQ](#faq)

<br>

<img src="docs/screenshots/hero.webp" width="880" alt="MyDouyin desktop client theme preview showing Porcelain Light and Pure Black Dark themes with floating navigation rail">

</div>

> [!IMPORTANT]
> MyDouyin is an independent open-source project and is not affiliated with Douyin, Hongguo, TikTok, ByteDance, bilibili, or YouTube / Google. All data stays locally on your machine with zero telemetry or analytics. Use only with your own account and follow each platform's terms of service.

## What is MyDouyin?

**MyDouyin** is an open-source native desktop client for **macOS (Apple Silicon / Intel)** and **Windows 10/11 (x64)** that integrates **Douyin**, **Hongguo Short Dramas** (红果短剧), **TikTok**, **bilibili**, and **YouTube** inside one lightweight window. Built with Go and [MyGo](https://github.com/egoist/mygo), it draws its UI natively and decodes video through OS hardware pipelines instead of wrapping Chromium/Electron, running Android emulators, or shelling out to external tools.

| Property | Specification |
| --- | --- |
| **Five modes in one** | `MyDouyin` (`Cmd+1`), `MyHongguo` (`Cmd+2`), `MyTikTok` (`Cmd+3`), `MyBili` (`Cmd+4`), and `MyYouTube` (`Cmd+5`), switching cleanly with isolated state |
| **Supported platforms** | macOS 13 or later (Apple Silicon / arm64 and Intel / x86_64), Windows 10 / 11 (x64) |
| **Playback and streaming** | Native AVFoundation on macOS (zero persistent disk cache); native Media Foundation + D3D11 GPU textures on Windows (no FFmpeg); built-in Hongguo streaming CENC decryption, bilibili DASH-to-HLS local bridge, and pure-Go YouTube SABR adaptive streaming (no Node/Deno/yt-dlp) |
| **Subtitles and danmaku** | TikTok WebVTT subtitle overlay with automatic Chinese translation, YouTube bilingual subtitles and chapters, bilibili segmented long-video danmaku and AI subtitles, and Douyin and Hongguo live danmaku |
| **Proxy isolation** | TikTok and YouTube share an overseas proxy (auto-detect the system proxy when blank, or enter `http://` / `socks5://`). Douyin, Hongguo, and bilibili connect directly without proxy conflicts |
| **Accounts and privacy** | MyHongguo works without an account; MyDouyin, MyBili, and MyYouTube support public browsing without signing in; every mode keeps isolated local session files alongside cross-mode watch history and signed in-app delta updates |

## Why use MyDouyin instead of web, Electron, or Android emulators?

Watching multiple domestic and international video platforms on desktop usually means leaking browser memory, bloated Electron background processes, running Android emulators for Hongguo, and fighting global proxy switches. MyDouyin replaces those workarounds with one native binary.

| Dimension | MyDouyin (5-Mode Native Desktop) | Web Browser | Electron App / Android Emulator |
| --- | --- | --- | --- |
| **Platform coverage** | Douyin, Hongguo Short Dramas, TikTok, bilibili, and YouTube in one window with shortcut switching, cross-source search, and unified local history | Scattered across browser tabs; Hongguo has no full desktop web app | Usually single-platform; Hongguo requires running a full Android VM |
| **Launch experience** | Douyin opens to For You by default; Hongguo opens to its recommendation feed | Autoplays feeds across open tabs immediately | Slow cold start with multiple resident background processes |
| **Decode and dependencies** | AVFoundation zero-disk-cache decode on macOS; Media Foundation on Windows; no FFmpeg, yt-dlp, or Node/Deno | Continuous browser media caching across tabs | Heavy virtualization or Chromium overhead, fan noise, and disk writes |
| **Proxy isolation** | TikTok and YouTube share one overseas proxy setting (system-proxy auto-detect or manual); Douyin, Hongguo, and bilibili connect directly | Relies on global browser proxy or PAC extensions | Often forces one global proxy across domestic and overseas platforms |
| **Memory footprint** | ~**65 MB** 1080p native decoder on macOS; on-demand Douyin/YouTube helper pages free automatically when idle | Climbs to hundreds of MB or multiple GB over long sessions | Typically 500 MB to 2 GB+ resident memory |
| **Desktop updates** | Signed in-app delta updates via top-right pill | Web-only | Full installer downloads |

## How to switch modes

Click the top-left brand switcher pill, or press `Cmd+1` through `Cmd+5` on macOS (`Ctrl+1` through `Ctrl+5` on Windows), to switch directly among **MyDouyin**, **MyHongguo**, **MyTikTok**, **MyBili**, and **MyYouTube**.

- All five modes share the Porcelain White and Pure Black grounds with dedicated brand icons, accent colors, window titles, floating navigation rails, and unified top-bar alignment across macOS and Windows.
- The top of the floating left rail opens unified cross-mode **History** (`hub.json`) to resume any recent title in its source mode. Every mode's search dropdown shares recent searches (with single-item delete and clear all) and cross-source search across all five modes.
- A shared **Always on Top** pin button in the top-right bar works in every mode, highlights in the active mode's accent color, stays session-only, and toggles anytime (including web fullscreen) with `Cmd+Shift+T` (macOS) or `Ctrl+Shift+T` (Windows/Linux).
- Web fullscreen supports narrow windows: when a window is too narrow for side-by-side layout, comment, episode, and related-video panels float over the right edge instead of squeezing the video. Douyin, Hongguo, and bilibili also include a one-click **贴合视频 / 去黑边 (Fit to video)** action.
- Switching modes automatically saves watch progress and releases the outgoing media player so no background audio or duplicate decoder lingers, while keeping each mode's page stack and login session independent.
- Hongguo, TikTok, bilibili, and YouTube services initialize on demand, for example when switching modes or using cross-source search.

## MyDouyin mode: For You, native playback, live rooms, and comments

MyDouyin mode provides desktop Douyin discovery, native video and live playback, and full comment interaction while keeping memory and disk writes bounded.

<div align="center">

<img src="docs/screenshots/player.webp" width="880" alt="MyDouyin native Douyin video player screenshot showing 1080p playback, side engagement rail, and live danmaku controls">

</div>

| Module | Capabilities |
| --- | --- |
| **Startup page and search** | Opens to For You by default. Choose Picks in settings to start there. The search bar and channel dock stay available. |
| **Native VOD and Skip Live** | Vertical slide transitions, `W/A/S/D` and arrow-key navigation (hold `Right` or `D` for 2x speed), resolution and speed menus, autoplay-next, clean screen, audio-only listening, picture-in-picture, theater mode with **Fit to video**, and fullscreen. Enable **Skip Live** under `Settings → Playback` to filter live rooms out of recommendation feeds. Prewarms the next video on both macOS and Windows. |
| **Live streaming** | Multi-quality H.264 stream selection, automatic primary/backup CDN failover, live danmaku, chat feed, and in-app gifting. |
| **Comments, media replies, and in-app links** | Virtualized comment list, nested reply threads, Douyin emoji picker, image uploads via file dialog, clipboard paste, or drag-and-drop, full-resolution image viewer, and in-app navigation for Douyin video/note/profile links, `@mentions`, and `v.douyin.com` short links. |
| **Channels and watch history** | Covers Picks, Recommend, Following, Friends, Live, Short Dramas, Mixes, Creator Profiles, Likes, Saves, Watch History, Watch Later, read-only DMs, and Notifications. Sidebars adapt to window width (340 / 380 / 420 px), and videos watched past 2 seconds batch-report to Douyin watch history. |
| **Lightweight signing and single instance** | Write actions open an ~80 MB signing page on demand and destroy it after 10 seconds idle. A single-instance lock prevents duplicate launches from invalidating sessions. |

## MyHongguo mode: desktop short dramas and animated dramas without login

MyHongguo mode (`Cmd+2` / `Ctrl+2`) brings Hongguo Short Dramas natively to macOS and Windows with zero login and no Android emulator, with a recommendation feed, Find Dramas, rankings, new releases, and tracking, plus streaming CENC decryption, danmaku, comments, and local resume.

<div align="center">

<table>
  <tr>
    <td align="center" width="50%">
      <img src="docs/screenshots/hongguo-detail.webp" alt="MyHongguo series detail view with portrait cover, heat score, tags, cast links, grouped episodes, and series reviews">
      <br><sub>Series Detail · Grouped Episodes · Reviews</sub>
    </td>
    <td align="center" width="50%">
      <img src="docs/screenshots/hongguo-player.webp" alt="MyHongguo native episode player with real-time CENC decryption, controls, and episodes, comments, and danmaku drawer">
      <br><sub>Native Episode Player · Episodes / Comments / Danmaku</sub>
    </td>
  </tr>
</table>

</div>

| Module | Capabilities |
| --- | --- |
| **Recommendation feed** | Opens to Recommended, with Live-action and Animated channels. Scroll or press Up / Down to move between series, or open the current series’ detail page. |
| **Find Dramas and rankings** | The left rail offers Recommended, Find Dramas, Rankings, New Releases, and Tracking. Search or filter in Find Dramas, browse series and actor charts in Rankings, see releases by date in New Releases, and revisit favorites and recent watches in Tracking. |
| **Detail cache and target pre-resolution** | Displays ratings, status tags, clickable cast pills, synopsis, multi-season switching, grouped episode grids, series reviews with replies, and related series. Caches 16 recent series in memory for 5 minutes and pre-resolves + prewarms the target episode as soon as episodes load. |
| **Encrypted streaming playback** | Resolves anonymous playback URLs and decrypts ISO-BMFF CENC (AES-128-CTR) streams on the fly through a loopback proxy. Probes 512 KiB in a single round trip to capture `moov` and opening frames, prewarms the next episode at 75% progress, auto-advances at EOF, and supports **Fit to video** and narrow-window floating drawers. |
| **Danmaku, comments, and local tracking** | Side drawer integrates episode selector, episode comments, series reviews, and clickable danmaku timestamps alongside real-time danmaku overlay. Persists favorites and per-episode resume positions locally every 2 seconds in the background. |
| **Cross-platform HEIC covers and direct mode** | Decodes signed Hongguo HEIC covers via ImageIO on macOS and pure-Go `h265/heic` on Windows, saving compact JPEG disk caches. Direct connection (bypassing system proxy) is enabled by default, with optional remote signer settings and one-click anonymous device reset. |

## MyTikTok mode: For You, multilingual subtitles, live rooms, and overseas proxy

MyTikTok is the third top-level mode in the brand switcher (`Cmd+3` / `Ctrl+3`), sharing MyDouyin's native short-video surface and hardware player while adding multilingual WebVTT subtitle translation, caption translation, and an overseas proxy pipeline shared with MyYouTube.

| Module | Capabilities |
| --- | --- |
| **For You and channels** | Browse For You, Following, Search, Creator Profiles, and TikTok Live on the shared search, Skip Live, and native player interface, while keeping page stacks and accounts completely separate from MyDouyin. |
| **WebVTT subtitles and caption translation** | Renders native WebVTT multilingual subtitles over video and automatically translates non-Chinese subtitles to Chinese by default, plus inline caption translation toggles (`Settings → Playback → Subtitles`). |
| **Comments and interactions** | Read comment threads and replies, like, bookmark, follow creators, and post comments with built-in X-Bogus signing. |
| **Overseas proxy and region** | Automatically follows OS system proxy settings when left blank (macOS network proxy via `scutil`, Windows Internet Options, reacting within 5 seconds), or configure a dedicated `http://` / `socks5://` overseas proxy (shared with MyYouTube) and TikTok region. Proxy settings apply **only to overseas modes**, leaving Douyin, Hongguo, and bilibili untouched. |
| **Flexible sign-in and session isolation** | Supports in-app web, QR, and email sign-in, plus clipboard cURL / Cookie-Editor JSON import for external browser passkey logins. Cookies persist separately from Douyin. |

## MyBili mode: videos, anime, segmented danmaku, live rooms, and QR sign-in

MyBili is the fourth mode in the brand switcher (`Cmd+4` / `Ctrl+4`). It brings bilibili onto the same native interface and hardware player, with seven entries on the floating rail: **Home, Dynamics, Popular, Rankings, Anime, Live, and Mine**.

| Module | Capabilities |
| --- | --- |
| **Browse, wide cards, and search** | Home recommendations and categories, Popular, Rankings, and the anime index, with two-column wide cards for Rankings, Watch History, and Watch Later. Search supports suggestions, trending terms, and direct BV id lookup. |
| **Native playback and theater mode** | Bridges bilibili's split DASH audio and video tracks to HLS locally for hardware decoding via AVFoundation (macOS) and Media Foundation (Windows). Supports quality, speed, multi-part and anime episode lists, AI subtitles (signed in), watch-progress sync, responsive control bars, **Fit to video**, and narrow-window floating sidebars. |
| **Segmented long-video danmaku** | Loads danmaku in 6-minute segments (up to 3,000 per segment, 60 segments max) so long videos keep full danmaku to the end. Hover pauses a line and releases it smoothly without collisions, paired with a dedicated Danmaku tab and live posting. |
| **Comments and in-app links** | Like, coin, one-tap triple, save to folders, and follow uploaders. Comments render bilibili emojis, `@mentions`, level and VIP badges, pinned comments, and images in the shared in-app image viewer. Links in comments and descriptions (videos, uploader spaces, anime, live rooms, `b23.tv` short links, bare BV ids, and blue search terms) open directly inside the app. |
| **Live rooms and uploader spaces** | Live recommendations and search, real-time WebSocket danmaku and Super Chats, quality switching, and room chat. Clicking an avatar or name opens the uploader space and resumes playback on return. |
| **Isolated QR sign-in** | In-app QR login stored locally in `bilibili-session.json`, unlocking Dynamics, history, favorites, and account interactions independently from all other modes. |

## MyYouTube mode: pure-Go SABR playback, bilingual subtitles, and one-click OAuth

MyYouTube is the fifth mode in the brand switcher (`Cmd+5` / `Ctrl+5`), bringing a native 16:9 watch page, pure-Go SABR adaptive streaming, bilingual subtitles, and zero-friction OAuth2 sign-in with five rail entries: **Home, Explore, Subscriptions, Live, and Mine**.

| Module | Capabilities |
| --- | --- |
| **Home, Explore, channels, and direct URLs** | Browse personalized Home, Explore topic channels (Music, News, Courses, Sports, Live), Subscriptions, Live, and Mine (History, Watch Later, Liked). Search supports suggestions as well as pasting a YouTube video URL or video ID directly; click any channel to browse its uploads and subscribe. |
| **Pure-Go SABR hardware playback** | Built-in pure-Go YouTube SABR (Server ABR) adaptive streaming decoded natively by AVFoundation on macOS and Media Foundation on Windows (auto-selecting hardware-compatible AV1 / H.264 tracks) with **no Node, Deno, yt-dlp, or FFmpeg required**. An on-demand hidden WebView only handles BotGuard PoToken minting and signature solving, then destroys itself after 3 minutes idle. Supports quality selection, speed, theater mode, and fullscreen. |
| **Bilingual subtitles and watch drawer** | Fetches multilingual captions with translation support, letting you toggle **Bilingual (Original + Chinese) / Translation Only / Off** directly in the player menu. The side drawer combines nested comments, video chapters with seek, and related videos. |
| **One-click OAuth2 sign-in and actions** | Uses YouTube TV OAuth2 device authorization: click **One-click browser sign-in** (copies the code and opens the pre-filled activation page) or scan the QR code on your phone. Sessions save locally to `youtube-session.json`, syncing Home, Subscriptions, History, Watch Later, Liked videos, Likes, Channel Subscriptions, and Save to Watch Later. |
| **Overseas proxy and live notes** | Shares the overseas proxy setting with MyTikTok (auto-detects OS proxy when blank, or manual `http://` / `socks5://`) without affecting the three domestic modes. YouTube Live plays natively on macOS; on Windows, live streams are not yet supported by the SABR bridge and prompt to open in a browser. |


## MyFanqie mode: direct free novel reading, TTS, split-pane reader, and custom sources

MyFanqie is a desktop mode in the brand switcher (`Cmd+8` / `Ctrl+8`). It targets the **macOS 13+ (Apple Silicon / Intel)** and **Windows 10/11 (x64)** desktop client. The floating left rail provides **Shelf, Store, Charts, and History** (`书架、书城、榜单、历史`), while reading records and search also integrate with unified cross-mode Hub history and search.

MyFanqie reads free chapters directly; paid chapters, paid stories, and paid publications remain locked and paid authentication is never bypassed. Custom book sources and the optional external HTTP Sidecar are supplied by the user.

| Module | Capabilities |
| --- | --- |
| **Direct free-chapter reading** | Reads directories and free chapter text directly without QR sign-in or an Android emulator, falling back to web endpoints when needed. Paid chapters, paid stories, and paid publications stay locked and paid authentication is never bypassed. |
| **Browsing, discovery, and cross-links** | Covers **Shelf**, **Store** (`Recommend / Popular / Published / Genres`), **Charts** (rankings), **Search** (with read-only fallback), and local reading **History**, plus unified cross-mode Hub search ("Search across all sources") and history (`hub.json`). Links back and forth with MyHongguo dramas (**Read original** / `阅读原著`, **Find short dramas** / `搜改编短剧`, **Find comic dramas** / `搜改编漫剧`). |
| **Native reader and split side-pane** | Adjust font size (`13–32 px`), line height (`1.30–2.40×`), page width (`520–1200 px`), first-line indent, 5 paper themes (`Follow / Paper / Sepia / Sage / Night` — `跟随 / 素纸 / 羊皮 / 护眼 / 夜间`), and **Scroll / Paged** modes. Includes next-chapter prefetch, bookmarks, in-chapter and cached-book search, WOFF/TTF fallback fonts (unpacking WOFF to TTF locally), and **split side-pane reading** (read novels alongside videos in the main pane; unzoomed side-pane window shortcuts stay guarded so they never steal keys from the main video player). |
| **Read-aloud TTS** | Click **Listen** (`听书`) in the reader toolbar for a floating playback bar with active paragraph highlighting, scroll follow, automatic next-chapter advance (stops on locked chapters), pitch-preserving `0.5x–2.0x` speed (`mygo/audio`), and OS media controls (`mygo.NowPlaying`). Uses built-in **offline system TTS** on macOS and Windows by default, plus an optional user-configured **OpenAI-compatible `/v1/audio/speech`** endpoint (API key stored strictly in the OS keychain, with an explicit third-party voice notice and automatic fallback to offline system TTS) and an independent bounded LRU disk audio cache (default `200 MiB`). Note: official Fanqie server-side TTS voices are not included yet. |
| **Account, backup, and WebDAV sync** | Optional web account sign-in (credentials stored strictly in the OS keychain) enables fallback reads, your own purchased / SVIP content, and cloud bookshelf sync **for the built-in `fanqie` source only**—local custom-source books stay strictly local and separate. Supports JSON bookshelf and bookmark export/import (merge restore), plus optional WebDAV backup/sync for bookshelf/bookmarks and custom sources alongside settings backups. |
| **Sidecar and custom book sources** | Optional user-supplied external HTTP Sidecar (bearer token stored in the OS keychain). Supports declarative, JS-free JSON/regex custom book sources imported via local file, paste, or SSRF-guarded URL; Legado JS book sources are explicitly rejected and not supported. |
| **Offline cache, TXT export, and shortcuts** | Bounded local LRU disk cache under `cache/` (default `100 MiB`, configurable or set to `0` to disable). Supports optional throttled whole-book chapter caching (skipping already-cached and locked chapters) and atomic UTF-8 TXT export (cached readable chapters only). Reader shortcuts can be customized independently under **Settings → Shortcuts**. |


## Measured performance and resource usage

All figures come from measurements recorded in this repository (see [PERFORMANCE.md](PERFORMANCE.md) and [CHANGELOG.md](CHANGELOG.md)):

- **~65 MB 1080p decoder memory on macOS**: Switching to `AVPlayerLayer` reduced `VTDecoderXPCService` physical footprint from ~180 MB to ~65 MB.
- **Zero persistent video disk writes on macOS**: Setting `AVURLAssetUsesNoPersistentCacheKey` keeps playback in bounded memory buffers instead of writing ~300 MB of temporary MP4 files per 8 watched videos.
- **On-demand helper pages free automatically**: Douyin's signing page (~80 MB) destroys after 10 seconds idle; YouTube's hidden BotGuard/signature WebView destroys after 3 minutes idle.
- **Bounded memory across long lists**: Virtualized grids and comment lists, 12 concurrent cover downloads, 4 concurrent decoders, display-sized scaling, and CPU pixel release after GPU texture upload.
- **Lower click-to-play latency**: 512 KiB single-RTT CENC probe covers typical 252 KiB Hongguo `moov` boxes; 256 KiB VOD head cache serves Windows proxy `HEAD` and opening ranges from RAM; HTTP pools set `MaxIdleConnsPerHost=16` to avoid repeated TLS handshakes.

## Installation and updates

### macOS (Apple Silicon / Intel)

1. Download the disk image for your chip: `mydouyin-<version>-arm64.dmg` for Apple Silicon (M series) or `mydouyin-<version>-amd64.dmg` for Intel (macOS 13 Ventura or later). If you are not sure, open the Apple menu › About This Mac: a "Chip" line starting with Apple M means Apple Silicon, a "Processor" line with Intel means Intel. Get it from [GitHub Releases](https://github.com/Kongbaiqwe/MyDouyin/releases/latest).
2. Open the `.dmg` and drag **MyDouyin.app** into **Applications**.
3. Because the build is not Apple-notarized yet, allow it under **System Settings › Privacy & Security › Open Anyway**, or run:

```sh
xattr -dr com.apple.quarantine /Applications/MyDouyin.app
```

4. When a newer release ships, click the update pill in the top-right corner to view release notes and confirm installation of the signed update.

### Windows 10 / 11 (x64)

1. Download `mydouyin-setup-<version>-amd64.exe` (or the portable archive `mydouyin-<version>-windows-amd64.tar.gz`) from [GitHub Releases](https://github.com/Kongbaiqwe/MyDouyin/releases/latest).
2. Run directly to play videos across all five modes and render HEIC covers with **no FFmpeg, yt-dlp, or Windows Store HEIF extension required**. Hongguo serves HEVC (H.265) video only; on a PC without an HEVC decoder, click **一键安装** (One-click install) in the player to add Microsoft's free HEVC Video Extension. Windows N and KN editions need the **Media Feature Pack** under **Settings › Apps › Optional features**.
3. If Windows SmartScreen warns on first launch, choose **More info › Run anyway** and verify checksums against `SHA256SUMS` if desired.

### Keyboard shortcuts

| Action | Shortcut |
| --- | --- |
| Switch to MyDouyin mode | `Cmd+1` (macOS) / `Ctrl+1` (Windows) |
| Switch to MyHongguo mode | `Cmd+2` (macOS) / `Ctrl+2` (Windows) |
| Switch to MyTikTok mode | `Cmd+3` (macOS) / `Ctrl+3` (Windows) |
| Switch to MyBili mode | `Cmd+4` (macOS) / `Ctrl+4` (Windows) |
| Switch to MyYouTube mode | `Cmd+5` (macOS) / `Ctrl+5` (Windows) |
| Toggle Always on Top (also works in web fullscreen) | `Cmd+Shift+T` (macOS) / `Ctrl+Shift+T` (Windows/Linux) |
| Play or pause current video or episode | `Space` |
| Previous or next video or episode | `Up` / `Down` or `W` / `S` |
| Back or forward 5 seconds (hold `Right` or `D` for 2x speed) | `Left` / `Right` or `A` / `D` |
| Like / comments / favorite / author page / follow / watch later (Douyin, TikTok) | `Z` / `X` / `C` / `F` / `G` / `L` |
| Autoplay / danmaku / clean screen / fullscreen / theater mode | `K` / `B` / `J` / `H` / `Y` |
| Volume up or down | `Shift` + `+` / `Shift` + `-` |
| List all shortcuts | `?` |
| Close dialog, exit viewer or fullscreen, or go back | `Esc` |
| Previous or next image in comment lightbox | `Left` / `Right` |
| Zoom comment image in, out, or reset | `+` / `-` / `0` |

## Build from source

Requires **Go 1.27.3+** (invokes the bundled MyGo toolchain via `go tool mygo`).

```sh
go run .
go test ./...
```

- **macOS (builds `darwin/arm64`, `darwin/amd64`, and `windows/amd64` releases)**: Run `./scripts/build-release.sh`. It builds from a clean Git archive and keeps only the latest 1 `build.noindex/release-*` directory by default (run `./scripts/build-release.sh --prune-only --keep 0` after uploading to free disk space).
- **Upload to a GitHub release draft**. Run `./scripts/publish-release.sh --dry-run RELEASE_DIR` to verify the artifacts for all three platforms, then omit `--dry-run` to upload to the existing fork draft.
- **Windows (PowerShell 7)**: Run `./scripts/build-windows.ps1`, which also prunes old `build.noindex/release-*` directories automatically.

## FAQ

### Is there a desktop client for Hongguo Short Dramas without using an Android emulator?

Yes. MyDouyin includes a native **MyHongguo** mode that runs directly on macOS (Apple Silicon / Intel) and Windows 10/11 (x64) without Android emulators or screen mirroring. Click the top-left brand pill or press `Cmd+2` / `Ctrl+2` to browse Recommended or search and filter in Find Dramas. You can also open Rankings, New Releases, Tracking, and series details, with danmaku, comments, and local resume during playback.

### What works without signing in?

**MyHongguo** runs completely anonymously with local favorites and resume progress. **MyDouyin**, **MyBili**, and **MyYouTube** let you browse public recommendations, categories, search, and creator or channel pages and play public videos or episodes without signing in. Sign-in is only required for personalized feeds, subscriptions, likes, saves, comments, danmaku posting, or bilibili AI subtitles.

### Do I need FFmpeg, yt-dlp, or Microsoft Store HEIF/HEVC extensions on Windows?

Not FFmpeg, yt-dlp, or the HEIF extension. Windows builds decode video natively through Windows Media Foundation with no bundled FFmpeg, stream YouTube via the built-in pure-Go SABR client with no Node/Deno/yt-dlp, and decode Hongguo's signed HEIC covers with an embedded pure-Go `h265/heic` decoder cached locally as JPEG.

Hongguo's videos are all HEVC (H.265), which needs Microsoft's HEVC Video Extension. If it is missing, click **一键安装** in the player. MyDouyin downloads the free "HEVC Video Extensions from Device Manufacturer" straight from Microsoft's download servers, verifies it, installs it, and resumes the episode, usually within seconds. This skips the Microsoft Store, so it works with Windows Update disabled, on stripped-down editions, and where the Store is blocked; MyDouyin falls back to the Store only when Microsoft's servers are unreachable. Do not sideload the paid package from third-party sites, because it fails the license check (error 0xc00db3b3).

Only Windows N and KN editions need the built-in OS Media Feature Pack.

### Does MyDouyin fill up disk space when watching videos on macOS?

No. MyDouyin sets `AVURLAssetUsesNoPersistentCacheKey` on macOS AVFoundation streams so playback buffers briefly in memory instead of writing full MP4 files into `$TMPDIR/MediaCache`, and the local thumbnail cache enforces a strict file count cap.

### What should I do if Hongguo fails to load behind a proxy or hits anonymous limits?

Open **Settings** in the top-right corner and check the **MyHongguo** section. Direct connection (bypassing system proxy) is enabled by default. Click **Reset anonymous device** if an anonymous profile is rate-limited, or optionally configure a custom remote signer URL and token.

### How do I configure a proxy for MyTikTok and MyYouTube, and does it affect Douyin, Hongguo, or bilibili?

No. When entering **MyTikTok** (`Cmd+3` / `Ctrl+3`) or **MyYouTube** (`Cmd+5` / `Ctrl+5`), overseas API requests, media streaming, and subtitle translation automatically follow your OS system proxy (macOS network proxy settings or Windows Internet Options, picking up changes within 5 seconds). You can also enter a manual `http://` or `socks5://` proxy under **Settings › 海外网络代理（TikTok / YouTube 共用） (Overseas proxy)**. It applies only to TikTok and YouTube; Douyin, Hongguo, and bilibili connect directly.

If you use a rule-based tool such as Clash, route all ByteDance domains directly, not just `GEOSITE,douyin`. Douyin's captcha and login pages use shared domains such as `zijieapi.com`, `bytedance.com`, and `byteimg.com`. If those go through an overseas node, one session shows both domestic and overseas IPs, and the captcha fails with "网络环境较差 [5014]". Use the rule order `GEOSITE,tiktok,PROXY`, then `GEOSITE,bytedance,DIRECT`, then `GEOSITE,cn,DIRECT`. The `bytedance` list also contains tiktok.com, so the tiktok rule must come first.

### How do I open MyDouyin on macOS if Gatekeeper blocks an unnotarized app?

Drag **MyDouyin.app** into `/Applications`, click **Open Anyway** under **System Settings › Privacy & Security**, or run `xattr -dr com.apple.quarantine /Applications/MyDouyin.app` in Terminal.

### Where are login sessions, tracking lists, and settings stored?

All personal data stays in standard local OS configuration directories (`~/Library/Application Support/Douyin`, `~/Library/Application Support/TikTok`, and `~/Library/Application Support/mydouyin` on macOS, or `%APPDATA%` on Windows), including `bilibili-session.json`, `youtube-session.json`, and cross-mode history in `hub.json`. After updating, the app opens Douyin if you last used Renren Video or MyTV. The retired modes’ local history, cookies, and subscription files are not deleted, but those modes no longer appear in unified history or recent searches. Manual upgrades and in-app delta updates preserve all sessions, tracking lists, and preferences.

## Acknowledgements

MyDouyin builds on and draws inspiration from the following open-source projects and contributors:

- **[MyGo](https://github.com/egoist/mygo)**: Native Go cross-platform UI, OS media playback, and signed delta update framework powering this app.
- **[openhongguo](https://github.com/beilunyang/openhongguo)** (and upstream contributor **[J3n5en/openhongguo](https://github.com/J3n5en/openhongguo)**): Open-source Hongguo Short Drama protocol research and Go SDK behind MyHongguo mode.
- **[purego](https://github.com/ebitengine/purego)**: Calling native OS libraries from Go without CGo.
- **[gen2brain/h265](https://github.com/gen2brain/h265)**: Pure-Go HEVC / HEIC decoding that renders Hongguo covers on Windows without Store codec packs.

## Community Links

- **[LINUX DO](https://linux.do)**: A friendly, open-source and technology community.

## License

Licensed under the [Apache License 2.0](LICENSE).
