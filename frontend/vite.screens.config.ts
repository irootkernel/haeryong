import { readFileSync } from "node:fs";
import postcss from "postcss";
import { defineConfig } from "vite";

const mount = "[data-haeryong-mount]";

function source(path: string): string {
  return readFileSync(new URL(path, import.meta.url), "utf8");
}

function scopedTheme(): string {
  const css = postcss.parse(source("./src/app/theme.css"));
  css.walkRules(rule => {
    rule.selectors = [...new Set(rule.selectors.flatMap(selector => {
      if ([":root", "html", "body", "#root"].includes(selector)) return [mount];
      if (selector === "*") return [mount, mount + " *"];
      return [mount + " " + selector];
    }))];
  });
  return css.toString();
}

// Flags below mirror the existing whole-screen and optional-surface guards.
const screens = {
  home: { required: [], optional: ["scans", "revisit", "review"] },
  library: { required: [], optional: ["search", "purpose_discovery", "review", "generation", "drafts", "scans", "document_purpose"] },
  projects: { required: [], optional: ["scans", "ai"] },
  sources: { required: [], optional: ["scans", "ai"] },
  reader: { required: [], optional: ["source_verification", "references", "backlinks", "review", "annotations", "questions", "revisit", "lifecycle", "document_purpose", "management_overlays", "scans"] },
  viewer: { required: [], optional: [], renderer_required_for_page_delivery: true },
  versions: { required: [], optional: ["review", "scans"] },
  maintenance: { required: ["scans"], optional: ["generation", "drafts", "management_overlays"] },
  job: { required: ["scans"], optional: ["generation", "drafts", "management_overlays"] },
  trash: { required: ["lifecycle"], optional: [] },
  settings: { required: [], optional: ["ai", "provider", "scans", "generation", "questions"] },
};

export default defineConfig({
  define: { "process.env.NODE_ENV": JSON.stringify("production") },
  build: {
    outDir: "consumable",
    emptyOutDir: true,
    sourcemap: false,
    minify: true,
    lib: { entry: "src/consumable.tsx", formats: ["es"], fileName: () => "index.mjs" },
    rolldownOptions: { output: { codeSplitting: false } },
  },
  plugins: [{
    name: "haeryong-consumable-screens",
    generateBundle(_options, bundle) {
      const entry = bundle["index.mjs"];
      if (Object.keys(bundle).length !== 1 || entry?.type !== "chunk" ||
          entry.imports.length || entry.dynamicImports.length) {
        throw new Error("The screens must be one self-contained ESM");
      }
      this.emitFile({ type: "asset", fileName: "index.d.ts", source: source("./src/client/host-contract.d.ts") });
      this.emitFile({ type: "asset", fileName: "screens.css", source: scopedTheme() });
      this.emitFile({ type: "asset", fileName: "screens.json", source: JSON.stringify({ kind: "haeryong-screens/v1", screens }, null, 2) + "\n" });
    },
  }],
});
