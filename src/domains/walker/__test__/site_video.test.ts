import { expect, test } from "vitest";
import { DriveClient } from "@/domains/clients/types";
import { File } from "@/domains/folder";
import { FolderWalker, SearchedEpisode, SearchedMovie } from "@/domains/walker";
import { parse_filename_for_video } from "@/utils/parse_filename_for_video";

for (const folders of [[], ["tv", "Blacked.com", "S01"]]) {
  test(`a dated site video retains the original TV decision under ${folders.join("/") || "root"}`, async () => {
    const filename = "[2016.05.20]Blacked.com - Young Teen Loves BBC a Little Too Much.mp4";
    const file = new File("video", { parents: [], parent: null, client: {} as DriveClient });
    file.name = filename;
    const parents = folders.map((file_name, index) => ({ file_id: String(index), file_name,
      ...parse_filename_for_video(file_name, ["name", "original_name", "season", "episode", "year"]),
    }));
    const walker = new FolderWalker({});
    const episodes: SearchedEpisode[] = [], movies: SearchedMovie[] = [];
    walker.on_episode = async (episode) => { episodes.push(episode); };
    walker.on_movie = async (movie) => { movies.push(movie); };
    await walker.walk(file, parents);
    expect(episodes).toHaveLength(1);
    expect(movies).toHaveLength(0);
    expect(episodes[0].episode.episode_text).toBe("20160520");
    expect(episodes[0].episode.file_name).toBe(filename);
  });
}
