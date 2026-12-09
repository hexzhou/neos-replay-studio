import { envConfig as config } from "@/config/env";

// Configure resource URLs before modules capture them at import time.
const resource = `${location.origin}/resources`;
config.releaseResource.cdb = `${resource}/ygopro-database/zh-CN/cards.cdb`;
config.releaseResource.img = `${resource}/images/ygopro-images-zh-CN`;
config.preReleaseResource.cdb = `${resource}/ygopro-super-pre/data/test-release.cdb`;
config.preReleaseResource.img = `${resource}/ygopro-super-pre/data/pics`;
config.preReleaseResource.config = `${resource}/ygopro-super-pre/data/test-release-v2.json`;
config.preReleaseResource.scripts = `${resource}/ygopro-super-pre/data/script/`;
config.preReleaseResource.version = `${resource}/ygopro-super-pre/data/version.txt`;
config.stringsUrl = `${resource}/ygopro-database/zh-CN/strings.conf`;
config.localReplay.scripts = [`${resource}/koishipro/script-zip/script.zip`];
localStorage.setItem("language", "cn");
void import("./renderer").catch((error) => {
  Object.assign(window, { rendererError: String(error) });
});
