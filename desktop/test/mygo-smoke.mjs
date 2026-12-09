import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import {
  mkdtemp,
  mkdir,
  readFile,
  writeFile,
  readdir,
  rm,
} from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { readYrp3dPackets, writeYrp3dPackets } from "ygopro-yrp3d-encode";

const root = path.resolve(import.meta.dirname, "../..");
const executable =
  process.env.NEOS_TEST_APP ||
  path.join(
    root,
    "output/mygo-dev",
    process.platform === "win32"
      ? "neos-replay-studio.exe"
      : "neos-replay-studio",
  );
const temporary = await mkdtemp(path.join(tmpdir(), "neos-mygo-smoke-"));
const settings = {
  width: 1920,
  fps: 30,
  speed: 1.5,
  zoom: 125,
  hold: 5,
  sound: true,
  fieldArtwork: false,
};
const reports = {};

async function run(name, input, extra = {}) {
  const spec = {
    input,
    output: path.join(temporary, name + ".mp4"),
    report: path.join(temporary, name + ".json"),
    settings,
    ...extra,
  };
  const specification = path.join(temporary, name + "-spec.json");
  await writeFile(specification, JSON.stringify(spec));
  await new Promise((resolve, reject) => {
    const child = spawn(executable, [], {
      env: {
        ...process.env,
        NEOS_EXPORT_SMOKE: specification,
        ...(process.env.NEOS_TEST_APP ? {} : { NEOS_STUDIO_DEV: root }),
      },
      stdio: "inherit",
    });
    // A hang guard; assertions depend on the finished result, not wall time.
    const timeout = setTimeout(() => {
      child.kill();
      reject(new Error("MyGo export did not finish"));
    }, 600000);
    child.on("error", (e) => {
      clearTimeout(timeout);
      reject(e);
    });
    child.on("exit", (code) => {
      clearTimeout(timeout);
      code === 0 ? resolve() : reject(new Error(`MyGo exited with ${code}`));
    });
  });
  assert.equal(
    (await readdir(temporary)).some((n) => n.startsWith(".neos-export-")),
    false,
    "temporary video and audio removed",
  );
  const report = JSON.parse(await readFile(spec.report, "utf8"));
  reports[name] = report;
  return report;
}

function checkSuccess(report, width, height, fieldArtwork = false) {
  assert.equal(report.error, undefined);
  const r = report.result;
  assert.equal(r.finalBoardSeconds, 5);
  assert.equal(r.finalStatus.missingImages, 0);
  assert.equal(r.finalStatus.continueClicked, true);
  assert.equal(r.finalStatus.endModalVisible, false);
  assert.equal(r.finalStatus.toolbarHidden, true);
  assert.equal(r.finalStatus.tipsHidden, true);
  assert.equal(r.finalStatus.music, false);
  assert.equal(r.finalStatus.fieldArtwork, fieldArtwork);
  if (!fieldArtwork) {
    assert.equal(r.initial.backgrounds, 0);
    assert.equal(r.finalStatus.fieldImages, 0);
  }
  assert.equal(r.initial.viewport.width, 1536);
  assert.equal(r.initial.viewport.height, 864);
  assert.ok(report.previewUpdates > 0);
  assert.equal(report.playback.width, width);
  assert.equal(report.playback.height, height);
  assert.ok(report.playback.time > 0, "result video actually plays");
  assert.ok(!report.playback.error);
}

try {
  const minimal = await run(
    "minimal",
    path.join(root, "tests/e2e/fixtures/replays/minimal-duel/replay.yrp3d"),
    { settings: { ...settings, width: 3840, fps: 60 } },
  );
  checkSuccess(minimal, 3840, 2160);
  assert.equal(minimal.result.frames, 300);
  const fieldFixture = path.join(temporary, "field.yrp3d");
  const fieldCode = new Uint8Array(4);
  new DataView(fieldCode.buffer).setUint32(0, 56725612, true);
  const [start] = readYrp3dPackets(
    await readFile(
      path.join(root, "tests/e2e/fixtures/replays/minimal-duel/replay.yrp3d"),
    ),
  );
  await writeFile(
    fieldFixture,
    writeYrp3dPackets([
      start,
      {
        type: 50,
        payload: new Uint8Array([
          ...fieldCode,
          0,
          1,
          0,
          2, // From the first player's deck.
          0,
          8,
          5,
          1, // Face-up field zone.
          0,
          0,
          0,
          0,
        ]),
      },
      { type: 5, payload: new Uint8Array([1, 0]) },
    ]),
  );
  const fieldOff = await run("field-off", fieldFixture);
  checkSuccess(fieldOff, 1920, 1080);
  const fieldOn = await run("field-on", fieldFixture, {
    settings: { ...settings, fieldArtwork: true },
  });
  checkSuccess(fieldOn, 1920, 1080, true);
  assert.equal(fieldOn.result.initial.backgrounds, 1, "background preloaded");
  assert.equal(
    fieldOn.result.finalStatus.fieldImages,
    1,
    "background rendered",
  );
  const fixture = path.join(temporary, "motion.yrp3d");
  const packets = readYrp3dPackets(
    await readFile(
      path.join(root, "tests/e2e/fixtures/replays/1/replay.yrp3d"),
    ),
  );
  await writeFile(
    fixture,
    writeYrp3dPackets([
      ...packets.slice(0, 100),
      { type: 5, payload: new Uint8Array([1, 0]) },
    ]),
  );
  const motion = await run("motion", fixture);
  checkSuccess(motion, 1920, 1080);
  assert.ok(motion.result.distinct > 30, "animation produced distinct frames");
  assert.ok(
    motion.result.duration > 6,
    "hidden renderer preserved presentation delays",
  );
  assert.ok(motion.result.finalStatus.soundEvents > 0);
  const cancelled = await run("cancelled", fixture, { cancelAfterFrames: 1 });
  assert.match(cancelled.error, /canceled|destroyed|closed/);
  assert.equal((await readdir(temporary)).includes("cancelled.mp4"), false);

  const batchDir = path.join(temporary, "batch");
  const duplicateDir = path.join(temporary, "duplicate");
  await mkdir(batchDir);
  await mkdir(duplicateDir);
  const minimalInput = path.join(
    root,
    "tests/e2e/fixtures/replays/minimal-duel/replay.yrp3d",
  );
  const duplicateInput = path.join(duplicateDir, "replay.yrp3d");
  const brokenInput = path.join(temporary, "损坏录像.yrp3d");
  await writeFile(duplicateInput, await readFile(minimalInput));
  await writeFile(brokenInput, "invalid replay fixture");
  const existing = path.join(batchDir, "replay_1080p30.mp4");
  await writeFile(existing, "preserve this existing video");
  const batch = await run("batch", minimalInput, {
    inputs: [minimalInput, brokenInput, duplicateInput],
    outputDir: batchDir,
    allowFailures: true,
  });
  assert.ok(batch.error, "bad replay reported an error");
  assert.deepEqual(
    batch.queue.items.map((item) => item.state),
    ["done", "failed", "done"],
  );
  assert.equal(batch.queue.running, false);
  assert.equal(
    batch.results.length,
    2,
    "remaining replay exported after a failure",
  );
  assert.deepEqual(
    batch.results.map((result) => path.basename(result.output)),
    ["replay_1080p30 (2).mp4", "replay_1080p30 (3).mp4"],
  );
  for (const result of batch.results) {
    assert.equal(result.frames, 150);
    assert.equal(result.finalStatus.missingImages, 0);
  }
  assert.ok(batch.playback.time > 0, "last queue result plays");
  assert.equal(
    await readFile(existing, "utf8"),
    "preserve this existing video",
  );
  assert.equal(
    (await readdir(batchDir)).some((name) => name.startsWith(".neos-export-")),
    false,
  );

  const cancelDir = path.join(temporary, "batch-cancel");
  await mkdir(cancelDir);
  const batchCancelled = await run("batch-cancel", minimalInput, {
    inputs: [minimalInput, fixture, fieldFixture],
    outputDir: cancelDir,
    cancelAfterFrames: 1,
    cancelAtJob: 2,
  });
  assert.match(batchCancelled.error, /canceled|destroyed|closed/);
  assert.deepEqual(
    batchCancelled.queue.items.map((item) => item.state),
    ["done", "waiting", "waiting"],
  );
  assert.equal(batchCancelled.queue.running, false);
  assert.deepEqual(await readdir(cancelDir), ["replay_1080p30.mp4"]);
  console.log(
    "MyGo smoke passed: 4K, optional CDN backgrounds, animation, SFX, playback, sequential queue, failure recovery, filename conflicts, cancel and cleanup.",
  );
} finally {
  await rm(temporary, { recursive: true, force: true });
  if (process.env.NEOS_TEST_REPORT)
    await writeFile(
      process.env.NEOS_TEST_REPORT,
      JSON.stringify(reports, null, 2) + "\n",
    );
}
