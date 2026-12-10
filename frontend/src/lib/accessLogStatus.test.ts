import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { accessLogStatusLine } from "./accessLogStatus";

const t = (key: string, params?: Record<string, unknown>) =>
  key.replace(/\{(\w+)\}/g, (_, k) => String(params?.[k] ?? `{${k}}`));

describe("accessLogStatusLine", () => {
  it("says nothing when the status could not be read", () => {
    expect(accessLogStatusLine(null, t)).toBe("");
  });
  it("asks for the panel password first", () => {
    expect(accessLogStatusLine({ panelPasswordSet: false, error: "x", waiting: 3 }, t)).toBe(
      "Save the machine's panel password to send its access log to kashi.",
    );
  });
  it("shows the last error before anything else", () => {
    expect(accessLogStatusLine({ panelPasswordSet: true, error: "refused", waiting: 2 }, t)).toBe("Access log: refused");
  });
  it("counts entries and pictures waiting together", () => {
    expect(accessLogStatusLine({ panelPasswordSet: true, waiting: 2, picturesWaiting: 3 }, t)).toBe(
      "Access log: 5 waiting to reach kashi.",
    );
    expect(accessLogStatusLine({ panelPasswordSet: true, picturesWaiting: 1 }, t)).toBe("Access log: 1 waiting to reach kashi.");
  });
  it("says sent when nothing waits", () => {
    expect(accessLogStatusLine({ panelPasswordSet: true, waiting: 0, picturesWaiting: 0, error: "" }, t)).toBe(
      "Access log: sent to kashi.",
    );
  });
});

describe("Settings, attendance machine card", () => {
  const settings = readFileSync(resolve(__dirname, "../pages/settings.vue"), "utf8");
  it("has a panel password field that is never filled back in", () => {
    expect(settings).toContain('data-test="akuvox-panel-password"');
    expect(settings).toContain('akuvoxPanelPassword: "",\n        attendanceDuplicateIntervalSeconds');
  });
  it("saves the panel password only when one was typed, then clears the field", () => {
    expect(settings).toMatch(/if \(form\.akuvoxPanelPassword\) \{\n\s+await UpdateAttendancePanelPassword\(form\.akuvoxPanelPassword\);\n\s+form\.akuvoxPanelPassword = "";/);
  });
  it("shows the status line", () => {
    expect(settings).toContain('data-test="access-log-status"');
    expect(settings).toContain("accessLogStatusLine(accessLogStatus.value, t)");
  });
});
