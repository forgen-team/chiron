import { List, ListRow, Section } from "@forgen-team/ui";
import { useT, type MessageKey } from "@/src/shared/i18n";
import { Page } from "@/src/shared/ui/Page";
import { ConnectionSources, OPEN_MARK } from "./Connections";

/** chiron 설정 하위 화면 7개(+ CX 피드백, + 캘린더 연결, 019). 제목은 각 화면 제목(app/titles.ts)과 같은 키, 한 줄은 무엇을 하는 곳인지. */
export const SETTINGS_LINKS: ReadonlyArray<{ to: string; title: MessageKey; meta: MessageKey }> = [
  { to: "/settings/questions", title: "app.title.questions", meta: "settings.hub.questions_meta" },
  { to: "/settings/criteria", title: "app.title.criteria", meta: "settings.hub.criteria_meta" },
  { to: "/settings/pseudonyms", title: "app.title.pseudonyms", meta: "settings.hub.pseudonyms_meta" },
  { to: "/settings/slack", title: "app.title.slack", meta: "settings.hub.slack_meta" },
  { to: "/settings/cx", title: "app.title.cx", meta: "settings.hub.cx_meta" },
  { to: "/settings/calendar", title: "app.title.calendar", meta: "settings.hub.calendar_meta" },
  { to: "/settings/data", title: "app.title.data", meta: "settings.hub.data_meta" },
];

/** 구역 메뉴에서 빠진 화면(v5: 구역은 이번 주·1:1·설정 셋) — 주소는 그대로, 여기서 찾아 들어간다. */
export const MORE_LINKS: ReadonlyArray<{ to: string; title: MessageKey; meta: MessageKey }> = [
  { to: "/members", title: "app.nav.members", meta: "settings.more.members_meta" },
  { to: "/work", title: "app.nav.work", meta: "settings.more.work_meta" },
  { to: "/review", title: "app.review", meta: "settings.more.review_meta" },
  { to: "/reflect", title: "app.title.reflect", meta: "settings.more.reflect_meta" },
  { to: "/accuracy", title: "app.title.accuracy", meta: "settings.more.accuracy_meta" },
];

/** 연결 허브: 출처 줄(Slack·GitHub·Jira·Calendar·Figma/Notion) + 읽는 범위 · 설정 하위 화면 7행 · 더 보기(구역 메뉴에 없는 화면) 5행. */
export function SettingsPage() {
  const t = useT();
  return (
    <Page title={t("app.nav.settings")} kind="read">
      <ConnectionSources />
      <Section variant="card" aria-label={t("settings.hub.label")}>
        <List>
          {SETTINGS_LINKS.map((link) => <ListRow key={link.to} href={link.to} title={t(link.title)} meta={t(link.meta)} trailing={OPEN_MARK} />)}
        </List>
      </Section>
      <Section variant="card" title={t("settings.more.title")}>
        <List>
          {MORE_LINKS.map((link) => <ListRow key={link.to} href={link.to} title={t(link.title)} meta={t(link.meta)} trailing={OPEN_MARK} />)}
        </List>
      </Section>
    </Page>
  );
}
