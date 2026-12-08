package autodraft

import (
	"context"
	"sync"
	"testing"
	"time"
)

// 같은 팀원을 여러 번 표시해도 한 번만, 한 명씩 차례로 만든다. 만드는 동안 Busy, 끝나면 아님.
func TestQueueCoalescesAndRunsOneAtATime(t *testing.T) {
	var mu sync.Mutex
	drafted := []string{}
	release := make(chan struct{})
	started := make(chan string, 4)
	q := New(func(_ context.Context, id string) error {
		started <- id
		<-release
		mu.Lock()
		drafted = append(drafted, id)
		mu.Unlock()
		return nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q.Mark("a", "b", "a")
	go q.Run(ctx)
	if id := <-started; id != "a" || !q.Busy("a") || !q.Busy("b") || q.Busy("c") {
		t.Fatalf("first %s busy a=%v b=%v", id, q.Busy("a"), q.Busy("b"))
	}
	q.MarkStale("a") // 만드는 중인 팀원은 주기 점검이 다시 넣지 않는다
	q.Mark("b")      // 이미 기다리는 팀원은 한 번만
	release <- struct{}{}
	if id := <-started; id != "b" {
		t.Fatalf("second %s", id)
	}
	q.Mark("b") // 만드는 도중 바뀌면 끝난 뒤 한 번 더
	release <- struct{}{}
	if id := <-started; id != "b" {
		t.Fatalf("third %s", id)
	}
	release <- struct{}{}
	deadline := time.Now().Add(2 * time.Second)
	for q.Busy("b") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(drafted) != 3 || drafted[0] != "a" || drafted[1] != "b" || drafted[2] != "b" || q.Busy("a") || q.Busy("b") {
		t.Fatalf("drafted %v", drafted)
	}
}
