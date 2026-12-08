import { useQuery } from "@tanstack/react-query";
import { getSignalSettings, getWeights, tuningKeys, type Preset } from "@/src/shared/api/state";
import { listMembers, teamKeys } from "@/src/shared/api/team";
import { useT } from "@/src/shared/i18n";
import { Page } from "@/src/shared/ui/Page";
import { OverrideSection, OverrideSheet } from "./criteria/OverrideSection";
import { ReflectSection } from "./criteria/ReflectSection";
import { useEditParam } from "./criteria/shared";
import { LinkSection, LinkSheet, PreviewSection, PresetSheet, RuleSheet, SignalSection } from "./criteria/SignalSections";
import { AxisSection, AxisSheet, GradeSection, RecencySection } from "./criteria/WeightSections";

const PRESET_KEYS: Preset[] = ["sensitive", "normal", "insensitive"];

/**
 * 설정 › 판단 기준: 옛 신호 민감도·축 가중치를 한 화면 섹션으로 —
 * 신호 · 팀원별 덮어쓰기 · 근거 무게 · 성향 중요도 · 상태 체크 최근성 · 가설 다시 보기 · 배분 연결 · 신호 미리 보기.
 * 값 바꾸기는 시트(`?edit=preset:<p>|rule:<key>|axis:<key>|link|override`)에서 사유와 함께 저장하고, 서버가 조절 기록에 남긴다.
 */
export function CriteriaPage() {
  const signals = useQuery({ queryKey: tuningKeys.signals, queryFn: getSignalSettings });
  const weights = useQuery({ queryKey: tuningKeys.weights, queryFn: getWeights });
  const members = useQuery({ queryKey: teamKeys.members, queryFn: listMembers });
  const { edit, close } = useEditParam();
  const t = useT();
  const [kind, value = ""] = (edit ?? "").split(":");
  const rule = kind === "rule" ? signals.data?.base.find((b) => b.ruleKey === value) : undefined;
  return (
    <Page title={t("app.title.criteria")} kind="read" back={{ to: "/settings", label: t("app.nav.settings") }}>
      <SignalSection q={signals} />
      <OverrideSection signals={signals} weights={weights} />
      <GradeSection q={weights} />
      <AxisSection q={weights} />
      <RecencySection q={weights} />
      <ReflectSection />
      <LinkSection q={signals} />
      <PreviewSection members={members.data ?? []} />
      {kind === "preset" && PRESET_KEYS.includes(value as Preset) ? <PresetSheet preset={value as Preset} close={close} /> : null}
      {rule ? <RuleSheet row={rule} close={close} /> : null}
      {kind === "link" && signals.data ? <LinkSheet settings={signals.data} close={close} /> : null}
      {kind === "override" && signals.data ? <OverrideSheet settings={signals.data} members={members.data ?? []} close={close} /> : null}
      {kind === "axis" && weights.data ? <AxisSheet axisKey={value} data={weights.data} close={close} /> : null}
    </Page>
  );
}
