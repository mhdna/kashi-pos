// The one line under the attendance machine settings that says whether the
// access log (every entry at the door, with its picture) is reaching kashi.
// status is GetAttendanceAccessLogStatus's answer; null when it failed.
export type AccessLogStatus = {
  panelPasswordSet?: boolean;
  waiting?: number;
  picturesWaiting?: number;
  error?: string;
} | null;

export function accessLogStatusLine(status: AccessLogStatus, t: (key: string, params?: Record<string, unknown>) => string): string {
  if (!status) return "";
  if (!status.panelPasswordSet) return t("Save the machine's panel password to send its access log to kashi.");
  if (status.error) return t("Access log: {error}", { error: status.error });
  const waiting = Number(status.waiting ?? 0) + Number(status.picturesWaiting ?? 0);
  if (waiting > 0) return t("Access log: {count} waiting to reach kashi.", { count: waiting });
  return t("Access log: sent to kashi.");
}
