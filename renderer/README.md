# NEOS 回放渲染器来源

逐文件的 Git blob ID 记录在 [SNAPSHOT.txt](SNAPSHOT.txt)。

`neos/src` 是 [NEOS 上游 main](https://github.com/DarkNeos/neos-ts/tree/120665ff1036a3751ab636e3add201f2846d77e9) 的共享 TypeScript、React 和样式源码快照，对应提交 `120665ff1036a3751ab636e3add201f2846d77e9`（2026-12-04）。`neos/neos.config.json` 与 `neos/neos.config.prod.json` 来自相同提交。网页入口、站点路由、匹配和组卡页面、部署与 CI 未包含。个别目录中的 `store` 或 `util` 函数是回放调用的共享代码。

快照包含播放器与 YRP 演算工作线程的 Vite/Rollup 构建输入、两者使用的本地类型，以及 Sass 间接导入的样式。软件不会在构建时从其他 Neos 工程读取文件。`../src/desktop` 是导出器自己的时钟和渲染入口，与共享源码分开。导出器最初引入于 Neos 提交 `99a1965a`。

`../neos-assets` 保存相同版本中实际需要的卡背、对局图标、样式纹理、音效，以及共享卡组存储在构建时引用的预设 YDK。场地背景、卡图、数据库及 Lua 脚本由本地资源服务按需下载，不包含整套美术或背景音乐。`../tests/e2e/fixtures/replays` 保存同一提交中原生导出冒烟测试使用的两份 YRP3D 输入。

`neos-filed/artwork/manifest.json` 来自 Neos 固定的 [neos-field](https://github.com/DarkNeos/neos-field/tree/4bf031e0dfcc46f76807f17bf10d5c86c2c12949) 子模块 `4bf031e0dfcc46f76807f17bf10d5c86c2c12949`，只包含有专用场地图的卡号。`../LICENSE` 是原项目的 GPL v3 许可，适用的第三方声明见 `../desktop/THIRD-PARTY-NOTICES.txt`。MyGo、FFmpeg 及资源各自保留其原始许可。

更新快照时以明确的 Neos 和 neos-filed 版本为准，使用独立工程重新运行类型检查、WebView 播放器构建、Go 单测和实际导出测试，并更新本文件中的来源版本。

在 Studio 根目录运行 `npm run snapshot:check` 可核对清单中的每一个文件。升级时先在一份 NEOS 克隆中检出目标提交并执行 `git submodule update --init neos-filed`，再在 Studio 运行 `npm run snapshot:sync -- /path/to/neos-ts <commit>`。命令从 Git 提交读取原始文件，不会使用上游工作区的未提交改动。若新版本增加或移动构建所需文件，需一并调整清单，检查差异并更新两个上游链接，然后运行构建和导出测试。
