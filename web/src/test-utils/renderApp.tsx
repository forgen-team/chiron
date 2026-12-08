import type { ReactElement, ReactNode } from "react";
import { render } from "@testing-library/react";
import { createMemoryRouter, Outlet, RouterProvider } from "react-router-dom";
import { AppProviders, appRoutes } from "@/src/app/App";
import { AppShell } from "@/src/app/AppShell";
import { setLang, type Lang } from "@/src/shared/i18n";

interface RenderAppOptions {
  /** 기본은 단독판 AppShell */
  shell?: ReactElement;
  /** 화면 옆에 같이 그릴 것(주소 보기 등) — 라우터 안이라 useLocation·useNavigate 를 쓸 수 있다 */
  extra?: ReactNode;
  /** 화면 언어(기본: 테스트 기본 ko — vitest.setup). 서버 status 에 lang 이 오면 그것을 따른다. */
  lang?: Lang;
}

/**
 * 테스트용: 앱 화면 전체를 메모리 데이터 라우터로 그린다(App·mount 와 같은 appRoutes — useBlocker 가 돈다).
 * 영어 화면을 볼 때는 { lang: "en" }.
 * entries 가 배열이면 마지막 주소에서 연다(앞의 것은 뒤로 가기 기록).
 */
export function renderApp(entries: string | string[], { shell = <AppShell />, extra, lang }: RenderAppOptions = {}) {
  if (lang) { setLang(lang); }
  const list = Array.isArray(entries) ? entries : [entries];
  const router = createMemoryRouter([{ id: "test-root", element: <><Outlet />{extra}</>, children: appRoutes(shell) }], {
    initialEntries: list,
    initialIndex: list.length - 1,
  });
  const result = render(
    <AppProviders>
      <RouterProvider router={router} />
    </AppProviders>,
  );
  return { ...result, router };
}
