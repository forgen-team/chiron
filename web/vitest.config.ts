import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

// 렌더 테스트(@testing-library/react)는 witems 와 같이 jsdom 에서 돈다.
export default defineConfig({
  resolve: { alias: { "@": fileURLToPath(new URL(".", import.meta.url)) } },
  test: {
    // @forgen-team/ui 가 쓰는 SEED recipe 모듈이 JS 안에서 CSS 를 import 한다 → Node 가 아니라 Vite 가 처리하게
    server: { deps: { inline: [/@seed-design\//, /@forgen-team\/ui/] } },
    include: ["src/**/__tests__/**/*.test.{ts,tsx}"],
    environment: "jsdom",
    setupFiles: ["./src/vitest.setup.ts"],
    // 기본(코어 수-1 개 워커)은 다른 일로 이미 바쁜 맥에서 스스로 과부하를 만들어 렌더 테스트가 5초를 넘긴다.
    // 워커를 절반으로 — 테스트 한도는 그대로 두고 경쟁을 줄인다.
    maxWorkers: "50%",
    // src/styles 의 CSS(mount 가 읽는 globals.css?inline)를 빈 문자열이 아니라 처리한 원문으로 받게 한다.
    css: { include: [/src\/styles\/.+\.css/] },
  },
});
