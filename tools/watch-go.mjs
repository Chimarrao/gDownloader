// Recompila o sidecar Go quando um .go muda. Não executa o servidor:
// quem sobe e mata o binário é o Electron (src/main/backend-runtime.ts).
// `go run` criava um processo filho extra que sobrevivia ao Ctrl+C.
import { spawn } from "node:child_process";
import { watch } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const goDir = join(root, "backend/go");
const output = join(root, "out", process.platform === "win32" ? "gdownloader-go.exe" : "gdownloader-go");

let building = false;
let queued = false;

function build() {
  if (building) {
    queued = true;
    return;
  }
  building = true;
  const child = spawn("go", ["build", "-o", output, "."], {
    cwd: goDir,
    stdio: "inherit",
  });
  child.on("exit", (code) => {
    building = false;
    if (code !== 0) {
      console.error(`go build saiu com código ${code}`);
    }
    if (queued) {
      queued = false;
      build();
    }
  });
}

build();
watch(goDir, { recursive: true }, (_event, filename) => {
  if (!filename || !filename.endsWith(".go")) return;
  build();
});
