import { build } from "vite";
import vue from "@vitejs/plugin-vue";
import { viteSingleFile } from "vite-plugin-singlefile";
import path from "node:path";
import fs from "node:fs";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const rootDir = path.resolve(__dirname, "..");
const outDir = path.resolve(rootDir, "../backend/internal/mcp/apps/dist");

const apps = [
  { name: "spend-dashboard", entry: path.resolve(rootDir, "src/apps/spend-dashboard/index.html") },
  { name: "inventory-explorer", entry: path.resolve(rootDir, "src/apps/inventory-explorer/index.html") },
];

fs.mkdirSync(outDir, { recursive: true });

for (const app of apps) {
  const tempOut = path.resolve(rootDir, `.dist-tmp/${app.name}`);
  fs.rmSync(tempOut, { recursive: true, force: true });

  await build({
    configFile: false,
    root: path.dirname(app.entry),
    plugins: [vue(), viteSingleFile()],
    resolve: {
      alias: {
        "@": path.resolve(rootDir, "src"),
      },
    },
    build: {
      outDir: tempOut,
      emptyOutDir: true,
      target: "es2022",
      assetsInlineLimit: 100_000_000,
      cssCodeSplit: false,
      rollupOptions: {
        input: app.entry,
      },
    },
  });

  const builtHtml = path.join(tempOut, "index.html");
  const targetHtml = path.join(outDir, `${app.name}.html`);
  fs.copyFileSync(builtHtml, targetHtml);
  const sizeKb = (fs.statSync(targetHtml).size / 1024).toFixed(1);
  console.log(`Built ${app.name}.html (${sizeKb} KiB) -> ${path.relative(rootDir, targetHtml)}`);
}

fs.rmSync(path.resolve(rootDir, ".dist-tmp"), { recursive: true, force: true });
