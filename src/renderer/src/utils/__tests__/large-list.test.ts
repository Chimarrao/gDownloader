import { describe, expect, it } from "vitest";

import { DownloadStatus } from "../../../../shared/constants";
import type { DownloadItem } from "../../../../shared/types";
import { buildPackageAggregates } from "../package-aggregate";
import { variableVirtualRange, virtualRange } from "../virtual-window";

function item(index: number, packageId?: string): DownloadItem {
  return {
    id: `dl-${index}`,
    url: `https://example.com/${index}`,
    moduleId: "mega",
    title: `arquivo-${index}.mkv`,
    size: 1_000_000,
    status: index % 5 === 0 ? DownloadStatus.Downloading : DownloadStatus.Pending,
    percent: index % 100,
    speedBps: 200_000,
    etaSec: 30,
    error: "",
    addedAt: index,
    packageId,
  };
}

describe("lista grande", () => {
  it("a janela virtual alcança o último de 5000 itens", () => {
    const count = 5000;
    const itemHeight = 112;
    const viewport = 640;
    const maxScroll = count * itemHeight - viewport;
    const atTop = virtualRange(0, viewport, itemHeight, count, 8);
    const atBottom = virtualRange(maxScroll, viewport, itemHeight, count, 8);
    expect(atTop.start).toBe(0);
    expect(atTop.end).toBeLessThan(count);
    expect(atBottom.end).toBe(count);
    expect(atBottom.start).toBeGreaterThan(0);
    expect(atTop.top + (atTop.end - atTop.start) * itemHeight + atTop.bottom).toBe(count * itemHeight);
  });

  it("linhas de alturas diferentes também chegam no fim", () => {
    const count = 5000;
    const offsets = new Array<number>(count + 1);
    offsets[0] = 0;
    for (let i = 0; i < count; i++) offsets[i + 1] = offsets[i] + (i % 10 === 0 ? 64 : 56);
    const total = offsets[count];
    const viewport = 700;
    const bottom = variableVirtualRange(total - viewport, viewport, offsets, 400);
    expect(bottom.end).toBe(count);
    expect(bottom.top + (total - bottom.top - bottom.bottom)).toBeLessThanOrEqual(total);
    const top = variableVirtualRange(0, viewport, offsets, 400);
    expect(top.start).toBe(0);
    expect(top.end).toBeGreaterThan(0);
    expect(top.end).toBeLessThan(count);
  });

  it("agrega 5000 downloads em um passe e a contagem bate com a real", () => {
    const groups = new Map<string, DownloadItem[]>();
    for (let i = 0; i < 5000; i++) {
      const packageId = `pkg-${i % 200}`;
      const list = groups.get(packageId) ?? [];
      list.push(item(i, packageId));
      groups.set(packageId, list);
    }
    const started = performance.now();
    const aggregates = buildPackageAggregates(groups, 10_000);
    const elapsed = performance.now() - started;
    expect(aggregates.size).toBe(200);
    let members = 0;
    for (const aggregate of aggregates.values()) members += aggregate.memberCount;
    expect(members).toBe(5000);
    expect(elapsed).toBeLessThan(250);
  });
});
