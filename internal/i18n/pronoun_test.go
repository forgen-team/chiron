package i18n

import "testing"

func TestNeutralPronouns(t *testing.T) {
	cases := map[string]string{
		"Said he wanted to finish it alone":                          "Said they wanted to finish it alone",
		"Led the incident retrospective himself":                     "Led the incident retrospective themselves",
		"Said she was tired of the same icons":                       "Said they were tired of the same icons",
		"She asks why first, then accepts part of the cut":           "They ask why first, then accept part of the cut",
		"He always tries alone for half a day":                       "They always try alone for half a day",
		"Asked her about her plan":                                   "Asked them about their plan",
		"Shared his notes with the team":                             "Shared their notes with the team",
		"Said the screen was his":                                    "Said the screen was theirs",
		"She's sharing it in the afternoon":                          "They're sharing it in the afternoon",
		"He doesn't ask before trying":                               "They don't ask before trying",
		"Said she finishes the login screen today":                   "Said they finish the login screen today",
		"Shared the checklist one day before the deadline (3 times)": "Shared the checklist one day before the deadline (3 times)",
		"the shelf and the theme":                                    "the shelf and the theme",
		"그는 혼자 끝냈다":                                                  "그는 혼자 끝냈다",
		// 3라운드 N5: 's + 과거분사, 이어지는 동사의 일치, 두 사람.
		"He's been asking for reviews early.":                     "They've been asking for reviews early.",
		"She's already shared the plan":                           "They've already shared the plan",
		"She's on call this week":                                 "They're on call this week",
		"He watches the alerts and fixes them.":                   "They watch the alerts and fix them.",
		"She reviews the PR, tests it and merges it the same day": "They review the PR, test it and merge it the same day",
		"He is on call and answers the pages first":               "They are on call and answer the pages first",
		"He asks first and then tries alone":                      "They ask first and then try alone",
		"He writes docs and tests.":                               "They write docs and tests.",
		"She has finished the module herself.":                    "They have finished the module themselves.",
		"He fixes it. The team reviews it and merges it":          "They fix it. The team reviews it and merges it",
		"He went to the meeting and she asked him why.":           "He went to the meeting and she asked him why.",
		"Shared his notes after she asked":                        "Shared his notes after she asked",
	}
	for in, want := range cases {
		if got := NeutralPronouns(in); got != want {
			t.Errorf("NeutralPronouns(%q) = %q, want %q", in, got, want)
		}
	}
}
