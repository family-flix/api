import { expect, test } from "vitest";
import { DriveClient } from "@/domains/clients/types";
import { File } from "@/domains/folder";
import { FolderWalker } from "@/domains/walker";
import { parse_filename_for_video } from "@/utils/parse_filename_for_video";
import fixtures from "./fixtures/reference_decisions.json";

// Snapshot of the legacy Walker decisions also used by the Swift port.
for (const fixture of fixtures) {
  test([fixture.parents.join("/"), fixture.filename].join("/"), async () => {
    const parents = fixture.parents.map((file_name, index) => ({
      file_id: String(index), file_name,
      ...parse_filename_for_video(file_name, ["name", "original_name", "season", "episode", "year"]),
    }));
    const file = new File("video", { parents: [], parent: null, client: {} as DriveClient });
    file.name = fixture.filename;
    const walker = new FolderWalker({});
    let actual: unknown = null;
    let issue: string | null = null;
    walker.on_episode = async (value) => {
      actual = { kind: 1, name: value.tv.name || "", originalName: value.tv.original_name || null,
        seasonText: value.season.season_text || null, episodeText: value.episode.episode_text || null,
        year: value.episode.year || null, diagnostic: value._position };
    };
    walker.on_movie = async (value) => {
      actual = { kind: 2, name: value.name || "", originalName: value.original_name || null,
        seasonText: null, episodeText: null, year: value.year || null, diagnostic: value._position };
    };
    walker.on_error = (value) => { issue = value._position; };
    await walker.walk(file, parents);
    expect(actual).toEqual(fixture.expected);
    expect(issue).toEqual(fixture.issue);
  });
}
