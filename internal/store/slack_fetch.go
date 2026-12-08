package store

import (
	"context"
	"database/sql"
)

// '지금 가져오기' 요청 상태("원할 때 바로"). 요청·실행 중·마지막 결과를
// settings 표의 한 키에 JSON 으로 둔다 — 표를 새로 만들지 않는다(마이그레이션 없음).
// 내용과 상태 전이는 slackpull(fetch.go)이 정하고, 여기는 한 트랜잭션 안의 읽고-바꾸고-쓰기만 한다.

const settingSlackFetch = "slack_fetch"

// SlackFetch reads the stored request state ("" when none).
func (s *SQLiteStore) SlackFetch(ctx context.Context) (string, error) {
	v, _, err := getSetting(ctx, s.db, settingSlackFetch)
	return v, err
}

// UpdateSlackFetch reads the state, lets fn change it and writes the result
// in one transaction (the store has one connection, so two requests cannot
// interleave). fn returning the same string writes nothing.
func (s *SQLiteStore) UpdateSlackFetch(ctx context.Context, fn func(cur string) (string, error)) (string, error) {
	var out string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		cur, _, err := getSetting(ctx, tx, settingSlackFetch)
		if err != nil {
			return err
		}
		next, err := fn(cur)
		if err != nil {
			return err
		}
		out = next
		if next == cur {
			return nil
		}
		return putSetting(ctx, tx, settingSlackFetch, next)
	})
	return out, err
}
