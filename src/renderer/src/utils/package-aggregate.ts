import { effectiveEta, effectiveSpeed, getDownloadActions } from "./download-display";
import { effectiveSize } from "./display-size";
import type { DownloadItem } from "../../../shared/types";

export interface PackageAggregate {
  memberCount: number;
  totalSize: number;
  totalDownloaded: number;
  percent: number;
  mixed: boolean;
  representativeMember: DownloadItem | null;
  totalSpeedBps: number;
  maxEtaSec: number;
  latestAddedAt: number;
  canPause: boolean;
  canResume: boolean;
  canCancel: boolean;
}

export const EMPTY_PACKAGE_AGGREGATE: PackageAggregate = {
  memberCount: 0,
  totalSize: 0,
  totalDownloaded: 0,
  percent: 0,
  mixed: false,
  representativeMember: null,
  totalSpeedBps: 0,
  maxEtaSec: 0,
  latestAddedAt: 0,
  canPause: false,
  canResume: false,
  canCancel: false,
};

/**
 * Um passe por pacote. O template da lista chamava esse cálculo várias vezes
 * por linha, a cada tick de progresso — com milhares de arquivos isso sozinho
 * re-renderizava a tela inteira.
 */
export function buildPackageAggregates(
  groups: ReadonlyMap<string, readonly DownloadItem[]>,
  now: number,
): Map<string, PackageAggregate> {
  const result = new Map<string, PackageAggregate>();
  for (const [packageId, members] of groups) {
    let totalSize = 0;
    let totalDownloaded = 0;
    let totalSpeedBps = 0;
    let maxEtaSec = 0;
    let latestAddedAt = 0;
    let canPause = false;
    let canResume = false;
    let canCancel = false;
    const statuses = new Set<string>();
    for (const member of members) {
      const size = effectiveSize(member.size, member.children, member.isFolder);
      totalSize += size;
      totalDownloaded += Math.floor((member.percent / 100) * size);
      statuses.add(member.status);
      if (member.status === "downloading") {
        totalSpeedBps += effectiveSpeed(member, now);
        maxEtaSec = Math.max(maxEtaSec, effectiveEta(member, now));
      }
      if ((member.addedAt || 0) > latestAddedAt) latestAddedAt = member.addedAt || 0;
      const actions = getDownloadActions(member);
      canPause = canPause || Boolean(actions.canPause);
      canResume = canResume || Boolean(actions.canResume);
      canCancel = canCancel || Boolean(actions.canCancel);
    }
    result.set(packageId, {
      memberCount: members.length,
      totalSize,
      totalDownloaded,
      percent: totalSize > 0 ? Math.min(100, Math.round((totalDownloaded / totalSize) * 100)) : 0,
      mixed: statuses.size > 1,
      representativeMember: members[0] ?? null,
      totalSpeedBps,
      maxEtaSec,
      latestAddedAt,
      canPause,
      canResume,
      canCancel,
    });
  }
  return result;
}
