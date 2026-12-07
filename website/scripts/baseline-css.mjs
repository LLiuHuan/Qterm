import { readFileSync, readdirSync } from "node:fs";
import { resolve } from "node:path";
import postcss from "postcss";

export function activeScopes(dir) {
  const scopes = new Set();
  function walk(path) {
    for (const entry of readdirSync(path, { withFileTypes: true })) {
      const file = resolve(path, entry.name);
      if (entry.isDirectory()) walk(file);
      else if (/\.(vue|js|ts)$/.test(file))
        for (const match of readFileSync(file, "utf8").matchAll(
          /data-v-([a-f0-9]{8})/g,
        ))
          scopes.add(match[1]);
    }
  }
  walk(dir);
  return scopes;
}
export function trimBaseline(css, scopes) {
  const root = postcss.parse(css);
  root.walkRules((rule) => {
    const selectors = rule.selectors.filter((selector) =>
      [...selector.matchAll(/\[data-v-([a-f0-9]{8})\]/g)].every((match) =>
        scopes.has(match[1]),
      ),
    );
    if (selectors.length) rule.selectors = selectors;
    else rule.remove();
  });
  root.walkAtRules((rule) => {
    if (/keyframes$/i.test(rule.name)) {
      const suffix = rule.params.match(/-([a-f0-9]{8})$/);
      if (suffix && !scopes.has(suffix[1])) rule.remove();
    }
  });
  root.walkAtRules((rule) => {
    if (rule.nodes?.length === 0) rule.remove();
  });
  return root.toString();
}
export function baselineCssPlugin() {
  const scopes = activeScopes(resolve("docs/.vitepress/theme"));
  return {
    name: "qterm-used-baseline",
    enforce: "pre",
    transform(code, id) {
      if (!id.split("?")[0].endsWith("/theme/styles/original.css")) return;
      return { code: trimBaseline(code, scopes), map: null };
    },
  };
}
