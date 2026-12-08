package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// 직군(직군): 배분·속도는 개발 직군만 다룬다.
// 디자인·기획·CX 는 결과물 단위가 일정하지 않고 대기 비중이 커 같은 '일 종류별 속도'로
// 재기 어렵고, CX 의 개인 처리량은 감시 지표가 되기 쉬워 아직 대상이 아니다.
const (
	JobDev    = "dev"
	JobDesign = "design"
	JobPM     = "pm"
	JobCX     = "cx"
	JobOther  = "other"
)

// JobFamilies are the allowed members.job_family values (011 CHECK).
var JobFamilies = map[string]bool{JobDev: true, JobDesign: true, JobPM: true, JobCX: true, JobOther: true}

// DevOnlyKey is the 400 message key when a non-dev member is put into allocation.
const DevOnlyKey = "work.dev_only"

// Allocatable reports whether the member takes part in allocation and speed
// (dev only; 미정 = nil is out until the user picks a 직군).
func (m Member) Allocatable() bool {
	return m.JobFamily != nil && *m.JobFamily == JobDev
}

// devMember checks a member a work item may be recorded for: it exists and is dev.
func devMember(ctx context.Context, q queryer, id string) error {
	var job sql.NullString
	err := q.QueryRowContext(ctx, `SELECT job_family FROM members WHERE id = ?`, id).Scan(&job)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("member job family: %w", err)
	}
	if !job.Valid || job.String != JobDev {
		return invalid(DevOnlyKey)
	}
	return nil
}
