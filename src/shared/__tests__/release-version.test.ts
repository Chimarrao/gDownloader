import { execFileSync } from "node:child_process";
import { createRequire } from "node:module";
import { describe, expect, it } from "vitest";

const require = createRequire(import.meta.url);
const semver = require("semver") as {
  valid: (version: string) => string | null;
};

describe("versão do instalador", () => {
  it("rejeita 4 partes e aceita 0.1.<commits>", () => {
    expect(semver.valid("0.0.1.1234")).toBeNull();
    expect(semver.valid("0.1.1234")).toBe("0.1.1234");
  });

  it("o script deriva uma semver de 3 partes do git", () => {
    const version = execFileSync("bash", ["tools/release-version.sh"], {
      encoding: "utf8",
    }).trim();
    expect(semver.valid(version)).toBe(version);
    expect(version.split(".")).toHaveLength(3);
    expect(version.startsWith("0.1.")).toBe(true);
  });
});
