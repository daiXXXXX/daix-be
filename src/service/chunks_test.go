package service

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestOrphanCleanup(t *testing.T) {
	s := NewAgentService(nil)
	const id = "early"
	first := s.lockStream(id)
	first.mu.Unlock()
	s.expireOrphan(id, first)
	if _, ok := s.streams.Load(id); ok {
		t.Fatal("孤立流未清理")
	}

	next := s.lockStream(id)
	next.mu.Unlock()
	s.expireOrphan(id, first)
	if got, _ := s.streams.Load(id); got != next {
		t.Fatal("旧定时器误删了同 ID 的新流")
	}

	next.mu.Lock()
	next.registered = true
	next.mu.Unlock()
	s.expireOrphan(id, next)
	if got, _ := s.streams.Load(id); got != next {
		t.Fatal("已接管的流被误删")
	}
}

func TestConcurrentStreamCreation(t *testing.T) {
	s := NewAgentService(nil)
	const count = 32
	start := make(chan struct{})
	results := make(chan *runStream, count)
	for range count {
		go func() {
			<-start
			stream := s.lockStream("same")
			stream.mu.Unlock()
			results <- stream
		}()
	}
	close(start)
	first := <-results
	for i := 1; i < count; i++ {
		if <-results != first {
			t.Fatal("相同 Run ID 创建了多个可见流")
		}
	}
}

func TestCallbackIndependentRuns(t *testing.T) {
	s := NewAgentService(nil)
	busy := s.lockStream("busy")
	defer busy.mu.Unlock()

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Params = gin.Params{{Key: "runID", Value: "other"}}
	ctx.Request = httptest.NewRequest("POST", "/", strings.NewReader(`{"attempt":1,"seq":1,"text":"首块"}`))
	done := make(chan struct{})
	go func() {
		s.ReceiveChunk(ctx)
		close(done)
	}()
	select {
	case <-done:
		if ctx.Writer.Status() != 204 {
			t.Fatalf("回调状态 %d", ctx.Writer.Status())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("其他 Run 阻塞了回调")
	}
}

func TestReadChunkRejectsAmbiguousFields(t *testing.T) {
	for _, body := range []string{
		`{"attempt":1,"seq":1,"seq":2,"text":"x"}`,
		`{"attempt":1,"Seq":1,"text":"x"}`,
		`{"attempt":1,"seq":1,"text":"x","other":true}`,
		`{"attempt":1,"seq":1,"text":"x"}{}`,
	} {
		if _, ok := readChunk(strings.NewReader(body)); ok {
			t.Fatal("不应接受有歧义的分片")
		}
	}
}
