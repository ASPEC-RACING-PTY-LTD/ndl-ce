import { describe, expect, it } from "vitest";
import { niceStep, timeTicks, toRate, valueTicks } from "./TimeChart";
import { perSecond } from "./HostMonitor";

describe("chart scales", () => {
  it("rounds steps to readable values", () => {
    expect(niceStep(0.23)).toBe(0.25);
    expect(niceStep(7)).toBe(10);
    expect(valueTicks(0, 1).ticks).toEqual([0, 0.25, 0.5, 0.75, 1]);
  });

  it("puts byte scales on binary units", () => {
    const gib = 1024 ** 3;
    const { ticks } = valueTicks(0, 60 * gib, 4, true);
    expect(ticks.every((v) => (v / gib) % 1 === 0 || (v / gib) % 0.5 === 0)).toBe(true);
  });

  it("labels round clock times", () => {
    const t0 = Date.UTC(2026, 0, 1, 10, 3);
    const ticks = timeTicks(t0, t0 + 60 * 60e3, 6);
    expect(ticks.every((t) => t % (10 * 60e3) === 0)).toBe(true);
  });

  it("turns counters into rates and skips resets", () => {
    expect(toRate([{ t: 0, v: 0 }, { t: 1000, v: 100 }, { t: 2000, v: 50 }])).toEqual([{ t: 1000, v: 100 }]);
    expect(perSecond([{ t: 0, v: 150 }, { t: 15000, v: 300 }])).toEqual([{ t: 0, v: 10 }, { t: 15000, v: 20 }]);
  });
});
