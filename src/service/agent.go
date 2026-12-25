package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"daix-be/src/middleware"
	"daix-be/src/repository"

	"github.com/gin-gonic/gin"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
)

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type agentSession struct {
	userID uint64
	// 互斥锁
	mu sync.Mutex
	// 当前 session 的历史消息
	history []chatMessage
	// 上一轮 run
	previous client.WorkflowRun
	prompt   string
}

type agentRequest struct {
	SessionID string `json:"session_id"`
	Prompt    string `json:"prompt" binding:"required"`
}

type agentRunResponse struct {
	SessionID  string  `json:"session_id,omitempty"`
	WorkflowID string  `json:"workflow_id"`
	RunID      string  `json:"run_id"`
	Status     string  `json:"status"`
	Result     *string `json:"result,omitempty"`
}

// 承接 credits 的一些方法
type runStore interface {
	ChargeRun(context.Context, string, uint64) error
	CheckRunOwner(context.Context, string, uint64) error
	SetRunStatus(context.Context, string, string, string) error
}

type AgentService struct {
	Runs           runStore
	sessions       sync.Map // session ID -> *agentSession
	streams        sync.Map // 运行 ID 对应的消息流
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

	userID := c.GetUint64(middleware.UserIDKey)
	sessionID := request.SessionID
	session := &agentSession{userID: userID}
	if sessionID == "" {
		sessionID = rand.Text()
	} else {
		stored, ok := s.sessions.Load(sessionID)
		if !ok || stored.(*agentSession).userID != userID {
			c.JSON(http.StatusNotFound, gin.H{"error": "agent session not found"})
			return
		}
		session = stored.(*agentSession)
	}
	if !session.mu.TryLock() {
		c.JSON(http.StatusConflict, gin.H{"error": "agent session is busy"})
		return
	}
	defer session.mu.Unlock()

	if prev := session.previous; prev != nil {
		// 取上一轮 run ，未完成就不推进这一轮了
		desc, err := s.temporalClient.DescribeWorkflow(ctx, prev.GetID(), prev.GetRunID())
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "unable to query previous run"})
			return
		}
		switch desc.Status {
		case enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED:
			var reply struct {
				Result string `json:"result"`
			}
			if err := prev.Get(ctx, &reply); err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "unable to read previous result"})
				return
			}
			session.history = append(session.history, chatMessage{"user", session.prompt}, chatMessage{"assistant", reply.Result})
			if len(session.history) > 10 {
				session.history = slices.Clone(session.history[len(session.history)-10:])
			}
		case enumspb.WORKFLOW_EXECUTION_STATUS_FAILED, enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED,
			enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED, enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT:
			// 失败的轮次不进入对话历史。
		default:
			c.JSON(http.StatusConflict, gin.H{"error": "agent session is busy"})
			return
		}
		session.previous = nil
	}
	input := struct {
		Prompt  string        `json:"prompt"`
		History []chatMessage `json:"history,omitempty"`
	}{request.Prompt, session.history}
	workflowID := "agent-" + rand.Text()
	if err := s.Runs.ChargeRun(ctx, workflowID, userID); err != nil {
		if errors.Is(err, repository.ErrInsufficientCredits) {
			c.JSON(http.StatusPaymentRequired, gin.H{"error": "insufficient credits"})
			return
		}
		creditError(c, err)
		return
	}
	run, err := s.startStreamingRun(workflowID, userID, input)
	if err != nil {
		log.Printf("start agent workflow: %v", err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "unable to start agent workflow", "workflow_id": workflowID})
		return
	}

	session.previous = run
	session.prompt = request.Prompt
	if request.SessionID == "" {
		s.sessions.Store(sessionID, session)
	}

	c.JSON(http.StatusAccepted, agentRunResponse{
		SessionID:  sessionID,
		WorkflowID: run.GetID(),
		RunID:      run.GetRunID(),
		Status:     "running",
	})
}

func (s *AgentService) GetRun(c *gin.Context) {
	workflowID := c.Param("workflowID")
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	userID := c.GetUint64(middleware.UserIDKey)
	if err := s.Runs.CheckRunOwner(ctx, workflowID, userID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "agent workflow not found"})
			return
		}
		creditError(c, err)
		return
	}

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
