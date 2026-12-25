package service_test

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"daix-be/src/middleware"
	"daix-be/src/router"
	"daix-be/src/service"

	"github.com/gin-gonic/gin"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/client"
)

type streamClient struct {
	client.Client
	run      *testRun
	status   enumspb.WorkflowExecutionStatus
	startErr error
}

func (c streamClient) ExecuteWorkflow(_ context.Context, options client.StartWorkflowOptions, _ any, _ ...any) (client.WorkflowRun, error) {
	c.run.workflowID = options.ID
	c.run.timeout = options.WorkflowExecutionTimeout
	if c.startErr != nil {
		return nil, c.startErr
	}
	return c.run, nil
}

func (c streamClient) DescribeWorkflow(_ context.Context, workflowID, runID string) (*client.WorkflowExecutionDescription, error) {
	desc := &client.WorkflowExecutionDescription{}
	desc.Status = c.status
	desc.WorkflowExecution.ID = workflowID
	desc.WorkflowExecution.RunID = runID
	return desc, nil
}

type streamStore struct{}

func (streamStore) ChargeRun(context.Context, string, uint64) error            { return nil }
func (streamStore) CheckRunOwner(context.Context, string, uint64) error        { return nil }
func (streamStore) SetRunStatus(context.Context, string, string, string) error { return nil }

func streamHandler(run *testRun) *gin.Engine {
	agent := service.NewAgentService(streamClient{run: run, status: enumspb.WORKFLOW_EXECUTION_STATUS_FAILED})
	agent.Runs = streamStore{}
	handler := gin.New()
	handler.Use(func(c *gin.Context) { c.Set(middleware.UserIDKey, uint64(101)) })
	handler.POST("/agent/runs", agent.StartRun)
	handler.GET("/agent/streams/:runID", agent.StreamRun)
	handler.POST("/internal/agent/runs/:runID/chunks", middleware.RequireAgentCallback(os.Getenv("AGENT_CALLBACK_TOKEN")), agent.ReceiveChunk)
	return handler
}

type testRun struct {
	client.WorkflowRun
	workflowID string
	timeout    time.Duration
	finish     chan error
}

func (r *testRun) GetID() string    { return r.workflowID }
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
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENT_CALLBACK_TOKEN", hex.EncodeToString(key))
	run := &testRun{finish: make(chan error, 1)}
	defer close(run.finish)
	handler := streamHandler(run)
	call := testRequest(t, handler)
	const callback = "/internal/agent/runs/run-1/chunks"
	const stream = "/agent/streams/run-1"
	call("GET", "/agent/streams/unknown", "", "", 404)
	post := func(path, body, signedBody string, seconds int64, want int) {
		t.Helper()
		stamp := strconv.FormatInt(seconds, 10)
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte("POST\n" + path + "\n" + stamp + "\n" + signedBody))
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("X-Agent-Timestamp", stamp)
		req.Header.Set("X-Agent-Signature", hex.EncodeToString(mac.Sum(nil)))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("回调得到 %d，期望 %d", w.Code, want)
		}
	}
	now := time.Now().Unix()
	const invalid = `{"attempt":1,"seq":0,"text":"无效"}`
	post(callback, invalid, invalid, now, 400)
	const first = `{"attempt":1,"seq":1,"text":"你好\n"}`
	const second = `{"attempt":1,"seq":2,"text":"世界"}`
	const retry = `{"attempt":2,"seq":1,"text":"重试"}`
	call("POST", callback, first, "", 401)
	post(callback, second, first, now, 401)
	post(callback, first, first, now-60, 401)
	post(callback, first, first, now+60, 401)
	post(callback, first, first, now, 204)
	// 首块早于 Go 注册到达，注册前不允许订阅，注册后仍能回放。
	call("GET", stream, "", "", 404)
	call("POST", "/agent/runs", `{"prompt":"你好"}`, "", 202)
	if run.timeout != 24*time.Hour {
		t.Fatalf("workflow timeout = %v", run.timeout)
	}
	post("/internal/agent/runs/other/chunks", first, first, now, 204)
	call("GET", "/agent/streams/other", "", "", 404)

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
	post(callback, first, first, now, 204)
	post(callback, second, second, now, 204)
	expect(event("chunk", second))
	res.Body.Close()

	// 断开连接不取消工作流。重新订阅后，旧尝试的迟到分片应被忽略。
	post(callback, retry, retry, now, 204)
	post(callback, second, second, now, 204)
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

func TestCallbackNotConfigured(t *testing.T) {
	t.Setenv("AGENT_CALLBACK_TOKEN", "")
	call := testRequest(t, router.New(nil, nil, nil))
	call("POST", "/internal/agent/runs/run-1/chunks", `{}`, "", 503)
}

func TestStreamRunFailure(t *testing.T) {
	run := &testRun{finish: make(chan error, 1)}
	run.finish <- errors.New("internal failure")
	handler := streamHandler(run)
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
