import { spawn, type ChildProcess } from "child_process";

/**
 * Mata o processo e os netos. No POSIX o filho precisa ter sido criado com
 * `detached: true` (vira líder de grupo). `child.kill()` sozinho não alcança
 * um binário que o `go run` deixava para trás.
 */
export function killProcessTree(child: ChildProcess): void {
  const pid = child.pid;
  if (!pid) return;
  if (process.platform === "win32") {
    spawn("taskkill", ["/pid", String(pid), "/t", "/f"], { stdio: "ignore" });
    return;
  }
  try {
    process.kill(-pid, "SIGTERM");
  } catch {
    try {
      child.kill("SIGTERM");
    } catch {
      return;
    }
  }
  const timer = setTimeout(() => {
    try {
      process.kill(-pid, "SIGKILL");
    } catch {
      try {
        process.kill(pid, "SIGKILL");
      } catch {
        // já morreu
      }
    }
  }, 1500);
  timer.unref();
  child.once("exit", () => clearTimeout(timer));
}

export function backendSpawnOptions(env: NodeJS.ProcessEnv): {
  stdio: ["ignore", "pipe", "pipe"];
  env: NodeJS.ProcessEnv;
  detached: boolean;
} {
  return {
    stdio: ["ignore", "pipe", "pipe"],
    env,
    detached: process.platform !== "win32",
  };
}
