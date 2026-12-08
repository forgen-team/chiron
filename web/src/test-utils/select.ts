import { within } from "@testing-library/react";

/**
 * SEED Select 는 닫혀 있어도 모든 Select 의 option 을 DOM 에 그리고, 같은 레이블을 숨은 native select·listbox 에도 붙인다.
 * 그래서 화면 전체에서 option 을 찾으면 다른 Select 의 것까지 잡힌다. 이 combobox 가 여는 listbox 안으로 범위를 좁힌다.
 */
export function selectListbox(combobox: HTMLElement): HTMLElement {
  const id = combobox.getAttribute("aria-controls");
  const listbox = id ? document.getElementById(id) : null;
  if (!listbox) { throw new Error(`listbox not found for combobox (aria-controls=${id ?? "none"})`); }
  return listbox;
}

export function selectOptions(combobox: HTMLElement) {
  return within(selectListbox(combobox)).getAllByRole("option");
}
