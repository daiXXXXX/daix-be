package service

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
)

type agentRequest struct {
	Prompt string `json:"prompt" binding:"required"`
}

type agentRunResponse struct {
	WorkflowID string  `json:"workflow_id"`
	RunID      string  `json:"run_id"`
	Status     string  `json:"status"`
	Result     *string `json:"result,omitempty"`
}

type AgentService struct {
	temporalClient client.Client
}

func NewAgentService(temporalClient client.Client) *AgentService {
	return &AgentService{temporalClient: temporalClient}
}

func (s *AgentService) StartRun(c *gin.Context) {
	var request agentRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "prompt must be a non-empty string"})
		return
	}
	if strings.TrimSpace(request.Prompt) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "prompt must be a non-empty string"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	run, err := s.temporalClient.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:        "agent-" + rand.Text(),
		TaskQueue: "daix-agent",
	}, "Agent_Workflow", request)
	if err != nil {
		log.Printf("start agent workflow: %v", err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "unable to start agent workflow"})
		return
	}

	c.JSON(http.StatusAccepted, agentRunResponse{
		WorkflowID: run.GetID(),
		RunID:      run.GetRunID(),
		Status:     "running",
	})
}

func (s *AgentService) GetRun(c *gin.Context) {
	workflowID := c.Param("workflowID")
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	description, err := s.temporalClient.DescribeWorkflow(ctx, workflowID, "")
	if err != nil {
		var notFound *serviceerror.NotFound
		if errors.As(err, &notFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "agent workflow not found"})
			return
		}
		log.Printf("describe agent workflow %s: %v", workflowID, err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "unable to query agent workflow"})
		return
	}

	response := agentRunResponse{
		WorkflowID: workflowID,
		RunID:      description.WorkflowExecution.RunID,
		Status:     strings.ToLower(description.Status.String()),
	}
	if description.Status == enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED {
		var result struct {
			Result string `json:"result"`
		}
		err := s.temporalClient.GetWorkflow(ctx, workflowID, response.RunID).Get(ctx, &result)
		if err != nil {
			log.Printf("get agent workflow result %s: %v", workflowID, err)
			c.JSON(http.StatusBadGateway, gin.H{"error": "unable to read agent workflow result"})
			return
		}
		response.Result = &result.Result
	}

	c.JSON(http.StatusOK, response)
}
