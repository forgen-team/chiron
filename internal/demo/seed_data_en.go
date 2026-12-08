package demo

import "github.com/forgen-team/chiron/internal/store"

// The English example team (the default language): the same story as
// seed_data_ko.go, with English names and notes. Every quote is part of its
// note, and the behavior and hypothesis lines describe what was seen or said —
// no labels, no guessed feelings, no personality words (the same rules the AI
// output follows, checked by TestSeedEvidenceBothPolaritiesEveryAxis).
var datasetEN = dataset{
	members: []memberSpec{
		{"minsu", "Alex Kim", "Backend engineer", store.JobDev, 14, 5},
		{"seoyeon", "Sam Lee", "Frontend engineer", store.JobDev, 14, 5},
		{"jihoon", "Jordan Park", "Designer", store.JobDesign, 14, 6},
		{"yuna", "Riley Choi", "CX", store.JobCX, 21, 5},
	},
	past:      pastMeetingsEN,
	open:      openMeetingsEN,
	checks:    stateCheckSpecsEN,
	workTypes: []string{"Feature work", "Bug fix", "Code review"},
	work:      workSpecsEN,
	practice: practiceSpec{
		situation:  "I need to ask Sam to cut the scope of the login screen this sprint",
		prediction: "Sam will ask why first, and accept only part of the cut",
		branches: []branchSpec{
			{summary: "Explains their reasons first, then offers a revised plan", reply: "I did it that way for a reason. Still, let's look at how much we can cut together.",
				axis: "feedback", statement: "After review comments, explains the reasons first and then makes the changes"},
			{summary: "Asks for the done criteria to be written again", reply: "Once we know what to cut, could you write the done criteria with me?",
				axis: "intake", statement: "Starts a task right away when the done criteria are written down"},
			{summary: "Says they will sort it out and reply in the afternoon", reply: "I'll sort out the schedule and get back to you this afternoon.",
				axis: "blocked", statement: "Says in advance that they will share a blocker within half a day"},
			{summary: "Says only \"OK\" without raising the schedule pressure first", reply: "OK, got it."},
		},
		outcome: "Sam explained their reasons first, then offered a revised plan, and accepted half of the cut",
	},
}

// Past 1:1s — where the approved evidence came from (records closed). Every
// one of the 6 trait axes has at least one strength and one caution.
var pastMeetingsEN = []meetingSpec{
	{member: "minsu", label: "k1", daysAgo: 35, extracted: true, recorded: true,
		note: `Asked Alex how the payment module refactor went. Alex worked on it alone for two days, and afterwards wrote down why it changed and how to roll it back.
Asked what Alex does when stuck: "I try on my own for half a day, and if that doesn't work, I ask."
Asked how it is when a review gets many comments: "I prefer to get them in writing, sort them, and reply."
When I gave Alex an open-ended task, Alex worked on it alone for two days without questions, then sent a list of questions on the morning of the third day.
Alex said a call is better than chat for urgent things: "If it's urgent, just call me."
Asked how work is going lately: "This month I have some room."`,
		approve: []evSpec{
			{axis: "intake", polarity: caution, mode: "did", grade: "G1", situation: "When given an open-ended task",
				quote:    "Alex worked on it alone for two days without questions, then sent a list of questions on the morning of the third day",
				behavior: "Worked on an open-ended task for two days without questions, then sent questions on the third day",
				hyp:      "With an open-ended task, works on it alone for about two days before asking questions"},
			{axis: "blocked", polarity: caution, mode: "said", grade: "G2",
				quote:    "I try on my own for half a day, and if that doesn't work, I ask.",
				behavior: "Said they try alone for half a day before asking when stuck",
				hyp:      "When stuck, works on it alone for half a day before asking"},
			{axis: "feedback", polarity: strength, mode: "said", grade: "G2",
				quote:    "I prefer to get them in writing, sort them, and reply.",
				behavior: "Chose to get review comments in writing, sort them, and reply",
				hyp:      "Gets review comments in writing, sorts them, then replies"},
			{axis: "channel", polarity: strength, mode: "said", grade: "G4",
				quote:    "If it's urgent, just call me.",
				behavior: "Said they want a call for urgent things",
				hyp:      "Wants a call rather than chat for urgent things"},
		}},
	{member: "seoyeon", label: "s1", daysAgo: 28, extracted: true, recorded: true,
		note: `The day before the release the schedule was tight, and Sam did not bring up the schedule first. When I asked, Sam said, "It's been weighing on me since yesterday."
At standup Sam said, "Today I'll finish the login screen, and if I get stuck I'll tell you in the afternoon."
When I wrote the done criteria into a new task with Sam, Sam started right away without a first question.
Asked what helps when the load is heavy: "It helps a lot if we just sort the priorities together."`,
		approve: []evSpec{
			{axis: "stress_signs", polarity: caution, mode: "did", grade: "G1", situation: "The day before a release",
				quote:    "the schedule was tight, and Sam did not bring up the schedule first",
				behavior: "Did not bring up a tight schedule first; answered when asked",
				hyp:      "Does not bring up schedule pressure first, and talks about it when asked"},
			{axis: "blocked", polarity: strength, mode: "said", grade: "G2",
				quote:    "if I get stuck I'll tell you in the afternoon",
				behavior: "Said in advance they would share it in the afternoon if stuck",
				hyp:      "Says in advance that they will share a blocker within half a day"},
			{axis: "intake", polarity: strength, mode: "did", grade: "G1",
				quote:    "When I wrote the done criteria into a new task with Sam, Sam started right away without a first question.",
				behavior: "Started a task with written done criteria right away, without questions",
				hyp:      "Starts a task right away when the done criteria are written down"},
			{axis: "stress_signs", polarity: strength, mode: "said", grade: "G4",
				quote:    "It helps a lot if we just sort the priorities together.",
				behavior: "Said sorting the priorities together helps when the load is heavy",
				hyp:      "Says sorting the priorities together helps when the load is heavy"},
		}},
	{member: "seoyeon", label: "s2", daysAgo: 14, extracted: true, recorded: true,
		note: `When the design review pointed something out, Sam first explained, "I did that part that way for a reason," and then made the change.
The next morning Sam posted a summary of the changes in Slack.
Last week Sam answered 2 of 5 review comments three days later.
Asked what keeps Sam going lately: "When I see the team using a screen I built."
When we talked about the new screen, Sam spoke faster and opened the screen to show it first.`,
		approve: []evSpec{
			{axis: "feedback", polarity: strength, mode: "did", grade: "G1", situation: "When the design review pointed something out",
				quote:    `Sam first explained, "I did that part that way for a reason," and then made the change`,
				behavior: "When something was pointed out, explained the reason first and then made the change",
				hyp:      "After review comments, explains the reasons first and then makes the changes"},
			{axis: "feedback", polarity: strength, mode: "did", grade: "G1",
				quote:    "The next morning Sam posted a summary of the changes in Slack.",
				behavior: "Shared a summary of the changes the next morning after review comments",
				hyp:      "Shares a summary of the changes the day after review comments"},
			{axis: "feedback", polarity: caution, mode: "did", grade: "G1",
				quote:    "Last week Sam answered 2 of 5 review comments three days later.",
				behavior: "Answered 2 of 5 review comments three days later (last week)",
				hyp:      "When several review comments come in, some answers come a few days late"},
			{axis: "motivation_drivers", polarity: strength, mode: "said", grade: "G4",
				quote:    "When I see the team using a screen I built.",
				behavior: "Said seeing the team use a screen they built keeps them going",
				hyp:      "Says seeing the team use what they built keeps them going"},
		}},
	{member: "jihoon", label: "p0", daysAgo: 40, extracted: true, recorded: true,
		note: `Asked how work is going lately. Jordan said, "If I only keep cleaning up the same icons, it gets dull."
Jordan said the most rewarding time was when words from a user interview made it into a mockup.
An urgent request I sent at 7 p.m. on Friday got a reply at 10 a.m. on Monday.`,
		approve: []evSpec{
			{axis: "motivation_drivers", polarity: caution, mode: "said", grade: "G2",
				quote:    "If I only keep cleaning up the same icons, it gets dull.",
				behavior: "Said it gets dull when the same kind of cleanup work continues",
				hyp:      "Says it gets dull when the same kind of work continues"},
			{axis: "motivation_drivers", polarity: strength, mode: "said", grade: "G2",
				quote:    "the most rewarding time was when words from a user interview made it into a mockup",
				behavior: "Said it is rewarding when words from an interview make it into a mockup",
				hyp:      "Says it is rewarding when words from an interview make it into a mockup"},
			{axis: "channel", polarity: caution, mode: "did", grade: "G1", situation: "When a request came in after work hours",
				quote:    "An urgent request I sent at 7 p.m. on Friday got a reply at 10 a.m. on Monday.",
				behavior: "Replied to a request sent after work hours on the next workday morning",
				hyp:      "Replies to requests sent after work hours on the next workday morning"},
		}},
	{member: "yuna", label: "c1", daysAgo: 21, extracted: true, recorded: true,
		note: `In the week customer complaints piled up, Riley said they kept the Slack channel open and answered there.
Asked whether it was a hard week: "There were a few days I skipped lunch."
Asked what Riley does with a new support guide: "Just give me three sample answers first."`,
		approve: []evSpec{
			{axis: "stress_signs", polarity: caution, mode: "said", grade: "G2", situation: "The week customer complaints piled up",
				quote:    "There were a few days I skipped lunch.",
				behavior: "Said they skipped lunch on some days in the week complaints piled up",
				hyp:      "Says they work through meals in weeks when complaints pile up"},
			{axis: "intake", polarity: strength, mode: "said", grade: "G2",
				quote:    "Just give me three sample answers first.",
				behavior: "Asks for sample answers first when given a new guide",
				hyp:      "Asks for sample answers first when given a new support guide"},
			{axis: "channel", polarity: strength, mode: "said", grade: "G2", situation: "The week customer complaints piled up",
				quote:    "they kept the Slack channel open and answered there",
				behavior: "Said they kept the Slack channel open and answered there in the week complaints piled up",
				hyp:      "Answers right in the Slack channel in weeks when complaints pile up"},
		}},
	// Later 1:1s that saw the same things again: every axis a portrait label names
	// rests on three evidence or more, so its 6축 card is not "little evidence yet".
	{member: "minsu", label: "k3", daysAgo: 21, extracted: true, recorded: true,
		note: `Alex took the open-ended export task and spent the first two days on it alone; the questions came on the third morning, all in one list.
Alex was stuck on a flaky test and said, "I gave it the morning on my own before asking."
On the review for the retry change, Alex asked, "Can you leave those as comments? I'll sort them and reply tonight."`,
		approve: []evSpec{
			{axis: "intake", polarity: caution, mode: "did", grade: "G1", situation: "When given an open-ended task",
				quote:    "spent the first two days on it alone; the questions came on the third morning, all in one list",
				behavior: "Worked alone on an open-ended task for two days, then sent all questions on the third morning",
				joins:    "With an open-ended task, works on it alone for about two days before asking questions"},
			{axis: "blocked", polarity: caution, mode: "said", grade: "G2",
				quote:    "I gave it the morning on my own before asking.",
				behavior: "Said they spent the morning alone on a stuck test before asking",
				joins:    "When stuck, works on it alone for half a day before asking"},
			{axis: "feedback", polarity: strength, mode: "said", grade: "G2",
				quote:    "Can you leave those as comments? I'll sort them and reply tonight.",
				behavior: "Asked for review points as written comments, to sort and reply later",
				joins:    "Gets review comments in writing, sorts them, then replies"},
		}},
	{member: "minsu", label: "k4", daysAgo: 10, extracted: true, recorded: true,
		note: `Alex got the open-ended alert cleanup and worked on it alone for two days before the first question.
When the deploy script broke, Alex tried alone until the afternoon and then asked in the channel.
For the batch design review Alex said, "Send me the points in writing first, and I'll come back with answers."`,
		approve: []evSpec{
			{axis: "intake", polarity: caution, mode: "did", grade: "G1", situation: "When given an open-ended task",
				quote:    "worked on it alone for two days before the first question",
				behavior: "Worked alone on an open-ended task for two days before the first question",
				joins:    "With an open-ended task, works on it alone for about two days before asking questions"},
			{axis: "blocked", polarity: caution, mode: "did", grade: "G1",
				quote:    "Alex tried alone until the afternoon and then asked in the channel",
				behavior: "Tried alone until the afternoon, then asked in the channel",
				joins:    "When stuck, works on it alone for half a day before asking"},
			{axis: "feedback", polarity: strength, mode: "said", grade: "G2",
				quote:    "Send me the points in writing first, and I'll come back with answers.",
				behavior: "Asked for review points in writing first, then answers",
				joins:    "Gets review comments in writing, sorts them, then replies"},
		}},
	{member: "seoyeon", label: "s3", daysAgo: 10, extracted: true, recorded: true,
		note: `At Monday standup Sam said, "If the payment form blocks me, you'll hear by lunch."
When QA flagged the button spacing, Sam first said why the spacing was set that way, then changed it.`,
		approve: []evSpec{
			{axis: "blocked", polarity: strength, mode: "said", grade: "G2",
				quote:    "If the payment form blocks me, you'll hear by lunch.",
				behavior: "Said in advance they would share a blocker by lunch",
				joins:    "Says in advance that they will share a blocker within half a day"},
			{axis: "feedback", polarity: strength, mode: "did", grade: "G1",
				quote:    "Sam first said why the spacing was set that way, then changed it",
				behavior: "Explained the reason for the spacing first, then made the change",
				joins:    "After review comments, explains the reasons first and then makes the changes"},
		}},
	{member: "seoyeon", label: "s4", daysAgo: 6, extracted: true, recorded: true,
		note: `On the day the date picker work started, Sam said at 11 a.m., "I'm stuck on the date picker and I'm sharing it now."
On the copy review Sam explained the reason for the wording first and then took the edits.`,
		approve: []evSpec{
			{axis: "blocked", polarity: strength, mode: "did", grade: "G1",
				quote:    "I'm stuck on the date picker and I'm sharing it now.",
				behavior: "Shared a blocker the same morning the work started",
				joins:    "Says in advance that they will share a blocker within half a day"},
			{axis: "feedback", polarity: strength, mode: "did", grade: "G1",
				quote:    "Sam explained the reason for the wording first and then took the edits",
				behavior: "Explained the reason for the wording first, then took the edits",
				joins:    "After review comments, explains the reasons first and then makes the changes"},
		}},
	{member: "jihoon", label: "p2", daysAgo: 26, extracted: true, recorded: true,
		note: `Jordan said, "Another round of the same icon cleanup makes the week drag."
A request I sent at 8 p.m. on Tuesday got its reply at 9:30 the next morning.`,
		approve: []evSpec{
			{axis: "motivation_drivers", polarity: caution, mode: "said", grade: "G2",
				quote:    "Another round of the same icon cleanup makes the week drag.",
				behavior: "Said another round of the same cleanup work makes the week drag",
				joins:    "Says it gets dull when the same kind of work continues"},
			{axis: "channel", polarity: caution, mode: "did", grade: "G1", situation: "When a request came in after work hours",
				quote:    "A request I sent at 8 p.m. on Tuesday got its reply at 9:30 the next morning.",
				behavior: "Replied to a request sent after work hours the next morning",
				joins:    "Replies to requests sent after work hours on the next workday morning"},
		}},
	{member: "jihoon", label: "p3", daysAgo: 12, extracted: true, recorded: true,
		note: `Asked about the spacing token pass, Jordan said, "Doing the same token fixes for a third week is dull."
A question I posted after 7 p.m. on Thursday was answered at 10 a.m. on Friday.`,
		approve: []evSpec{
			{axis: "motivation_drivers", polarity: caution, mode: "said", grade: "G2",
				quote:    "Doing the same token fixes for a third week is dull.",
				behavior: "Said doing the same token fixes for a third week is dull",
				joins:    "Says it gets dull when the same kind of work continues"},
			{axis: "channel", polarity: caution, mode: "did", grade: "G1", situation: "When a request came in after work hours",
				quote:    "A question I posted after 7 p.m. on Thursday was answered at 10 a.m. on Friday.",
				behavior: "Answered a question posted after work hours the next morning",
				joins:    "Replies to requests sent after work hours on the next workday morning"},
		}},
	{member: "yuna", label: "c2", daysAgo: 14, extracted: true, recorded: true,
		note: `When the refund guide changed, Riley asked, "Can I see two sample replies before I start?"
During the outage morning, when complaints piled up, Riley stayed in the support Slack channel and replied to each thread there.`,
		approve: []evSpec{
			{axis: "intake", polarity: strength, mode: "said", grade: "G2",
				quote:    "Can I see two sample replies before I start?",
				behavior: "Asked for sample replies first when a guide changed",
				joins:    "Asks for sample answers first when given a new support guide"},
			{axis: "channel", polarity: strength, mode: "did", grade: "G1", situation: "The morning complaints piled up",
				quote:    "Riley stayed in the support Slack channel and replied to each thread there",
				behavior: "Stayed in the support Slack channel and replied to each thread there",
				joins:    "Answers right in the Slack channel in weeks when complaints pile up"},
		}},
	{member: "yuna", label: "c3", daysAgo: 7, extracted: true, recorded: true,
		note: `For the new shipping guide Riley said, "Send me a few sample answers and I'll start from those."
In the week the delay complaints piled up, Riley answered customers right in the Slack channel.`,
		approve: []evSpec{
			{axis: "intake", polarity: strength, mode: "said", grade: "G2",
				quote:    "Send me a few sample answers and I'll start from those.",
				behavior: "Asked for sample answers first for a new guide",
				joins:    "Asks for sample answers first when given a new support guide"},
			{axis: "channel", polarity: strength, mode: "did", grade: "G1", situation: "The week delay complaints piled up",
				quote:    "Riley answered customers right in the Slack channel",
				behavior: "Answered customers right in the Slack channel in a week complaints piled up",
				joins:    "Answers right in the Slack channel in weeks when complaints pile up"},
		}},
}

// Open stages — candidates to review (Alex), a record to write (Jordan). The
// prep (Sam) is made with ReselectPrep after the 1:1s above.
var openMeetingsEN = []meetingSpec{
	{member: "minsu", label: "k2", daysAgo: 3, extracted: true,
		note: `We went over this quarter's goals. Alex brought up first wanting to take the settlement batch after the payment module.
An incident alert came in right before a deploy and we looked at it together; without posting in the channel Alex said, "Let me look first," and opened the logs alone. Alex posted the situation in the channel an hour later.
Asked how Alex likes to handle code reviews: "I like to go through reviews all at once in the morning."
Alex told me directly that the late nights lately have been hard.`,
		pending: []evSpec{
			{axis: "blocked", polarity: caution, mode: "did", grade: "G1", situation: "When an incident alert came in",
				quote:    `without posting in the channel Alex said, "Let me look first," and opened the logs alone`,
				behavior: "Checked the logs alone without posting in the channel when an alert came in",
				joins:    "When stuck, works on it alone for half a day before asking"},
			{axis: "feedback", polarity: strength, mode: "said", grade: "G4",
				quote:    "I like to go through reviews all at once in the morning.",
				behavior: "Said they want to go through code reviews together in the morning",
				hyp:      "Goes through code reviews all at once in the morning"},
			{axis: "motivation_drivers", polarity: strength, mode: "said", grade: "G2",
				quote:    "Alex brought up first wanting to take the settlement batch after the payment module.",
				behavior: "Brought up first the work they want to take next",
				hyp:      "Brings up first the work they want to take next"},
		},
		states: []stateCandSpec{{axis: "st_stress", quote: "Alex told me directly that the late nights lately have been hard.", kind: "self_report"}}},
	{member: "jihoon", label: "p1", daysAgo: 2,
		note: `We set the mockup review for this Thursday. Jordan said the items to line up with engineering are not sorted out yet.
Jordan said, "Once this week is over, I'll be fine." There have been late nights lately.
Three new component requests came in at once, so I set the priorities for Jordan.`},
}

var stateCheckSpecsEN = []checkSpec{
	{member: "minsu", meeting: "k1", axis: "st_stress", level: 2, daysAgo: 35, mode: "said", note: `Answered "This month I have some room"`},
	{member: "seoyeon", meeting: "s2", axis: "st_motivation", level: 4, daysAgo: 14, mode: "did", note: "Spoke faster about the new screen and opened it to show first"},
	{member: "seoyeon", axis: "st_energy", level: 3, daysAgo: 7, mode: "did", note: "Ran standup at the usual pace"},
	{member: "yuna", meeting: "c1", axis: "st_stress", level: 4, daysAgo: 21, mode: "said", note: "Said they skipped lunch on a few days"},
}

var workSpecsEN = []workSpec{
	{member: "minsu", typ: "Feature work", title: "Payment module refactor", status: store.WorkDone, estimate: 12, by: "me", startedAgo: 45, finishedAgo: 38, actual: 14},
	{member: "minsu", typ: "Feature work", title: "Settlement batch design doc", status: store.WorkDone, estimate: 6, by: "member", startedAgo: 30, finishedAgo: 27, actual: 5},
	{member: "minsu", typ: "Bug fix", title: "Coupon applied twice", status: store.WorkDone, estimate: 3, by: "me", startedAgo: 20, finishedAgo: 19, actual: 4},
	{member: "minsu", typ: "Feature work", title: "Settlement batch build", status: store.WorkInProgress, estimate: 16, by: "member", startedAgo: 6},
	{member: "minsu", typ: "Bug fix", title: "Look into delayed notifications", status: store.WorkPlanned, estimate: 4, by: "me"},
	{member: "seoyeon", typ: "Feature work", title: "Login screen", status: store.WorkDone, estimate: 10, by: "me", startedAgo: 29, finishedAgo: 22, actual: 12},
	{member: "seoyeon", typ: "Feature work", title: "Clean up the button component", status: store.WorkDone, estimate: 4, by: "member", startedAgo: 15, finishedAgo: 13, actual: 3},
	{member: "seoyeon", typ: "Bug fix", title: "Fix the login error message", status: store.WorkDone, estimate: 2, by: "me", startedAgo: 9, finishedAgo: 8, actual: 2.5},
	{member: "seoyeon", typ: "Feature work", title: "Payment screen redesign", status: store.WorkInProgress, estimate: 14, by: "member", startedAgo: 4},
	{member: "seoyeon", typ: "Code review", title: "Accessibility check review", status: store.WorkPlanned, estimate: 3, by: "me"},
}
