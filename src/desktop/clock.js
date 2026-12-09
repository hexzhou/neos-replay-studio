import { replayStore } from "@/stores/replayStore";
import { settingStore } from "@/stores/settingStore";
import { audioContextManger } from "@/infra/audio/core/manager";
import { getEffectName } from "@/infra/audio/core/resource";
import { AudioActionType } from "@/infra/audio/type";
import { raf, Globals, frameLoop } from "@react-spring/shared";
import { flushSync } from "react-dom";
import { endModalStore } from "@/ui/Duel/Message/EndModal";

export async function createExportClock({ fps, speed, sound }) {
  if (!replayStore.paused || replayStore.currentIndex > 0)
    throw new Error("Replay must be at its beginning");
  replayStore.setSpeed(speed);
  audioContextManger.disableMusic();
  const images = [...document.images];
  const effects = new Map();
  const decoder = new AudioContext({ sampleRate: 48000 });
  await Promise.all(
    Object.entries(AudioActionType)
      .filter(([k]) => k.startsWith("SOUND_"))
      .map(async ([, effect]) => {
        const name = getEffectName(effect);
        const bytes = await (
          await fetch("/neos-assets/sound/" + name)
        ).arrayBuffer();
        effects.set(effect, await decoder.decodeAudioData(bytes));
      }),
  );
  await decoder.close();
  const style = document.createElement("style");
  style.id = "offline-video-style";
  style.textContent =
    '[data-testid="duel-toolbar"],[data-testid="duel-chain-setting"],.ant-tooltip,.ant-message,.ant-notification,.ant-alert{display:none!important}';
  document.head.appendChild(style);
  await Promise.all([...document.images].map((i) => i.decode()));
  // Keep the original clocks for restoration; only the recording page is affected.
  const real = {
    setTimeout: setTimeout.bind(window),
    clearTimeout: clearTimeout.bind(window),
    setInterval: setInterval.bind(window),
    clearInterval: clearInterval.bind(window),
    requestAnimationFrame: requestAnimationFrame.bind(window),
    cancelAnimationFrame: cancelAnimationFrame.bind(window),
    now: performance.now.bind(performance),
    dateNow: Date.now,
    playEffect: audioContextManger.playEffect,
  };
  const clock = {
    now: real.now(),
    origin: real.now(),
    epoch: real.dateNow(),
    id: 100000000,
    timers: new Map(),
    rafs: new Map(),
    css: new WeakMap(),
    events: [],
    images,
    effects,
    frames: 0,
  };
  clock.origin = clock.now;
  const queue = (fn, delay = 0, interval = 0, args = []) => {
    const id = ++clock.id;
    clock.timers.set(id, {
      fn,
      time: clock.now + Math.max(0, Number(delay) || 0),
      interval,
      args,
    });
    return id;
  };
  window.setTimeout = (fn, delay, ...args) => queue(fn, delay, 0, args);
  window.setInterval = (fn, delay, ...args) =>
    queue(fn, delay, Math.max(1, Number(delay) || 1), args);
  window.clearTimeout = window.clearInterval = (id) => {
    clock.timers.delete(id);
    real.clearTimeout(id);
  };
  window.requestAnimationFrame = (fn) => {
    const id = ++clock.id;
    clock.rafs.set(id, fn);
    return id;
  };
  window.cancelAnimationFrame = (id) => {
    clock.rafs.delete(id);
    real.cancelAnimationFrame(id);
  };
  Object.defineProperty(performance, "now", {
    configurable: true,
    value: () => clock.now,
  });
  Date.now = () => clock.epoch + clock.now - clock.origin;
  Globals.assign({
    now: () => clock.now,
    frameLoop: "demand",
    requestAnimationFrame: () => 0,
  });
  audioContextManger.playEffect = async (effect, volume = 1) => {
    if (!effects.has(effect)) throw new Error("Unknown audio effect " + effect);
    if (sound)
      clock.events.push({
        effect,
        volume,
        time: (clock.now - clock.origin) / 1000,
      });
  };
  const microtasks = async () => {
    for (let i = 0; i < 24; i++) await Promise.resolve();
  };
  clock.cssSync = () => {
    for (const a of document.getAnimations()) {
      let start = clock.css.get(a);
      if (start === undefined) {
        start = clock.now;
        clock.css.set(a, start);
        a.pause();
      }
      a.currentTime = Math.max(0, clock.now - start);
    }
  };
  clock.tick = async (frame) => {
    const target = clock.origin + (frame * 1000) / fps;
    if (target < clock.now - 0.001) throw new Error("Clock moved backwards");
    let count = 0;
    while (true) {
      const due = [...clock.timers]
        .filter(([, v]) => v.time <= target)
        .sort((a, b) => a[1].time - b[1].time)[0];
      if (!due) break;
      if (++count > 10000) throw new Error("Timer loop");
      const [id, t] = due;
      clock.now = t.time;
      clock.timers.delete(id);
      if (t.interval) clock.timers.set(id, { ...t, time: t.time + t.interval });
      flushSync(() => t.fn(...t.args));
      await microtasks();
    }
    clock.now = target;
    const callbacks = [...clock.rafs.values()];
    clock.rafs.clear();
    flushSync(() => {
      for (const fn of callbacks) fn(clock.now);
      raf.advance();
    });
    await microtasks();
    if (window.exportNextTask) await window.exportNextTask();
    else await new Promise((resolve) => real.setTimeout(resolve, 0));
    flushSync(() => {});
    await microtasks();
    clock.cssSync();
    await Promise.all([...document.images].map((i) => i.decode()));
    clock.frames++;
    return {
      frame,
      index: replayStore.currentIndex,
      total: replayStore.total,
      ended: replayStore.ended,
      css: document.getAnimations().length,
      motion: !frameLoop.idle,
      time: (clock.now - clock.origin) / 1000,
    };
  };
  clock.status = () => ({
    index: replayStore.currentIndex,
    total: replayStore.total,
    ended: replayStore.ended,
    speed: replayStore.speed,
    decodedImages: images.length,
    allDecoded: images.every((i) => i.complete && i.naturalWidth > 0),
    missingImages: [...document.images].filter(
      (i) => !i.complete || !i.naturalWidth,
    ).length,
    toolbarHidden:
      getComputedStyle(document.querySelector('[data-testid="duel-toolbar"]'))
        .display === "none",
    tipsHidden: [
      ...document.querySelectorAll(
        ".ant-alert,.ant-message,.ant-notification,.ant-tooltip",
      ),
    ].every((n) => !n.getClientRects().length),
    music: settingStore.audio.enableMusic,
    soundEffects: settingStore.audio.enableSoundEffects,
    fieldArtwork: settingStore.duel.fieldArtwork,
    fieldImages: document.querySelectorAll('[data-testid="duel-field-artwork"]')
      .length,
    endModalVisible: !!document
      .querySelector('[data-testid="duel-end-modal"]')
      ?.getClientRects().length,
    viewport: { width: innerWidth, height: innerHeight, dpr: devicePixelRatio },
  });
  clock.renderAudio = async (seconds) => {
    const offline = new OfflineAudioContext(
      2,
      Math.ceil(seconds * 48000),
      48000,
    );
    for (const e of clock.events) {
      const s = offline.createBufferSource();
      s.buffer = effects.get(e.effect);
      const gain = offline.createGain();
      gain.gain.value = e.volume;
      s.connect(gain).connect(offline.destination);
      s.start(e.time);
    }
    const buffer = await offline.startRendering();
    const data = new Uint8Array(44 + buffer.length * 4);
    const view = new DataView(data.buffer);
    const str = (o, s) =>
      [...s].forEach((c, i) => (data[o + i] = c.charCodeAt(0)));
    str(0, "RIFF");
    view.setUint32(4, data.length - 8, true);
    str(8, "WAVE");
    str(12, "fmt ");
    view.setUint32(16, 16, true);
    view.setUint16(20, 1, true);
    view.setUint16(22, 2, true);
    view.setUint32(24, 48000, true);
    view.setUint32(28, 192000, true);
    view.setUint16(32, 4, true);
    view.setUint16(34, 16, true);
    str(36, "data");
    view.setUint32(40, data.length - 44, true);
    const l = buffer.getChannelData(0),
      r = buffer.getChannelData(1);
    for (let i = 0; i < buffer.length; i++) {
      view.setInt16(
        44 + i * 4,
        Math.round(Math.max(-1, Math.min(1, l[i])) * 32767),
        true,
      );
      view.setInt16(
        46 + i * 4,
        Math.round(Math.max(-1, Math.min(1, r[i])) * 32767),
        true,
      );
    }
    let binary = "";
    for (let i = 0; i < data.length; i += 32768)
      binary += String.fromCharCode(...data.subarray(i, i + 32768));
    return btoa(binary);
  };
  clock.restore = () => {
    Object.assign(window, {
      setTimeout: real.setTimeout,
      clearTimeout: real.clearTimeout,
      setInterval: real.setInterval,
      clearInterval: real.clearInterval,
      requestAnimationFrame: real.requestAnimationFrame,
      cancelAnimationFrame: real.cancelAnimationFrame,
    });
    Object.defineProperty(performance, "now", {
      configurable: true,
      value: real.now,
    });
    Date.now = real.dateNow;
    Globals.assign({
      now: real.now,
      frameLoop: "always",
      requestAnimationFrame: real.requestAnimationFrame,
    });
    audioContextManger.playEffect = real.playEffect;
    for (const t of clock.timers.values())
      real.setTimeout(() => t.fn(...t.args), Math.max(0, t.time - clock.now));
    clock.timers.clear();
    for (const fn of clock.rafs.values()) real.requestAnimationFrame(fn);
    clock.rafs.clear();
    for (const animation of document.getAnimations()) animation.play();
  };
  clock.finish = async () => {
    // Playback can end before React commits the modal. Restore real timers
    // first, then wait for its actual state and closing transition.
    clock.restore();
    const waitUntil = async (ready, message) => {
      const deadline = real.now() + 10000;
      while (!ready()) {
        if (real.now() >= deadline) throw new Error(message);
        await new Promise((resolve) => real.setTimeout(resolve, 25));
      }
    };
    let button;
    if (endModalStore.isOpen) {
      await waitUntil(() => {
        button = [...document.querySelectorAll("button")].find(
          (b) =>
            b.textContent.trim() === "继续查看" &&
            b.getClientRects().length &&
            !b.disabled,
        );
        return !!button;
      }, "终场继续查看按钮未出现");
      flushSync(() => button.click());
    }
    await waitUntil(
      () =>
        !endModalStore.isOpen &&
        !document.querySelector('[data-testid="duel-end-modal"]')
          ?.getClientRects().length,
      "终场弹窗未关闭",
    );
    await waitUntil(() => frameLoop.idle, "终场动画未完成");
    await new Promise((resolve) =>
      real.requestAnimationFrame(() => real.requestAnimationFrame(resolve)),
    );
    await Promise.all([...document.images].map((i) => i.decode()));
    return {
      ...clock.status(),
      continueClicked: !!button,
      soundEvents: clock.events.length,
    };
  };
  clock.cssSync();
  replayStore.resume();
  return {
    tick: clock.tick,
    status: clock.status,
    finish: clock.finish,
    renderAudio: clock.renderAudio,
  };
}
