package service

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type agentChunk struct {
	Attempt int    `json:"attempt" binding:"gte=1"`
	Seq     int    `json:"seq" binding:"gte=1"`
	Text    string `json:"text" binding:"required"`
}

func (s *AgentService) ReceiveChunk(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	var chunk agentChunk
	if err := c.ShouldBindJSON(&chunk); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expected positive attempt and seq and non-empty text"})
		return
	}

	id := c.Param("runID")
	value, ok := s.streams.Load(id)
	if !ok {
		// 极快的 Worker 可能在 ExecuteWorkflow 返回运行 ID 前就发来首块。
		s.starting.Lock()
		value, ok = s.streams.Load(id)
		s.starting.Unlock()
		if !ok {
			c.JSON(http.StatusNotFound, gin.H{"error": "agent stream not found"})
			return
		}
	}

	stream := value.(*runStream)
	stream.mu.Lock()
	defer stream.mu.Unlock()
	if !stream.finished {
		// Worker 同步按序回调，忽略重复分片和旧尝试的迟到消息。
		if n := len(stream.chunks); n > 0 {
			last := stream.chunks[n-1]
			if chunk.Attempt < last.Attempt || (chunk.Attempt == last.Attempt && chunk.Seq <= last.Seq) {
				c.Status(http.StatusNoContent)
				return
			}
		}
		if stream.bytes+len(chunk.Text) > 4<<20 || len(stream.chunks) >= 65536 {
			c.Status(http.StatusRequestEntityTooLarge)
			return
		}
		stream.chunks = append(stream.chunks, chunk)
		stream.bytes += len(chunk.Text)
		close(stream.changed)
		stream.changed = make(chan struct{})
	}
	c.Status(http.StatusNoContent)
}
