package service

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
)

func ReceiveChunk(c *gin.Context) {
	var chunk struct {
		Attempt int    `json:"attempt" binding:"gte=1"`
		Seq     int    `json:"seq" binding:"gte=1"`
		Text    string `json:"text" binding:"required"`
	}
	if err := c.ShouldBindJSON(&chunk); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expected positive attempt and seq and non-empty text"})
		return
	}

	log.Printf("agent chunk run_id=%q attempt=%d seq=%d text=%q", c.Param("runID"), chunk.Attempt, chunk.Seq, chunk.Text)
	c.Status(http.StatusNoContent)
}
