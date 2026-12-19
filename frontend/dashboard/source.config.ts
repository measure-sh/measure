import { defineConfig } from "fumadocs-mdx/config";

export default defineConfig({
  mdxOptions: {
    // Keep image srcs as plain public/ paths instead of bundler imports.
    // With imports, the processed markdown behind llms-full.txt and the
    // /docs/*.md routes serializes srcs as dangling __img0 placeholders.
    // The site still renders through next/image with real dimensions;
    // this only gives up build-time asset hashing and blur placeholders,
    // neither of which the docs use.
    remarkImageOptions: { useImport: false },
  },
});
