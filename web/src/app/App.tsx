import { useEffect, useMemo, useState, type ReactElement, type ReactNode } from "react";
import { MutationCache, QueryCache, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createBrowserRouter, createRoutesFromElements, Navigate, Route, RouterProvider, useLocation, useParams, type RouteObject } from "react-router-dom";
import { DataPage, MeetingPage, MemberDetailPage, MembersPage, NotFoundPage, PseudonymsPage, RehearsalPage, SettingsPage, TodayPage, WorkPage } from "@/src/pages";
import { AccuracyPage } from "@/src/pages/accuracy/AccuracyPage";
import { NextMeetingRedirect } from "@/src/pages/meetings/NextMeetingRedirect";
import { SummaryPage } from "@/src/pages/members/SummaryPage";
import { LegacyRehearsalRedirect } from "@/src/pages/practice/LegacyRehearsalRedirect";
import { FeedbackPage } from "@/src/pages/feedback/FeedbackPage";
import { OosPage } from "@/src/pages/oos/OosPage";
import { PromisesPage } from "@/src/pages/promises/PromisesPage";
import { ReflectPage } from "@/src/pages/reflect/ReflectPage";
import { ReviewPage } from "@/src/pages/review/ReviewPage";
import { CXPage } from "@/src/pages/settings/CXPage";
import { CalendarPage } from "@/src/pages/settings/CalendarPage";
import { CriteriaPage } from "@/src/pages/settings/CriteriaPage";
import { QuestionBankPage } from "@/src/pages/settings/questions/QuestionBankPage";
import { SlackPage } from "@/src/pages/settings/SlackPage";
import { InterventionPage } from "@/src/pages/state/InterventionPage";
import { FeedbackProvider, UIProvider } from "@forgen-team/ui";
import { ApiError, ServerUnreachableError, type AIStatus } from "@/src/shared/api/client";
import { LangProvider, useLang } from "@/src/shared/i18n";
import { RouterLink } from "@/src/shared/ui/RouterLink";
import { AppShell } from "./AppShell";
import { settingsLabel } from "./pageActions";
import { PageActionsProvider } from "./pageActionsContext";
import { PageWidthProvider } from "./pageWidthContext";

/** 4xx(없음·잘못된 요청)는 다시 해도 같으므로 재시도하지 않는다. 그 밖의 실패는 1번. */
function retryOnce(failureCount: number, error: unknown): boolean {
  if (error instanceof ApiError && error.status >= 400 && error.status < 500) { return false; }
  return failureCount < 1;
}

/**
 * Claude 배너(["status"])는 60초 동안 캐시된다. 그 사이 AI 요청(다시 뽑기 등)이 성공하면 배너가 "못 씀"으로 남았다.
 * 요청이 성공했는데 캐시된 상태가 아직 준비 안 됨이면 상태를 다시 읽는다. AI 요청이 503 으로 실패하면 바로 다시 읽어 배너를 띄운다.
 */
function refreshStatusAfter(client: () => QueryClient) {
  return new MutationCache({
    onSuccess: () => {
      const status = client().getQueryData<AIStatus>(["status"]);
      if (status && !status.claude.ready) { void client().invalidateQueries({ queryKey: ["status"] }); }
    },
    onError: (error) => {
      const status = client().getQueryData<AIStatus>(["status"]);
      if (error instanceof ApiError && error.status === 503 && status?.claude.ready) { void client().invalidateQueries({ queryKey: ["status"] }); }
    },
  });
}

/**
 * 서버에 못 닿아(ServerUnreachableError) 다시 읽기가 실패했는데 이미 받은 데이터가 있으면, 오류 대신 그 데이터를 그대로 둔다.
 * 화면들은 isError 를 데이터보다 먼저 보므로, 그대로 두면 보던 내용이 "불러오지 못했어요"로 바뀐다.
 * 오래된 내용이라는 표시와 다시 시도는 전역 ConnectionBanner 가 맡고, 다시 닿으면 배너가 모두 다시 읽는다.
 * 처음 불러오는 화면(데이터 없음)과 서버 오류 응답(500 등)은 그대로 오류 — 화면이 원인을 말한다.
 */
function keepDataWhenUnreachable(): QueryCache {
  const cache = new QueryCache();
  cache.subscribe((event) => {
    if (event.type !== "updated" || event.action.type !== "error") { return; }
    const { query } = event;
    if (!(event.action.error instanceof ServerUnreachableError) || query.state.data === undefined) { return; }
    query.setState({ status: "success", error: null, fetchStatus: "idle" });
  });
  return cache;
}

function createQueryClient(): QueryClient {
  const client: QueryClient = new QueryClient({
    queryCache: keepDataWhenUnreachable(),
    mutationCache: refreshStatusAfter(() => client),
    defaultOptions: {
      queries: { staleTime: 30_000, gcTime: 300_000, refetchOnWindowFocus: false, retry: retryOnce },
      mutations: { retry: false },
    },
  });
  return client;
}

interface AppProvidersProps {
  /** Witems 셸 안(앱 모드): h1·←·페이지 동작은 셸이 그린다 */
  inShell?: boolean;
  /** 오버레이(확인 창·토스트·메뉴)를 붙일 자리 — 앱 모드에서는 ctx.portal */
  portalRoot?: HTMLElement | null;
  children: ReactNode;
}

/**
 * Query client + 화면 언어(LangProvider: 서버 /v1/status 의 lang 을 따른다) + @forgen-team/ui 공급자 — 단독판과 Witems mount(S0-2)가 함께 쓴다.
 * 부품 링크(ListRow href 등)는 React Router 로 이동하고(RouterLink), useConfirm·useToast 는 FeedbackProvider 가 띄운다.
 */
export function AppProviders({ inShell = false, portalRoot = null, children }: AppProvidersProps) {
  const [queryClient] = useState(createQueryClient);
  return (
    <QueryClientProvider client={queryClient}>
      <LangProvider>
        <KitProviders inShell={inShell} portalRoot={portalRoot}>{children}</KitProviders>
      </LangProvider>
    </QueryClientProvider>
  );
}

/** 키트 공급자 — 키트 안 문구(빈 목록·닫기·확인 창 버튼 등)도 화면 언어를 따른다(UIProvider locale). */
function KitProviders({ inShell, portalRoot, children }: Required<Omit<AppProvidersProps, "children">> & { children: ReactNode }) {
  const lang = useLang();
  // 키트의 데스크톱 "설정" 버튼 글자(messages.settings, 기본 "Settings"/"설정")를 그 버튼이 여는 화면 이름으로 — "Connections"/"연결"(r7 N6).
  const messages = useMemo(() => ({ settings: settingsLabel(lang) }), [lang]);
  return (
    <UIProvider linkAs={RouterLink} inShell={inShell} portalRoot={portalRoot} locale={lang} messages={messages}>
      <FeedbackProvider>
        <PageActionsProvider><PageWidthProvider>{children}</PageWidthProvider></PageActionsProvider>
      </FeedbackProvider>
    </UIProvider>
  );
}

/**
 * 옛 주소 → 새 주소(replace). to 는 경로 변수(:id)를 채운 새 주소를 돌려준다. keepSearch 면 지금 검색값을 덧붙인다.
 */
function Moved({ to, keepSearch = false }: { to: (params: Record<string, string | undefined>) => string; keepSearch?: boolean }) {
  const params = useParams();
  const { search } = useLocation();
  const target = to(params);
  const extra = keepSearch && search ? (target.includes("?") ? `&${search.slice(1)}` : search) : "";
  return <Navigate to={`${target}${extra}`} replace />;
}

const enc = (v: string | undefined) => encodeURIComponent(v ?? "");

/**
 * 셸 아래 화면 17개(+ 내 관리 돌아보기 /reflect) + 옛 주소 옮기기 — 데이터 라우터(createBrowserRouter·createMemoryRouter)의 route objects.
 * 단독판은 AppShell, Witems 안에서는 WitemsShell 을 shell 로 준다. 데이터 라우터라야 useBlocker(면담 이탈 가드)가 돈다.
 */
export function appRoutes(shell: ReactElement): RouteObject[] {
  return createRoutesFromElements(
    <Route element={shell}>
      <Route index element={<TodayPage />} />
      <Route path="oos" element={<OosPage />} />
      <Route path="promises" element={<PromisesPage />} />
      <Route path="review" element={<ReviewPage />} />
      <Route path="accuracy" element={<AccuracyPage />} />
      <Route path="reflect" element={<ReflectPage />} />
      <Route path="members" element={<MembersPage />} />
      <Route path="members/:id" element={<MemberDetailPage />} />
      <Route path="members/:id/meetings/next" element={<NextMeetingRedirect />} />
      <Route path="members/:id/meetings/:mid" element={<MeetingPage />} />
      <Route path="members/:id/practice/:rid" element={<RehearsalPage />} />
      <Route path="members/:id/actions/:aid" element={<InterventionPage />} />
      <Route path="members/:id/summary" element={<SummaryPage />} />
      <Route path="work" element={<WorkPage />} />
      <Route path="work/feedback" element={<FeedbackPage />} />
      <Route path="settings" element={<SettingsPage />} />
      <Route path="settings/questions" element={<QuestionBankPage />} />
      <Route path="settings/criteria" element={<CriteriaPage />} />
      <Route path="settings/pseudonyms" element={<PseudonymsPage />} />
      <Route path="settings/slack" element={<SlackPage />} />
      <Route path="settings/cx" element={<CXPage />} />
      <Route path="settings/calendar" element={<CalendarPage />} />
      <Route path="settings/data" element={<DataPage />} />

      {/* 옛 주소(북마크·옛 링크) — 한 릴리스 동안 새 자리로 옮긴다. */}
      <Route path="today" element={<Moved to={() => "/"} keepSearch />} />
      <Route path="members/:id/prep" element={<Moved to={(p) => `/members/${enc(p.id)}/meetings/next`} />} />
      <Route path="members/:id/meetings/new" element={<Moved to={(p) => `/members/${enc(p.id)}?record=meeting`} />} />
      <Route path="members/:id/state" element={<Moved to={(p) => `/members/${enc(p.id)}?tab=state`} />} />
      <Route path="members/:id/slack" element={<Moved to={(p) => `/review?member=${enc(p.id)}&source=slack`} />} />
      <Route path="members/:id/judgment" element={<Moved to={(p) => `/members/${enc(p.id)}?tab=know`} />} />
      <Route path="practice" element={<Moved to={() => "/accuracy"} />} />
      <Route path="practice/:rid" element={<LegacyRehearsalRedirect />} />
      <Route path="work/plan" element={<Moved to={() => "/work?tab=plan"} />} />
      <Route path="work/bundle" element={<Moved to={() => "/work?tab=plan"} />} />
      <Route path="settings/signals" element={<Moved to={() => "/settings/criteria"} />} />
      <Route path="settings/weights" element={<Moved to={() => "/settings/criteria"} />} />
      <Route path="settings/holidays" element={<Moved to={() => "/work?tab=time"} />} />
      <Route path="connections" element={<Moved to={() => "/settings"} keepSearch />} />
      <Route path="*" element={<NotFoundPage />} />
    </Route>,
  );
}

/** 단독판 문서의 <html lang> 을 화면 언어에 맞춘다(Witems 에서는 셸이 문서 주인이라 하지 않는다). */
function DocumentLang() {
  const lang = useLang();
  useEffect(() => { document.documentElement.lang = lang; }, [lang]);
  return null;
}

/** 단독판: 페이지가 살아 있는 동안 라우터 하나(브라우저 주소). */
export function App() {
  const [router] = useState(() => createBrowserRouter(appRoutes(<AppShell />)));
  return (
    <AppProviders>
      <DocumentLang />
      <RouterProvider router={router} />
    </AppProviders>
  );
}
