import { expect, test } from "vitest";
import { parse_filename_for_video } from "../parse_filename_for_video";

test("date-prefixed website filename retains the original parser result", () => {
  const filename = "[2016.05.20]Blacked.com - Young Teen Loves BBC a Little Too Much.mp4";
  expect(parse_filename_for_video(filename, ["name", "original_name", "season", "episode", "year", "air_date"]))
    .toStrictEqual({
      name: "",
      original_name: "Young.Teen.Loves.BBC.a.Little.Too.Much",
      season: "",
      episode: "20160520",
      year: "",
      air_date: "",
    });
});
