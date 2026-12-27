import { afterEach, describe, expect, it } from "vitest";
import { deepActiveElement } from "@forgen-team/ui";
import { prepareFocusAfterRemoval } from "../focusAfterRemoval";

/** Witems 셸 모양: 셸 틀(바깥 문서)에 h1·main, 앱은 main 안 Shadow root 에 목록만(앱은 h1 을 그리지 않는다). */
function shellWithOneRow({ hiddenHeadFirst = false, withH1 = true } = {}) {
  document.body.innerHTML = `${hiddenHeadFirst ? '<h1 id="hidden-head">Members</h1>' : ""}${withH1 ? '<h1 id="head">Members</h1>' : ""}<main id="main"><div id="host"></div></main>`;
  if (hiddenHeadFirst) {
    // 숨은 요소처럼 focus() 가 아무것도 하지 않게 한다(jsdom 은 display:none 이어도 포커스를 준다).
    document.getElementById("hidden-head")!.focus = () => undefined;
  }
  const shadow = document.getElementById("host")!.attachShadow({ mode: "open" });
  shadow.innerHTML = '<section aria-label="Members"><ul><li><a class="fg-row__main" href="/members/a">Alex</a></li></ul></section>';
  const li = shadow.querySelector("li")!;
  shadow.querySelector<HTMLElement>(".fg-row__main")!.focus();
  return { shadow, li };
}

async function removeAndSettle(li: Element) {
  li.remove();
  await new Promise((r) => setTimeout(r, 0));
}

afterEach(() => { document.body.innerHTML = ""; });

describe("prepareFocusAfterRemoval in the Witems shell (app in a shadow root, h1 in the shell frame)", () => {
  it("moves focus to the shell's h1 when the only row leaves", async () => {
    const { li } = shellWithOneRow();
    expect(deepActiveElement()?.textContent).toBe("Alex");
    prepareFocusAfterRemoval(li)();
    await removeAndSettle(li);
    const head = document.getElementById("head")!;
    expect(document.activeElement).toBe(head);
    expect(head.getAttribute("tabindex")).toBe("-1");
  });

  it("skips a heading that cannot take focus and leaves no tabindex on it", async () => {
    const { li } = shellWithOneRow({ hiddenHeadFirst: true });
    prepareFocusAfterRemoval(li)();
    await removeAndSettle(li);
    expect(document.activeElement).toBe(document.getElementById("head"));
    expect(document.getElementById("hidden-head")!.hasAttribute("tabindex")).toBe(false);
  });

  it("falls back to main when there is no h1", async () => {
    const { li } = shellWithOneRow({ withH1: false });
    prepareFocusAfterRemoval(li)();
    await removeAndSettle(li);
    expect(document.activeElement).toBe(document.getElementById("main"));
  });
});
