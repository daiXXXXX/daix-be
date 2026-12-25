package service

import (
	"context"
	"errors"
	"log"
	"time"

	"daix-be/src/repository"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
)

// 仅处理明确拒绝启动的错误，网络中断时工作流可能已经启动。
func startRejected(err error) bool {
	var invalid *serviceerror.InvalidArgument
	var denied *serviceerror.PermissionDenied
	var missing *serviceerror.NamespaceNotFound
	var precondition *serviceerror.FailedPrecondition
	return errors.As(err, &invalid) || errors.As(err, &denied) || errors.As(err, &missing) || errors.As(err, &precondition)
}

func (s *AgentService) recordRun(workflowID, runID, status string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Runs.SetRunStatus(ctx, workflowID, runID, status); err != nil {
		log.Printf("record run %s status %s: %v", workflowID, status, err)
	}
}

// 只有 Temporal 的执行状态能确认失败和超时，不能直接按 run.Get 的错误退款。
func (s *AgentService) checkRun(ctx context.Context, workflowID, runID string) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	desc, err := s.temporalClient.DescribeWorkflow(ctx, workflowID, runID)
	if err != nil {
		log.Printf("check run %s: %v", workflowID, err)
		return
	}
	var status string
	switch desc.Status {
	case enumspb.WORKFLOW_EXECUTION_STATUS_FAILED:
		status = "failed"
	case enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT:
		status = "timed_out"
	case enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED:
		status = "completed"
	case enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED:
		status = "canceled"
	case enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED:
		status = "terminated"
	case enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING:
		if runID != "" {
			return
		}
		status = "running"
	default:
		return
	}
	s.recordRun(workflowID, desc.WorkflowExecution.RunID, status)
}

// 服务重启或即时退款失败时，从扣款时注册的记录继续处理。
func ReconcileRefunds(ctx context.Context, temporalClient client.Client, credits repository.CreditRepository) {
	s := AgentService{temporalClient: temporalClient, Runs: credits}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		after := ""
		for ctx.Err() == nil {
			queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			tasks, err := credits.PendingRefunds(queryCtx, after)
			cancel()
			if err != nil {
				log.Printf("list pending refunds: %v", err)
				break
			}
			if len(tasks) == 0 {
				break
			}
			for _, task := range tasks {
				if ctx.Err() != nil {
					return
				}
				after = task.WorkflowID
				if task.Status == "starting" || task.Status == "running" {
					s.checkRun(ctx, task.WorkflowID, task.RunID)
					continue
				}
				refundCtx, stop := context.WithTimeout(ctx, 5*time.Second)
				err := credits.RefundRun(refundCtx, task.WorkflowID)
				stop()
				if err != nil {
					log.Printf("retry refund %s: %v", task.WorkflowID, err)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
