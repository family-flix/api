# 识别编号剧集与电影转剧集

JS Walker 先读取目录的全部分页。若同一目录至少有两个不同的非负整数集号，且视频文件名符合 `^[0-9]+ ?[\p{Han}]`，这些文件按父目录的名称归为电视剧；包含第 0 集时保留为 `E00`。

例如 `我的电视剧/01 买或死.mp4`、`我的电视剧/2初次见面.mkv` 分别得到 `S01/E01`、`S01/E02`。父目录包含第二季等信息时继承该季数。字幕、单个文件和同一集的不同编码版本不作为多集依据；不符合命名规则的视频继续走原有解析逻辑。文件名单独解析保持原样，避免把 `007系列` 直接当成剧集。

验证命令：

```sh
pnpm install --frozen-lockfile
pnpm exec vitest run src/utils/__tests__ src/domains/walker/__test__/numbered_chinese.test.ts src/domains/walker/__test__/reference_decisions.test.ts --threads false
```

2026-12-01：上述测试 656 项通过，3 项原有跳过。新增目录测试覆盖完整分页、无空格命名、第 0 集、季数继承、单文件、字幕、重复集号及混合电影；另保留 70 组原有 Walker 决策快照。Swift 在 Mi302/ios 的 MediaLibrary 包中实现同一规则，并保留 AV 番号优先级。

历史全量测试还有其他阻塞：部分测试引用已经缺失的 `src/mock` 和旧 store 接口，部分依赖开发者本机目录。全量执行结果不能视为全部通过；这次没有删除或跳过这些旧测试来隐藏问题。

## 解析后的电影转剧集

Walker 在单个目录的全部分页完成后，收集通过过滤并被原规则识别为电影的视频。若至少有两个不同编号，且原文件名符合 `^[0-9]+\s*[a-zA-Z\p{Han}]`，将这些电影更新为同一电视剧的剧集。剧名使用父目录，季数继承父目录／祖先季目录，缺省 `S01`；保留原文件 ID、绝对路径、大小和摘要。

例如 `ABC/1 abc.mp4`、`ABC/2 dac.mp4`，以及 `ABC/01abc.mp4`、`ABC/02dac.mp4`，分别聚合为 `ABC/S01/E01`、`ABC/S01/E02`。原来的 `01 abc.mp4` 若已经识别为剧集则沿用原结果。新逻辑支持不连续编号和 `E00`；单文件、重复同一编号、不同父目录、字幕、已解析为剧集或 AV 的文件不提供电影聚合依据，识别出的发行年份也不作为序号。

仅在最终类型确定后调用一次保存回调，再处理 NFO 和在线搜索。重扫时，未关联详情的旧电影解析记录原地改为剧集，保留解析 ID；同一事务内仅删除已经没有文件引用的原电影分组，避免级联删除共享文件。已有详情关联的电影不自动改为剧集类型。重新扫描后旧记录才会应用新规则。

验证包含目录聚合和持久化保护的用例：

```sh
pnpm exec vitest run src/utils/__tests__ src/domains/walker/__test__/numbered_movie_grouping.test.ts src/domains/walker/__test__/numbered_chinese.test.ts src/domains/walker/__test__/reference_decisions.test.ts src/domains/walker/__test__/site_video.test.ts src/domains/file_processor/__test__/movie_to_episode.test.ts --threads false
```

本轮验收：680 项通过、3 项原有跳过。Swift 媒体库 52 项通过、4 项公共网站联网用例默认跳过；AppDomain 17 项、iOS 资源库／架构／刮削任务 35 项通过。模拟器与真机构建通过，新版本已安装并启动于 iPhone 15 Pro。API 全量 TypeScript 检查仍受既有缺失 Prisma 生成依赖和旧测试接口影响。

## 保持原有文件名规则

日期开头的站点文件名继续使用原来的日期型集号规则，例如该问题文件名得到 `episode: "20160520"`，不添加站点 AV 特判。新用例只锁定现有行为，不更改原有解析预期。

验证 utils 全部单测：

```sh
pnpm exec vitest run src/utils/__tests__ --threads false
```

恢复原解析逻辑后的 utils 验收：579 项通过、0 失败，3 项原有跳过保持不变；已执行用例通过率 100%。`parse_filename_for_video` 函数实现与分支原版一致，新增用例只断言原有的 `20160520` 日期集号结果。
