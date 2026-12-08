# API errors

Every error response of the `/v1` API has the same envelope:

```json
{"error": {"code": "NOT_FOUND", "key": "member.not_found", "message": "Member not found", "requestId": "…"}}
```

- `code` is the class of the error (`BAD_REQUEST`, `NOT_FOUND`, `PSEUDONYM_HOLD`…). It does not change.
- `key` is a stable message key (the tables below). A client can show its own text for it.
- `params` (only when there are any) are the named values of the message, as strings. A `field` param holds a field label key (`label.*`, last table); a `rule` param holds another message key.
- `message` is the text of `key` in the server language: `CHIRON_LANG`, else the locale (`LC_ALL` → `LC_MESSAGES` → `LANG`), else English; Korean when the value starts with `ko`.
- The pseudonym refusals (`PSEUDONYM_HOLD`, `PSEUDONYM_BLOCKED`) also carry `findings` next to `error`.

The texts are in `internal/i18n/messages_en.go` and `messages_ko.go`; `go test ./internal/i18n` checks that both have every key, with the same placeholders, and that every key below is listed here.

The web shows these texts from its own dictionary in the screen language (`web/src/shared/i18n/dict/errors.ts` as `errors.<key>`, `label.ts`, `status.ts`), made from the catalogs with the param names of this file: after changing a catalog or this file, run `CHIRON_UPDATE_WEB_DICT=1 go test ./internal/i18n -run TestWebDict` (the test fails while they differ). `/v1/status` also carries `lang`, the server language the web follows. The screen text the server builds (home cards, export files, allocation notes — catalog section `screen`) is not an API error and is not listed here.

## activity

| key | code | HTTP | meaning |
|---|---|---|---|
| `activity.bad_github_scope` | `BAD_REQUEST` | 400 | Write a GitHub scope as an organization or owner/name: {scope} |
| `activity.bad_gitlab_scope` | `BAD_REQUEST` | 400 | Write a GitLab scope as a group or a group/project path: {scope} |
| `activity.bad_bitbucket_scope` | `BAD_REQUEST` | 400 | Write a Bitbucket scope as a workspace (Data Center: a project key) or workspace/repository: {scope} |
| `activity.bad_host` | `BAD_REQUEST` | 400 | Write a self-hosted address as a host name only (git.example.com): {host} |
| `activity.catalog_not_asked` | `BAD_REQUEST` | 400 | That host's list was not asked for — press Read list on Connections first |
| `activity.catalog_too_large` | `BAD_REQUEST` | 400 | Too many entries in one list upload |
| `activity.bad_jira_project` | `BAD_REQUEST` | 400 | Write Jira project keys in capital letters: {project} |
| `activity.bad_jira_site` | `BAD_REQUEST` | 400 | Write the Jira site as name.atlassian.net |
| `activity.jira_site_required` | `BAD_REQUEST` | 400 | Write the Jira site before choosing projects |
| `activity.not_target` | `NOT_DESIGNATED` | 400 | Not a member that is read, or too many items in one upload |
| `activity.off` | `CONFLICT` | 409 | The GitHub·Jira reading scope is empty (Connections) |
| `activity.too_many` | `BAD_REQUEST` | 400 | Up to {max} entries in a reading scope |

## ai

| key | code | HTTP | meaning |
|---|---|---|---|
| `ai.call_failed` | `LLM_FAILED` | 502 | The AI call failed. Try again in a moment. |
| `ai.extract_unusable` | `LLM_FAILED` | 502 | Could not suggest candidates (the reply was not in the expected format). Try again, or add evidence yourself. |
| `ai.pseudonym_blocked` | `PSEUDONYM_BLOCKED` | 422 | Nothing was sent: an identifier was left after pseudonymization. Check the pseudonym dictionary. |
| `ai.pseudonym_hold` | `PSEUDONYM_HOLD` | 409 | Nothing was sent: there are name candidates not in the dictionary. Register them or mark them 'Not a name', then try again. |
| `ai.request_build_failed` | `INTERNAL_ERROR` | 500 | Could not build the request to send |
| `ai.unavailable` | `GENERATION_UNAVAILABLE` | 503 | AI is not available right now. Try again in a moment. |
| `ai.unavailable_setup` | `GENERATION_UNAVAILABLE` | 503 | AI is not available. Check Connections › Pseudonyms › Claude connection. You can still add evidence yourself. |

## calendar

| key | code | HTTP | meaning |
|---|---|---|---|
| `calendar.bad_error_code` | `BAD_REQUEST` | 400 | The error code is not valid |
| `calendar.bad_event_id` | `BAD_REQUEST` | 400 | An event id is not valid |
| `calendar.bad_event_time` | `BAD_REQUEST` | 400 | An event time is not valid |
| `calendar.bad_range` | `BAD_REQUEST` | 400 | The range is not valid |
| `calendar.bad_unmatched` | `BAD_REQUEST` | 400 | The unmatched count is not valid |
| `calendar.event_not_found` | `NOT_FOUND` | 404 | Calendar event not found |
| `calendar.not_designated` | `NOT_DESIGNATED` | 400 | This event is not with a chosen member |
| `calendar.off` | `CONFLICT` | 409 | The calendar link is turned off |
| `calendar.too_many_events` | `BAD_REQUEST` | 400 | At most {max} events at a time |

## candidate

| key | code | HTTP | meaning |
|---|---|---|---|
| `candidate.already_approved` | `BAD_REQUEST` | 400 | This candidate is already approved |
| `candidate.axis_required` | `BAD_REQUEST` | 400 | Choose a trait |
| `candidate.bad_action` | `BAD_REQUEST` | 400 | action must be approve, edit, discard or undo |
| `candidate.linked_axis_fixed` | `BAD_REQUEST` | 400 | A candidate linked to an existing hypothesis cannot change its trait |
| `candidate.pseudonym_review` | `CONFLICT` | 409 | First check the spelling where the family and given names were both replaced. |
| `candidate.sensitive_no_hypothesis` | `BAD_REQUEST` | 400 | No hypothesis is made from possibly sensitive content |

## collect

| key | code | HTTP | meaning |
|---|---|---|---|
| `collect.bad_part` | `BAD_PART` | 400 | This part does not match the open import |
| `collect.bad_upload` | `BAD_REQUEST` | 400 | The upload does not match the agreed format |
| `collect.body_too_large` | `PAYLOAD_TOO_LARGE` | 413 | The body is too large |
| `collect.body_unreadable` | `BAD_REQUEST` | 400 | Could not read the body |
| `collect.not_due` | `NOT_DUE` | 429 | This member was already collected within the interval |
| `collect.not_target` | `NOT_FOUND` | 404 | This member is not an import target |
| `collect.request_not_running` | `CONFLICT` | 409 | This request is not running |
| `collect.request_not_waiting` | `CONFLICT` | 409 | This request is not waiting |
| `collect.token_check_failed` | `INTERNAL_ERROR` | 500 | Could not check the token |
| `collect.token_invalid` | `COLLECTOR_TOKEN` | 401 | The collector token is missing or revoked. Make a new one in Connections › Slack import. |

## cx

| key | code | HTTP | meaning |
|---|---|---|---|
| `cx.ack_required` | `BAD_REQUEST` | 400 | Confirm the notice before turning it on (the Mac collector reads the chosen CX channels' posts and the chosen repositories' PR details and uploads them) |
| `cx.bad_channel` | `BAD_REQUEST` | 400 | Write channels as Slack channel IDs (starting with C): {channel} |
| `cx.bad_feature_name` | `BAD_REQUEST` | 400 | A feature name is 1–120 characters |
| `cx.bad_kind` | `BAD_REQUEST` | 400 | Choose a type: praise, question, complaint or bug |
| `cx.bad_min_sample` | `BAD_REQUEST` | 400 | The minimum sample is {min}–{max} items |
| `cx.bad_repo` | `BAD_REQUEST` | 400 | Write repositories as owner/name: {repo} |
| `cx.before_release` | `BAD_REQUEST` | 400 | A post written before the release (merge) cannot be feedback on that feature |
| `cx.channel_required` | `BAD_REQUEST` | 400 | Choose at least one CX channel before turning it on |
| `cx.feature_missing` | `BAD_REQUEST` | 400 | This feature does not exist |
| `cx.feature_not_found` | `NOT_FOUND` | 404 | Feature not found |
| `cx.feedback_decided` | `BAD_REQUEST` | 400 | This feedback is already decided — undo it, then decide again |
| `cx.feedback_not_decided` | `BAD_REQUEST` | 400 | This feedback is not decided yet |
| `cx.feedback_not_found` | `NOT_FOUND` | 404 | Feedback not found |
| `cx.merge_already_merged` | `BAD_REQUEST` | 400 | This feature is already merged into another — choose that main feature |
| `cx.merge_has_children` | `BAD_REQUEST` | 400 | Other features are merged into this one — merge the other way, or unmerge them first |
| `cx.merge_same` | `BAD_REQUEST` | 400 | A feature cannot be merged into itself |
| `cx.no_suggestion` | `BAD_REQUEST` | 400 | There is no suggestion to approve as is — choose the feature and type, then approve the edit |
| `cx.not_designated` | `NOT_DESIGNATED` | 400 | This channel or repository is not one chosen in Connections › CX feedback |
| `cx.not_merged` | `BAD_REQUEST` | 400 | This feature is not merged |
| `cx.off` | `CONFLICT` | 409 | CX feedback import is turned off |
| `cx.suggest_unusable` | `LLM_FAILED` | 502 | Could not suggest candidates (the reply was not in the expected format). Try again, or choose yourself. |
| `cx.too_many_channels` | `BAD_REQUEST` | 400 | At most {max} CX channels |
| `cx.too_many_items` | `PAYLOAD_TOO_LARGE` | 413 | Too many items in one upload |
| `cx.too_many_repos` | `BAD_REQUEST` | 400 | At most {max} repositories |
| `cx.unknown_decision` | `BAD_REQUEST` | 400 | Unknown decision: {action} |
| `cx.unknown_state` | `BAD_REQUEST` | 400 | Unknown state: {state} |

## data

| key | code | HTTP | meaning |
|---|---|---|---|
| `data.bad_format` | `BAD_REQUEST` | 400 | The format must be json or md |
| `data.reset_unconfirmed` | `BAD_REQUEST` | 400 | Confirm that you want to delete everything |

## demo

| key | code | HTTP | meaning |
|---|---|---|---|
| `demo.no_import` | `DEMO_MODE` | 403 | Example data — Slack and CX imports and the Mac collector are off. |

## evidence

| key | code | HTTP | meaning |
|---|---|---|---|
| `evidence.axis_required` | `BAD_REQUEST` | 400 | Choose an axis |
| `evidence.bad_grade` | `BAD_REQUEST` | 400 | The evidence grade must be one of G1–G5 |
| `evidence.bad_source` | `BAD_REQUEST` | 400 | The source must be manual, observation or meeting |
| `evidence.chosen_twice` | `BAD_REQUEST` | 400 | The same evidence was chosen twice |
| `evidence.excluded` | `BAD_REQUEST` | 400 | Excluded evidence cannot back a hypothesis |
| `evidence.future_date` | `BAD_REQUEST` | 400 | The date it happened cannot be after today |
| `evidence.g1_is_did` | `BAD_REQUEST` | 400 | G1 (observed behavior) is "did" evidence |
| `evidence.g2_g4_are_said` | `BAD_REQUEST` | 400 | G2–G4 are "said" evidence |
| `evidence.g5_mode_required` | `BAD_REQUEST` | 400 | For hearsay (G5), choose "said" or "did" |
| `evidence.hypothesis_required` | `BAD_REQUEST` | 400 | Choose a hypothesis to link |
| `evidence.judging_statement` | `BAD_REQUEST` | 400 | Instead of a verdict on the whole person, write a situation and a behavior, like "when X, they do Y" |
| `evidence.link_same_axis` | `BAD_REQUEST` | 400 | Only active hypotheses on the same axis as the evidence can be linked |
| `evidence.linked_twice` | `BAD_REQUEST` | 400 | The same hypothesis cannot be linked twice |
| `evidence.no_explanation` | `BAD_REQUEST` | 400 | Only a caution with the member's explanation can be counted this way |
| `evidence.not_found` | `NOT_FOUND` | 404 | Evidence not found |
| `evidence.not_their` | `BAD_REQUEST` | 400 | This is not this member's evidence |
| `evidence.not_their_hypothesis` | `BAD_REQUEST` | 400 | Not this member's hypothesis: {hypothesis} |
| `evidence.other_axis` | `BAD_REQUEST` | 400 | This evidence is on another trait |
| `evidence.polarity_required` | `BAD_REQUEST` | 400 | Choose strength or caution |
| `evidence.relation_required` | `BAD_REQUEST` | 400 | Choose support or contradict |
| `evidence.state_axis` | `BAD_REQUEST` | 400 | A state axis ({axis}) gets state checks, not evidence or hypotheses |
| `evidence.too_many` | `BAD_REQUEST` | 400 | You can choose up to 50 pieces of evidence |
| `evidence.too_many_links` | `BAD_REQUEST` | 400 | One piece of evidence can link to up to 10 hypotheses |
| `evidence.unknown_axis` | `BAD_REQUEST` | 400 | Unknown axis: {axis} |

## feedback

| key | code | HTTP | meaning |
|---|---|---|---|
| `feedback.axis_required` | `BAD_REQUEST` | 400 | Choose a trait from the list |
| `feedback.kind_required` | `BAD_REQUEST` | 400 | Choose strength or improvement |
| `feedback.period_required` | `BAD_REQUEST` | 400 | Choose a period from the list |

## field

| key | code | HTTP | meaning |
|---|---|---|---|
| `field.bad_date` | `BAD_REQUEST` | 400 | {field} is not a valid date (for example 2026-11-25) |
| `field.future_date` | `BAD_REQUEST` | 400 | {field} cannot be after today |
| `field.hours_range` | `BAD_REQUEST` | 400 | {field} must be more than 0 and at most {max} hours |
| `field.ratio_range` | `BAD_REQUEST` | 400 | {field} must be 0.1–10 |
| `field.required` | `BAD_REQUEST` | 400 | {field} is required |
| `field.too_long` | `BAD_REQUEST` | 400 | {field} can be at most {max} characters |

## holiday

| key | code | HTTP | meaning |
|---|---|---|---|
| `holiday.bad_date` | `BAD_REQUEST` | 400 | Write the date like 2026-12-25 |
| `holiday.name_too_long` | `BAD_REQUEST` | 400 | A name is at most {max} characters |
| `holiday.too_many` | `BAD_REQUEST` | 400 | You can keep up to {max} holidays |

## hypothesis

| key | code | HTTP | meaning |
|---|---|---|---|
| `hypothesis.not_found` | `NOT_FOUND` | 404 | Hypothesis not found |
| `hypothesis.retire_reason_required` | `BAD_REQUEST` | 400 | Write the reason for retiring |

## intervention

| key | code | HTTP | meaning |
|---|---|---|---|
| `intervention.bad_windows` | `BAD_REQUEST` | 400 | Windows are 1–{max} days, and the third must end after the second |
| `intervention.end_before_start` | `BAD_REQUEST` | 400 | The end date cannot be before the start date |
| `intervention.fields_required` | `BAD_REQUEST` | 400 | Fill in the action type, summary and start date |
| `intervention.kind_required` | `BAD_REQUEST` | 400 | Choose an action type |
| `intervention.not_found` | `NOT_FOUND` | 404 | Action not found |
| `intervention.window_not_number` | `BAD_REQUEST` | 400 | Write the window as a number of days |

## judgment

| key | code | HTTP | meaning |
|---|---|---|---|
| `judgment.already_added` | `CONFLICT` | 409 | Already added as an evidence candidate |
| `judgment.axis_required` | `BAD_REQUEST` | 400 | Choose which axis the judgment is about |
| `judgment.check_not_found` | `NOT_FOUND` | 404 | Judgment check not found |
| `judgment.nothing_to_check` | `CONFLICT` | 409 | You have no judgments to check. Write one first with 'Write my judgment'. |
| `judgment.reply_unusable` | `LLM_FAILED` | 502 | The judgment check reply was not in the expected format, so it was not used. Try again. |
| `judgment.retired` | `CONFLICT` | 409 | This judgment is retired, so it cannot add evidence candidates. Restore it, then try again. |
| `judgment.slack_only` | `BAD_REQUEST` | 400 | Only Slack quotes can become evidence candidates (approved evidence quotes are evidence already) |
| `judgment.slack_purged` | `CONFLICT` | 409 | The Slack text was deleted by the retention setting, so it cannot become an evidence candidate |
| `judgment.too_many` | `BAD_REQUEST` | 400 | You can check up to 12 judgments at a time |

## meeting

| key | code | HTTP | meaning |
|---|---|---|---|
| `meeting.bad_agenda_key` | `BAD_REQUEST` | 400 | Unknown agenda line |
| `meeting.bad_topic` | `BAD_REQUEST` | 400 | Write a topic in 1 to {max} characters |
| `meeting.bad_topic_section` | `BAD_REQUEST` | 400 | Topics go into their topics or what to talk about only |
| `meeting.closed` | `BAD_REQUEST` | 400 | A 1:1 whose record is closed cannot be changed |
| `meeting.not_planned` | `BAD_REQUEST` | 400 | Only a 1:1 being prepared can be finished |
| `meeting.private_note_too_long` | `BAD_REQUEST` | 400 | A private note is up to {max} characters |
| `meeting.bad_outcome` | `BAD_REQUEST` | 400 | The outcome must be asked, not_asked, declined, observed or not_observed |
| `meeting.bad_status` | `BAD_REQUEST` | 400 | The status must be held or recorded |
| `meeting.candidate_not_found` | `NOT_FOUND` | 404 | Not a candidate of this meeting |
| `meeting.future_date` | `BAD_REQUEST` | 400 | The meeting date cannot be after today |
| `meeting.not_found` | `NOT_FOUND` | 404 | Meeting record not found |
| `meeting.note_empty` | `BAD_REQUEST` | 400 | The free notes are empty. Save notes first, then get suggestions. |
| `meeting.nothing_to_change` | `BAD_REQUEST` | 400 | Nothing to change |
| `meeting.prep_item_not_found` | `NOT_FOUND` | 404 | Prepared question not found |
| `meeting.quote_not_in_note` | `CONFLICT` | 409 | The quote is not in the notes now. Edit it to a sentence exactly as in the notes, then approve. |

## member

| key | code | HTTP | meaning |
|---|---|---|---|
| `member.alias_too_short` | `BAD_REQUEST` | 400 | An alias must be at least 2 characters |
| `member.bad_cadence` | `BAD_REQUEST` | 400 | The meeting cadence must be 1–365 days |
| `member.bad_calendar_email` | `BAD_REQUEST` | 400 | Write the calendar email like name@example.com |
| `member.bad_focus_hours` | `BAD_REQUEST` | 400 | Daily focus hours must be more than 0 and at most 24 |
| `member.bad_github_login` | `BAD_REQUEST` | 400 | Write only the GitHub login (letters, digits, hyphens) |
| `member.bad_jira_account` | `BAD_REQUEST` | 400 | Write the Jira account as an accountId or an email |
| `member.bad_code_account` | `BAD_REQUEST` | 400 | The {field} is not in the right form |
| `member.code_account_taken` | `BAD_REQUEST` | 400 | This code host account is already linked to another member |
| `member.bad_job_family` | `BAD_REQUEST` | 400 | Choose a job family: development, design, planning, CX or other |
| `member.bad_slack_user` | `BAD_REQUEST` | 400 | Write only the Slack user ID (starts with U…) — Slack profile › ⋮ › Copy member ID |
| `member.calendar_email_taken` | `BAD_REQUEST` | 400 | This calendar email is already linked to another member |
| `member.github_login_taken` | `BAD_REQUEST` | 400 | This GitHub login is already linked to another member |
| `member.not_found` | `BAD_REQUEST` · `NOT_FOUND` | 400 · 404 | Member not found |
| `member.not_their_item` | `BAD_REQUEST` | 400 | This is not this member's item |
| `member.principles_unconfirmed` | `BAD_REQUEST` | 400 | Confirm the principles text |
| `member.too_many_aliases` | `BAD_REQUEST` | 400 | You can add up to 10 aliases at a time |

## portrait

| key | code | HTTP | meaning |
|---|---|---|---|
| `portrait.axis_required` | `BAD_REQUEST` | 400 | Choose a trait from the list |
| `portrait.choice_invalid` | `BAD_REQUEST` | 400 | Pick feedback choices from the list |
| `portrait.too_many` | `BAD_REQUEST` | 400 | {field}: up to {max} |

## promise

| key | code | HTTP | meaning |
|---|---|---|---|
| `promise.bad_link` | `BAD_REQUEST` | 400 | Link a Jira key (PAY-412) or a PR (#2231 · owner/repo#2231 · the PR address) |
| `promise.pick_repo` | `BAD_REQUEST` | 400 | This member opens PRs in several repositories — pick one |
| `promise.bad_meeting` | `BAD_REQUEST` | 400 | That 1:1 is not this member's |
| `promise.bad_owner` | `BAD_REQUEST` | 400 | Choose whose promise it is (you or them) |
| `promise.bad_status` | `BAD_REQUEST` | 400 | Choose a status from the list |
| `promise.not_found` | `NOT_FOUND` | 404 | Promise not found |

## growth

| key | code | HTTP | meaning |
|---|---|---|---|
| `growth.bad_kind` | `BAD_REQUEST` | 400 | Choose Thanks received, Done or Hard parts |
| `growth.note_not_found` | `NOT_FOUND` | 404 | Note not found |

## prep

| key | code | HTTP | meaning |
|---|---|---|---|
| `prep.already_in` | `BAD_REQUEST` | 400 | This question is already in this preparation |
| `prep.bad_undo_picker` | `BAD_REQUEST` | 400 | Who picked the question to restore is not valid |
| `prep.bad_undo_slot` | `BAD_REQUEST` | 400 | The place to restore is not valid |
| `prep.exclude_too_long` | `BAD_REQUEST` | 400 | exclude is too long |
| `prep.no_alternative` | `BAD_REQUEST` | 400 | No other question to swap in now. Write one, or pick one from the question bank |
| `prep.one_of` | `BAD_REQUEST` | 400 | Send only one of scenarioId and new |
| `prep.question_required` | `BAD_REQUEST` | 400 | Send a question to pick (scenarioId) or one you wrote (new) |
| `prep.too_many_observations` | `BAD_REQUEST` | 400 | At most {max} things to observe. Remove one, then add |
| `prep.too_many_questions` | `BAD_REQUEST` | 400 | At most {max} questions. Remove one, then add |
| `prep.undo_reason_empty` | `BAD_REQUEST` | 400 | The reason of the question to restore is empty |
| `prep.undo_scenario_only` | `BAD_REQUEST` | 400 | To undo, send only scenarioId |
| `prep.undo_written` | `BAD_REQUEST` | 400 | A new question you wrote cannot be restored |
| `prep.unknown_signal` | `BAD_REQUEST` | 400 | Unknown signal: {signal} |

## pseudonym

| key | code | HTTP | meaning |
|---|---|---|---|
| `pseudonym.auto_entry` | `BAD_REQUEST` | 400 | A spelling made automatically from a member's name cannot be deleted |
| `pseudonym.bad_alias` | `BAD_REQUEST` | 400 | This spelling cannot be used (at least 2 characters, no ⟦ ⟧): {surface} |
| `pseudonym.bad_limit` | `BAD_REQUEST` | 400 | limit must be 1–200 |
| `pseudonym.bad_surface` | `BAD_REQUEST` | 400 | This spelling cannot be used (at least 2 characters, no ⟦ ⟧) |
| `pseudonym.duplicate` | `BAD_REQUEST` | 400 | This spelling is already in the dictionary: {surface} |
| `pseudonym.entry_not_found` | `NOT_FOUND` | 404 | Dictionary entry not found |
| `pseudonym.exception_not_found` | `NOT_FOUND` | 404 | Exception word not found |
| `pseudonym.masked_not_found` | `NOT_FOUND` | 404 | Masked word not found |
| `pseudonym.self_rules` | `BAD_REQUEST` | 400 | Register your own name only as the person kind, with no member or token |
| `pseudonym.send_not_found` | `NOT_FOUND` | 404 | Send record not found |
| `pseudonym.unknown_kind` | `BAD_REQUEST` | 400 | Unknown kind: {kind} |
| `pseudonym.unknown_token` | `BAD_REQUEST` | 400 | This token is not in the dictionary: {token} |
| `pseudonym.used_by_member` | `BAD_REQUEST` | 400 | Already used as the name of another member ({member}): {surface} |

## reflect

| key | code | HTTP | meaning |
|---|---|---|---|
| `reflect.bad_hypothesis_days` | `BAD_REQUEST` | 400 | Hypothesis review must be {min}–{max} days |

## rehearsal

| key | code | HTTP | meaning |
|---|---|---|---|
| `rehearsal.actual_required` | `CONFLICT` | 409 | Record the actual reaction first |
| `rehearsal.branch_mismatch` | `NOT_FOUND` | 404 | Not a branch or candidate of this rehearsal |
| `rehearsal.branch_not_found` | `NOT_FOUND` | 404 | Rehearsal branch not found |
| `rehearsal.branches_exist` | `CONFLICT` | 409 | The possible reactions of this rehearsal are already made |
| `rehearsal.branches_first` | `CONFLICT` | 409 | Make the possible reactions first, then record the actual result |
| `rehearsal.gave_reason_required` | `BAD_REQUEST` | 400 | Send gaveReason |
| `rehearsal.match_required` | `BAD_REQUEST` | 400 | Choose whether your prediction was right (yes, partly, no) |
| `rehearsal.no_turns` | `CONFLICT` | 409 | Practice at least one line in this branch first |
| `rehearsal.not_found` | `NOT_FOUND` | 404 | Rehearsal not found |
| `rehearsal.not_its_branch` | `BAD_REQUEST` | 400 | Not a branch of this rehearsal |
| `rehearsal.prediction_first` | `CONFLICT` | 409 | Write your prediction first to see the possible reactions |
| `rehearsal.prediction_locked` | `CONFLICT` | 409 | Your prediction is already saved and locked |
| `rehearsal.reply_unusable` | `LLM_FAILED` | 502 | The AI reply was not in the expected format, so it was not used. Try again. |
| `rehearsal.turn_limit` | `CONFLICT` | 409 | This branch has reached its limit (8 replies). Get feedback, or practice another branch. |

## request

| key | code | HTTP | meaning |
|---|---|---|---|
| `request.body_empty` | `BAD_REQUEST` | 400 | The body is empty |
| `request.body_one_object` | `BAD_REQUEST` | 400 | The body must be exactly one JSON object |
| `request.body_too_large` | `PAYLOAD_TOO_LARGE` | 413 | The body is too large (at most {maxKB}KB) |
| `request.body_unreadable` | `BAD_REQUEST` | 400 | Could not read the body: {detail} |
| `request.invalid` | `BAD_REQUEST` | 400 | The request is not valid: {detail} |
| `request.store_failed` | `INTERNAL_ERROR` | 500 | A storage error occurred. Try again in a moment |

## review

| key | code | HTTP | meaning |
|---|---|---|---|
| `review.unknown_source` | `BAD_REQUEST` | 400 | Unknown source |

## scenario

| key | code | HTTP | meaning |
|---|---|---|---|
| `scenario.bad_kind` | `BAD_REQUEST` | 400 | The question kind must be A_pref, B_past, C_situation or D_observe |
| `scenario.disabled` | `BAD_REQUEST` | 400 | This question is turned off. You can turn it back on in Connections › Question bank |
| `scenario.enabled_required` | `BAD_REQUEST` | 400 | Send enabled |
| `scenario.not_found` | `NOT_FOUND` | 404 | Question not found |
| `scenario.not_found_id` | `BAD_REQUEST` | 400 | Question not found: {id} |
| `scenario.other_member` | `BAD_REQUEST` | 400 | This question was written for another member |
| `scenario.prep_not_found` | `NOT_FOUND` | 404 | There is no prepared meeting, or the question is not in it |

## settings

| key | code | HTTP | meaning |
|---|---|---|---|
| `settings.bad_days` | `BAD_REQUEST` | 400 | The period is 1–{max} days |
| `settings.bad_grade_weight` | `BAD_REQUEST` | 400 | An evidence grade weight must be {min}–{max} |
| `settings.bad_importance` | `BAD_REQUEST` | 400 | Axis importance must be {min}–{max} |
| `settings.bad_sigma_factor` | `BAD_REQUEST` | 400 | The widening must be ×1–×{max} (the middle does not move) |
| `settings.bad_state_recency` | `BAD_REQUEST` | 400 | State recency must be {min}–{max} days |
| `settings.nothing_to_change` | `BAD_REQUEST` | 400 | Nothing to change |
| `settings.unknown_grade` | `BAD_REQUEST` | 400 | Unknown evidence grade: {grade} |
| `settings.unknown_retention` | `BAD_REQUEST` | 400 | Unknown retention policy: {policy} |

## signal

| key | code | HTTP | meaning |
|---|---|---|---|
| `signal.bad_preset` | `BAD_REQUEST` | 400 | The preset must be sensitive, normal or relaxed |
| `signal.bad_rule` | `BAD_REQUEST` | 400 | A rule value is not valid: {detail} |
| `signal.bad_state` | `BAD_REQUEST` | 400 | This action is not possible in the current state ({state}) |
| `signal.no_ack` | `BAD_REQUEST` | 400 | This signal has no handled or seen mark |
| `signal.not_found` | `NOT_FOUND` | 404 | Signal not found |
| `signal.override_reason_required` | `BAD_REQUEST` | 400 | A per-member override needs a reason (for example: ups and downs are usual, the member said so) |
| `signal.unknown_action` | `NOT_FOUND` | 404 | Unknown action |

## slack

| key | code | HTTP | meaning |
|---|---|---|---|
| `slack.ack_required` | `BAD_REQUEST` | 400 | Confirm the notice before turning it on (the Mac collector reads the member's posts with your Slack account and uploads them) |
| `slack.bad_daily_cap` | `BAD_REQUEST` | 400 | The daily limit is 1–{max} times |
| `slack.bad_interval` | `BAD_REQUEST` | 400 | The interval is {min}–{max} hours |
| `slack.candidate_not_found` | `NOT_FOUND` | 404 | Not a candidate of this import |
| `slack.extract_unusable` | `LLM_FAILED` | 502 | Could not suggest candidates (the reply was not in the expected format). Try again. |
| `slack.no_flow` | `CONFLICT` | 409 | No import is turned on |
| `slack.no_targets` | `CONFLICT` | 409 | No members to import from |
| `slack.off` | `CONFLICT` | 409 | Slack import is turned off |
| `slack.pull_not_found` | `NOT_FOUND` | 404 | Import record not found |
| `slack.purged` | `CONFLICT` | 409 | The original text was deleted by the retention setting, so it cannot be suggested again. |
| `slack.query_too_long` | `BAD_REQUEST` | 400 | The search text is too long |
| `slack.quote_not_in_message` | `CONFLICT` | 409 | The quote is not in the imported message. Edit it to a sentence exactly as in the message, then approve. |
| `slack.said_only` | `BAD_REQUEST` | 400 | A Slack post is something the member 'said'. Approve it only as a past example (said) or lower. |

## state

| key | code | HTTP | meaning |
|---|---|---|---|
| `state.already_edited` | `BAD_REQUEST` | 400 | This check was already edited. Edit the latest value |
| `state.axes_count` | `BAD_REQUEST` | 400 | Choose 1–4 axes to check |
| `state.axis_required` | `BAD_REQUEST` | 400 | Choose at least one axis to check |
| `state.axis_twice` | `BAD_REQUEST` | 400 | You cannot check the same axis twice |
| `state.bad_level` | `BAD_REQUEST` | 400 | The state level must be 1–5 or unknown |
| `state.bad_source` | `BAD_REQUEST` | 400 | The check source must be meeting, observation or manual |
| `state.bad_weeks` | `BAD_REQUEST` | 400 | The period must be 4, 8 or 12 weeks |
| `state.basis_required` | `BAD_REQUEST` | 400 | Write a one-line basis (what you saw or heard that led to it) |
| `state.candidate_decided` | `BAD_REQUEST` | 400 | This candidate is already confirmed or discarded |
| `state.candidate_edited` | `BAD_REQUEST` | 400 | This check was already edited, so it cannot be undone. Exclude it on the state screen |
| `state.candidate_not_found` | `NOT_FOUND` | 404 | State check candidate not found |
| `state.check_not_found` | `NOT_FOUND` | 404 | State check not found |
| `state.edit_reason_required` | `BAD_REQUEST` | 400 | Write the reason for the change |
| `state.exclude_reason_required` | `BAD_REQUEST` | 400 | Write the reason for excluding |
| `state.excluded` | `BAD_REQUEST` | 400 | Restore an excluded check before editing it |
| `state.meeting_id_required` | `BAD_REQUEST` | 400 | A check from a meeting needs the meeting id |
| `state.mode_required` | `BAD_REQUEST` | 400 | Choose 'they said' or 'I saw' |
| `state.not_state_axis` | `BAD_REQUEST` | 400 | Not a state axis: {axis} |
| `state.not_their_meeting` | `BAD_REQUEST` | 400 | Not this member's meeting record |

## status

| key | code | HTTP | meaning |
|---|---|---|---|
| `status.cli_missing` | `GENERATION_UNAVAILABLE` | 503 | Claude is not connected, so evidence suggestions, rehearsals and judgment checks are off for now. |
| `status.demo` | `GENERATION_UNAVAILABLE` | 503 | The example team does not use AI. With real use, evidence suggestions, rehearsals and feedback drafts are on. |
| `status.gateway_busy` | `GENERATION_UNAVAILABLE` | 503 | Claude is busy or reached today's call limit. Try again in a moment (or tomorrow). |
| `status.gateway_not_configured` | `GENERATION_UNAVAILABLE` | 503 | The Claude connection is not set up, so evidence suggestions, rehearsals and judgment checks are off for now. |
| `status.gateway_unauthorized` | `GENERATION_UNAVAILABLE` | 503 | The Claude connection was refused, so evidence suggestions, rehearsals and judgment checks are off for now. |
| `status.gateway_unreachable` | `GENERATION_UNAVAILABLE` | 503 | Could not reach Claude, so evidence suggestions, rehearsals and judgment checks are off for now. |
| `status.not_logged_in` | `GENERATION_UNAVAILABLE` | 503 | Claude is not signed in, so evidence suggestions, rehearsals and judgment checks are off for now. |
| `status.rate_limited` | `GENERATION_UNAVAILABLE` | 503 | Claude hit its usage limit. Try again in a moment. |
| `status.timeout` | `GENERATION_UNAVAILABLE` | 503 | Claude took too long to reply and was stopped. Try again in a moment. |

## tuning

| key | code | HTTP | meaning |
|---|---|---|---|
| `tuning.not_found` | `NOT_FOUND` | 404 | Setting not found |
| `tuning.override_not_found` | `NOT_FOUND` | 404 | Override not found |
| `tuning.reason_required` | `BAD_REQUEST` | 400 | Write the reason for the change (it stays in the tuning log) |
| `tuning.weight_not_found` | `NOT_FOUND` | 404 | Weight setting not found |

## work

| key | code | HTTP | meaning |
|---|---|---|---|
| `work.actual_required` | `BAD_REQUEST` | 400 | Fill in the actual focus hours for a finished task |
| `work.archived_candidate` | `BAD_REQUEST` | 400 | A member you no longer work with cannot be a candidate: {name} |
| `work.assignee_from_candidates` | `BAD_REQUEST` | 400 | Choose the assignee from the candidates |
| `work.assignee_not_found` | `BAD_REQUEST` | 400 | The member to assign was not found |
| `work.bad_days` | `BAD_REQUEST` | 400 | The period is 1–{max} days |
| `work.bad_estimated_by` | `BAD_REQUEST` | 400 | The estimate is by me or member |
| `work.bad_hours_per_day` | `BAD_REQUEST` | 400 | Hours to take off per day must be more than 0 and at most 24 |
| `work.bundle_assignee_required` | `BAD_REQUEST` | 400 | In option {option}, choose someone for every task |
| `work.bundle_bad_start` | `BAD_REQUEST` | 400 | The start date of task {n} is not valid (for example 2026-12-01) |
| `work.bundle_duplicate` | `BAD_REQUEST` | 400 | The same task cannot be bundled twice |
| `work.bundle_fields_required` | `BAD_REQUEST` | 400 | Fill in the title and estimated focus hours (more than 0) of task {n} |
| `work.bundle_option_count` | `BAD_REQUEST` | 400 | You can compare 1–{max} allocation options |
| `work.bundle_planned_only` | `BAD_REQUEST` | 400 | Only tasks not started yet can go into an allocation option: {title} |
| `work.bundle_task_count` | `BAD_REQUEST` | 400 | You can bundle 1–{max} tasks |
| `work.bundle_task_not_found` | `BAD_REQUEST` | 400 | Task {n} not found |
| `work.bundle_type_required` | `BAD_REQUEST` | 400 | Choose the type of task {n} |
| `work.candidates_required` | `BAD_REQUEST` | 400 | Choose at least one candidate member |
| `work.days_not_number` | `BAD_REQUEST` | 400 | days must be a number |
| `work.dev_only` | `BAD_REQUEST` | 400 | Allocation and speed cover the development job family only |
| `work.end_before_start` | `BAD_REQUEST` | 400 | The end date cannot be before the start date |
| `work.estimate_positive` | `BAD_REQUEST` | 400 | Estimated focus hours must be more than 0 |
| `work.estimate_required` | `BAD_REQUEST` | 400 | Fill in the estimated focus hours |
| `work.forecast_member_missing` | `BAD_REQUEST` | 400 | The member of the forecast record was not found |
| `work.holiday_not_found` | `NOT_FOUND` | 404 | That date is not in the holiday list |
| `work.hours_per_day_required` | `BAD_REQUEST` | 400 | Fill in the hours to take off per day |
| `work.interruption_kind_required` | `BAD_REQUEST` | 400 | Choose an interruption type |
| `work.interruption_not_found` | `NOT_FOUND` | 404 | Interruption record not found |
| `work.item_not_found` | `BAD_REQUEST` · `NOT_FOUND` | 400 · 404 | Task not found |
| `work.member_required` | `BAD_REQUEST` | 400 | Choose a member |
| `work.member_type_required` | `BAD_REQUEST` | 400 | Choose a member and a work type |
| `work.no_focus_time` | `BAD_REQUEST` | 400 | A member has no focus time left (check leave, interruptions and daily focus hours) |
| `work.not_dev_member` | `BAD_REQUEST` | 400 | {rule} ({name} is not an allocation target — check the job family in the member details) |
| `work.not_dev_member_task` | `BAD_REQUEST` | 400 | {rule} (this task belongs to a member who is not an allocation target) |
| `work.option_required` | `BAD_REQUEST` | 400 | Choose the allocation option to fix |
| `work.pin_planned_only` | `BAD_REQUEST` | 400 | Only tasks not started yet can have their allocation fixed |
| `work.pr_link_https` | `BAD_REQUEST` | 400 | A PR link must start with https:// |
| `work.pr_link_too_long` | `BAD_REQUEST` | 400 | A PR link can be at most {max} characters |
| `work.restore_empty` | `BAD_REQUEST` | 400 | The task to restore is empty |
| `work.restore_exists` | `BAD_REQUEST` | 400 | The same task already exists |
| `work.restore_incomplete` | `BAD_REQUEST` | 400 | The task to restore is missing information |
| `work.restore_no_member` | `BAD_REQUEST` | 400 | The assigned member was not found, so the task cannot be restored |
| `work.seed_required` | `BAD_REQUEST` | 400 | Fixing needs the seed of the simulation |
| `work.seed_too_large` | `BAD_REQUEST` | 400 | The seed is too large |
| `work.simulate_planned_only` | `BAD_REQUEST` | 400 | Only tasks not started yet can be simulated |
| `work.title_required` | `BAD_REQUEST` | 400 | Fill in the task title |
| `work.too_many_candidates` | `BAD_REQUEST` | 400 | You can choose up to {max} candidates |
| `work.type_archived` | `BAD_REQUEST` | 400 | An archived work type cannot get new tasks: {label} |
| `work.type_duplicate` | `BAD_REQUEST` | 400 | A work type with this name already exists: {label} |
| `work.type_not_found` | `NOT_FOUND` | 404 | Work type not found |
| `work.type_required` | `BAD_REQUEST` | 400 | Choose a work type |
| `work.unknown_status` | `BAD_REQUEST` | 400 | Unknown status |
| `work.unknown_status_value` | `BAD_REQUEST` | 400 | Unknown status: {status} |
| `work.unknown_type` | `BAD_REQUEST` | 400 | Unknown work type: {type} |

## status

`GET /v1/status` returns `message` and `steps` (with `messageKey` and `stepKeys`) when Claude is not usable. The same `status.*` message is the 503 `GENERATION_UNAVAILABLE` text of the AI endpoints (see above). The steps:

| key | meaning |
|---|---|
| `status.step_gateway_env` | Set CLAUDE_GATEWAY_URL and WITEMS_INTERNAL_TOKEN in the chiron app container and restart it. |
| `status.step_gateway_running` | On the computer running Witems, check that claude-gateway is running. |
| `status.step_gateway_token` | Check that WITEMS_INTERNAL_TOKEN in the chiron app container matches the gateway, then restart it. |
| `status.step_gateway_url` | Check that CLAUDE_GATEWAY_URL in the chiron app container points to it (for example http://host.docker.internal:4790). |
| `status.step_install` | Install Claude Code: in a terminal, run curl -fsSL https://claude.ai/install.sh \| bash |
| `status.step_login` | Finish signing in (/login) as it guides you. |
| `status.step_reload` | Reload this page. |
| `status.step_reload_no_restart` | Reload this page (no need to restart chiron). |
| `status.step_run` | Run claude in a terminal. |
| `status.step_run_login` | Run claude in a terminal and sign in as it guides you. |

## label

Field labels, the values of the `field` param (`field.required`, `field.too_long`…).

| key | label |
|---|---|
| `label.actual_hours` | Actual focus hours |
| `label.actual_reaction` | Actual reaction |
| `label.alias` | Alias |
| `label.answer_note` | Answer summary |
| `label.basis_note` | One-line basis |
| `label.behavior` | Behavior |
| `label.calendar_email` | Calendar email |
| `label.corrected_ratio` | Ratio the member gave |
| `label.date` | Date |
| `label.dismiss_reason` | Reason for skipping |
| `label.edit_reason` | Reason for the change |
| `label.ended_on` | End date |
| `label.ends_on` | End date |
| `label.estimate_hours` | Estimated focus hours |
| `label.exclude_reason` | Reason for excluding |
| `label.github_login` | GitHub login |
| `label.held_on` | Meeting date |
| `label.next_meeting` | Next 1:1 |
| `label.hypothesis_statement` | Hypothesis |
| `label.intervention_summary` | Action summary |
| `label.jira_account` | Jira account |
| `label.gitlab_account` | GitLab account |
| `label.bitbucket_account` | Bitbucket account |
| `label.member_view` | The member's answer |
| `label.my_line` | What I say |
| `label.my_note` | My note |
| `label.my_prediction` | My prediction |
| `label.name` | Name |
| `label.note` | Note |
| `label.observed_on` | Date it happened |
| `label.portrait_avoid` | Avoid |
| `label.portrait_label` | Label |
| `label.portrait_line` | Behaviour line |
| `label.portrait_note` | Feedback note |
| `label.portrait_push_body` | Where to push — details |
| `label.portrait_push_title` | Where to push |
| `label.portrait_works` | Works |
| `label.promise_due` | Due date |
| `label.promise_text` | Promise |
| `label.growth_title` | This quarter's goal |
| `label.growth_body` | Goal details |
| `label.growth_note` | What happened |
| `label.question` | Question |
| `label.quote` | Quote |
| `label.raw_note` | Free notes |
| `label.reason_short` | Reason |
| `label.reason` | Reason |
| `label.rehearsal_situation` | Situation to practice |
| `label.retire_reason` | Reason for retiring |
| `label.reviewed_on` | Review date |
| `label.role` | Role |
| `label.scheduled_on` | Planned meeting date |
| `label.seen_on` | Date seen or heard |
| `label.shown_ratio` | Ratio shown |
| `label.situation` | Situation |
| `label.slack_user_id` | Slack user ID |
| `label.start_date` | Start date |
| `label.started_on` | Start date |
| `label.started_with` | Working together since |
| `label.surface` | Spelling |
| `label.task_n_estimate` | Task {n} estimated focus hours |
| `label.task_n_start` | Task {n} start date |
| `label.task_n_title` | Task {n} title |
| `label.task_start_date` | Start date of this task |
| `label.word` | Word |
| `label.work_title` | Task title |
| `label.work_type_name` | Work type name |
