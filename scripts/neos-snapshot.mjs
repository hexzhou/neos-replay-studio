import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("../", import.meta.url));
const manifest = path.join(root, "renderer/SNAPSHOT.txt");
const lines = readFileSync(manifest, "utf8").trimEnd().split(/\r?\n/);
const entries = lines.filter(line => !line.startsWith("#")).map(line => {
  const match = /^([a-f0-9]{40})  (.+)$/.exec(line);
  if (!match) throw new Error("无效的快照记录：" + line);
  const [, hash, name] = match;
  if (!/^(renderer\/neos\/|renderer\/neos-filed\/|neos-assets\/|tests\/e2e\/fixtures\/replays\/)/.test(name) ||
      name.includes("\\") || path.posix.normalize(name) !== name) {
    throw new Error("不属于快照的路径：" + name);
  }
  return { hash, name };
});
if (!entries.length || new Set(entries.map(e => e.name)).size !== entries.length) {
  throw new Error("清单为空或包含重复路径");
}

// Git hashes the object type and length along with the original bytes.
const blob = bytes => createHash("sha1").update("blob " + bytes.length + "\0").update(bytes).digest("hex");
const changed = entries.filter(e => blob(readFileSync(path.join(root, e.name))) !== e.hash);
if (changed.length) throw new Error("快照与清单不符：\n" + changed.map(e => e.name).join("\n"));

const args = process.argv.slice(2);
if (args.length === 0) {
  console.log("NEOS 快照校验通过：" + entries.length + " 个文件");
} else {
  if (args.length !== 3 || args[0] !== "--sync") {
    throw new Error("用法：npm run snapshot:sync -- /path/to/neos-ts <commit>");
  }
  const repo = path.resolve(args[1]);
  const git = (dir, ...argv) => execFileSync("git", ["-C", dir, ...argv]);
  const neos = git(repo, "rev-parse", "--verify", "--end-of-options", args[2] + "^{commit}").toString().trim();
  const field = git(repo, "rev-parse", "--verify", neos + ":neos-filed").toString().trim();
  // Read committed objects only. Resolve every file before changing the snapshot.
  const next = entries.map(({ name }) => {
    const isField = name.startsWith("renderer/neos-filed/");
    const relative = name.replace(/^renderer\/neos(?:-filed)?\//, "");
    const bytes = git(isField ? path.join(repo, "neos-filed") : repo, "cat-file", "blob",
      (isField ? field : neos) + ":" + relative);
    return { name, bytes, hash: blob(bytes) };
  });
  for (const row of next) writeFileSync(path.join(root, row.name), row.bytes);
  writeFileSync(manifest, [lines[0], "# NEOS: " + neos, "# neos-filed: " + field,
    ...next.map(e => e.hash + "  " + e.name), ""].join("\n"));
  console.log("已同步 " + next.length + " 个文件，NEOS " + neos + "；请检查差异并更新来源说明。");
}
