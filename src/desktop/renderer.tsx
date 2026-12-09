import "u-reset.css";
import "overlayscrollbars/overlayscrollbars.css";
import "@/styles/core.scss";
import "@/styles/inject.scss";
import "./renderer.css";

import { App, ConfigProvider } from "antd";
import availableArt from "neos-filed/artwork/manifest.json";
import React from "react";
import { createRoot } from "react-dom/client";
import { MemoryRouter } from "react-router-dom";

import { fetchCard, getCardImgUrl } from "@/api/cards";
import { duelAssetUrl } from "@/api/duelAssets";
import { parseYrp3dRecords } from "@/api/ocgcore/replay";
import { isYrp } from "@/api/ocgcore/yrp";
import { initStrings } from "@/api/strings";
import { initSuperPrerelease } from "@/api/superPreRelease";
import { envConfig } from "@/config/env";
import { useAdaptiveViewportScale } from "@/hook/useAdaptiveViewportScale";
import sqlite, { sqliteCmd } from "@/middleware/sqlite";
import { replayImport } from "@/service/replayImport";
import { initStore } from "@/stores/initStore";
import { replayStore } from "@/stores/replayStore";
import { settingStore } from "@/stores/settingStore";
import { Component as Duel } from "@/ui/Duel/Main";
import { setCssProperties } from "@/ui/Duel/PlayMat/css";
import backgroundStyles from "@/ui/Duel/PlayMat/Underlying/index.module.scss";
import { I18NProvider } from "@/ui/I18N";
import { NeosConfigProvider } from "@/ui/NeosConfigProvider";

import { createExportClock } from "./clock.js";

function Scene() {
  useAdaptiveViewportScale({ designWidth: 1000, designHeight: 920 });
  return (
    <I18NProvider>
      <NeosConfigProvider>
        <ConfigProvider theme={{ token: { motion: false } }}>
          <App>
            <MemoryRouter initialEntries={["/duel"]}>
              <Duel />
            </MemoryRouter>
          </App>
        </ConfigProvider>
      </NeosConfigProvider>
    </I18NProvider>
  );
}

let phase = "准备资源";
// Native WebKit snapshots render CSS filters in software. A viewport-sized
// 500px blur is prohibitively expensive; use soft gradients for this decoration.
const backgroundStyle = document.createElement("style");
backgroundStyle.textContent = `
  .${backgroundStyles.inner} {
    filter: none !important;
    transform: none !important;
    width: 100% !important;
    background: radial-gradient(ellipse at 50% 100%, #00814f30, #1c016114 50%, transparent 90%) !important;
  }
  .${backgroundStyles.opponent} .${backgroundStyles.inner} {
    background: radial-gradient(ellipse at 50% 0%, #81000030, #54005f14 50%, transparent 90%) !important;
  }
`;
document.head.appendChild(backgroundStyle);
const retainedImages: HTMLImageElement[] = [];
const availableBackgrounds = new Set(availableArt);
const api = {
  get phase() {
    return phase;
  },
  async prepare(settings: {
    fps: number;
    speed: number;
    sound: boolean;
    fieldArtwork: boolean;
  }) {
    settingStore.saveDuelConfig({ fieldArtwork: settings.fieldArtwork });
    settingStore.saveAudioConfig({
      enableMusic: false,
      enableSoundEffects: settings.sound,
      soundEffectsVolume: 0.75,
      musicVolume: 0,
    });
    phase = "加载卡片数据库";
    await sqlite({
      cmd: sqliteCmd.INIT,
      initInfo: {
        releaseDbUrl: envConfig.releaseResource.cdb,
        preReleaseDbUrl: envConfig.preReleaseResource.cdb,
      },
    });
    await Promise.all([initSuperPrerelease(), initStrings()]);
    initStore.ready = true;
    initStore.loading = false;
    initStore.error = "";
    initStore.sqlite.progress = 1;
    initStore.superprerelease = true;
    let data = await (await fetch("/input")).arrayBuffer();
    if (isYrp(data)) {
      phase = "正在演算本地录像";
      const { renderLocalReplay } = await import("@/api/ocgcore/localReplay");
      const result = await renderLocalReplay(data, {
        onProgress: (text) => {
          phase = text;
        },
      });
      if (!result.replay) throw new Error("录像演算没有生成播放数据");
      data = result.replay;
    }
    phase = "预载卡图";
    const codes = new Set<number>([0]);
    // Packets mix byte-aligned and unaligned card codes. Validate candidates
    // against the database; skip the embedded compressed legacy replay.
    const checked = new Set<number>();
    for (const record of parseYrp3dRecords(data)) {
      if (record.func === 231) continue;
      const view = new DataView(record.data);
      for (let offset = 0; offset + 4 <= view.byteLength; offset++) {
        const code = view.getUint32(offset, true) & 0x7fffffff;
        if (!code || checked.has(code)) continue;
        checked.add(code);
        if (fetchCard(code).text.name) codes.add(code);
      }
    }
    const preload = async (
      entries: number[],
      source: (code: number) => string,
      label: string,
    ) => {
      let loaded = 0;
      if (entries.length) phase = `预载${label} 0/${entries.length}`;
      const queue = [...entries];
      await Promise.all(
        Array.from({ length: 6 }, async () => {
          while (queue.length) {
            const code = queue.shift()!;
            const image = new Image();
            image.src = source(code);
            try {
              await image.decode();
            } catch {
              throw new Error(`${label} ${code} 加载失败，请联网后重试`);
            }
            retainedImages.push(image);
            phase = `预载${label} ${++loaded}/${entries.length}`;
          }
        }),
      );
    };
    await preload([...codes], getCardImgUrl, "卡图");
    const backgrounds = settings.fieldArtwork
      ? [...codes].filter((code) => availableBackgrounds.has(code))
      : [];
    await preload(
      backgrounds,
      (code) => duelAssetUrl(`fields/${code}.webp`),
      "场地背景",
    );
    phase = "建立录像会话";
    await replayImport.select(data);
    if (!(await replayImport.run("play")))
      throw new Error(replayImport.state.error || "录像启动失败");
    replayStore.pause();
    phase = "初始化场地";
    setCssProperties();
    createRoot(document.getElementById("root")!).render(<Scene />);
    await new Promise((resolve) => setTimeout(resolve, 100));
    phase = "定位录像第一帧";
    await replayStore.restart();
    replayStore.setSpeed(settings.speed);
    phase = "等待场地布局完成";
    await document.fonts.ready;
    await new Promise((resolve) =>
      requestAnimationFrame(() =>
        requestAnimationFrame(() => requestAnimationFrame(resolve)),
      ),
    );
    if (
      document.hidden &&
      !(window as Window & { nativeExport?: boolean }).nativeExport
    )
      throw new Error("渲染窗口不可见，无法保证动画完整");
    phase = "准备音效和动画时钟";
    const clock = await createExportClock(settings);
    Object.assign(api, {
      tick: clock.tick,
      status: clock.status,
      finish: clock.finish,
      renderAudio: clock.renderAudio,
    });
    phase = "准备完成";
    return {
      cards: codes.size,
      backgrounds: backgrounds.length,
      total: replayStore.total,
      viewport: {
        width: innerWidth,
        height: innerHeight,
        dpr: devicePixelRatio,
      },
    };
  },
};
Object.assign(window, { replayExporter: api });
