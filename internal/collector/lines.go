package collector

import "github.com/forgen-team/chiron/internal/i18n"

// The one-line summaries the collector prints to the terminal after a run.
// Each count is filled with its own noun (i18n.N), so English reads
// "1 message" and "2 messages" (oss-r7).

func slackDoneLine(targets, uploaded, failed int, people string) string {
	return i18n.T("collector.slack_done", i18n.N("collector.n.targets", targets),
		i18n.N("collector.n.messages_uploaded", uploaded), i18n.N("collector.n.members_failed", failed), people)
}

func peopleDoneLine(people, counted int) string {
	return i18n.T("collector.people_done", i18n.N("collector.n.slack_users", people), counted)
}

func calendarDoneLine(members, events, unmatched int) string {
	return i18n.T("collector.calendar_done", i18n.N("collector.n.calendar_members", members),
		i18n.N("collector.n.oo_events", events), i18n.N("collector.n.oo_unmatched", unmatched))
}

func cxDoneLine(channels, posts int, skipped string, repos, prs, failures int) string {
	return i18n.T("collector.cx_done", i18n.N("collector.n.cx_channels", channels), i18n.N("collector.n.cx_posts", posts), skipped,
		i18n.N("collector.n.repos", repos), i18n.N("collector.n.prs", prs), failures)
}

func activityDoneLine(members, items, failures int) string {
	return i18n.T("collector.activity_done", i18n.N("collector.n.member_reads", members),
		i18n.N("collector.n.items_uploaded", items), i18n.N("collector.n.failures", failures))
}

func catalogDoneLine(hosts, failures int) string {
	return i18n.T("collector.catalog_done", i18n.N("collector.n.hosts_uploaded", hosts), i18n.N("collector.n.host_failures", failures))
}

func requestRunLine(result string, messages, people int) string {
	return i18n.T("collector.request_run", result, i18n.N("collector.n.messages_uploaded", messages), i18n.N("collector.n.slack_users", people))
}
