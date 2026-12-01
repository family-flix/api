import { describe, expect, test, vi } from "vitest";

import { MediaTypes } from "@/constants";
import { EpisodeFileProcessor } from "@/domains/file_processor/episode";
import type { SearchedEpisode } from "@/domains/walker";

const episode: SearchedEpisode = {
  tv: { name: "ABC", original_name: "" },
  season: { season_text: "S01" },
  episode: {
    file_id: "file-1", file_name: "1 abc.mp4", parent_file_id: "abc",
    parent_ids: "root/abc", parent_paths: "media/ABC", size: 1024, md5: "digest",
    season_text: "S01", episode_text: "E01", year: "",
  },
};

function setup(bound = false) {
  const old_group = { id: "old-group", name: "abc", original_name: null, season_text: null, air_year: null };
  const source = {
    id: "source-1", type: MediaTypes.Movie, file_id: "file-1", name: "abc",
    parsed_media_id: old_group.id, parsed_media: old_group,
    media_source_id: bound ? "bound-source" : null,
  };
  const prisma = {
    parsed_media: {
      findFirst: vi.fn().mockResolvedValue({ id: "tv-group" }),
      delete: vi.fn(), deleteMany: vi.fn(), create: vi.fn(),
    },
    parsed_media_source: {
      findFirst: vi.fn().mockResolvedValue(source),
      update: vi.fn().mockImplementation(async ({ data }) => ({ ...source, ...data })),
      delete: vi.fn(), create: vi.fn(),
    },
  };
  const transaction = vi.fn(async (action: (tx: typeof prisma) => Promise<unknown>) => action(prisma));
  const processor = new EpisodeFileProcessor({
    episode, unique_id: "scan-2", user: { id: "user-1" }, drive: { id: "drive-1" },
    store: { prisma: { ...prisma, $transaction: transaction } },
  } as unknown as ConstructorParameters<typeof EpisodeFileProcessor>[0]);
  return { prisma, processor, source, transaction };
}

describe("已有电影解析记录转换为剧集", () => {
  test("原地更新文件，保留 id，且不删除可能被其他文件引用的电影分组", async () => {
    const { prisma, processor, transaction } = setup();
    const result = await processor.run();
    expect(result.error).toBeNull();
    expect(result.data).toMatchObject({
      id: "source-1", file_id: "file-1", parsed_media_id: "tv-group",
      type: MediaTypes.Season, name: "ABC", season_text: "S01", episode_text: "E01",
      file_name: "1 abc.mp4", parent_paths: "media/ABC", size: 1024, md5: "digest", can_search: 1,
    });
    expect(prisma.parsed_media_source.update).toHaveBeenCalledWith({
      where: { id: "source-1" }, data: expect.objectContaining({ cause_job_id: "scan-2" }),
    });
    expect(prisma.parsed_media_source.delete).not.toHaveBeenCalled();
    expect(prisma.parsed_media_source.create).not.toHaveBeenCalled();
    expect(prisma.parsed_media.delete).not.toHaveBeenCalled();
    expect(transaction).toHaveBeenCalledOnce();
    expect(prisma.parsed_media.deleteMany).toHaveBeenCalledWith({
      where: { id: "old-group", parsed_sources: { none: {} } },
    });
  });

  test("更新失败时保留原电影记录及共享分组", async () => {
    const { prisma, processor, source } = setup();
    prisma.parsed_media_source.update.mockRejectedValueOnce(new Error("write failed"));
    const result = await processor.run();
    expect(result.error).not.toBeNull();
    expect(source.type).toBe(MediaTypes.Movie);
    expect(prisma.parsed_media_source.delete).not.toHaveBeenCalled();
    expect(prisma.parsed_media.delete).not.toHaveBeenCalled();
    expect(prisma.parsed_media.deleteMany).not.toHaveBeenCalled();
  });

  test("已有详情关联的电影不自动改成剧集类型", async () => {
    const { prisma, processor } = setup(true);
    await processor.run();
    for (const [request] of prisma.parsed_media_source.update.mock.calls) {
      expect(request.data.type).toBeUndefined();
    }
    expect(prisma.parsed_media_source.delete).not.toHaveBeenCalled();
    expect(prisma.parsed_media_source.create).not.toHaveBeenCalled();
  });
});
