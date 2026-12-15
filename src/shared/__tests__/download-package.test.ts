import { describe, expect, it } from "vitest";

import { mergePackageId, nextPackageId } from "../download-package";

describe("merge do packageId na store", () => {
  it("não apaga o grupo quando o evento de progresso omite package_id", () => {
    const updated = nextPackageId("pkg-grupo", {
      type: "progress",
      id: "dl-1",
      bytes: 500,
      total: 1000,
      speed: 100,
      eta: 5,
      status: "downloading",
    });
    expect(updated).toBe("pkg-grupo");
  });

  it("troca o grupo quando o evento traz package_id", () => {
    expect(nextPackageId("pkg-velho", { package_id: "pkg-novo" })).toBe("pkg-novo");
  });

  it("aceita packageId camelCase do Go e tira o item do grupo quando vem null", () => {
    expect(nextPackageId(undefined, { packageId: "pkg-go" })).toBe("pkg-go");
    expect(nextPackageId("pkg-grupo", { package_id: null })).toBeUndefined();
    expect(nextPackageId("pkg-grupo", { packageId: "" })).toBeUndefined();
  });

  it("no snapshot da lista, campo ausente preserva e null desagrupa", () => {
    expect(mergePackageId("pkg-grupo", undefined)).toBe("pkg-grupo");
    expect(mergePackageId("pkg-grupo", null)).toBeUndefined();
    expect(mergePackageId("pkg-grupo", "pkg-outro")).toBe("pkg-outro");
  });
});
