package slackpull

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/store"
)

// 자동 반영: 추출이 끝나면 승인 없이 근거가 되고(auto_at), 성향 다시 계산을 부른다.
func TestAutoAppliesAfterExtraction(t *testing.T) {
	f := newFixture(t, true)
	var heard []string
	f.svc.Auto, f.svc.OnEvidence = true, func(id string) { heard = append(heard, id) }
	p := f.receive(t, f.upload())
	cands, _ := f.st.ListSourceCandidates(context.Background(), store.SourceSlack, p.ID)
	if len(cands) != 1 || cands[0].State != store.CandidateApproved || cands[0].Decision == nil {
		t.Fatalf("candidates %+v", cands)
	}
	if count(t, f.st, `SELECT COUNT(*) FROM evidence WHERE auto_at IS NOT NULL AND source_kind = 'slack' AND mode = 'said' AND grade = 'G2'`) != 1 {
		t.Fatal("the candidate did not become auto evidence ('말' G2)")
	}
	if len(heard) != 1 || heard[0] != f.member.ID {
		t.Fatalf("re-draft asked for %v", heard)
	}
	// 팀장이 직접 승인한 근거는 auto_at 이 비어 있다(확정).
	if count(t, f.st, `SELECT COUNT(*) FROM evidence WHERE auto_at IS NULL`) != 0 {
		t.Fatal("auto evidence stored as the owner's")
	}
}

// 승인 규칙과 보류 규칙은 그대로: 인용 미확인·민감·되돌림 확인 필요·성씨 붙임 미확인은 검토 대기로 남는다.
// 새 가설 문장은 판단하는 말이 아니면 함께 만든다.
func TestAutoApplyKeepsHoldRules(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	p := f.receive(t, f.upload()) // Auto 꺼짐: 후보는 검토 전
	base := meetings.Payload{AxisKey: "blocked", Mode: "said", Grade: "G2", Quote: "리뷰는 오전에 몰아서 볼게요", QuoteVerified: true,
		Relation: "new", SensitiveFlags: []string{}, NeedsCheck: []string{}, Adjusted: nil}
	withNew := base
	withNew.ProposedStatement = "리뷰를 한 번에 몰아서 본다"
	judging := base
	judging.ProposedStatement = "게으르다"
	unverified := base
	unverified.QuoteVerified = false
	sensitive := base
	sensitive.SensitiveFlags = []string{"health"}
	needsCheck := base
	needsCheck.NeedsCheck = []string{"[인물1]"}
	cands := []store.NewCandidate{}
	for _, pl := range []meetings.Payload{withNew, judging, unverified, sensitive, needsCheck} {
		b, err := json.Marshal(pl)
		if err != nil {
			t.Fatal(err)
		}
		cands = append(cands, store.NewCandidate{Payload: b, SensitiveFlags: pl.SensitiveFlags, State: store.CandidatePending})
	}
	if err := f.st.ReplaceSourceCandidates(ctx, f.member.ID, store.SourceSlack, p.ID, cands); err != nil {
		t.Fatal(err)
	}
	res, err := f.svc.AutoApply(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied[f.member.ID] != 2 || res.Held != 3 {
		t.Fatalf("result %+v", res)
	}
	if count(t, f.st, `SELECT COUNT(*) FROM evidence_candidates WHERE state = 'pending'`) != 3 {
		t.Fatal("held candidates did not stay pending")
	}
	if count(t, f.st, `SELECT COUNT(*) FROM hypotheses WHERE statement = '리뷰를 한 번에 몰아서 본다'`) != 1 ||
		count(t, f.st, `SELECT COUNT(*) FROM hypotheses`) != 1 {
		t.Fatal("hypotheses: the proposed sentence should be made, the judging one not")
	}

	// 성씨 붙임 확인은 자동 반영을 막지 않는다 — 확인 알림은 남고, 팀장이 직접 승인할 때만 먼저 확인한다.
	n := meetings.Notes{Joined: []meetings.Joined{{Text: "김지은", Token: "[인물1]", Display: "지은"}}}
	if err := f.st.SetSlackPullExtraction(ctx, p.ID, store.ExtractionDone, meetings.EncodeNotes(n)); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(base)
	sens, _ := json.Marshal(sensitive)
	if err := f.st.ReplaceSourceCandidates(ctx, f.member.ID, store.SourceSlack, p.ID, []store.NewCandidate{
		{Payload: b, SensitiveFlags: []string{}, State: store.CandidatePending},
		{Payload: sens, SensitiveFlags: sensitive.SensitiveFlags, State: store.CandidatePending},
	}); err != nil {
		t.Fatal(err)
	}
	if res, err := f.svc.AutoApply(ctx, f.member.ID); err != nil || res.Applied[f.member.ID] != 1 || res.Held != 1 {
		t.Fatalf("joins unconfirmed: %+v %v", res, err)
	}
	stored, _ := f.st.ListSourceCandidates(ctx, store.SourceSlack, p.ID)
	var held store.Candidate
	for _, c := range stored {
		if c.State == store.CandidatePending {
			held = c
		}
	}
	if _, err := f.svc.Approve(ctx, p.ID, held.ID, meetings.Approval{}); !errors.Is(err, meetings.ErrJoinsUnconfirmed) {
		t.Fatalf("the owner's own approval should ask for the check first: %v", err)
	}
	if err := f.svc.ConfirmJoins(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Approve(ctx, p.ID, held.ID, meetings.Approval{}); err != nil {
		t.Fatalf("after the check: %v", err)
	}
}

// 웹에서 다시 뽑기(POST /slack/pulls/{id}/extract → Service.Extract)도 수집 업로드와 같이 자동 반영한다.
func TestAutoAppliesAfterReextract(t *testing.T) {
	f := newFixture(t, true)
	ctx := context.Background()
	p := f.receive(t, f.upload()) // Auto 꺼짐: 후보는 검토 전
	if count(t, f.st, `SELECT COUNT(*) FROM evidence_candidates WHERE state = 'pending'`) != 1 {
		t.Fatal("the upload should leave one pending candidate while Auto is off")
	}
	f.svc.Auto = true
	if _, err := f.svc.Extract(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if count(t, f.st, `SELECT COUNT(*) FROM evidence WHERE auto_at IS NOT NULL AND source_kind = 'slack'`) != 1 {
		t.Fatal("re-extracting did not apply the candidate")
	}
}
