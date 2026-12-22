package service

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

type agentChunk struct {
	Attempt int    `json:"attempt"`
	Seq     int    `json:"seq"`
	Text    string `json:"text"`
}

// 只接受三个名称精确匹配且不重复的字段，防止重复序号绕过去重。
func readChunk(body io.Reader) (agentChunk, bool) {
	decoder := json.NewDecoder(body)
	var chunk agentChunk
	if start, err := decoder.Token(); err != nil || start != json.Delim('{') {
		return chunk, false
	}
	fields := map[string]any{"attempt": &chunk.Attempt, "seq": &chunk.Seq, "text": &chunk.Text}
	for decoder.More() {
		key, err := decoder.Token()
		name, ok := key.(string)
		if err != nil || !ok || fields[name] == nil || decoder.Decode(fields[name]) != nil {
			return chunk, false
		}
		delete(fields, name)
	}
	end, err := decoder.Token()
	return chunk, err == nil && end == json.Delim('}') && decoder.Decode(new(any)) == io.EOF &&
		chunk.Attempt > 0 && chunk.Seq > 0 && chunk.Text != ""
}

func (s *AgentService) ReceiveChunk(c *gin.Context) {
	chunk, ok := readChunk(c.Request.Body)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expected positive attempt and seq and non-empty text"})
		return
	}

	id := c.Param("runID")
	stream := s.lockStream(id)
	defer stream.mu.Unlock()
	if !stream.finished {
		// 只从首块开始计时，后续回调不能延长孤立流的寿命。
		if !stream.registered && len(stream.chunks) == 0 {
			time.AfterFunc(30*time.Second, func() { s.expireOrphan(id, stream) })
		}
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
