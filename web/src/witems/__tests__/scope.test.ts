import { describe, expect, it } from "vitest";
import { SHELL_OWNED_VARS, scopeSelector } from "@forgen-team/postcss-shadow-scope";
import { ROOT_SELECTOR } from "../scope";

// Witems 빌드가 @forgen-team/postcss-shadow-scope 에 { root: ROOT_SELECTOR } 로 넘길 때의 결과(vite.witems.config.ts).
describe("scopeSelector with the chiron root", () => {
  it.each([
    [":root", ".chiron-root"],
    [":root:not([data-theme])", ".chiron-root:not([data-theme])"],
    ["html", ".chiron-root"],
    ["body", ".chiron-root"],
    ["html[data-theme=\"dark\"] .x", ".chiron-root[data-theme=\"dark\"] .x"],
    ["body > main", ".chiron-root > main"],
    [":is(html) a", ":is(.chiron-root) a"],
  ])("%s → %s", (input, output) => {
    expect(scopeSelector(input, ROOT_SELECTOR)).toBe(output);
  });

  it.each(["[data-theme=\"dark\"]", ".html-preview", ".tbody", "td.body-cell", "#htmlish", ":host"])("leaves %s alone", (sel) => {
    expect(scopeSelector(sel, ROOT_SELECTOR)).toBe(sel);
  });
});

describe("SHELL_OWNED_VARS", () => {
  it("drops the shell's layout variables from the Witems build", () => {
    expect(SHELL_OWNED_VARS).toEqual(expect.arrayContaining(["--app-header-offset", "--app-bottom-offset", "--app-topbar-h"]));
    expect(SHELL_OWNED_VARS).not.toContain("--safe-top");
    expect(SHELL_OWNED_VARS).not.toContain("--color-bg");
  });
});
