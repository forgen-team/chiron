import { deepActiveElement } from "@wooo-jin/ui";

const ROW_MAIN = ".fg-row__main";
const WAIT_MS = 10_000;

/**
 * 목록 행이 보관·삭제로 빠질 때 포커스가 문서 맨 위(body)로 떨어지지 않게(31 G7): 행이 실제로 빠지면
 * 다음 행 → 이전 행 → 목록 머리(화면 제목 h1, 없으면 main — 셸 안이면 셸 틀의 것) 순서로 옮긴다. 그 행의 ⋯ 를 누르기 전(행이 아직 있을 때) 이웃을 잡아 두고,
 * 돌려준 arm() 을 숨기는 때에 부른다(삭제는 확인 창 뒤). 그때 포커스가 이미 다른 살아 있는 곳(토스트·사용자가 옮긴 자리)에 있으면 건드리지 않는다.
 */
export function prepareFocusAfterRemoval(row: Element | null): () => void {
  if (!row?.isConnected) { return () => undefined; }
  const root = row.getRootNode() as Document | ShadowRoot;
  const next = row.nextElementSibling;
  const prev = row.previousElementSibling;
  const lost = () => {
    const a = deepActiveElement();
    return !a || !a.isConnected || a === a.ownerDocument.body || a === a.ownerDocument.documentElement;
  };
  const move = () => {
    if (!lost()) { return; }
    const sibling = [next, prev].map((li) => (li?.isConnected ? li.querySelector<HTMLElement>(ROW_MAIN) : null)).find((el) => el);
    if (sibling) { sibling.focus(); return; }
    // 목록 머리: 앱 안(셸이면 Shadow root)에 h1 이 없으면 셸 틀(바깥 문서)의 h1, 그다음 main.
    // 숨은 h1(폰 머리 등)은 focus() 가 먹지 않으므로 실제로 포커스가 갔는지 보고 다음 후보로 넘어간다.
    const doc = row.ownerDocument;
    const scopes = root === doc ? [doc] : [root, doc];
    const heads = ["h1", "main"].flatMap((sel) => scopes.flatMap((s) => Array.from(s.querySelectorAll<HTMLElement>(sel))));
    heads.some((head) => focusHead(head));
  };
  return () => {
    if (!row.isConnected) { move(); return; }
    const observer = new MutationObserver(() => {
      if (row.isConnected) { return; }
      stop();
      move();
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
