import { spawn } from "node:child_process";
import { describe, expect, it } from "vitest";

import { killProcessTree } from "../process-tree";

describe("killProcessTree", () => {
  it("mata o líder e o neto do grupo", async () => {
    if (process.platform === "win32") return;
    const child = spawn(
      "bash",
      ["-c", "sleep 30 & echo $! >&2; wait"],
      { detached: true, stdio: ["ignore", "ignore", "pipe"] },
    );
    const grandchild = await new Promise<number>((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error("neto não apareceu")), 3000);
      child.stderr?.on("data", (chunk: Buffer) => {
        const pid = Number.parseInt(chunk.toString().trim(), 10);
        if (pid > 0) {
          clearTimeout(timer);
          resolve(pid);
        }
      });
    });

    killProcessTree(child);
    await new Promise((resolve) => child.once("exit", resolve));

    const alive = spawn("bash", ["-c", `kill -0 ${grandchild} && echo vivo || echo morto`], {
      stdio: ["ignore", "pipe", "ignore"],
    });
    const output = await new Promise<string>((resolve) => {
      let text = "";
      alive.stdout?.on("data", (chunk: Buffer) => {
        text += chunk.toString();
      });
      alive.on("exit", () => resolve(text.trim()));
    });
    expect(output).toBe("morto");
  });
});
