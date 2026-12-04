import { describe, expect, it } from "vitest";
import type { Workload } from "../api/phase5";
import { tallyWorkloads, workloadScope, worst } from "./model";

const wl = (name: string, status: string, desired_power?: string, health?: string): Workload =>
  ({ id: name, name, kind: "lxc", status, desired_power, health: health ? { status: health } : undefined }) as Workload;

describe("workload health", () => {
  it("does not treat a workload stopped on purpose as a problem", () => {
    const t = tallyWorkloads([wl("a", "running", "running"), wl("b", "stopped", "stopped")]);
    expect(t.problems).toEqual([]);
    expect(t.resting).toBe(1);
    expect(workloadScope([wl("b", "stopped", "stopped")], null).tone).toBe("ok");
  });

  it("flags a workload that should run but is stopped, or reports an error", () => {
    const t = tallyWorkloads([wl("a", "stopped", "running"), wl("b", "error"), wl("c", "running", "running", "unhealthy")]);
    expect(t.problems.map((w) => w.name)).toEqual(["a", "b", "c"]);
    const scope = workloadScope([wl("a", "stopped", "running")], null);
    expect(scope.tone).toBe("bad");
    expect(scope.issue).toMatch(/a: stopped/);
  });

  it("never reports all clear while any scope has a problem", () => {
    expect(worst(["ok", "ok", "bad"])).toBe("bad");
    expect(worst(["ok", "warn"])).toBe("warn");
    expect(worst(["idle", "ok"])).toBe("ok");
  });
});
