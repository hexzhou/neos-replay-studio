# NEOS Replay Studio

将游戏王 YGOPro 的 `.yrp`、`.yrp3d` 录像导出为带游戏音效的 MP4。支持单场和批量导出，最高 4K / 60 FPS。录像由本机处理，首次获取卡图、数据库和脚本时需要联网。

![NEOS Replay Studio 在 macOS 上完成两场录像导出，左侧为视频预览和队列，右侧为导出设置](docs/images/studio.webp)

## 导出录像

1. 把录像拖入窗口，或点击 **添加录像**。可以一次选择多场，也可以继续追加。
2. 选择分辨率、帧率、回放速度和终场停留时间。默认是 3840 × 2160、60 FPS、1.5 倍速，保留游戏音效，终场停留 5 秒。需要场地背景时勾选 **场地背景图**。
3. 点击 **导出 MP4**。单场选择文件名，多场选择输出目录。每场生成一个视频，同名文件自动编号。
4. 在窗口内预览结果，或点击队列中的 **查看** 打开所在文件夹。一场失败后会继续导出下一场；停止队列会保留已完成的视频。

下面这帧直接取自 Studio 导出的 MP4。视频只保留对局画面和音效，不会录入桌面窗口、工具栏或鼠标。

![示例录像导出的对局画面：双方场区、卡片和生命值](docs/images/replay.webp)

<details>
<summary>查看开启场地背景图后的画面</summary>

场地卡生效时，对应一侧的场区会显示专用背景。下面是同一版本导出的另一段测试录像。

![场地卡生效后，玩家一侧的场区出现对应的背景图](docs/images/field.webp)

</details>

## 从源码运行

**[v0.0.1](https://github.com/hexzhou/neos-replay-studio/releases/tag/v0.0.1) 是首个公开源码版本。** 运行环境为 macOS 13 及以上（Apple Silicon 或 Intel），或 Windows 10/11 x64（需要 [Microsoft Edge WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/)）。

开发需要 Git、Node.js 22+ 和 Go 1.27.3+。Apple Silicon 首次构建还需要 Xcode Command Line Tools 和 `pkg-config`。首次完整构建需要联网获取依赖、编码器源码或预编译编码器，以及 NEOS 图标资源。

```sh
git clone --recurse-submodules https://github.com/hexzhou/neos-replay-studio.git
cd neos-replay-studio
npm ci
npm run dev
```

如果已经普通克隆，请先运行 `git submodule update --init --recursive`。GitHub 自动生成的 Source code 压缩包不包含子模块；无 Git 环境时，可从发布页下载包含 MyGo 的完整源码包，然后运行上述 npm 命令。

| 命令 | 用途 |
| --- | --- |
| `npm run snapshot:check` | 按文件校验随仓库保存的 NEOS 快照 |
| `npm run typecheck`、`npm test` | 检查 TypeScript 类型，运行 Go 队列和资源服务测试 |
| `npm run build:player` | 构建 WebView 界面、播放器和 WebAssembly 工作线程 |
| `npm run build` | 构建本机桌面程序、播放器和编码器 |
| `npm run test:smoke` | 构建本机程序后，实际导出测试录像，检查音效、结果播放、批量队列及取消清理 |

打包单个平台时，运行 `node desktop/mygo-build.mjs package darwin-arm64`；也可指定 `darwin-x64` 或 `win32-x64`。产物保存在 `builds/replay-studio-mygo/`。DMG 在 macOS 上生成，Windows 安装器需要 NSIS。默认未配置开发者证书或 Apple 公证。

## 工程和上游

| 部分 | 在 Studio 中负责什么 | 与上游的关系 |
| --- | --- | --- |
| [NEOS](https://github.com/DarkNeos/neos-ts/tree/120665ff1036a3751ab636e3add201f2846d77e9) | 回放事件、绘制对局和动画 | 只保留播放器所需文件；来源、场地图索引、更新步骤见[快照说明](renderer/README.md) |
| [MyGo](https://github.com/egoist/mygo/tree/0b06291cef164369dbd4671881107a532d925a9c) | 桌面窗口、系统 WebView、Go 与前端通信、打包 | 固定在 [third_party/mygo](third_party/mygo)；Go、前端运行库和构建工具都读取同一提交 |
| Studio | 文件、队列、下载缓存、音效合成和视频导出 | [桌面程序](desktop/mygo)、[逐帧渲染入口](src/desktop)和[桌面界面](desktop/ui.html)由本项目维护 |

升级 MyGo 时，在 `third_party/mygo` 检出目标版本，同时更新 [go.mod](desktop/mygo/go.mod) 中的版本号，再运行 `npm run build` 重新生成前端通信接口。把子模块指针、依赖记录和接口改动放在同一次提交里，其他开发者就能复现同一套版本。

`.yrp3d` 直接提供事件；`.yrp` 由内置的 WebAssembly 对局内核配合卡片脚本演算事件。Studio 按固定时间间隔推进播放，等卡图解码后再截帧，把画面和音效送给 FFmpeg，生成 H.264 / AAC 视频。第一次下载的资源会在本机缓存。

## 许可与致谢

本项目由 [hexzhou](https://github.com/hexzhou) 独立维护，沿用 [GPL-3.0-only](LICENSE)。感谢 NEOS、MyGo、FFmpeg 和游戏王开源社区。MyGo 使用 MIT 许可；第三方组件、图标、卡图、音效和商标保留各自的许可与权利，详见[第三方来源说明](desktop/THIRD-PARTY-NOTICES.txt)。本项目不是游戏发行商的官方产品。
