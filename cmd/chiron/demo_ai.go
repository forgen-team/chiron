package main

import (
	"context"

	"github.com/forgen-team/chiron/internal/claudecli"
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/forgen-team/chiron/internal/llm"
)

// demoAI is both the status source and the generator of the 예시 모드: it never reaches a
// model. Create answers "unavailable" (the API turns it into 503 + the demo message).
type demoAI struct{}

func (demoAI) Status(context.Context) claudecli.Status {
	return claudecli.Status{Code: handlers.CodeDemoMode}
}

func (demoAI) Create(context.Context, string, llm.MessagesRequest) (llm.MessagesResult, error) {
	return llm.MessagesResult{}, &llm.LLMError{Message: "demo mode: AI is off", Err: llm.ErrGenerationUnavailable, Code: handlers.CodeDemoMode}
}
