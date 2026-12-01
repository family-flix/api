import { describe, expect, test } from "vitest";

import { DriveClient } from "@/domains/clients/types";
import { Folder } from "@/domains/folder";
import { Result } from "@/domains/result";
import { FolderWalker, SearchedEpisode, SearchedMovie } from "@/domains/walker";
import { parse_filename_for_video, parse_numbered_chinese_episode } from "@/utils/parse_filename_for_video";

async function walk_pages(pages: string[][], folder_name = "我的电视剧") {
  const client = {
    fetch_files: async (_id, options) => {
      const page = Number(options?.marker || 0);
      return Result.Ok({
        items: pages[page].map((name, index) => ({
          file_id: `${page}-${index}`, name, type: "file", parent_file_id: "series", size: 10,
        })),
        next_marker: page + 1 < pages.length ? String(page + 1) : "",
      });
    },
  } as DriveClient;
  const folder = new Folder("series", { name: folder_name, client });
  const walker = new FolderWalker({});
  const episodes: SearchedEpisode[] = [];
  const movies: SearchedMovie[] = [];
  walker.on_episode = async (episode) => { episodes.push(episode); };
  walker.on_movie = async (movie) => { movies.push(movie); };
  await walker.run(folder);
  return { episodes, movies };
}

describe("numbered Chinese episodes require directory evidence", () => {
  test("multiple files use their parent title and numeric episode order", async () => {
    const { episodes, movies } = await walk_pages([["01 买或死.mp4", "2初次见面.mkv", "12 重逢.mp4"]]);
    expect(movies).toHaveLength(0);
    expect(episodes.map((episode) => [episode.tv.name, episode.season.season_text, episode.episode.episode_text]))
      .toEqual([["我的电视剧", "S01", "E01"], ["我的电视剧", "S01", "E02"], ["我的电视剧", "S01", "E12"]]);
    expect(episodes.every((episode) => episode.episode.parent_paths === "我的电视剧")).toBe(true);
  });

  test("evidence spans paginated directory listings", async () => {
    const { episodes, movies } = await walk_pages([["01 买或死.mp4"], ["02 重逢.mp4"]]);
    expect(episodes).toHaveLength(2);
    expect(movies).toHaveLength(0);
  });

  test("one video and a subtitle are not a series", async () => {
    const { episodes, movies } = await walk_pages([["007系列.mp4", "2字幕.srt"]]);
    expect(episodes).toHaveLength(0);
    expect(movies).toHaveLength(1);
  });

  test("alternate encodings of one episode are not evidence of multiple episodes", async () => {
    const names = ["01 开始.mp4", "1 开始.mkv"];
    const together = await walk_pages([names]);
    const separate = await Promise.all(names.map((name) => walk_pages([[name]])));
    expect(together.episodes).toHaveLength(separate.reduce((count, result) => count + result.episodes.length, 0));
    expect(together.movies).toHaveLength(separate.reduce((count, result) => count + result.movies.length, 0));
  });

  test("unrelated movies keep their own classification", async () => {
    const { episodes, movies } = await walk_pages([["01 开始.mp4", "2 结束.mp4", "流浪地球.2019.mp4"]]);
    expect(episodes).toHaveLength(2);
    expect(movies).toHaveLength(1);
    expect(movies[0].name).toBe("流浪地球");
  });

  test("directory season is retained", async () => {
    const { episodes } = await walk_pages([["1 开始.mp4", "2 结束.mp4"]], "我的电视剧 第二季");
    expect(episodes.map((episode) => episode.season.season_text)).toEqual(["S02", "S02"]);
  });

  test("episode zero is allowed by the numeric naming rule", async () => {
    const { episodes, movies } = await walk_pages([["0 片头.mp4", "1 正片.mp4"]]);
    expect(episodes.map((episode) => episode.episode.episode_text)).toEqual(["E00", "E01"]);
    expect(movies).toHaveLength(0);
  });

  test("standalone parsing does not reinterpret numeric movie names", () => {
    expect(parse_filename_for_video("01买或死？ .mp4").episode).toBe("");
    for (const filename of ["9007199254740993 标题.mp4", "ABP-123-UC.mp4", "1 English.mp4"]) {
      expect(parse_numbered_chinese_episode(filename)).toBe(null);
    }
  });
});
