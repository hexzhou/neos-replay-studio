import { execFileSync } from "node:child_process";
import { cp, mkdir, readFile, writeFile, chmod, rm } from "node:fs/promises";
import { createHash } from "node:crypto";
import { gunzipSync } from "node:zlib";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
let targets = process.argv.slice(2);
if (targets.includes("--package"))
  targets =
    process.platform === "darwin"
      ? ["darwin-arm64", "darwin-x64"]
      : ["win32-x64"];
if (!targets.length) targets = [`${process.platform}-${process.arch}`];
const manifest = {
  "darwin-x64":
    "929b375c1182d956c51f7ac25e0b2b0411fb01f6f407aa15c9758efeb4242106",
  "win32-x64":
    "8883a3dffbd0a16cf4ef95206ea05283f78908dbfb118f73c83f4951dcc06d77",
};
const release =
  "https://github.com/eugeneware/ffmpeg-static/releases/download/b6.1.1";
async function download(url) {
  const response = await fetch(url, { signal: AbortSignal.timeout(180000) });
  if (!response.ok)
    throw new Error(`Download failed: ${response.status} ${url}`);
  return Buffer.from(await response.arrayBuffer());
}
for (const target of targets) {
  const destination = path.join(root, "desktop/vendor", target);
  const version =
    target === "darwin-arm64" ? "neos-ffmpeg-8.0.1-v2" : "ffmpeg-static-b6.1.1";
  if (
    await readFile(path.join(destination, "version.txt"), "utf8").then(
      (v) => v.trim() === version,
      () => false,
    )
  )
    continue;
  await mkdir(destination, { recursive: true });
  if (target === "darwin-arm64") {
    if (process.platform !== "darwin" || process.arch !== "arm64")
      throw new Error(
        "Build the Apple Silicon encoder on an Apple Silicon Mac.",
      );
    execFileSync("bash", [path.join(root, "desktop/build-ffmpeg-mac.sh")], {
      stdio: "inherit",
    });
  } else {
    if (!manifest[target]) throw new Error(`Unsupported platform: ${target}`);
    const bytes = await download(`${release}/ffmpeg-${target}.gz`);
    if (createHash("sha256").update(bytes).digest("hex") !== manifest[target])
      throw new Error(`Encoder checksum mismatch: ${target}`);
    const binary = path.join(
      destination,
      target.startsWith("win") ? "ffmpeg.exe" : "ffmpeg",
    );
    await writeFile(binary, gunzipSync(bytes));
    await chmod(binary, 0o755);
    for (const name of ["LICENSE", "README"])
      await writeFile(
        path.join(destination, name),
        await download(`${release}/${target}.${name}`),
      );
    await writeFile(path.join(destination, "version.txt"), version);
  }
  for (const stale of ["package.json", "README.md"])
    await rm(path.join(destination, stale), { force: true });
}
// The source snapshot contains only the assets used by the replay renderer.
await cp(
  path.join(root, "neos-assets"),
  path.join(root, "desktop/player/neos-assets"),
  { recursive: true },
);
await cp(path.join(root, "LICENSE"), path.join(root, "desktop/LICENSE"));
// Use the same icon set as NEOS. Keep the CDN asset out of the source repository.
const iconFile = path.join(root, "desktop/static/iconfont.js");
const cached = await readFile(iconFile).catch(error => {
  if (error.code !== "ENOENT") throw error;
  return null;
});
const icons = cached || await download("https://at.alicdn.com/t/c/font_4188978_m65y344sn8h.js");
if (createHash("sha256").update(icons).digest("hex") !== "a8588af95710ad61aa3d21ecedf7534e735ad4947f04b2ed83d1d02ba6d9a16e")
  throw new Error("NEOS iconfont checksum mismatch");
if (!cached) {
  await mkdir(path.dirname(iconFile), { recursive: true });
  await writeFile(iconFile, icons);
}
await writeFile(path.join(root, "desktop/player/iconfont.js"), icons);
