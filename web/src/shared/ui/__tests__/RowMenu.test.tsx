import { Fragment, useState } from "react";
import { MemoryRouter } from "react-router-dom";
import { AppProviders } from "@/src/app/App";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { List, ListRow } from "@forgen-team/ui";
import { RowMenu } from "../RowMenu";

// 31 G6·G7: ⋯ 에서 행을 빼는 항목(leaves)을 고르면 포커스가 body 로 떨어지지 않고 다음 행 → 이전 행 → 목록 머리로 간다.
function Rows({ initial, withErrorLine = false }: { initial: string[]; withErrorLine?: boolean }) {
  const [rows, setRows] = useState(initial);
  const [renamed, setRenamed] = useState("");
  return (
    <main>
      <h1>Things</h1>
      <List aria-label="things">
        {rows.map((r) => (
          <Fragment key={r}>
            <ListRow title={r === renamed ? `${r}!` : r} href={`/x/${r}`}
              trailing={<RowMenu label={`More for ${r}`} items={[
                { key: "rename", label: "Rename", onSelect: () => setRenamed(r) },
                { key: "remove", label: "Remove", leaves: true, onSelect: () => setTimeout(() => setRows((xs) => xs.filter((x) => x !== r)), 5) },
              ]} />} />
            {withErrorLine && r === "a" ? <li key={`${r}-err`}>could not save</li> : null}
          </Fragment>
        ))}
      </List>
    </main>
  );
}

/** 누를 수 없는 행(본문이 div) — 넘기면 행이 빠진다. keepRow 면 행은 남고 ⋯ 자리만 사라진다(문장 줄의 신호). */
function PlainRows({ initial, keepRow = false }: { initial: string[]; keepRow?: boolean }) {
  const [rows, setRows] = useState(initial);
  const [done, setDone] = useState<string[]>([]);
  const drop = (r: string) => setTimeout(() => (keepRow ? setDone((xs) => [...xs, r]) : setRows((xs) => xs.filter((x) => x !== r))), 5);
  return (
    <main>
      <h1>Signals</h1>
      <List aria-label="signals">
        {rows.map((r) => (
          <ListRow key={r} title={r}
            trailing={(
              <>
                <button type="button">Prep {r}</button>
                {done.includes(r) ? null : <RowMenu label={`More for ${r}`} items={[{ key: "skip", label: "Skip", leaves: true, onSelect: () => drop(r) }]} />}
              </>
            )} />
        ))}
      </List>
    </main>
  );
}

const renderRows = (ui: React.ReactElement) => render(<MemoryRouter><AppProviders>{ui}</AppProviders></MemoryRouter>);

async function pick(row: string, item: string) {
  const more = screen.getByRole("button", { name: `More for ${row}` });
  more.focus();
  fireEvent.click(more);
  fireEvent.click(within(await screen.findByRole("menu", { name: `More for ${row}` })).getByRole("menuitem", { name: item }));
}

describe("RowMenu", () => {
  it("moves focus to the next row when a leaving item takes the row away", async () => {
    renderRows(<Rows initial={["a", "b", "c"]} />);
    await pick("b", "Remove");
    await waitFor(() => expect(screen.getByRole("link", { name: /^c/ })).toHaveFocus());
  });

  it("skips a non-row line (an error line) next to the row", async () => {
    renderRows(<Rows initial={["a", "b"]} withErrorLine />);
    await pick("a", "Remove");
    await waitFor(() => expect(screen.getByRole("link", { name: /^b/ })).toHaveFocus());
  });

  it("goes to the previous row, then to the list head when nothing is left", async () => {
    renderRows(<Rows initial={["a"]} />);
    await pick("a", "Remove");
    await waitFor(() => expect(screen.getByRole("heading", { name: "Things" })).toHaveFocus());
  });

  it("lands on the next row's first control when the row itself cannot take focus", async () => {
    renderRows(<PlainRows initial={["a", "b"]} />);
    await pick("a", "Skip");
    await waitFor(() => expect(screen.getByRole("button", { name: "Prep b" })).toHaveFocus());
  });

  it("stays in the same row when only the menu goes away and the row is kept", async () => {
    renderRows(<PlainRows initial={["a", "b"]} keepRow />);
    await pick("a", "Skip");
    await waitFor(() => expect(screen.queryByRole("button", { name: "More for a" })).toBeNull());
    await waitFor(() => expect(screen.getByRole("button", { name: "Prep a" })).toHaveFocus());
  });

  it("leaves focus alone for items that keep the row", async () => {
    renderRows(<Rows initial={["a", "b"]} />);
    await pick("a", "Rename");
    await screen.findByRole("link", { name: /^a!/ });
    // 행이 남았으니 다음 행·목록 머리로 옮기지 않는다(포커스는 메뉴 쪽이 정한다).
    await new Promise((r) => setTimeout(r, 20));
    expect(screen.getByRole("link", { name: /^b/ })).not.toHaveFocus();
    expect(screen.getByRole("heading", { name: "Things" })).not.toHaveFocus();
  });
});
