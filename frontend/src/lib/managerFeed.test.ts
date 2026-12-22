import { describe, expect, it } from "vitest";
import golden from "./testdata/manager_feed.json";
import { appendEntries, feedActor, feedDetail, feedNotice, feedSentence, feedTag, firstName, timeAgo, type FeedEntry, type FeedList } from "./managerFeed";

const entry = (over: Partial<FeedEntry>): FeedEntry => ({
  id: 1, at: "2026-12-14T09:00:00Z", kind: "command", subject: "", detail: "", status: "", registerCode: "", userName: "", userColor: "", repeat: 1, ...over,
});
const line = (e: FeedEntry) => [feedActor(e), feedSentence(e)].filter(Boolean).join(" ");

describe("wording what the Go side returns (testdata/manager_feed.json)", () => {
  it("commands say who, what, on which till, and how it went", () => {
    const [first, second] = golden.commands.entries as [FeedEntry, FeedEntry];
    expect(line(first)).toBe('Alex sent "Update settings"');
    expect(feedDetail(first)).toBe("CT1");
    expect(feedTag(first).label).toBe("Done");
    expect(line(second)).toBe('Someone sent "restart"');
    expect(feedTag(second)).toEqual({ label: "Waiting", color: "warning" });
  });

  it("a matched item has no made-up person; one let through names who did it", () => {
    const [matched, waived, auto] = golden.unknown.entries as [FeedEntry, FeedEntry, FeedEntry];
    expect(line(matched)).toBe("Matched to Blue shirt");
    expect(feedDetail(matched)).toBe("SA/CT1/12");
    expect(line(waived)).toBe("alex let Unknown item 1 through without a picture");
    expect(feedTag(auto).label).toBe("Resolved by itself");
  });

  it("other changes read as kashi wrote them", () => {
    expect(line(golden.other.entries[0] as FeedEntry)).toBe("Alex updated quick access of Hara");
  });
});

describe("odd entries", () => {
  it("never shows an empty line or tag, whatever kashi sends", () => {
    for (const kind of ["command", "resolved", "auto_resolved", "waived", "added", "edited", "deleted", "settings", "something_new"]) {
      for (const subject of ["", "   ", "cart_override"]) {
        for (const status of ["", "pending", "success", "failed", "cancelled", "new_status"]) {
          const e = entry({ kind, subject, status });
          expect(line(e).trim(), `${kind}/${subject}`).not.toBe("");
          expect(line(e)).not.toMatch(/undefined|\{/);
          if (kind === "command") expect(line(e)).not.toContain("_");
          expect(feedTag(e).label).not.toBe("");
        }
      }
    }
  });
  it("takes the first name only", () => {
    expect([firstName("  Alex  Smith "), firstName("Alex"), firstName("")]).toEqual(["Alex", "Alex", ""]);
  });
});

describe("timeAgo", () => {
  const now = Date.parse("2026-12-14T12:00:00Z");
  it.each([
    ["2026-12-14T11:59:31Z", "now"],
    ["2026-12-14T12:05:00Z", "now"], // kashi's clock ahead of the till's
    ["2026-12-14T11:59:00Z", "1m"],
    ["2026-12-14T11:00:01Z", "59m"],
    ["2026-12-14T11:00:00Z", "1h"],
    ["2026-12-13T12:00:01Z", "23h"],
    ["2026-12-13T12:00:00Z", "1d"],
    ["2026-12-07T12:00:01Z", "6d"],
    ["not a date", ""],
  ])("%s is %s", (at, want) => expect(timeAgo(at, now)).toBe(want));
  it("shows the date after a week", () => {
    expect(timeAgo("2026-12-01T12:00:00Z", now)).toBe("01/12/2026");
  });
});

describe("pages", () => {
  it("adds only entries not shown yet, in order (randomized)", () => {
    for (let run = 0; run < 300; run++) {
      const all = Array.from({ length: Math.floor(Math.random() * 40) }, (_, i) => entry({ id: 1000 - i }));
      const cut = Math.floor(Math.random() * (all.length + 1));
      const overlap = Math.floor(Math.random() * (cut + 1));
      expect(appendEntries(all.slice(0, cut), all.slice(cut - overlap))).toEqual(all);
    }
  });
});

describe("notices", () => {
  it("each state and each empty list has its own calm words", () => {
    const lists: FeedList[] = ["commands", "unknown", "other"];
    const texts = [...["offline", "kashi_too_old", "not_connected"].map((s) => feedNotice(s, "other")), ...lists.map((l) => feedNotice("ok", l))];
    expect(new Set(texts).size).toBe(6);
    for (const text of texts) expect(text).not.toMatch(/error|fail|404|undefined/i);
  });
});
