package store

import "context"

// settingExampleSlack is written only by the example team of `chiron --demo`
// (internal/demo): its made-up Slack posts count as read for the members who
// have a Slack ID, so 활동·1:1 준비 do not call Slack "not connected" next to
// the posts they show. Slack import itself stays off (nothing is collected);
// a real database never has this key.
const settingExampleSlack = "example_slack_read"

// MarkExampleSlack marks the example team's Slack posts as read (demo seed only).
func (s *SQLiteStore) MarkExampleSlack(ctx context.Context) error {
	return putSetting(ctx, s.db, settingExampleSlack, "1")
}

func exampleSlackRead(ctx context.Context, q queryer) (bool, error) {
	v, ok, err := getSetting(ctx, q, settingExampleSlack)
	return ok && v == "1", err
}
