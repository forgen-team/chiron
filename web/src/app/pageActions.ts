/**
 * 화면별 페이지 동작. 순서 = setActions 순서, 폰은 아이콘 있는 첫 동작 하나만 밖에(가장 잦은 동작을 첫째로).
 * - `to` 가 있으면 앱 안 주소로의 이동(시트·패널은 주소의 검색값으로 열린다 — ?record=1, ?edit=1, ?new=1 …).
 * - `to` 가 없으면 실행 동작: 화면이 usePageActionHandlers 로 핸들러를 넘겨야 보인다(확인 창·되돌리기 토스트 — 주소에 두지 않는다).
 * '설정'은 여기 넣지 않는다 — 셸·단독판 머리가 설정 화면이 아닐 때 "chiron 설정"을 붙인다.
 * Witems 는 이 목록을 ctx.setActions 로 넘기고(WitemsShell), 단독판은 화면 머리줄(PageHeader)이 같은 목록을 그린다.
 */
import { getLang, tIn, type Lang, type MessageKey } from "@/src/shared/i18n";

export interface PageAction {
  id: string;
  label: string;
  /** lucide 아이콘 이름(kebab-case, 셸용) */
  icon?: string;
  /** 앱 안 주소. 없으면 실행 동작(핸들러가 있어야 보인다) */
  to?: string;
  danger?: boolean;
  /** 늘 ⋯ 안에 둔다(셸 계약 kind "more") — 드문 동작 */
  more?: boolean;
}

/** 셸·단독판 머리에 붙는 앱 설정 이름("○○ 설정") — 지금 언어. */
export function settingsLabel(lang: Lang = getLang()): string {
  return tIn(lang, "app.settings");
}

const MEMBER_PATH = /^\/members\/([^/]+)$/;
const MEETING_PATH = /^\/members\/([^/]+)\/meetings\/([^/]+)$/;
const PRACTICE_PATH = /^\/members\/([^/]+)\/practice\/([^/]+)$/;
const ACTION_PATH = /^\/members\/([^/]+)\/actions\/([^/]+)$/;
const SUMMARY_PATH = /^\/members\/([^/]+)\/summary$/;

/** /members/:id 의 id (없으면 null). */
export function memberIdFrom(pathname: string): string | null {
  const match = MEMBER_PATH.exec(pathname);
  return match ? decodeURIComponent(match[1]) : null;
}

/** /members/:id 아래 모든 화면(상세·면담·연습·조치·요약)의 팀원 id — 셸 제목·최근 팀원에 쓴다. */
export function memberIdIn(pathname: string): string | null {
  const match = /^\/members\/([^/]+)/.exec(pathname);
  return match ? decodeURIComponent(match[1]) : null;
}

/** /members/:id/practice/:rid 의 연습 id (없으면 null). */
export function rehearsalIdFrom(pathname: string): string | null {
  const match = PRACTICE_PATH.exec(pathname);
  return match ? decodeURIComponent(match[2]) : null;
}

/** /members/:id/meetings/:mid 의 면담 id (없으면 null). */
export function meetingIdFrom(pathname: string): string | null {
  const match = MEETING_PATH.exec(pathname);
  return match ? decodeURIComponent(match[2]) : null;
}

/** 지금 검색값에 key=value 를 얹은 주소(같은 화면의 시트·패널을 연다). drop 은 함께 지울 키. */
export function withParam(pathname: string, search: string, key: string, value = "1", drop: string[] = []): string {
  const params = new URLSearchParams(search);
  for (const k of drop) { params.delete(k); }
  params.set(key, value);
  return `${pathname}?${params.toString()}`;
}

/** 열려 있던 시트·패널 키 — 다른 시트를 열 때 함께 닫는다. */
const OVERLAY_KEYS = ["record", "member", "axis", "judgment", "feedback", "edit", "new", "pick", "print", "item", "finish"];

/** 지금 언어의 동작 목록(라벨). */
export function pageActionsFor(pathname: string, search = "", lang: Lang = getLang()): PageAction[] {
  const t = (key: MessageKey) => tIn(lang, key);
  if (pathname === "/") {
    return [{ id: "record", label: t("app.action.record"), icon: "pencil", to: withParam(pathname, search, "record", "1", OVERLAY_KEYS) }];
  }
  if (pathname === "/members") {
    return [{ id: "member-add", label: t("app.action.member_add"), icon: "plus", to: withParam(pathname, search, "new", "1", OVERLAY_KEYS) }];
  }
  const member = memberIdFrom(pathname);
  if (member !== null) {
    return [
      { id: "record", label: t("app.action.record"), icon: "pencil", to: withParam(pathname, search, "record", "1", OVERLAY_KEYS) },
      // 다음 면담(준비 중인 면담 = status planned)을 연다 — 없으면 새로 만들고 준비 단계(/meetings/next 가 옮긴다).
      { id: "meeting", label: t("app.action.meeting"), icon: "notebook-pen", to: `/members/${encodeURIComponent(member)}/meetings/next` },
      // 정보 고치기·내보내기·함께 일하지 않게 됨은 드문 동작 — 늘 ⋯ 안(kind "more").
      { id: "member-edit", label: t("app.action.member_edit"), icon: "pencil-line", to: withParam(pathname, search, "edit", "1", OVERLAY_KEYS), more: true },
      // 내보내기는 경고 문구가 있는 데이터 화면에서 이 팀원을 골라 둔 채로 연다.
      { id: "member-export", label: t("app.action.member_export"), icon: "download", to: `/settings/data?member=${encodeURIComponent(member)}`, more: true },
      // 되돌릴 수 있는 동작 — 바로 실행 + 토스트 [되돌리기].
      { id: "member-archive", label: t("app.action.member_archive"), icon: "user-minus", more: true },
      { id: "member-delete", label: t("app.action.member_delete"), icon: "trash-2", danger: true },
    ];
  }
  if (MEETING_PATH.test(pathname)) {
    return [
      { id: "meeting-print", label: t("app.action.meeting_print"), icon: "printer", to: withParam(pathname, search, "print", "1", ["pick"]) },
      { id: "meeting-delete", label: t("app.action.meeting_delete"), icon: "trash-2", danger: true },
    ];
  }
  if (PRACTICE_PATH.test(pathname)) {
    return [{ id: "practice-delete", label: t("app.action.practice_delete"), icon: "trash-2", danger: true }];
  }
  if (ACTION_PATH.test(pathname)) {
    return [
      { id: "action-end", label: t("app.action.action_end"), icon: "check" },
      { id: "action-delete", label: t("app.action.action_delete"), icon: "trash-2", danger: true },
    ];
  }
  if (SUMMARY_PATH.test(pathname)) {
    return [{ id: "summary-print", label: t("app.action.summary_print"), icon: "printer" }];
  }
  if (pathname === "/work") {
    return [
      { id: "work-new", label: t("app.action.work_new"), icon: "plus", to: withParam(pathname, search, "new", "1", OVERLAY_KEYS) },
      // 배분 섹션 아래 화면: 출시한 기능의 CX 피드백.
      { id: "cx-board", label: t("app.action.cx_board"), icon: "message-square", to: "/work/feedback" },
    ];
  }
  if (pathname === "/work/feedback") {
    // AI 후보 뽑기(가명 처리 → AI) — 실행 동작, CX 가 켜져 있을 때만 화면이 핸들러를 넘긴다.
    return [{ id: "cx-suggest", label: t("app.action.cx_suggest"), icon: "sparkles" }];
  }
  if (pathname === "/settings/questions") {
    return [{ id: "question-add", label: t("app.action.question_add"), icon: "plus", to: withParam(pathname, search, "new", "1") }];
  }
  if (pathname === "/settings/data") {
    return [{ id: "data-reset", label: t("app.action.data_reset"), icon: "trash-2", danger: true }];
  }
  return [];
}

/** 설정 화면(허브·하위)에서는 "chiron 설정"을 붙이지 않는다(지금 그 화면으로 가는 동작). */
export function onSettingsScreen(pathname: string): boolean {
  return pathname === "/settings" || pathname.startsWith("/settings/");
}
