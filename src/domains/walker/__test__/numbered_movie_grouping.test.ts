import { describe, expect, test } from "vitest";

import { DriveClient } from "@/domains/clients/types";
import { Folder } from "@/domains/folder";
import { Result } from "@/domains/result";
import { FolderWalker, SearchedEpisode, SearchedMovie } from "@/domains/walker";
import { parse_filename_for_video } from "@/utils/parse_filename_for_video";

type Directory = { id: string; name: string; pages: string[][] };
type Classified = { kind: "episode"; value: SearchedEpisode } | { kind: "movie"; value: SearchedMovie };
type Rules = { replace: [string, string] }[];

async function walk_directories(directories: Directory[], filename_rules: Rules = [], ignored_names: string[] = [], stop_after_name?: string) {
  const client = {
    fetch_files: async (id, options) => {
      if (id === "root") {
        return Result.Ok({ items: directories.map((folder) => ({
          file_id: folder.id, name: folder.name, type: "folder", parent_file_id: "root", size: 0,
        })), next_marker: "" });
      }
      const folder = directories.find((folder) => folder.id === id)!;
      const page = Number(options?.marker || 0);
      return Result.Ok({
        items: folder.pages[page].map((name, index) => ({
          file_id: `${id}:${page}:${index}`, name, type: "file", parent_file_id: id, size: 1024,
        })),
        next_marker: page + 1 < folder.pages.length ? String(page + 1) : "",
      });
    },
  } as DriveClient;
  const root = new Folder("root", { name: "media", client });
  const walker = new FolderWalker({ filename_rules, filter: async (file) => ignored_names.includes(file.name) });
  walker.on_file = async (file) => { if (file.name === stop_after_name) walker.need_stop = true; };
  // File IDs identify final results; converted files must not emit a temporary movie callback.
  const records = new Map<string, Classified>();
  const movie_emissions: string[] = [];
  walker.on_movie = async (value) => { movie_emissions.push(value.file_id); records.set(value.file_id, { kind: "movie", value }); };
  walker.on_episode = async (value) => { records.set(value.episode.file_id, { kind: "episode", value }); };
  await walker.run(root);
  return {
    movie_emissions,
    episodes: [...records.values()].flatMap((record) => record.kind === "episode" ? [record.value] : []),
    movies: [...records.values()].flatMap((record) => record.kind === "movie" ? [record.value] : []),
  };
}

function walk_files(pages: string[][], name = "ABC", rules: Rules = []) {
  return walk_directories([{ id: "abc", name, pages }], rules);
}

function expect_series(result: Awaited<ReturnType<typeof walk_files>>, files: [string, string][], season?: string) {
  expect(result.episodes).toHaveLength(files.length);
  for (const [filename, number] of files) {
    const episode = result.episodes.find((record) => record.episode.file_name === filename);
    expect(episode, filename).toBeDefined();
    if (!episode) continue;
    expect(episode.tv.name || episode.tv.original_name).toBe("ABC");
    expect(episode.episode.episode_text).toBe(number);
    expect(episode.episode.parent_file_id).toBe("abc");
    expect(episode.episode.parent_paths).toMatch(/^media\/ABC/);
    expect(episode.episode.size).toBe(1024);
    if (season !== undefined) expect(episode.season.season_text).toBe(season);
  }
}

function expect_initial_movies(filenames: string[], rules: Rules = []) {
  for (const filename of filenames) {
    expect(parse_filename_for_video(filename, ["name", "original_name", "season", "episode", "year"], rules).episode, filename).toBe("");
  }
}

describe("电影解析结果的同目录编号聚合", () => {
  test("用户示例：ABC/01 abc 与 ABC/02 dac 最终为同一部剧的两集", async () => {
    const result = await walk_files([["01 abc.mp4", "02 dac.mp4"]]);
    expect_series(result, [["01 abc.mp4", "E01"], ["02 dac.mp4", "E02"]]);
    expect(result.movies).toHaveLength(0);
    expect(result.movie_emissions).toHaveLength(0);
  });

  test("原解析先得到电影时，仍按原文件序号更新为剧集", async () => {
    // Reproduce the premise using a supported user rule, without changing or mocking parse_filename.
    const rules: Rules = [{ replace: ["^0([0-9]) ", "$1 "] }];
    const files = ["01 abc.mp4", "02 dac.mp4"];
    expect_initial_movies(files, rules);
    const result = await walk_files([files], "ABC", rules);
    expect_series(result, [[files[0], "E01"], [files[1], "E02"]], "S01");
    expect(result.movies).toHaveLength(0);
  });

  test.each<[string, string[]]>([
    ["不补零的英文编号", ["1 abc.mp4", "2 dac.mp4"]],
    ["序号紧邻英文片名", ["01abc.mp4", "02dac.mp4"]],
  ])("%s：两个初始电影合并为剧集", async (_name, files) => {
    expect_initial_movies(files);
    const result = await walk_files([files]);
    expect_series(result, [[files[0], "E01"], [files[1], "E02"]], "S01");
    expect(result.movies).toHaveLength(0);
  });

  test("同一目录不同分页也能形成聚合依据", async () => {
    const result = await walk_files([["01abc.mp4"], ["02dac.mp4"]]);
    expect_series(result, [["01abc.mp4", "E01"], ["02dac.mp4", "E02"]]);
    expect(result.movies).toHaveLength(0);
  });

  test("继承父目录的季数", async () => {
    const result = await walk_files([["01abc.mp4", "02dac.mp4"]], "ABC.S02");
    expect_series(result, [["01abc.mp4", "E01"], ["02dac.mp4", "E02"]], "S02");
  });

  test("只更新有编号的电影，普通电影仍保留", async () => {
    const result = await walk_files([["01abc.mp4", "02dac.mp4", "Feature.Film.2020.mp4"]]);
    expect_series(result, [["01abc.mp4", "E01"], ["02dac.mp4", "E02"]]);
    expect(result.movies.map((record) => record.file_name)).toEqual(["Feature.Film.2020.mp4"]);
  });

  test("允许缺集，不补造不存在的剧集", async () => {
    const result = await walk_files([["01abc.mp4", "03extra.mp4"]]);
    expect_series(result, [["01abc.mp4", "E01"], ["03extra.mp4", "E03"]]);
  });

  test("允许第 0 集", async () => {
    const result = await walk_files([["0 opening.mp4", "1 ending.mp4"]]);
    expect_series(result, [["0 opening.mp4", "E00"], ["1 ending.mp4", "E01"]]);
  });

  test("只有一个编号电影时保持电影", async () => {
    const result = await walk_files([["01abc.mp4"]]);
    expect(result.episodes).toHaveLength(0);
    expect(result.movies.map((record) => record.file_name)).toEqual(["01abc.mp4"]);
  });

  test("同一序号的不同版本不能充当两集", async () => {
    const result = await walk_files([["01abc.mp4", "1 abc.mkv"]]);
    expect(result.episodes).toHaveLength(0);
    expect(result.movies).toHaveLength(2);
  });

  test("不同父目录不能共同形成聚合依据", async () => {
    const result = await walk_directories([
      { id: "a", name: "A", pages: [["01abc.mp4"]] },
      { id: "b", name: "B", pages: [["02dac.mp4"]] },
    ]);
    expect(result.episodes).toHaveLength(0);
    expect(result.movies).toHaveLength(2);
  });

  test("现有电视剧集不参与编号电影的数量判断", async () => {
    const result = await walk_files([["01abc.mp4", "ABC.S01E02.mp4"]]);
    expect(result.movies.map((record) => record.file_name)).toEqual(["01abc.mp4"]);
    expect(result.episodes.map((record) => record.episode.file_name)).toEqual(["ABC.S01E02.mp4"]);
  });

  test("字幕和图片不参与数量判断", async () => {
    const result = await walk_files([["01abc.mp4", "02subtitle.srt", "03poster.jpg"]]);
    expect(result.episodes).toHaveLength(0);
    expect(result.movies).toHaveLength(1);
  });

  test("被过滤的文件不充当同目录的聚合依据", async () => {
    const result = await walk_directories([{ id: "abc", name: "ABC", pages: [["01abc.mp4", "02dac.mp4"]] }], [], ["02dac.mp4"]);
    expect(result.episodes).toHaveLength(0);
    expect(result.movies.map((record) => record.file_name)).toEqual(["01abc.mp4"]);
  });

  test("目录遍历被取消时不提交未完成的聚合结果", async () => {
    const result = await walk_directories([{ id: "abc", name: "ABC", pages: [["01abc.mp4", "02dac.mp4"]] }], [], [], "02dac.mp4");
    expect(result.episodes).toHaveLength(0);
    expect(result.movies).toHaveLength(0);
    expect(result.movie_emissions).toHaveLength(0);
  });

  test("上映年份不当作剧集序号", async () => {
    const files = ["2019 First.Movie.mp4", "2020 Second.Movie.mp4"];
    expect_initial_movies(files);
    const result = await walk_files([files]);
    expect(result.episodes).toHaveLength(0);
    expect(result.movies).toHaveLength(2);
  });

  test("数字开头的 AV 番号不提供电影序号依据", async () => {
    const result = await walk_files([["259LUXU-1234.mp4", "300MIUM-5678.mp4", "01abc.mp4"]]);
    expect(result.episodes.filter((record) => record._position === "numbered_movie_siblings")).toHaveLength(0);
    expect(result.movies.map((record) => record.file_name)).toContain("01abc.mp4");
    const mixed = await walk_files([["259LUXU-1234.mp4", "01abc.mp4", "02dac.mp4"]]);
    expect_series(mixed, [["01abc.mp4", "E01"], ["02dac.mp4", "E02"]], "S01");
    expect(mixed.movies.map((record) => record.file_name)).toContain("259LUXU-1234.mp4");
  });
});
