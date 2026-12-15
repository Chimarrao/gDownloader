// O vínculo do grupo (package_id) vive no SQLite e precisa sobreviver a
// eventos parciais de progresso. Esses eventos trazem bytes/status e, na
// maior parte do tempo, NÃO trazem o pacote. Tratar "campo ausente" como
// "sem pacote" fazia a lista desagrupar no meio do download e só voltar
// ao agrupamento certo depois de reiniciar (quando a lista era relida do banco).

export type PackageId = string | null | undefined;

/**
 * Próximo packageId depois de um payload do backend.
 *
 * - campo ausente: mantém o valor que a interface já tinha (progresso, pausa, retry);
 * - string: entra nesse pacote;
 * - null ou string vazia: sai do pacote.
 *
 * Aceita `package_id` (Rust) e `packageId` (Go antigo). O snake_case ganha
 * se os dois vierem juntos, porque é o contrato da lista de downloads.
 */
/** Lê o campo cru. `undefined` = não veio; `null` = veio vazio; string = id. */
export function packageIdFromPayload(payload: object): PackageId {
  const record = payload as Record<string, unknown>;
  const hasSnake = Object.prototype.hasOwnProperty.call(record, "package_id");
  const hasCamel = Object.prototype.hasOwnProperty.call(record, "packageId");
  if (!hasSnake && !hasCamel) return undefined;
  const raw = hasSnake ? record.package_id : record.packageId;
  if (typeof raw === "string" && raw.length > 0) return raw;
  return null;
}

export function nextPackageId(existing: PackageId, payload: object): string | undefined {
  return mergePackageId(existing, packageIdFromPayload(payload));
}

/**
 * Merge de um snapshot completo (GET /downloads) com o item que já está na lista.
 * O snapshot manda no pacote quando o campo veio; se não veio, o grupo local fica.
 */
export function mergePackageId(existing: PackageId, fresh: PackageId): string | undefined {
  if (fresh === undefined) {
    return typeof existing === "string" && existing.length > 0 ? existing : undefined;
  }
  if (typeof fresh === "string" && fresh.length > 0) return fresh;
  return undefined;
}
