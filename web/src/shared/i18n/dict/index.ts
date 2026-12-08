/**
 * 영역 사전 모음. 영역 = web/src 의 폴더(app·common(shared)·pages/<폴더>) + 서버 문구 키(errors·label·status, Go 카탈로그에서 만든 것).
 * 모든 영역이 미리 등록되어 있다 — 폴더별 작업은 자기 영역 파일(dict/<영역>.ts)만 고치고 이 파일은 건드리지 않는다.
 */
import { accuracy } from "./accuracy";
import { app } from "./app";
import { common } from "./common";
import { errors } from "./errors";
import { feedback } from "./feedback";
import { label } from "./label";
import { meetings } from "./meetings";
import { members } from "./members";
import { practice } from "./practice";
import { prep } from "./prep";
import { reflect } from "./reflect";
import { review } from "./review";
import { settings } from "./settings";
import { state } from "./state";
import { status } from "./status";
import { today } from "./today";
import { work } from "./work";

/** 영역 이름 → 사전. 키는 모두 "<영역>." 으로 시작한다(__tests__/dict.test.ts). */
export const areas = { accuracy, app, common, errors, feedback, label, meetings, members, practice, prep, reflect, review, settings, state, status, today, work };

export const dictionaries = {
  en: {
    ...accuracy.en, ...app.en, ...common.en, ...errors.en, ...feedback.en, ...label.en, ...meetings.en, ...members.en, ...practice.en,
    ...prep.en, ...reflect.en, ...review.en, ...settings.en, ...state.en, ...status.en, ...today.en, ...work.en,
  },
  ko: {
    ...accuracy.ko, ...app.ko, ...common.ko, ...errors.ko, ...feedback.ko, ...label.ko, ...meetings.ko, ...members.ko, ...practice.ko,
    ...prep.ko, ...reflect.ko, ...review.ko, ...settings.ko, ...state.ko, ...status.ko, ...today.ko, ...work.ko,
  },
};

export type MessageKey = keyof typeof dictionaries.en;
