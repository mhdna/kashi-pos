import { describe, expect, it } from "vitest";
import { addDays, mondayOf, monthAtTop, weeksFrom } from "./calendarWeeks";

const ymd = (d: Date) => `${d.getFullYear()}-${d.getMonth() + 1}-${d.getDate()}`;

describe("calendar weeks", () => {
  it("a week starts on Monday", () => {
    expect(ymd(mondayOf(new Date(2026, 11, 14)))).toBe("2026-12-14"); // a Monday
    expect(ymd(mondayOf(new Date(2026, 11, 20)))).toBe("2026-12-14"); // its Sunday
    expect(ymd(mondayOf(new Date(2027, 0, 1)))).toBe("2026-12-28"); // across the year
  });

  it("weeks run on without gaps, every day once", () => {
    const weeks = weeksFrom(new Date(2026, 9, 26), 60);
    const days = weeks.flat();
    expect(days).toHaveLength(420);
    for (let i = 1; i < days.length; i++) expect(ymd(days[i]!)).toBe(ymd(addDays(days[i - 1]!, 1)));
    for (const w of weeks) expect(w[0]!.getDay()).toBe(1);
  });

  it("the month at the top follows the scroll", () => {
    const first = new Date(2026, 10, 30); // Mon 30 Nov 2026
    expect(monthAtTop(first, 100, 0).getMonth()).toBe(11); // week of 30 Nov: Thu 3 Dec
    expect(monthAtTop(first, 100, 500).getMonth()).toBe(0); // 5 rows down: week of 4 Jan
    expect(monthAtTop(first, 100, 500).getFullYear()).toBe(2027);
  });
});
