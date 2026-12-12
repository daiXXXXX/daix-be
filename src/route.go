package main

import (
	"database/sql"

	"daix-be/src/service"

	"github.com/gin-gonic/gin"
	"go.temporal.io/sdk/client"
)

func newRouter(temporalClient client.Client, db *sql.DB) *gin.Engine {
	router := gin.Default()
	healthRoutes := router.Group("/health")
	healthRoutes.GET("", service.Health)
	healthRoutes.GET("/mysql", service.MySQLHealth(db))

	agent := service.NewAgentService(temporalClient)
	agentRoutes := router.Group("/agent")
	agentRoutes.POST("/runs", agent.StartRun)
	agentRoutes.GET("/runs/:workflowID", agent.GetRun)

	// 供 worker 消费
	internalAgent := router.Group("/internal/agent")
	internalAgent.POST("/runs/:runID/chunks", service.ReceiveChunk)

	return router
}
