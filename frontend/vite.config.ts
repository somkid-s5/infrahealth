import { defineConfig } from "vite";
import { loadEnv } from "vite";
import { fileURLToPath } from "node:url";
import { dirname, resolve } from "node:path";
import { svelte } from "@sveltejs/vite-plugin-svelte";
import tailwindcss from "@tailwindcss/vite";

const root = dirname(fileURLToPath(import.meta.url));

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, root, "VITE_");
  const uiMode = env.VITE_UI_MODE === "mock" ? "mock" : "production";

  return {
    // The mock variant is also copied to dist/mock-preview and opened directly
    // from disk. Relative asset URLs keep that browser preview self-contained;
    // the production build retains the normal root-relative Wails paths.
    base: uiMode === "mock" ? "./" : "/",
    plugins: [
      tailwindcss(),
      svelte(),
      {
        name: "infrahealth-ui-mode-stamp",
        apply: "build",
        generateBundle() {
          this.emitFile({ type: "asset", fileName: "ui-mode.txt", source: `${uiMode}\n` });
        },
      },
    ],
    resolve: {
      alias: {
        $lib: resolve(root, "src/lib"),
      },
    },
    build: {
      outDir: "dist",
      emptyOutDir: true,
    },
  };
});
