import { Studio, events } from "./mygo-client";

Object.assign(window, {
  studio: {
    selectReplays: Studio.selectReplays,
    updateQueue: Studio.updateQueue,
    startExport: Studio.startExport,
    cancelExport: Studio.cancelExport,
    revealExport: Studio.revealExport,
    onProgress: events.exportProgress.on,
    onQueueChanged: events.queueChanged.on,
  },
});
void import("./ui.js");
