import { deepActiveElement } from "@forgen-team/ui";

const ROW_MAIN = ".fg-row__main";
// 행 본문이 누를 수 없는 줄(div)이면 행 안의 첫 조작 요소(⋯·행 버튼)로 간다.
const FOCUSABLE = "a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex='-1'])";
// 확인 창(삭제·지우기)을 거치는 동안에도 기다린다. 취소해서 행이 남으면 이 시간 뒤 그냥 그만둔다.
const WAIT_MS = 60_000;

/**
 * 목록 행이 보관·삭제로 빠질 때 포커스가 문서 맨 위(body)로 떨어지지 않게(31 G7): 행이 실제로 빠지면
 * 다음 행 → 이전 행 → 목록 머리(화면 제목 h1, 없으면 main — 셸 안이면 셸 틀의 것) 순서로 옮긴다. 그 행의 ⋯ 를 누르기 전(행이 아직 있을 때) 이웃을 잡아 두고,
 * 돌려준 arm() 을 숨기는 때에 부른다(삭제는 확인 창 뒤). 그때 포커스가 이미 다른 살아 있는 곳(토스트·사용자가 옮긴 자리)에 있으면 건드리지 않는다.
 */
export function prepareFocusAfterRemoval(row: Element | null, part?: Element | null): () => void {
  if (!row?.isConnected) { return () => undefined; }
  const root = row.getRootNode() as Document | ShadowRoot;
  // 바로 옆이 행이 아닌 줄(오류 줄 등)이면 건너뛰고 가장 가까운 행을 잡는다.
  const next = nearestRow(row, "nextElementSibling");
  const prev = nearestRow(row, "previousElementSibling");
  const lost = () => {
    const a = deepActiveElement();
    return !a || !a.isConnected || a === a.ownerDocument.body || a === a.ownerDocument.documentElement;
  };
  const move = () => {
    if (!lost()) { return; }
    if ([next, prev].some((li) => focusInRow(li))) { return; }
    // 목록 머리: 앱 안(셸이면 Shadow root)에 h1 이 없으면 셸 틀(바깥 문서)의 h1, 그다음 main.
    // 숨은 h1(폰 머리 등)은 focus() 가 먹지 않으므로 실제로 포커스가 갔는지 보고 다음 후보로 넘어간다.
    const doc = row.ownerDocument;
    const scopes = root === doc ? [doc] : [root, doc];
    const heads = ["h1", "main"].flatMap((sel) => scopes.flatMap((s) => Array.from(s.querySelectorAll<HTMLElement>(sel))));
    heads.some((head) => focusHead(head));
  };
  // 행은 남고 그 안의 조작 자리(part: ⋯ 메뉴 등)만 사라지면(문장 줄의 신호를 넘김) 같은 행의 남은 조작 요소로, 없으면 이웃 행·머리로.
  const partGone = () => !!part && !part.isConnected;
  const stay = () => { if (lost() && !focusInRow(row)) { move(); } };
  return () => {
    if (!row.isConnected) { move(); return; }
    if (partGone()) { stay(); return; }
    const observer = new MutationObserver(() => {
      if (!row.isConnected) { stop(); move(); return; }
      if (partGone()) { stop(); stay(); }
    });
    const timer = window.setTimeout(() => stop(), WAIT_MS);
    const stop = () => { observer.disconnect(); window.clearTimeout(timer); };
    observer.observe(root, { childList: true, subtree: true });
  };
}

/** 머리(h1·main)에 포커스를 준다. tabindex 가 없으면 -1 을 붙이고, 포커스가 실제로 가지 않으면(숨은 요소) 붙인 것을 되돌린다. */
function focusHead(head: HTMLElement): boolean {
  const added = !head.hasAttribute("tabindex");
  if (added) { head.setAttribute("tabindex", "-1"); }
  head.focus({ preventScroll: true });
  const root = head.getRootNode() as Document | ShadowRoot;
  if (root.activeElement === head) { return true; }
  if (added) { head.removeAttribute("tabindex"); }
  return false;
}

/** 행 본문(누를 수 있으면) → 행 안의 첫 조작 요소 순서로, 실제로 포커스가 간 것이 있으면 true. */
function focusInRow(li: Element | null): boolean {
  if (!li?.isConnected) { return false; }
  const main = li.querySelector<HTMLElement>(ROW_MAIN);
  const targets = [...(main ? [main] : []), ...Array.from(li.querySelectorAll<HTMLElement>(FOCUSABLE))];
  return targets.some((el) => {
    el.focus();
    return (el.getRootNode() as Document | ShadowRoot).activeElement === el;
  });
}

function nearestRow(row: Element, dir: "nextElementSibling" | "previousElementSibling"): Element | null {
  for (let el = row[dir]; el; el = el[dir]) {
    if (el.querySelector(ROW_MAIN)) { return el; }
  }
  return null;
}

/**
 * 행 안의 버튼(⋯ 메뉴 자리·[빼기] 같은 행 버튼)에서 바로 시작: 그 행(li)의 이웃을 잡고 곧바로 지켜본다.
 * 행이 곧(확인 창을 거쳐도 WAIT_MS 안에) 빠지면 포커스를 옮긴다. 행은 남고 from 만 사라지면 같은 행의 남은 조작 요소로,
 * 둘 다 남으면 아무것도 하지 않는다.
 */
export function armFocusAfterRemoval(from: Element | null): void {
  prepareFocusAfterRemoval(from?.closest("li") ?? null, from)();
}
