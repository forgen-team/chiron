import { useNoPageActions } from "@/src/app/pageActionsContext";
import { useT } from "@/src/shared/i18n";
import { Page } from "@/src/shared/ui/Page";
import { RouterLink } from "@/src/shared/ui/RouterLink";

export { MembersPage } from "./members/MembersPage";
export { MemberDetailPage } from "./members/MemberDetailPage";
export { WorkPage } from "./work/WorkPage";
export { MeetingPage } from "./meetings/MeetingPage";
export { PseudonymsPage } from "./settings/PseudonymsPage";
export { DataPage } from "./settings/DataPage";
export { TodayPage } from "./today/TodayPage";
export { RehearsalPage } from "./practice/RehearsalPage";
export { SettingsPage } from "./settings/SettingsPage";

export function NotFoundPage() {
  useNoPageActions();
  const t = useT();
  return (
    <Page title={t("today.not_found")} kind="read">
      {/* 제목은 화면 제목(h1) 하나 — 키트 StatusScreen 은 자기 제목("Not found")을 또 그려 두 번 나왔다(r4 B3-6) */}
      <div className="fg-state fg-state--screen">
        <p className="fg-state__desc">{t("today.not_found_hint")}</p>
        <div className="fg-state__action"><RouterLink href="/" className="fg-link">{t("today.go_today")}</RouterLink></div>
      </div>
    </Page>
  );
}
