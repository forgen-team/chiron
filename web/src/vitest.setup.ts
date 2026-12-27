// witems apps/web/src/vitest.setup.ts 와 같은 설정: jest-dom 매처, 테스트마다 렌더 정리.
import "@testing-library/jest-dom/vitest";
import { afterEach, beforeEach, vi } from "vitest";
import { cleanup, configure, getConfig, prettyDOM } from "@testing-library/react";
import { forgetInFlightDeletes } from "@/src/pages/members/useDeleteMember";
import { forgetSection } from "@/src/app/sections";
import { resetConnection } from "@/src/shared/api/connection";
import { setLang } from "@/src/shared/i18n";

// findBy·waitFor 는 DOM 이 바뀔 때마다 다시 찾고, 못 찾을 때마다 getElementError 가 화면 전체를 문자열로 만든다(prettyDOM).
// 큰 화면에서는 이 직렬화가 테스트 시간의 큰 몫이 되어 부하가 걸리면 기본 한도(1초·5초)를 넘긴다.
// 재시도 중(_disableExpensiveErrorDiagnostics)에는 메시지만 만들고, 마지막 실패(onTimeout)·바로 실패하는 getBy 에서만 화면을 붙인다.
configure({
  getElementError(message, container) {
    const retrying = (getConfig() as { _disableExpensiveErrorDiagnostics?: boolean })._disableExpensiveErrorDiagnostics === true;
    const dom = retrying || !container ? "" : prettyDOM(container) || "";
    const error = new Error([message, dom && `Ignored nodes: comments, ${getConfig().defaultIgnore}\n${dom}`].filter(Boolean).join("\n\n"));
    error.name = "TestingLibraryElementError";
    return error;
  },
});

// 기존 화면 테스트는 한국어 문구로 찾는다 — 테스트 기본 언어는 ko. 영어는 renderApp(…, { lang: "en" }) 이나 setLang("en").
// jsdom 은 창 스크롤을 구현하지 않는다(useScrollMemory 가 부른다) — 조용히 무시한다.
window.scrollTo = (() => {}) as typeof window.scrollTo;

beforeEach(() => { setLang("ko"); });

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  // 앱이 localStorage·sessionStorage 에 두는 것(삭제 대기·최근 팀원·들어온 구역·스크롤 위치 등)이 다음 테스트로 새지 않게
  window.localStorage.clear();
  window.sessionStorage.clear();
  forgetInFlightDeletes();
  forgetSection(); // 들어온 구역(문서 동안만 기억) — 다음 테스트는 새로 연 문서처럼
  resetConnection(); // 서버 연결 상태(모듈 전역)가 다음 테스트로 새지 않게
});

// @forgen-team/ui(SEED) 가 쓰는데 jsdom 에 없는 것들 — 디자인 패키지 test/setup.ts 와 같다
class ResizeObserverStub { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: typeof ResizeObserverStub }).ResizeObserver ??= ResizeObserverStub;
(Element.prototype as unknown as { scrollIntoView: () => void }).scrollIntoView ??= () => {};
(HTMLElement.prototype as unknown as { hasPointerCapture: () => boolean }).hasPointerCapture ??= () => false;
const cssGlobal = globalThis as unknown as { CSS?: { supports?: (...a: string[]) => boolean } };
cssGlobal.CSS ??= {};
cssGlobal.CSS.supports ??= () => false;
