// The Events page calendar scrolls through weeks without end: these helpers
// say which Monday a date's week starts on, build a run of weeks, and which
// month a scroll position is showing.

export function startOfDay(d: Date): Date {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate());
}

/** The Monday that starts the week holding d (weeks run Monday to Sunday). */
export function mondayOf(d: Date): Date {
  const day = startOfDay(d);
  const back = (day.getDay() + 6) % 7;
  return new Date(day.getFullYear(), day.getMonth(), day.getDate() - back);
}

export function addDays(d: Date, n: number): Date {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate() + n);
}

/** count weeks, each its seven dates, the first starting on firstMonday. */
export function weeksFrom(firstMonday: Date, count: number): Date[][] {
  return Array.from({ length: count }, (_, w) =>
    Array.from({ length: 7 }, (_, d) => addDays(firstMonday, w * 7 + d)),
  );
}

/**
 * The month the calendar is showing: the one that holds the Thursday of the
 * week at the top of the view (so a week split across two months counts for
 * the month most of its days are in).
 */
export function monthAtTop(firstMonday: Date, rowHeight: number, scrollTop: number): Date {
  const row = Math.max(0, Math.floor((scrollTop + rowHeight / 2) / rowHeight));
  const thursday = addDays(firstMonday, row * 7 + 3);
  return new Date(thursday.getFullYear(), thursday.getMonth(), 1);
}
