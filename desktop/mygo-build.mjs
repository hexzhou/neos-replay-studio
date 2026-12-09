import { execFileSync } from "node:child_process";
import { cp, mkdir, rm } from "node:fs/promises";
import { existsSync } from "node:fs";
import path from "node:path";
import os from "node:os";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const project = path.join(root, "desktop/mygo");
const mygoRoot = path.join(root, "third_party/mygo");
if (!existsSync(path.join(mygoRoot, "go.mod"))) {
  throw new Error("缺少 MyGo 源码，请先运行 git submodule update --init --recursive");
}
const localGo = path.join(
  root,
  "output/mygo-dev/go/bin",
  process.platform === "win32" ? "go.exe" : "go",
);
const go = process.env.GO || (existsSync(localGo) ? localGo : "go");
const env = { ...process.env, CGO_ENABLED: "0" };
if (path.isAbsolute(go))
  env.PATH = path.dirname(go) + path.delimiter + env.PATH;
if (go === localGo) {
  env.GOCACHE ||= path.join(os.tmpdir(), "neos-mygo-go-cache");
  env.GOMODCACHE ||= path.join(root, "output/mygo-dev/mod");
}
const run = (file, args, cwd = root) =>
  execFileSync(file, args, { cwd, env, stdio: "inherit" });
const mode = process.argv[2] || "build";
if (mode === "test") {
  run(go, ["test", "./..."], project);
  process.exit(0);
}
run(go, ["run", "github.com/egoist/mygo/cmd/mygo", "generate", "."], project);
run(process.execPath, [
  path.join(root, "node_modules/vite/bin/vite.js"),
  "build",
  "--config",
  "vite.desktop.config.ts",
]);
const native = `${process.platform}-${process.arch}`;
const targets =
  mode === "package"
    ? (process.argv[3] || "darwin-arm64,darwin-x64,win32-x64").split(",")
    : [native];
run(process.execPath, ["desktop/build.mjs", ...targets]);
for (const target of targets) {
  const mapped = target.replace("win32", "windows").replace("x64", "amd64");
  const dest = path.join(project, "resources", mapped, "ffmpeg");
  await rm(dest, { recursive: true, force: true });
  await mkdir(dest, { recursive: true });
  await cp(path.join(root, "desktop/vendor", target), dest, {
    recursive: true,
  });
}
await cp(
  path.join(mygoRoot, "LICENSE"),
  path.join(project, "resources", "MyGo-LICENSE"),
);
if (mode === "package") {
  const platforms = targets
    .map((t) =>
      t.replace("win32", "windows").replace("x64", "amd64").replace("-", "/"),
    )
    .join(",");
  run(
    go,
    [
      "run",
      "github.com/egoist/mygo/cmd/mygo",
      "build",
      "-platform",
      platforms,
      ".",
    ],
    project,
  );
} else {
  const output = path.join(
    root,
    "output/mygo-dev",
    process.platform === "win32"
      ? "neos-replay-studio.exe"
      : "neos-replay-studio",
  );
  await mkdir(path.dirname(output), { recursive: true });
  run(
    go,
    [
      "build",
      "-trimpath",
      "-tags",
      "mygo_noinspector",
      "-ldflags",
      "-s -w",
      "-o",
      output,
      ".",
    ],
    project,
  );
  if (mode === "dev") {
    execFileSync(output, [], {
      cwd: root,
      stdio: "inherit",
      env: { ...env, NEOS_STUDIO_DEV: root },
    });
  }
}
