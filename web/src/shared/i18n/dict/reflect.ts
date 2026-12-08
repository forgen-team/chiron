// web/src/pages/reflect — 이 폴더 화면의 문구. 키는 "reflect." 로 시작한다.
// 내 관리 돌아보기: 팀장 자신을 위한 화면 — 영어도 점수·순위·평가 말투 없이 사실만 쓴다.
import { defineDict } from "../define";

export const reflect = defineDict({
  en: {
    "reflect.what": "your look-back",
    "reflect.empty": "Nothing to look back on right now",

    "reflect.meetings": "Members without a 1:1 in a while",
    "reflect.meetings_help": "Same rule as signals · 1:1 cadence × multiplier",
    "reflect.polarity": "Traits with one-sided evidence",
    "reflect.polarity_help": "{count}+ evidence · within 1 year",
    "reflect.hypotheses": "Hypotheses to revisit",
    "reflect.hypotheses_help": "Last supporting evidence over {count} days ago",
    "reflect.change_criteria": "Change criteria",
    "reflect.unrecorded": "Unrecorded 1:1s",
    "reflect.held": "On hold",
    "reflect.held_help": "One-sided, but fewer than {count} evidence",

    "reflect.go": "{label}: {who}",
    "reflect.record": "Record",
    "reflect.prep": "Prep 1:1",
    "reflect.record_evidence": "Record evidence",
    "reflect.revisit": "Revisit hypothesis",
    "reflect.unrecorded_row": "{name} · {day} 1:1",

    "reflect.last_meeting": { one: "Last 1:1 {day} · {count} day ago", other: "Last 1:1 {day} · {count} days ago" },
    "reflect.no_meeting": { one: "No 1:1 yet · working together for {count} day", other: "No 1:1 yet · working together for {count} days" },
    "reflect.cadence": { one: "cadence {count} day × {factor}", other: "cadence {count} days × {factor}" },
    "reflect.strength_only": "Strengths only: {count}",
    "reflect.caution_only": "Cautions only: {count}",
    "reflect.last_support": { one: "Last support {day} · {count} day ago", other: "Last support {day} · {count} days ago" },
    "reflect.no_support": { one: "No supporting evidence · made {count} day ago", other: "No supporting evidence · made {count} days ago" },
  },
  ko: {
    "reflect.what": "내 관리 돌아보기",
    "reflect.empty": "지금 돌아볼 것이 없어요",

    "reflect.meetings": "면담을 오래 못 한 사람",
    "reflect.meetings_help": "신호와 같은 기준 · 면담 주기 × 배수",
    "reflect.polarity": "근거가 한쪽으로 치우친 성향",
    "reflect.polarity_help": "근거 {count}개 이상 · 1년 안",
    "reflect.hypotheses": "다시 볼 가설",
    "reflect.hypotheses_help": "마지막 뒷받침 근거가 {count}일 넘음",
    "reflect.change_criteria": "기준 바꾸기",
    "reflect.unrecorded": "기록 안 한 면담",
    "reflect.held": "판단 보류",
    "reflect.held_help": "한쪽뿐이지만 근거가 {count}개보다 적어요",

    "reflect.go": "{who} {label}",
    "reflect.record": "기록하기",
    "reflect.prep": "면담 준비",
    "reflect.record_evidence": "근거 기록",
    "reflect.revisit": "가설 다시 보기",
    "reflect.unrecorded_row": "{name} · {day} 면담",

    "reflect.last_meeting": "마지막 면담 {day} · {count}일 전",
    "reflect.no_meeting": "아직 면담 없음 · 함께 일한 지 {count}일",
    "reflect.cadence": "주기 {count}일 × {factor}",
    "reflect.strength_only": "강점만 {count}개",
    "reflect.caution_only": "주의할 점만 {count}개",
    "reflect.last_support": "마지막 뒷받침 {day} · {count}일 전",
    "reflect.no_support": "뒷받침 근거 없음 · 만든 지 {count}일",
  },
});
