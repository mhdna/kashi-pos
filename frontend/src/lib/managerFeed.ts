import { t } from "@/i18n";
import type { main } from "../../wailsjs/go/models";

/** One entry of the Manager page's feed, as GetManagerFeed returns it. */
export type FeedEntry = Omit<main.ManagerFeedEntry, "convertValues">;

export type FeedList = "commands" | "unknown" | "other";
export type FeedTag = { label: string; color: string };

/** kashi's names for its commands (its Commands page); any other shows as its own name. */
const COMMANDS: Record<string, string> = {
  update_settings: "Update settings",
  remote_return_invoice: "Return invoice",
  print_shift_report: "Print close shift",
  reprint_invoice: "Reprint invoice",
  sync_now: "Sync now",
  replace_shift_balance: "Swap shift balance",
  transfer_decision: "Transfer decision",
};

/** "adjust_balance" -> "adjust balance" */
function plainWords(name: string) {
  return name.replace(/[_-]+/g, " ").trim();
}

export function firstName(name: string) {
  return name.trim().split(/\s+/)[0] ?? "";
}

/** What was done, to follow the name of who did it. */
export function feedSentence(entry: FeedEntry): string {
  const subject = entry.subject.trim();
  switch (entry.kind) {
    case "command": {
      const label = COMMANDS[subject];
      return t('sent "{command}"', { command: label ? t(label) : plainWords(subject) || t("Command") });
    }
    case "resolved":
    case "auto_resolved":
      return t("Matched to {product}", { product: subject || t("a product") });
    case "waived":
      return t("let {item} through without a picture", { item: subject || t("an unknown item") });
    default:
      return subject;
  }
}

/** Who did it, or "" when kashi doesn't say (a matched item has no name). */
export function feedActor(entry: FeedEntry): string {
  if (entry.kind === "resolved" || entry.kind === "auto_resolved") return "";
  return firstName(entry.userName) || t("Someone");
}

export function feedTag(entry: FeedEntry): FeedTag {
  if (entry.kind === "command") {
    switch (entry.status) {
      case "success":
        return { label: t("Done"), color: "success" };
      case "failed":
        return { label: t("Failed"), color: "error" };
      case "cancelled":
        return { label: t("Cancelled"), color: "grey" };
      default:
        return { label: t("Waiting"), color: "warning" };
    }
  }
  switch (entry.kind) {
    case "resolved":
      return { label: t("Resolved"), color: "success" };
    case "auto_resolved":
      return { label: t("Resolved by itself"), color: "success" };
    case "waived":
      return { label: t("Let through"), color: "warning" };
    case "added":
      return { label: t("Added"), color: "success" };
    case "deleted":
      return { label: t("Deleted"), color: "error" };
    case "settings":
      return { label: t("Settings"), color: "blue-grey" };
    default:
      return { label: t("Edited"), color: "info" };
  }
}

/** The small print beside the tag: which till, which invoice, a name. */
export function feedDetail(entry: FeedEntry): string {
  return entry.kind === "command" ? entry.registerCode : entry.detail;
}

/** "now", "5m", "3h", "2d", then the date. Never negative: clocks differ. */
export function timeAgo(at: string, now = Date.now()): string {
  const then = new Date(at);
  if (Number.isNaN(then.getTime())) return "";
  const minutes = Math.floor(Math.max(0, now - then.getTime()) / 60000);
  if (minutes < 1) return t("now");
  if (minutes < 60) return t("{n}m", { n: minutes });
  if (minutes < 24 * 60) return t("{n}h", { n: Math.floor(minutes / 60) });
  if (minutes < 7 * 24 * 60) return t("{n}d", { n: Math.floor(minutes / (24 * 60)) });
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(then.getDate())}/${pad(then.getMonth() + 1)}/${then.getFullYear()}`;
}

/** What a list shows when it has no entries: why, in plain words. */
export function feedNotice(state: string, list: FeedList): string {
  switch (state) {
    case "offline":
      return t("Can't reach Kashi right now.");
    case "kashi_too_old":
      return t("Available after Kashi's next update.");
    case "not_connected":
      return t("This till isn't connected to Kashi.");
  }
  return {
    commands: t("No commands sent to this branch yet."),
    unknown: t("No unknown items settled yet."),
    other: t("Nothing else changed yet."),
  }[list];
}

/** Adds a page under what is shown, never the same entry twice. */
export function appendEntries(shown: FeedEntry[], page: FeedEntry[]): FeedEntry[] {
  const have = new Set(shown.map((entry) => entry.id));
  return [...shown, ...page.filter((entry) => !have.has(entry.id))];
}
