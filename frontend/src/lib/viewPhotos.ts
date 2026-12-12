// Staff viewing pictures for the Attendance page: kashi's avatar-only
// picture of each person (never the attendance machine's face photo). The
// page reloads its rows on every sync, so each picture is asked of the Go
// side once per (person, sha); a new sha is a new picture. A failed or empty
// answer isn't kept, so the next load tries again.

type Fetch = (id: number) => Promise<string>;

const cache = new Map<string, Promise<string>>();

export function viewPhotoKey(id: number, sha: string): string {
  return `${id}|${sha}`;
}

export function viewPhotoUrl(id: number, sha: string | undefined | null, fetch: Fetch): Promise<string> {
  if (!id || !sha) return Promise.resolve("");
  const key = viewPhotoKey(id, sha);
  let hit = cache.get(key);
  if (!hit) {
    hit = fetch(id)
      .then((url) => url || "")
      .catch(() => "")
      .then((url) => {
        if (!url) cache.delete(key);
        return url;
      });
    cache.set(key, hit);
  }
  return hit;
}

export function clearViewPhotos() {
  cache.clear();
}
