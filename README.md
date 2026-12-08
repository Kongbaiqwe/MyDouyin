<div align="center">

<p>
  <img src="docs/douyin-icon.png" width="80" height="80" alt="MyDouyin 抖音原生桌面客户端图标">
  &nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/hongguo-icon.png" width="80" height="80" alt="MyHongguo 红果短剧桌面模式图标">
  &nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/tiktok-icon.png" width="80" height="80" alt="MyTikTok 桌面模式图标">
  &nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/bilibili-icon.png" width="80" height="80" alt="MyBili 哔哩哔哩桌面模式图标">
  &nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/youtube-icon.png" width="80" height="80" alt="MyYouTube 桌面模式图标">
  &nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/fanqie-icon.png" width="80" height="80" alt="MyFanqie 番茄小说桌面模式图标">
</p>

# MyDouyin · MyHongguo · MyTikTok · MyBili · MyYouTube

**开源原生五合一视频桌面客户端（macOS / Windows）**

**MyDouyin** 是基于 Go 与 [MyGo](https://github.com/egoist/mygo) 构建的轻量原生桌面软件，在一个窗口内集成 **抖音（MyDouyin）**、**红果短剧（MyHongguo）**、**TikTok（MyTikTok）**、**哔哩哔哩（MyBili）**和 **YouTube（MyYouTube）** 五种模式，原生支持 **macOS（Apple Silicon / Intel）** 与 **Windows 10/11（x64）**。无需 Electron、无需安卓模拟器、无需额外安装 FFmpeg、Node/Deno 或 yt-dlp，打开即可通过系统硬件解码观看五个平台的内容。国内平台直连，海外平台走代理，互不干扰。

**简体中文** · [English](README.en.md)

[![最新版本](https://img.shields.io/github/v/release/Kongbaiqwe/MyDouyin?style=flat-square&label=%E6%9C%80%E6%96%B0%E7%89%88%E6%9C%AC&color=fe2c55)](https://github.com/Kongbaiqwe/MyDouyin/releases/latest) ![macOS Apple Silicon | Intel](https://img.shields.io/badge/macOS-Apple%20Silicon%20%7C%20Intel-111111?style=flat-square&logo=apple&logoColor=white) ![Windows 10/11 x64](https://img.shields.io/badge/Windows-10%20%7C%2011%20x64-0078d4?style=flat-square) ![Go + MyGo](https://img.shields.io/badge/Go-MyGo%20Native-00add8?style=flat-square&logo=go&logoColor=white) [![Apache-2.0](https://img.shields.io/badge/License-Apache%202.0-2563eb?style=flat-square)](LICENSE)

[![Listed on Awesome MyGo](https://awesomemygo.dev/badge.svg)](https://awesomemygo.dev/apps/mydouyin)

**[下载最新版](https://github.com/Kongbaiqwe/MyDouyin/releases/latest)** · [产品定义](#mydouyin-五模式桌面客户端是什么) · [对比传统方案](#为什么用-mydouyin-替代网页版electron-客户端或安卓模拟器) · [抖音](#抖音模式mydouyin推荐原生播放直播与评论) · [红果短剧](#红果短剧模式myhongguo电脑端免登录看免费短剧与漫剧) · [TikTok](#tiktok-模式mytiktokfor-you多语言字幕翻译直播与海外代理) · [哔哩哔哩](#哔哩哔哩模式mybili视频番剧分段弹幕直播与扫码登录) · [YouTube](#youtube-模式myyoutube纯-go-sabr-播放中英双语字幕与一键授权) · [性能实测](#实测性能与资源占用数据) · [安装指南](#如何在-macos-与-windows-上安装与更新) · [常见问题](#常见问题faq)

<br>

<img src="docs/screenshots/hero.webp" width="880" alt="MyDouyin 抖音桌面客户端主题截图，展示极净瓷白浅色与纯黑黑洞深色双主题及左侧悬浮导航栏">

</div>

> [!IMPORTANT]
> MyDouyin 是个人开源项目，与抖音（Douyin）、红果短剧（Hongguo）、TikTok、字节跳动、哔哩哔哩（bilibili）及 YouTube / Google 没有任何官方关联。应用所有数据仅在本地运行和存储，不收集任何遥测或统计信息。请仅使用个人账号合理浏览，并遵守对应平台的服务条款。

> [!NOTE]
> 本仓库是 [margbug01/MyDouyin](https://github.com/margbug01/MyDouyin) 的 fork，基于上游 v0.2.94，应用从本 fork 的 GitHub Releases 检查更新。
>
> MyFanqie（番茄小说）可从左上角模式菜单或按 Ctrl+8 / ⌘8 打开，支持原生阅读、书架、搜索、阅读进度和关联红果剧集。
>
> Fork 改动（摘要）：
> - 红果短剧：推荐页改为刷视频式的信息流（推荐/找剧/排行榜/新剧/追剧），本地个性化推荐（收藏/观看/跳过计分），断点续播、切集按钮、真人剧/漫剧频道。
> - 倍速按模式分别记忆：抖音/红果/TikTok/B 站/YouTube 各记各的（FAQ 里说的「全局倍速」在本分支不存在）。
> - 抖音分享按常分享的人排前面；红果播放页透明底 + 文字描边；弹幕在 HUD 隐藏/清屏时继续显示，顶部信息放在视频上方黑框里。
> - YouTube 字幕请求带登录会话、画质列出全部高度；观看历史可清空、记录更快同步到手机；支持界面缩放、关闭缩到托盘、鼠标侧键返回。

## MyDouyin 五模式桌面客户端是什么

**MyDouyin** 是一款运行在 macOS（Apple Silicon / Intel）与 Windows 10/11（x64）上的开源原生桌面客户端，把 **抖音**、**红果短剧**、**TikTok**、**哔哩哔哩**和 **YouTube** 收拢进同一个轻量化窗口。界面由 Go 与原生图形框架 [MyGo](https://github.com/egoist/mygo) 直接绘制，视频统一走系统原生硬件解码管线，不常驻 Chromium / Electron，也不需要安卓模拟器或外部脚本工具链。

| 属性 | 说明 |
| --- | --- |
| **五模式一体** | `MyDouyin`（`⌘1`）、`MyHongguo`（`⌘2`）、`MyTikTok`（`⌘3`）、`MyBili`（`⌘4`）和 `MyYouTube`（`⌘5`），单窗秒切且状态互不干扰 |
| **支持系统** | macOS 13 及以上（Apple Silicon / arm64 与 Intel / x86_64）、Windows 10 / 11（x64） |
| **视频解码与流媒体** | macOS 原生 AVFoundation（零写盘硬解）；Windows 原生 Media Foundation + D3D11 GPU 纹理（无需 FFmpeg）；内置红果流式 CENC 解密、B 站 DASH→HLS 本地桥接、YouTube 纯 Go SABR 自适应流解析（无需 Node/Deno/yt-dlp） |
| **字幕与弹幕** | TikTok WebVTT 多语言字幕自动译中、YouTube 中英双语字幕与章节跳转、B 站长视频分段弹幕与 AI 字幕、抖音/红果实时弹幕 |
| **网络代理隔离** | TikTok 与 YouTube 共用海外代理（留空时自动跟随系统代理，也可手动填 `http://` / `socks5://`）；抖音、红果短剧与 B 站保持直连，互不冲突 |
| **账号与隐私** | 红果默认免登录；抖音、B 站与 YouTube 支持免登录看公开内容，各端登录会话分别存本机且互相独立；支持跨平台全局观看历史与签名增量热更新（Delta Update） |

## 为什么用 MyDouyin 替代网页版、Electron 客户端或安卓模拟器

在桌面端同时追国内外多个视频平台，常见痛点是浏览器多标签内存持续飙升、套壳客户端后台进程臃肿、红果短剧缺少电脑版被迫装安卓模拟器，以及国内外平台来回切代理互相打架。MyDouyin 用一套统一原生客户端把这些场景一次打通。

| 对比维度 | MyDouyin 五模式原生桌面端 | 浏览器网页版 | Electron 客户端 / 安卓模拟器 |
| --- | --- | --- | --- |
| **多平台覆盖** | 单窗口集成抖音、红果短剧、TikTok、B 站和 YouTube，快捷键一键切换且支持全来源搜索与全局历史 | 需常开多组标签页；红果短剧缺少完整桌面网页端 | 通常只覆盖单一平台，看红果需开整套安卓虚拟机 |
| **打开首屏体验** | 抖音默认打开「推荐」播放流；红果打开「推荐」播放流 | 打开即自动播放推荐流，后台多标签持续消耗资源 | 启动慢，后台常驻多个高内存进程 |
| **视频解码与依赖** | macOS 走 AVFoundation 零写盘硬解，Windows 走 Media Foundation；无需 FFmpeg / yt-dlp / Node | 浏览器持续写入媒体缓存，多开标签内存上涨 | 虚拟化或 Chromium 包装开销高，风扇与硬盘写入明显 |
| **国内外网络隔离** | TikTok 与 YouTube 共用海外代理（自动识别系统代理或手动配置），抖音、红果和 B 站默认直连 | 依赖浏览器全局代理或第三方分流插件 | 往往全局走同一代理，国内与海外平台容易互相影响 |
| **内存占用** | macOS 1080p 原生解码约 **65 MB**；抖音/YouTube 按需轻量签名页闲置后自动销毁 | 长时间看视频易涨至数百 MB 至数 GB | 常驻内存普遍在 500 MB 至 2 GB 以上 |
| **桌面更新体验** | 应用内签名增量更新，顶部胶囊一键重启升级 | 无独立桌面更新 | 多需重新下载完整安装包 |

## 如何在五种模式之间一键切换

点击窗口左上角的品牌切换胶囊，或按下 `⌘1` 至 `⌘5`（Windows 为 `Ctrl+1` 至 `Ctrl+5`），即可在 **MyDouyin**、**MyHongguo**、**MyTikTok**、**MyBili** 与 **MyYouTube** 之间自由切换。

- 五种模式共用「极净瓷白」浅色主题与「纯黑黑洞」深色主题，各自保留独立品牌图标、强调色与顶栏标题，macOS 与 Windows 顶栏品牌位置统一对齐。
- 左侧悬浮栏顶部提供跨平台**历史**入口，统一汇总五种模式的本地观看记录（`hub.json`）并支持一键切回对应模式续播；各模式的搜索下拉均共享「最近搜索」（支持单条删除或清空）与「在所有来源中搜索」。
- 顶栏右上角提供全局**窗口置顶**图钉按钮（五种模式通用），开启后以当前模式强调色高亮；置顶仅在当前会话生效，网页全屏下也可按 `⌘⇧T`（macOS） / `Ctrl+Shift+T`（Windows/Linux）随时切换。
- 网页全屏时支持缩窄窗口：当窗口收窄到不足以并排显示侧栏时，评论、选集与相关推荐自动转为右侧浮层不挤压画面；抖音、红果与 B 站均提供「贴合视频 / 去黑边」按钮一键贴合视频比例。
- 切换模式时自动保存观看进度并释放退出模式的播放器，避免后台音频残留或双播放器占内存；各模式的账号会话与页面栈各自独立保留。
- 红果、TikTok、B 站和 YouTube 服务按需初始化，例如切换模式或使用全来源搜索时。

## 抖音模式（MyDouyin）：推荐、原生播放、直播与评论

MyDouyin 的抖音模式为桌面端提供完整的刷视频、看直播、逛主页与评论区互动体验，同时通过原生硬解和按需签名控制内存与磁盘占用。

<div align="center">

<img src="docs/screenshots/player.webp" width="880" alt="MyDouyin 抖音原生视频播放页截图，展示 1080p 原生视频画面、右侧关注点赞评论收藏互动栏与底部实时弹幕控制条">

</div>

| 功能模块 | 具体能力 |
| --- | --- |
| **启动页与搜索** | 默认打开「推荐」，可在设置中改为「精选」。顶部搜索框和左侧频道随时可用。 |
| **原生点播与跳过直播** | 支持上下平滑切视频、`W/A/S/D` 与方向键播控、按住 `→` / `D` 2 倍速、清晰度与倍速切换、连播、清屏、听抖音、小窗播放、网页全屏「贴合视频」与系统全屏；可在「设置 → 播放 → 跳过直播」自动过滤视频流中的直播间。macOS 与 Windows 均支持播放时预热下一条视频。 |
| **直播间观看与互动** | 覆盖直播频道与直播间，支持多档位 H.264 清晰度（原画 / 蓝光 / 超清 / 高清 / 标清 / 智能）、主备 CDN 线路自动容灾切换，以及实时弹幕、直播评论和常规礼物送出。 |
| **评论区、带图与链内直达** | 虚拟化滚动评论列表与楼中楼展开回复、抖音官方表情面板、文件选图/粘贴截图/拖拽上传带图评论、高清原图查看器（缩放、切换、复制与保存）；评论及简介中的抖音视频、笔记、用户主页、`@` 提及与 `v.douyin.com` 短链均可直接在应用内打开。 |
| **完整频道与观看历史** | 覆盖精选分区、推荐、关注、朋友、直播、短剧、合集、作者主页、我的作品/喜欢/收藏/观看历史/稍后再看、私信（只读）与通知；侧栏按窗口宽度自适应（340 / 380 / 420），视频观看满 2 秒自动攒批上报观看历史。 |
| **按需轻量签名与单实例** | 仅在点赞、收藏、关注、发评论、发弹幕等写操作时拉起约 80 MB 的轻量签名页，闲置 10 秒自动释放；单实例运行防止多开互踢登录态。 |

## 红果短剧模式（MyHongguo）：电脑端免登录看免费短剧与漫剧

MyHongguo 是内置在 MyDouyin 中的红果短剧电脑端模式（`⌘2` / `Ctrl+2` 进入），支持在 Mac 与 Windows 上免登录、免安卓模拟器直接浏览和播放红果免费短剧与漫剧，提供推荐播放流、找剧、排行榜、新剧与追剧，支持流式解密、弹幕评论与本地续播。

<div align="center">

<table>
  <tr>
    <td align="center" width="50%">
      <img src="docs/screenshots/hongguo-detail.webp" alt="MyHongguo 红果短剧详情页截图，展示竖版海报、热度与分类标签、主演列表、分组选集和剧评">
      <br><sub>红果剧集详情 · 分组选集 · 剧评</sub>
    </td>
    <td align="center" width="50%">
      <img src="docs/screenshots/hongguo-player.webp" alt="MyHongguo 红果短剧原生播放页截图，展示实时 CENC 解密画面、播放控制栏与右侧选集评论弹幕抽屉">
      <br><sub>原生短剧播放 · 选集 / 评论 / 弹幕抽屉</sub>
    </td>
  </tr>
</table>

</div>

| 功能模块 | 具体能力 |
| --- | --- |
| **推荐播放流** | 默认进入「推荐」，可切换「推荐 / 真人剧 / 漫剧」频道，用滚轮或 ↑ / ↓ 切剧，也可打开当前剧的详情。 |
| **找剧与排行** | 左侧导航提供「推荐 / 找剧 / 排行榜 / 新剧 / 追剧」。在「找剧」搜索关键词或按分类筛选；在「排行榜」看剧集榜与演员榜，在「新剧」按日期浏览，在「追剧」查看收藏与最近观看。 |
| **详情页缓存与首集预热** | 展示评分、热度、状态标签、主演跳转、简介、多季切换、分组选集、剧评与楼中楼回复及相关推荐。内置近期 16 部剧集的 5 分钟内存缓存，选集加载后后台预解析并预热目标集，点「开始播放」跳过解析等待。 |
| **流式解密与连播体验** | 匿名解析播放地址并内置纯 Go 流式 ISO-BMFF CENC（AES-128-CTR）回环解密。首轮 512 KiB 单次探测拉齐 `moov` 与开篇关键帧，75% 进度预解析并预热下一集、播完自动连播；支持网页全屏「贴合视频」与窄窗浮层抽屉。 |
| **弹幕、评论与本地追剧** | 播放页右侧抽屉集成选集、本集评论、剧评与弹幕列表（点击弹幕跳转对应时间点），画面实时渲染避让弹幕。本地持久化「我的追剧」与「最近观看」，每 2 秒后台落盘断点并支持一键续播。 |
| **跨平台 HEIC 封面与直连** | macOS 通过系统 ImageIO、Windows 通过内置纯 Go `h265/heic` 解码红果签名 HEIC 封面并转存紧凑 JPEG 缓存。默认「绕过系统代理直连」，支持自定义远端签名服务与一键重置匿名设备。 |

## TikTok 模式（MyTikTok）：For You、多语言字幕翻译、直播与海外代理

MyTikTok 是品牌切换菜单中的第三个模式（`⌘3` / `Ctrl+3` 进入），复用 MyDouyin 原生短视频界面与硬解播放器，同时提供 WebVTT 多语言字幕自动译中文、文案翻译以及与 YouTube 共用的海外代理链路。

| 功能模块 | 具体能力 |
| --- | --- |
| **For You 与频道浏览** | 支持刷 For You 推荐流、关注、搜索、作者主页与 TikTok 直播，复用 MyDouyin 的搜索、跳过直播与原生播控体验；切回 MyDouyin 时两边的页面栈与账号状态各自独立保留。 |
| **多语言字幕与文案翻译** | 自动加载并原生叠加渲染视频自带的 WebVTT 多语言字幕，非中文字幕默认自动译成中文；外语视频文案下方提供「查看翻译 / 查看原文」。可在「设置 → 播放 → 字幕」分别开关。 |
| **评论与社交互动** | 支持浏览评论区与展开楼中楼回复、点赞、收藏、关注与发表评论，内置 X-Bogus 签名支持。 |
| **海外代理与区域设置** | 留空时自动识别系统代理（macOS 读取网络代理设置、Windows 读取 Internet 选项，代理开关 5 秒内自动跟进），也可在设置中手动填写 `http://` / `socks5://` 海外代理（与 MyYouTube 共用）并指定 TikTok 区域。代理**仅作用于海外模式**，不影响抖音、红果和 B 站。 |
| **多种登录方式与会话隔离** | 支持应用内网页、扫码或邮箱登录，也支持外部浏览器完成通行密钥登录后从剪贴板导入 cURL 或 Cookie-Editor JSON。TikTok 会话独立持久化，与抖音登录互不干扰。 |

## 哔哩哔哩模式（MyBili）：视频、番剧、分段弹幕、直播与扫码登录

MyBili 是品牌切换菜单中的第四个模式（`⌘4` / `Ctrl+4` 进入），以同一套原生界面与系统硬件解码观看 B 站，左侧悬浮导航轨提供 **首页、动态、热门、排行榜、番剧、直播、我的** 七个入口。

| 功能模块 | 具体能力 |
| --- | --- |
| **浏览、宽卡与搜索** | 首页推荐与分区、热门、排行榜、番剧影视索引；排行榜、观看历史与稍后再看采用双栏宽卡片布局。搜索支持联想词、热搜，也可直接粘贴 BV 号直达播放。 |
| **原生播放与网页全屏** | B 站 DASH 音视频分轨经本地代理桥接为 HLS，macOS 走 AVFoundation、Windows 走 Media Foundation 硬解；支持清晰度、倍速、多 P 与番剧选集、AI 字幕（需登录）、播放进度回传 B 站；播放条按窗口宽度自适应收起次要按钮，网页全屏支持「去黑边 / 贴合视频」与窄窗浮层侧栏。 |
| **长视频分段弹幕** | 弹幕按每 6 分钟一段（每段 3000 条、最多 60 段）加载，长视频后半段弹幕不断档；支持悬停暂停阅读并在松开后自然续飞避撞，侧栏提供独立「弹幕」列表标签与实时弹幕发送。 |
| **评论区与链内直达** | 支持点赞、投币、一键三连、收藏夹与关注 UP 主；评论区完整展示表情、`@`、等级、大会员、置顶与带图评论（应用内高清看图器直开）；评论与简介中的 B 站视频、UP 主空间、番剧、直播间、`b23.tv` 短链、纯 BV 号与蓝色搜索词均在应用内直接打开。 |
| **直播与 UP 主空间** | 直播推荐与搜索，WebSocket 实时弹幕与醒目留言，画质切换与直播间发言；点击头像或昵称进入 UP 主空间，返回后继续播放原视频。 |
| **独立扫码登录** | 应用内扫码登录，会话保存在本机 `bilibili-session.json`；登录后解锁动态、观看历史、收藏夹与完整账号互动，与其他模式互相独立。 |

## YouTube 模式（MyYouTube）：纯 Go SABR 播放、中英双语字幕与一键授权

MyYouTube 是品牌切换菜单中的第五个模式（`⌘5` / `Ctrl+5` 进入），提供原生 16:9 播放页、纯 Go SABR 自适应流解析、中英双语字幕与零门槛 OAuth2 授权登录，左侧悬浮导航轨提供 **首页、探索、订阅、直播、我的** 五个入口。

| 功能模块 | 具体能力 |
| --- | --- |
| **首页、探索、频道与直达搜索** | 首页推荐、探索分区（音乐、新闻、课程、体育、直播）、订阅动态、直播墙以及「我的」（观看历史、稍后观看、赞过）；搜索支持联想词，也可以直接粘贴 YouTube 视频链接或视频 ID 打开播放；支持进入频道主页浏览视频并订阅。 |
| **纯 Go SABR 原生硬解** | 内置纯 Go YouTube SABR（Server ABR）自适应流解析，macOS 走 AVFoundation、Windows 走 Media Foundation 硬件解码（自动匹配设备支持的 AV1 / H.264 硬解），**无需安装 Node、Deno、yt-dlp 或 FFmpeg**；仅在需要铸造 BotGuard PoToken 与计算签名时按需拉起轻量隐藏 WebView，闲置 3 分钟自动销毁。支持画质切换、倍速、网页全屏与系统全屏。 |
| **中英双语字幕与右侧抽屉** | 自动拉取视频多语言字幕并支持外语字幕翻译，播放菜单可一键切换「中英双语字幕 / 仅显示译文 / 关闭字幕」；右侧抽屉整合评论（含楼中楼回复展开）、视频章节跳转与相关推荐。 |
| **零门槛登录与账号互动** | 采用 YouTube TV OAuth2 设备授权：点击「一键前往浏览器登录」（自动复制授权码并打开预填授权页）或手机扫码确认即可完成登录，会话存于本机 `youtube-session.json`。登录后同步个性化首页、订阅更新、历史、稍后观看与赞过，支持点赞、订阅频道与加入稍后观看。 |
| **海外代理与直播说明** | 与 MyTikTok 共用海外网络代理（留空自动识别系统代理，也可手动配置 `http://` / `socks5://`），不影响国内三端直连。macOS 支持观看 YouTube 直播；Windows 因 SABR 直播时间轴切分差异暂不支持直播，会提示改用浏览器打开。 |

## 番茄小说模式（MyFanqie）：免登录读免费章节、听书、分栏与自定义书源

MyFanqie 是品牌切换菜单中的番茄小说模式（`⌘8` / `Ctrl+8` 进入），面向 **macOS 13+（Apple Silicon / Intel）** 与 **Windows 10/11（x64）** 桌面端。左侧悬浮导航轨提供 **书架、书城、榜单、历史** 四个入口，阅读记录与搜索同时接入全局跨模式历史与全来源搜索。

MyFanqie 仅直读免费章节；付费章节、付费故事与付费出版物保持锁定，不绕过任何付费鉴权。自定义书源与可选外部 HTTP Sidecar 均由用户自行配置。

| 功能模块 | 具体能力 |
| --- | --- |
| **免登录直读免费章节** | 无需扫码登录、无需安卓模拟器即可直接读取目录与免费章节正文，必要时自动回退网页接口；付费章节、付费故事与付费出版物保持锁定，绝不绕过付费鉴权。 |
| **书城浏览与跨端联动** | 覆盖 **书架**、**书城**（`推荐 / 热门 / 出版 / 分类`）、**榜单**、**搜索**（带只读回退）与本地 **历史**，并接入跨模式统一搜索（「在所有来源中搜索」）与全局历史（`hub.json`）；支持与红果短剧双向联动（`阅读原著` / `搜改编短剧` / `搜改编漫剧`）。 |
| **原生阅读器与分栏伴读** | 支持字号（13–32 px）、行距（1.30–2.40 倍）、页宽（520–1200 px）、首行缩进开关、5 种纸张主题（`跟随 / 素纸 / 羊皮 / 护眼 / 夜间`）、`滚动 / 翻页` 双模式、下一章预取、书签、章内与已缓存全书查找、WOFF/TTF 回退字体（本地解包 WOFF 为 TTF），以及**分栏副栏阅读**（主栏看视频的同时在右侧副栏读小说，未放大时自动屏蔽阅读器窗口快捷键，不抢占主栏播放器按键）。 |
| **听书朗读（TTS）** | 阅读器工具栏点击「听书」弹出底部悬浮播控条，支持当前段落高亮与自动滚动跟随、章末自动续读下一章（遇锁定章节自动停止提示）、不变调 `0.5x–2.0x` 倍速（`mygo/audio`）与系统媒体控制（`mygo.NowPlaying`）。默认内置**本机离线系统语音**（macOS / Windows），并可选配置 **OpenAI 兼容 `/v1/audio/speech`** 接口（API Key 仅存于系统钥匙串、附带第三方语音隐私提示，失败时可自动降级回系统离线语音）及独立 LRU 磁盘音频缓存（默认 200 MiB）。注：暂不包含番茄官方服务端听书音色。 |
| **账号、备份与 WebDAV 同步** | 可选番茄网页账号登录（凭证仅存于系统钥匙串），用于回退读取、查看本人已购 / SVIP 内容，以及**仅限内置 `fanqie` 书源**的云端书架同步（本地自定义书源书籍保持严格隔离、不上传云端）。支持书架与书签的 JSON 导出 / 导入（合并恢复），以及随「设置 → WebDAV 备份」同步可选的书架 / 书签与自定义书源备份文件。 |
| **外部 Sidecar 与自定义书源** | 支持对接用户自备的外部 HTTP Sidecar（Bearer Token 存于系统钥匙串）；支持无 JS 的声明式 JSON / 正则自定义书源，可通过本地文件、粘贴文本或带 SSRF 防护的 URL 导入（不执行脚本，明确拒绝 / 不支持 Legado 含 JS 书源）。 |
| **离线缓存、TXT 导出与快捷键** | 内置有上限的本地 LRU 磁盘缓存（默认 `100 MiB`，可调或设为 `0` 关闭）；支持可选的限速整本章节缓存（「缓存全部」，自动跳过已缓存与锁定章节）与 UTF-8 TXT 导出（「导出 TXT」，仅导出本地已缓存的可读章节）；阅读器快捷键可在「设置 → 快捷键」中独立自定义。 |


## 实测性能与资源占用数据

以下关键指标均来自本仓库实测记录，完整测试方法见 [PERFORMANCE.md](PERFORMANCE.md) 与 [CHANGELOG.md](CHANGELOG.md)：

- **macOS 1080p 解码内存约 65 MB**：改用 `AVPlayerLayer` 原生视频层后，系统解码进程 `VTDecoderXPCService` 物理内存由约 180 MB 降至约 65 MB。
- **macOS 刷视频零写盘**：通过 `AVURLAssetUsesNoPersistentCacheKey` 禁用系统持久媒体磁盘缓存，消除此前连看 8 条视频向 `$TMPDIR/MediaCache` 写入约 300 MB 的问题。
- **按需轻量签名页自动释放**：抖音写操作签名页约 80 MB（闲置 10 秒自动销毁）；YouTube 隐藏 WebView 仅在铸造 PoToken / 解析播放签名时按需拉起，闲置 3 分钟自动销毁。
- **长列表与高并发封面可控占用**：网格与评论采用虚拟化按需渲染，封面支持 12 路并发下载与 4 路并发解码，按显示尺寸缩放并在上传 GPU 后立即释放 CPU 像素内存。
- **起播与切集延迟优化**：红果 CENC 首轮探测 512 KiB 一次覆盖实测 252 KiB 的 `moov` 盒；Windows 代理点播预检缓存前 256 KiB 头部字节；HTTP 传输连接池提升至 `MaxIdleConnsPerHost=16`，减少并发封面与分段拉流的重复 TLS 握手。

## 如何在 macOS 与 Windows 上安装与更新

### macOS（Apple Silicon / Intel）安装步骤

1. 直接下载最新安装包（[GitHub Releases](https://github.com/Kongbaiqwe/MyDouyin/releases/latest)），获取对应芯片的安装包：Apple Silicon（M 系列）选 `mydouyin-<版本>-arm64.dmg`，Intel 芯片选 `mydouyin-<版本>-amd64.dmg`（需要 macOS 13 Ventura 及以上）。不确定的话，点左上角苹果菜单 →「关于本机」，「芯片」一栏写 Apple M 开头的是 Apple Silicon，「处理器」一栏写 Intel 的是 Intel。
2. 双击打开 `.dmg`，将 **MyDouyin.app** 拖入「应用程序（Applications）」目录。
3. 首次打开若因应用未做 Apple 官方公证被系统拦截，在「系统设置 › 隐私与安全性」底部点击「仍要打开」，或在终端执行：

```sh
xattr -dr com.apple.quarantine /Applications/MyDouyin.app
```

4. 后续有新版本发布时，应用自动检查本 fork 的 GitHub Releases，窗口右上角出现更新胶囊后点击即可查看更新日志、下载签名更新包并自动重启完成升级。

### Windows 10 / 11（x64）安装步骤

1. 直接下载安装程序 `mydouyin-setup-<版本>-amd64.exe` 或免安装压缩包 `mydouyin-<版本>-windows-amd64.tar.gz`（[GitHub Releases](https://github.com/Kongbaiqwe/MyDouyin/releases/latest)）。
2. 直接运行即可播放各模式视频并显示 HEIC 封面，**无需安装 FFmpeg、yt-dlp 或微软商店 HEIF 扩展**。红果短剧只提供 HEVC(H.265) 视频，没装 HEVC 解码器的电脑在播放时点「一键安装」即可装上微软官方免费的 HEVC 视频扩展。若使用 Windows N / KN 精简版，请先在「设置 › 应用 › 可选功能」中安装 Media Feature Pack。
3. 首次运行若触发 Windows SmartScreen 拦截，点击「更多信息 › 仍要运行」；如需校验文件完整性，可比对附带的 `SHA256SUMS`。

### 常用快捷键一览

| 操作 | 快捷键 |
| --- | --- |
| 切换到抖音模式（MyDouyin） | `⌘1`（macOS） / `Ctrl+1`（Windows） |
| 切换到红果短剧模式（MyHongguo） | `⌘2`（macOS） / `Ctrl+2`（Windows） |
| 切换到 TikTok 模式（MyTikTok） | `⌘3`（macOS） / `Ctrl+3`（Windows） |
| 切换到哔哩哔哩模式（MyBili） | `⌘4`（macOS） / `Ctrl+4`（Windows） |
| 切换到 YouTube 模式（MyYouTube） | `⌘5`（macOS） / `Ctrl+5`（Windows） |
| 切换窗口置顶（支持网页全屏） | `⌘⇧T`（macOS） / `Ctrl+Shift+T`（Windows/Linux） |
| 播放 / 暂停当前视频或短剧 | `Space`（空格） |
| 切换上一条 / 下一条视频，或上一集 / 下一集 | `↑` / `↓` 或 `W` / `S` |
| 后退 / 前进 5 秒（按住 `→` 或 `D` 2 倍速播放） | `←` / `→` 或 `A` / `D` |
| 点赞 / 评论 / 收藏 / 作者主页 / 关注 / 稍后再看（抖音、TikTok） | `Z` / `X` / `C` / `F` / `G` / `L` |
| 连播 / 弹幕 / 清屏 / 全屏 / 网页全屏 | `K` / `B` / `J` / `H` / `Y` |
| 调大 / 调小音量 | `Shift` + `+` / `Shift` + `-` |
| 查看全部快捷键 | `?` |
| 关闭弹窗 / 退出大图预览或全屏 / 返回上一页 | `Esc` |
| 评论原图查看器切换上一张 / 下一张 | `←` / `→` |
| 评论原图放大 / 缩小 / 还原比例 | `+` / `-` / `0` |

## 从源码运行与构建

构建 MyDouyin 需要 **Go 1.27.3** 或更新版本，仓库通过 `go tool mygo` 调用内置 MyGo 工具链。

```sh
# 开发模式直接运行与跑全量测试
go run .
go test ./...
```

- **macOS 构建跨平台发布包（默认同时输出 `darwin/arm64`、`darwin/amd64` 与 `windows/amd64`）**：运行 `./scripts/build-release.sh`。脚本从干净 Git 快照构建，`build.noindex/release-*` 默认仅保留最新 1 份，上传后可执行 `./scripts/build-release.sh --prune-only --keep 0` 释放磁盘空间。
- **上传到 GitHub Release 草稿**：先运行 `./scripts/publish-release.sh --dry-run RELEASE_DIR` 验证三个平台的构件，再去掉 `--dry-run` 上传到已建立的 fork 草稿。
- **Windows 本地构建（PowerShell 7）**：运行 `./scripts/build-windows.ps1`，默认同样自动清理旧产物并仅保留最新 1 份。

## 常见问题（FAQ）

### 红果短剧有电脑版吗？如何在 Mac 和 Windows 上不用安卓模拟器看红果短剧？

MyDouyin 内置了完整的 **MyHongguo 红果短剧模式**，原生运行在 macOS（Apple Silicon / Intel）和 Windows 10/11（x64）上，不需要安装安卓模拟器或手机投屏。打开软件后点击左上角品牌胶囊或按 `⌘2` / `Ctrl+2` 即可进入红果短剧模式，进入「推荐」连续刷剧，或在「找剧」搜索与筛选；也可查看排行榜、新剧、追剧与剧集详情，播放时支持弹幕、评论与断点续播。

### 如何让所有视频默认以 2 倍速播放？

打开「设置 → 播放 → 全局倍速」，选择 `2x`，切换视频、切集、切换模式及重启应用后都会保留；播放器下方的倍速菜单也会同步修改这一设置。直播保持原速。选择 `1x` 可恢复正常速度。

### 不登录账号可以直接使用吗？

可以。**MyHongguo** 全程免登录匿名运行，追剧收藏和断点进度保存在本机；**MyDouyin**、**MyBili** 与 **MyYouTube** 均支持免登录直接浏览公开推荐、分区、搜索、作者/频道主页并播放公开剧集或视频；仅在同步个人推荐、订阅动态、评论互动、点赞收藏或使用 B 站 AI 字幕时需要分别登录。

### Windows 上使用需要额外安装 FFmpeg、yt-dlp 或微软商店 HEIC/HEVC 扩展吗？

不需要 FFmpeg、yt-dlp 和 HEIC 扩展。Windows 版视频直接由系统自带的 Media Foundation 硬件解码，不附带 FFmpeg，YouTube 采用内置纯 Go SABR 解析也无需 Node/Deno/yt-dlp；红果短剧的签名 HEIC 封面由内置纯 Go `h265/heic` 解码器直接解码并转为本地 JPEG 缓存。

红果短剧的视频全部是 HEVC(H.265)，需要微软的 HEVC 视频扩展。没装的话，播放时点「一键安装」，会直接从微软的下载服务器取免费的「HEVC Video Extensions from Device Manufacturer」，校验后装上，装好自动接着播，一般几秒钟。这一步不经过微软商店，关了 Windows 更新、精简版系统或商店被禁用的电脑也能装；只有连不上微软服务器时才退回商店安装。请不要从第三方网站下载付费版的安装包，它们过不了授权校验（错误 0xc00db3b3）。

仅 Windows N / KN 精简版需要先安装系统可选功能 Media Feature Pack。

### Mac 长时间刷视频会把缓存写满硬盘吗？

不会。MyDouyin 在 macOS 上对 AVFoundation 显式启用 `AVURLAssetUsesNoPersistentCacheKey`，只保留少量内存预读，不会把整段 MP4 写入 `$TMPDIR/MediaCache`；本地封面缓存也带自动数量上限与清理策略。

### 红果短剧遇到地区限制、代理异常或风控加载不出来怎么办？

点击右上角齿轮打开「设置」，在「红果短剧 (MyHongguo)」分区确认「绕过系统代理直连」处于开启状态（默认开启）。如果匿名设备触发限流，点击「重置匿名设备」即可重新生成匿名身份；进阶用户也可以在该分区填写自定义的远端签名服务地址与 Token。

### MyTikTok 和 MyYouTube 如何配置代理？会影响抖音、红果或 B 站吗？

不会影响。进入 **MyTikTok**（`⌘3` / `Ctrl+3`）或 **MyYouTube**（`⌘5` / `Ctrl+5`）后，海外请求、媒体拉流与字幕翻译默认自动识别系统代理（macOS 读网络代理设置、Windows 读 Internet 选项，代理开关会在 5 秒内自动跟进）。如需单独指定，可在「设置 → 海外网络代理（TikTok / YouTube 共用）」填写 `http://` 或 `socks5://` 代理地址。该代理**只给 TikTok 和 YouTube 使用**，抖音、红果短剧和 B 站仍按直连链路访问。

如果用 Clash 一类的分流工具，请把字节跳动的域名整个设为直连，不要只直连 `GEOSITE,douyin`。抖音的验证码和登录页会用到 `zijieapi.com`、`bytedance.com`、`byteimg.com` 等公共域名，这些域名走海外节点时，同一个会话会同时出现国内和海外 IP，验证码会报「网络环境较差 [5014]」。推荐的规则顺序是 `GEOSITE,tiktok,PROXY` → `GEOSITE,bytedance,DIRECT` → `GEOSITE,cn,DIRECT`。`bytedance` 列表里也包含 tiktok.com，所以 tiktok 那条要放在前面。

### macOS 首次打开提示“无法验证开发者”或“已损坏”怎么办？

MyDouyin 尚未进行 Apple 官方公证，macOS Gatekeeper 会默认拦截首次运行。将应用拖入 `/Applications` 后，前往「系统设置 › 隐私与安全性」点击「仍要打开」，或在终端运行 `xattr -dr com.apple.quarantine /Applications/MyDouyin.app` 即可启动。

### 五种模式的登录凭证、追剧记录和个人设置保存在哪里？

所有个人数据只保存在本机标准应用配置目录中（macOS 位于 `~/Library/Application Support/Douyin`、`~/Library/Application Support/TikTok` 与 `~/Library/Application Support/mydouyin`，Windows 位于 `%APPDATA%` 对应目录）。其中 B 站登录会话存于 `bilibili-session.json`，YouTube OAuth 会话存于 `youtube-session.json`，跨平台历史存于 `hub.json`。升级后，原先停在人人视频或 MyTV 的应用会打开抖音。旧模式的本地历史、Cookie 和订阅文件不会被删除，也不再出现在全局历史和最近搜索中。覆盖安装或应用内热更新均会保留登录态、偏好设置与追剧进度。

## 致谢

MyDouyin 的实现借鉴并受益于以下优秀开源项目与社区贡献者的工作，特此致谢：

- **[MyGo](https://github.com/egoist/mygo)**：提供轻量原生的 Go 跨平台 GUI、系统原生视频播放与签名增量更新框架，构成了本项目的基础底座。
- **[openhongguo](https://github.com/beilunyang/openhongguo)**（及上游修复贡献者 **[J3n5en/openhongguo](https://github.com/J3n5en/openhongguo)**）：开源红果短剧协议分析与 Go SDK，为 MyHongguo 红果短剧模式提供了核心支持。
- **[purego](https://github.com/ebitengine/purego)**：让 Go 程序无需 CGo 即可直接调用系统原生动态库。
- **[gen2brain/h265](https://github.com/gen2brain/h265)**：纯 Go HEVC / HEIC 图像解码实现，使 Windows 端无需微软商店扩展即可直接显示红果短剧封面。

## 友链

- **[LINUX DO](https://linux.do)**：真诚、友善、团结、专业的开源与技术交流社区（新的理想型社区）。

## 开源许可

本项目基于 [Apache License 2.0](LICENSE) 开源。
