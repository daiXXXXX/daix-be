package service

import (
	"context"
	"log"
	"net/http"
	"sync"
	"time"

	"daix-be/src/middleware"

	"github.com/gin-gonic/gin"
	"go.temporal.io/sdk/client"
)

const runTimeout = 24 * time.Hour

// 每个订阅者用独立游标读取只追加的分片，慢连接不会阻塞 Worker 回调。
type runStream struct {
	userID     uint64
	mu         sync.Mutex
	changed    chan struct{}
	registered bool
	chunks     []agentChunk
	bytes      int
	finished   bool
	result     *string
}

// 返回持有锁的消息流，调用方负责解锁。回调和启动流程可以按任意顺序到达。
func (s *AgentService) lockStream(id string) *runStream {
	for {
		value, ok := s.streams.Load(id)
		if !ok {
			value, _ = s.streams.LoadOrStore(id, &runStream{changed: make(chan struct{})})
		}
		stream := value.(*runStream)
		stream.mu.Lock()
		// 等锁期间孤立流可能已被回收，不能继续往旧对象写入。
		if current, _ := s.streams.Load(id); current == stream {
			return stream
		}
		stream.mu.Unlock()
	}
}

// 即使清理过期 stream
func (s *AgentService) expireOrphan(id string, stream *runStream) {
	stream.mu.Lock()
	defer stream.mu.Unlock()
	if !stream.registered {
		s.streams.CompareAndDelete(id, stream)
	}
}

func (s *AgentService) startStreamingRun(workflowID string, userID uint64, input any) (client.WorkflowRun, error) {
	// 预扣已提交，浏览器断开不能取消向 Temporal 提交任务。
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	run, err := s.temporalClient.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:                       workflowID,
		TaskQueue:                "daix-agent",
		WorkflowExecutionTimeout: runTimeout,
	}, "Agent_Workflow", input)
	if err != nil {
		if startRejected(err) {
			s.recordRun(workflowID, "", "rejected")
		}
		return nil, err
	}
	id := run.GetRunID()
	s.recordRun(workflowID, id, "running")
	stream := s.lockStream(id)
	stream.userID = userID
	stream.registered = true
	stream.mu.Unlock()
	go func() {
		// 独立于提交请求和浏览器连接，只等待一次 Temporal 最终结果。
		// 给 Temporal 留出传递超时终态的时间。本地超时本身不触发退款。
		ctx, cancel := context.WithTimeout(context.Background(), runTimeout+time.Minute)
		defer cancel()
		var reply struct {
			Result string `json:"result"`
		}
		// run.Get成功返回，代表这次stream结束
		err := run.Get(ctx, &reply)
		if err != nil {
			log.Printf("wait for agent workflow run %s: %v", id, err)
			s.checkRun(context.Background(), workflowID, id)
		} else {
			s.recordRun(workflowID, id, "completed")
		}
		stream.mu.Lock()
		if err == nil {
			stream.result = &reply.Result
		}
		stream.finished = true
		close(stream.changed)
		stream.mu.Unlock()

		// 保留短时间供迟到的订阅和断线重连回放。
		time.AfterFunc(2*time.Minute, func() { s.streams.CompareAndDelete(id, stream) })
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
	stream.mu.Lock()
	registered := stream.registered && stream.userID == c.GetUint64(middleware.UserIDKey)
	stream.mu.Unlock()
	if !registered {
		c.JSON(http.StatusNotFound, gin.H{"error": "agent stream not found"})
		return
	}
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
