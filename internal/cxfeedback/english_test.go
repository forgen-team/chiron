package cxfeedback

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/llm"
	"github.com/forgen-team/chiron/internal/store"
)

// enLinkGen links every message to the first feature with an English reason that judges the builder.
type enLinkGen struct{ sent []string }

func (g *enLinkGen) Create(_ context.Context, _ string, req llm.MessagesRequest) (llm.MessagesResult, error) {
	g.sent = append(g.sent, req.System+"\n"+req.User)
	var in Input
	if err := json.Unmarshal([]byte(req.User[strings.Index(req.User, "{"):]), &in); err != nil {
		return llm.MessagesResult{}, err
	}
	reasons := []string{"The developer who built it was careless", "Mentions the booking screen"}
	links := []any{}
	for i, fb := range in.Feedback {
		links = append(links, link(fb.Ref, in.Features[0].Ref, "complaint", 0.7, reasons[i%2]))
	}
	b, err := json.Marshal(map[string]any{"links": links})
	return llm.MessagesResult{Text: string(b), Model: "fake"}, err
}

// 영어로 쓴 사람 평가 까닭(끝에서 끝까지)은 비우고, 글의 말을 가리키는 까닭은 남긴다.
func TestSuggestClearsEnglishPersonJudgment(t *testing.T) {
	f := newFixture(t)
	gen := &enLinkGen{}
	f.svc.Sender = aisend.New(gen, f.st, f.st)
	ctx := context.Background()
	merged := now.Add(-72 * time.Hour).UTC().Format(time.RFC3339)
	if _, err := f.svc.ReceivePRs(ctx, PRUpload{Repo: "acme/app", PRs: []IncomingPR{{Number: 12, Title: "Booking screen", URL: "https://github.com/acme/app/pull/12", MergedAt: merged, Author: "sarah"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ReceiveFeedback(ctx, FeedbackUpload{ChannelID: "C0CXDESK1", Messages: []IncomingMessage{
		msg(6, 1, "Saving a booking fails"), msg(5, 2, "The booking screen is slow")}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Suggest(ctx); err != nil {
		t.Fatal(err)
	}
	list, err := f.st.ListCXFeedback(ctx, store.CXFeedbackFilter{State: store.CXPending})
	if err != nil || len(list) != 2 {
		t.Fatalf("pending %v %v", list, err)
	}
	reasons := map[string]bool{}
	for _, it := range list {
		if it.Suggestion != nil && it.Suggestion.Reason != nil {
			reasons[*it.Suggestion.Reason] = true
		}
	}
	if len(reasons) != 1 || !reasons["Mentions the booking screen"] {
		t.Fatalf("reasons %v", reasons)
	}
	for _, r := range []string{"Blame is on the team that shipped it", "The engineers were lazy", "Not the author's fault"} {
		if !judgesPeople(r) {
			t.Errorf("%q kept", r)
		}
	}
	if judgesPeople("The export button is faulty after the update") {
		t.Error("a sentence about the feature was cleared")
	}
}
