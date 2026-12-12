import { beforeEach, describe, expect, it, vi } from "vitest";
import { clearViewPhotos, viewPhotoUrl } from "./viewPhotos";

describe("viewPhotoUrl", () => {
  beforeEach(() => clearViewPhotos());

  it("asks nothing for someone without a picture", async () => {
    const fetch = vi.fn(async () => "data:x");
    expect(await viewPhotoUrl(5, "", fetch)).toBe("");
    expect(await viewPhotoUrl(5, undefined, fetch)).toBe("");
    expect(await viewPhotoUrl(0, "abc", fetch)).toBe("");
    expect(fetch).not.toHaveBeenCalled();
  });

  it("asks once per person and picture, again for a new picture", async () => {
    const fetch = vi.fn(async (id: number) => `data:${id}`);
    const a = viewPhotoUrl(5, "v1", fetch);
    const b = viewPhotoUrl(5, "v1", fetch);
    expect(await a).toBe("data:5");
    expect(await b).toBe("data:5");
    expect(fetch).toHaveBeenCalledTimes(1);
    await viewPhotoUrl(5, "v2", fetch);
    await viewPhotoUrl(6, "v1", fetch);
    expect(fetch).toHaveBeenCalledTimes(3);
  });

  it("forgets a failed or empty answer so the next load tries again", async () => {
    const fetch = vi.fn().mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce("").mockResolvedValueOnce("data:ok");
    expect(await viewPhotoUrl(5, "v1", fetch)).toBe("");
    expect(await viewPhotoUrl(5, "v1", fetch)).toBe("");
    expect(await viewPhotoUrl(5, "v1", fetch)).toBe("data:ok");
    expect(await viewPhotoUrl(5, "v1", fetch)).toBe("data:ok");
    expect(fetch).toHaveBeenCalledTimes(3);
  });

  // Many people and pictures in any order: each (person, picture) is fetched
  // exactly once and always answers its own picture.
  it("randomized: one fetch per person and picture, never a mix-up", async () => {
    const fetch = vi.fn(async (id: number) => `data:${id}`);
    const seen = new Set<string>();
    for (let i = 0; i < 500; i++) {
      const id = 1 + Math.floor(Math.random() * 12);
      const sha = `s${Math.floor(Math.random() * 3)}`;
      seen.add(`${id}|${sha}`);
      expect(await viewPhotoUrl(id, sha, fetch)).toBe(`data:${id}`);
    }
    expect(fetch).toHaveBeenCalledTimes(seen.size);
  });
});
