package service_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"daix-be/src/router"

	"go.temporal.io/sdk/client"
)

type streamClient struct {
	client.Client
	run *testRun
}

func (c streamClient) ExecuteWorkflow(context.Context, client.StartWorkflowOptions, any, ...any) (client.WorkflowRun, error) {
	return c.run, nil
}

type testRun struct {
	client.WorkflowRun
	finish chan error
}

func (r *testRun) GetID() string    { return "workflow-1" }
func (r *testRun) GetRunID() string { return "run-1" }
func (r *testRun) Get(ctx context.Context, dest any) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-r.finish:
		if err != nil {
			return err
		}
		return json.Unmarshal([]byte(`{"result":"最终答案"}`), dest)
	}
}

func TestStreamRun(t *testing.T) {
	run := &testRun{finish: make(chan error, 1)}
	defer close(run.finish)
	handler := router.New(streamClient{run: run}, nil, nil)
	call := testRequest(t, handler)
	call("POST", "/agent/runs", `{"prompt":"你好"}`, "", 202)
	const callback = "/internal/agent/runs/run-1/chunks"
	const stream = "/agent/streams/run-1"
	call("GET", "/agent/streams/unknown", "", "", 404)
	call("POST", callback, `{"attempt":1,"seq":0,"text":"无效"}`, "", 400)
	const first = `{"attempt":1,"seq":1,"text":"你好\n"}`
	const second = `{"attempt":1,"seq":2,"text":"世界"}`
	const retry = `{"attempt":2,"seq":1,"text":"重试"}`
	call("POST", callback, first, "", 204)
	call("POST", "/internal/agent/runs/other/chunks", first, "", 404)

	server := httptest.NewServer(handler)
	defer server.Close()
	httpClient := &http.Client{Timeout: 4 * time.Second}
	connect := func() *http.Response {
		t.Helper()
		res, err := httpClient.Get(server.URL + stream)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
			res.Body.Close()
			t.Fatal("expected event stream")
		}
		return res
	}

	// 必须在工作流结束前就能分别读到提前到达和实时推送的分片。
	res := connect()
	defer res.Body.Close()
	reader := bufio.NewReader(res.Body)
	event := func(name, data string) string {
		return "event:" + name + "\ndata:" + data + "\n\n"
	}
	expect := func(want string) {
		t.Helper()
		got := make([]byte, len(want))
		if _, err := io.ReadFull(reader, got); err != nil || string(got) != want {
			t.Fatalf("stream got %q (%v), want %q", got, err, want)
		}
	}
	expect(event("chunk", first))
	call("POST", callback, first, "", 204)
	call("POST", callback, second, "", 204)
	expect(event("chunk", second))
	res.Body.Close()

	// 断开连接不取消工作流。重新订阅后，旧尝试的迟到分片应被忽略。
	call("POST", callback, retry, "", 204)
	call("POST", callback, second, "", 204)
	run.finish <- nil
	reconnected := connect()
	defer reconnected.Body.Close()
	body, err := io.ReadAll(reconnected.Body)
	want := event("chunk", first) + event("chunk", second) + event("chunk", retry) +
		event("done", `{"result":"最终答案"}`)
	if err != nil || string(body) != want {
		t.Fatalf("replay got %q (%v), want %q", body, err, want)
	}
}

func TestStreamRunFailure(t *testing.T) {
	run := &testRun{finish: make(chan error, 1)}
	run.finish <- errors.New("internal failure")
	handler := router.New(streamClient{run: run}, nil, nil)
	call := testRequest(t, handler)
	call("POST", "/agent/runs", `{"prompt":"你好"}`, "", 202)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", "/agent/streams/run-1", nil))
	if w.Body.String() != "event:failed\ndata:{\"status\":\"failed\"}\n\n" {
		t.Fatalf("unexpected failure event %q", w.Body.String())
	}
}
