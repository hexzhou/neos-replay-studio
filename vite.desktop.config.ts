import path from "node:path";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import svgr from "vite-plugin-svgr";
import ydkLoader from "vite-ydk-loader";
import arraybuffer from "vite-plugin-arraybuffer";

// These aliases bind the export renderer to the source snapshot shipped with Studio.
export default defineConfig({
  publicDir: false,
  worker: { format: "es" },
  resolve: {
    alias: {
      "/src/styles": path.resolve(__dirname, "renderer/neos/src/styles"),
      "@": path.resolve(__dirname, "renderer/neos/src"),
      "neos-filed": path.resolve(__dirname, "renderer/neos-filed"),
      "neos-assets": path.resolve(__dirname, "neos-assets"),
      "koishipro-core-assets": path.resolve(
        __dirname,
        "node_modules/koishipro-core.js/dist/vendor/wasm_esm",
      ),
      "mygo-runtime": path.resolve(
        __dirname, "third_party/mygo/packages/runtime/src/index.ts",
      ),
    },
    extensions: [".mjs", ".js", ".mts", ".ts", ".jsx", ".tsx", ".json", ".ydk"],
  },
  plugins: [
    react(),
    svgr(),
    ydkLoader(),
    arraybuffer(),
    {
      name: "desktop-local-fonts",
      enforce: "pre",
      transform(code, id) {
        if (id.endsWith("/Shared/IconFont/index.tsx"))
          return code.replace(
            "//at.alicdn.com/t/c/font_4188978_m65y344sn8h.js",
            "/iconfont.js",
          );
        if (id.endsWith("/styles/core.scss"))
          return code.replace(/@import url\([^;]+;/g, "");
      },
    },
  ],
  build: {
    outDir: "desktop/player",
    emptyOutDir: true,
    rollupOptions: { input: ["desktop-render.html", "desktop/ui.html"] },
  },
});
