import { useState } from "react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  getSuggestedSlackPeople, putSlackPeopleSettings, searchSlackPeople, slackKeys, slackPeopleReads, slackPeopleStores,
  type SlackPerson, type SlackPersonView, type SlackSuggestion,
} from "@/src/shared/api/slack";
import { useDemo } from "@/src/shared/api/demo";
import { Button, EmptyState, List, ListRow, TextField } from "@forgen-team/ui";
import { t as tNow, useT } from "@/src/shared/i18n";
import { SaveError } from "@/src/shared/ui/SaveError";
import { SlackFetchNow } from "../settings/SlackFetchNow";

/**
 * 팀원 추가 창(줄마다 [추가])·직접 적기·정보 고치기(줄을 눌러 고름)의 "슬랙 사용자 검색".
 * 검색어가 있으면 이름·표시명·이메일로 찾은 사람(이름순, 이미 팀원이면 그 팀원 화면으로),
 * 없으면 기본 추천 — 최근 90일 서로 부른 횟수 순(이미 팀원 제외). 이 횟수는 여기에만 보인다
 * (팀원 화면·오늘·셸 카드·내보내기에는 없음 — principles.TestSuggestionCountsStayOnSuggestions).
 * 스위치 "슬랙 사람 목록·호출 횟수"가 꺼져 있으면 팀원 추가(offerSwitch)에서만 한 번 켜자고 안내한다 — 읽는 것·저장하는 것
 * 두 줄과 [켜기]. 켜면 서버가 바로 한 번 가져오기를 요청하고, 그 진행 상태(SlackFetchNow)를 보이다 끝나면 검색이 채워진다. 어느 경우든 아래 칸에 직접 입력할 수 있다.
 */
export function SlackPersonPicker({ selectedId = "", onPick, add, offerSwitch = false }: {
  selectedId?: string;
  /** 줄을 누르면 고름(정보 고치기·직접 적기 폼) */
  onPick?: (person: SlackPerson) => void;
  /** 팀원 추가 창: 줄마다 [추가] 버튼(누르면 바로 팀원을 만든다). 주면 줄 누르기(onPick) 대신 이것을 쓴다 */
  add?: AddAction;
  /** 꺼져 있을 때 켜기 안내(팀원 추가). 정보 고치기는 안내 없이 숨김 */
  offerSwitch?: boolean;
}) {
  const t = useT();
  const [q, setQ] = useState("");
  const query = q.trim();
  const suggested = useQuery({ queryKey: slackKeys.suggested, queryFn: getSuggestedSlackPeople, retry: false });
  const demo = useDemo();
  if (!suggested.isSuccess) { return null; }
  if (!suggested.data.enabled) {
    if (!offerSwitch) { return null; }
    // 예시 팀: [켜기]는 서버가 막는다(DemoGuard, PUT /v1/slack/people/settings) — 버튼 대신 직접 적기로 가라는 한 줄.
    return demo ? <p className="text-sm text-fg-secondary">{t("members.slack.example_off")}</p> : <SwitchOffer />;
  }
  if (suggested.data.syncedAt === null) {
    // 막 켰으면 서버가 이미 한 번 요청해 두었다 — 진행 상태를 보이고, 끝나면 목록이 채워진다.
    return offerSwitch ? <SlackFetchNow /> : null;
  }
  const choose: Choose = { selectedId, onPick, add };
  return (
    <div className="flex flex-col gap-2">
      <TextField label={t("members.slack.search")} placeholder={t("members.slack.search_example")} value={q}
        onValueChange={({ value }) => setQ(value)}
        // 폼 안의 검색칸: Enter 가 팀원 추가(제출)로 가지 않게
        inputProps={{ type: "search", maxLength: 60, onKeyDown: (e) => { if (e.key === "Enter") { e.preventDefault(); } } }} />
      {query
        ? <SearchResults query={query} choose={choose} />
        : <Suggestions people={suggested.data.people} choose={choose} />}
      {offerSwitch ? <SlackFetchNow /> : null}
    </div>
  );
}

/** 팀원 추가 창의 줄 끝 [추가]: 누르면 onAdd, 원칙 확인 전이거나 만드는 중이면 막힘(만드는 그 줄은 loading). */
export interface AddAction {
  onAdd: (person: SlackPerson) => void;
  disabled: boolean;
  /** 지금 만드는 사람의 슬랙 ID */
  busyId: string | null;
}

interface Choose {
  selectedId: string;
  onPick?: (person: SlackPerson) => void;
  add?: AddAction;
}

/** 줄 동작: 추가 창이면 끝에 [추가], 아니면 줄 누르기로 고름. */
function rowAction(p: SlackPerson, { selectedId, onPick, add }: Choose, label: string) {
  if (add) {
    return {
      trailing: (
        <Button variant="primary" size="sm" aria-label={label} disabled={add.disabled || (add.busyId !== null && add.busyId !== p.id)}
          loading={add.busyId === p.id} onClick={() => add.onAdd(p)}>{tNow("members.add.add")}</Button>
      ),
    };
  }
  return { selected: p.id === selectedId, onClick: () => onPick?.(p) };
}

function Avatar({ person }: { person: SlackPerson }) {
  const [broken, setBroken] = useState(false);
  if (!person.imageUrl || broken) { return null; }
  return <img src={person.imageUrl} alt="" width={32} height={32} loading="lazy" referrerPolicy="no-referrer"
    className="h-8 w-8 rounded-full" onError={() => setBroken(true)} />;
}

function title(person: SlackPerson): string {
  return person.displayName ? `${person.name} (${person.displayName})` : person.name;
}

/** 서로 부른 횟수 — 0 은 뺀다. */
function countsText(s: SlackSuggestion): string {
  return [
    s.mentionedByMe ? tNow("members.slack.i_called", { count: s.mentionedByMe }) : null,
    s.mentionedMe ? tNow("members.slack.called_me", { count: s.mentionedMe }) : null,
  ].filter(Boolean).join(" · ");
}

function Suggestions({ people, choose }: { people: SlackSuggestion[]; choose: Choose }) {
  const t = useT();
  if (people.length === 0) { return null; }
  return (
    <List aria-label={t("members.slack.suggested")}>
      {people.map((p) => (
        <ListRow key={p.id} title={title(p)} meta={[p.title, countsText(p)].filter(Boolean).join(" · ")}
          leading={<Avatar person={p} />} {...rowAction(p, choose, t("members.add.add_of", { name: p.name }))} />
      ))}
    </List>
  );
}

function SearchResults({ query, choose }: { query: string; choose: Choose }) {
  const t = useT();
  const found = useQuery({ queryKey: slackKeys.people(query), queryFn: () => searchSlackPeople(query), retry: false, placeholderData: keepPreviousData });
  if (found.isPending) { return null; }
  if (found.isError) { return <EmptyState title={t("members.slack.search_failed")} />; }
  if (found.data.people.length === 0) { return <EmptyState title={t("members.slack.search_empty")} />; }
  return (
    <List aria-label={t("members.slack.found")}>
      {found.data.people.map((p: SlackPersonView) => (
        <ListRow key={p.id} title={title(p)} meta={[p.title, p.email].filter(Boolean).join(" · ")} leading={<Avatar person={p} />}
          {...(p.memberId
            ? { href: `/members/${encodeURIComponent(p.memberId)}`, badge: { label: t("members.slack.already_member") }, selected: p.id === choose.selectedId }
            : rowAction(p, choose, t("members.add.add_of", { name: p.name })))} />
      ))}
    </List>
  );
}

/** 스위치를 켜자는 안내: 제목·설명(선택 기능이고 꺼져 있음) + 읽는 것·저장하는 것 두 줄 + [켜기]. 켜면 다음 수집 때 목록을 받는다. */
function SwitchOffer() {
  const t = useT();
  const queryClient = useQueryClient();
  const turnOn = useMutation({
    mutationFn: () => putSlackPeopleSettings(true),
    onSuccess: async () => { await queryClient.invalidateQueries({ queryKey: ["slack"] }); },
  });
  return (
    <div role="group" aria-label={t("members.slack.switch")} className="flex flex-col gap-2 border border-line p-3 text-sm">
      <p className="font-medium text-fg">{t("members.slack.offer_title")}</p>
      <p className="text-fg-secondary">{t("members.slack.offer_desc")}</p>
      <p className="text-fg-secondary">{slackPeopleReads()}</p>
      <p className="text-fg-secondary">{slackPeopleStores()}</p>
      <Button variant="secondary" size="sm" className="self-start" loading={turnOn.isPending} onClick={() => turnOn.mutate()}>{t("members.slack.turn_on")}</Button>
      <SaveError error={turnOn.error} />
    </div>
  );
}
