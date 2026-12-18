package service

import (
	"context"
	"crypto/rand"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"go.temporal.io/sdk/client"
)

// 每个订阅者用独立游标读取只追加的分片，慢连接不会阻塞 Worker 回调。
type runStream struct {
	mu       sync.Mutex
	changed  chan struct{}
	chunks   []agentChunk
	bytes    int
	finished bool
	result   *string
}

func (s *AgentService) startStreamingRun(ctx context.Context, input any) (client.WorkflowRun, error) {
	// 允许并发启动，仅未命中运行 ID 的回调需要等待注册完成。
	s.starting.RLock()
	defer s.starting.RUnlock()
	run, err := s.temporalClient.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:        "agent-" + rand.Text(),
		TaskQueue: "daix-agent",
	}, "Agent_Workflow", input)
	if err != nil {
		return nil, err
	}
	id := run.GetRunID()
	stream := &runStream{changed: make(chan struct{})}
	s.streams.Store(id, stream)
	go func() {
		// 独立于提交请求和浏览器连接，只等待一次 Temporal 最终结果。
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		var reply struct {
			Result string `json:"result"`
		}
		// run.Get成功返回，代表这次stream结束
		err := run.Get(ctx, &reply)
		if err != nil {
			log.Printf("wait for agent workflow run %s: %v", id, err)
		}
		stream.mu.Lock()
		if err == nil {
			stream.result = &reply.Result
		}
		stream.finished = true
		close(stream.changed)
		stream.mu.Unlock()

		// 保留短时间供迟到的订阅和断线重连回放。
		time.AfterFunc(2*time.Minute, func() { s.streams.Delete(id) })
	}()
	return run, nil
}

// 转发 stream 消息，通过 sse 发给前端
func (s *AgentService) StreamRun(c *gin.Context) {
	value, ok := s.streams.Load(c.Param("runID"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "agent stream not found"})
		return
	}
	stream := value.(*runStream)
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache, no-transform")
	c.Header("X-Accel-Buffering", "no")
	c.Writer.Flush()

	ctx := c.Request.Context()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	cursor := 0
	for {
		stream.mu.Lock()
		pending := stream.chunks[cursor:]
		changed, finished, result := stream.changed, stream.finished, stream.result
		stream.mu.Unlock()

		for _, chunk := range pending {
			if ctx.Err() != nil {
				return
			}
			c.SSEvent("chunk", chunk)
			c.Writer.Flush()
			cursor++
		}
		if finished {
			if result == nil {
				c.SSEvent("failed", gin.H{"status": "failed"})
			} else {
				c.SSEvent("done", gin.H{"result": *result})
			}
			c.Writer.Flush()
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-heartbeat.C:
			if _, err := c.Writer.WriteString(": keep-alive\n\n"); err != nil {
				return
			}
			c.Writer.Flush()
		}
	}
}
