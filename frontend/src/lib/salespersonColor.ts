// Same palette central picks a salesperson color from (migration
// 000270_salesperson_diverse_colors in the central repo): hues spread around
// the wheel, all readable under white initials.
const PALETTE = [
  "#1E88E5", "#43A047", "#EF6C00", "#8E24AA", "#00897B", "#D81B60",
  "#6D4C41", "#3949AB", "#827717", "#E53935", "#546E7A", "#C79100",
];

/**
 * Avatar background for a salesperson: the color set in central, or for a
 * till-only salesperson (standalone mode, or not synced yet) a stable pick
 * from the palette based on the name, so it doesn't change between renders.
 */
export function salespersonColor(person: { color?: string | null; fullName?: string | null } | null | undefined) {
  const color = person?.color?.trim();
  if (color) return color;
  const name = (person?.fullName ?? "").trim().toLowerCase();
  let hash = 0;
  for (const ch of name) hash = (hash * 31 + ch.codePointAt(0)!) >>> 0;
  return PALETTE[hash % PALETTE.length];
}
