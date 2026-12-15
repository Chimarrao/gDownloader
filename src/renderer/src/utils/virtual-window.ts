// Janela de virtualização. A lista só monta as linhas visíveis mais uma margem;
// o restante vira espaçador. Sem isso, 5.000 cards ficam no DOM e a rolagem trava.

export interface VirtualSlice {
  start: number;
  end: number;
  top: number;
  bottom: number;
}

export function virtualRange(
  scrollTop: number,
  viewportHeight: number,
  itemHeight: number,
  count: number,
  overscan: number,
): VirtualSlice {
  if (count <= 0 || itemHeight <= 0) {
    return { start: 0, end: 0, top: 0, bottom: 0 };
  }
  const viewport = Math.max(viewportHeight, itemHeight);
  const start = Math.max(0, Math.floor(Math.max(0, scrollTop) / itemHeight) - overscan);
  const visible = Math.ceil(viewport / itemHeight) + overscan * 2;
  const end = Math.min(count, start + visible);
  const total = count * itemHeight;
  return {
    start,
    end,
    top: start * itemHeight,
    bottom: Math.max(0, total - end * itemHeight),
  };
}

/**
 * offsets[i] = posição Y da linha i. offsets.length === count + 1 e o último
 * valor é a altura total. Serve para linhas de alturas diferentes (cabeçalho
 * de grupo mais baixo que o card).
 */
export function variableVirtualRange(
  scrollTop: number,
  viewportHeight: number,
  offsets: readonly number[],
  overscanPx: number,
): VirtualSlice {
  const count = Math.max(0, offsets.length - 1);
  if (count === 0) return { start: 0, end: 0, top: 0, bottom: 0 };
  const total = offsets[count] ?? 0;
  const viewport = Math.max(viewportHeight, 1);
  const from = Math.max(0, scrollTop - overscanPx);
  const to = Math.max(0, scrollTop) + viewport + overscanPx;
  let start = lowerBound(offsets, from);
  if (start > 0) start -= 1;
  start = Math.min(start, count);
  let end = lowerBound(offsets, to);
  end = Math.min(count, Math.max(end, start));
  return {
    start,
    end,
    top: offsets[start] ?? 0,
    bottom: Math.max(0, total - (offsets[end] ?? total)),
  };
}

function lowerBound(offsets: readonly number[], target: number): number {
  let lo = 0;
  let hi = offsets.length - 1;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if ((offsets[mid] ?? 0) < target) lo = mid + 1;
    else hi = mid;
  }
  return lo;
}
