package main

import (
	"daix-be/service"

	"github.com/gin-gonic/gin"
	"go.temporal.io/sdk/client"
)

func newRouter(temporalClient client.Client) *gin.Engine {
	router := gin.Default()
	router.GET("/health", service.Health)

	agent := service.NewAgentService(temporalClient)
	agentRoutes := router.Group("/agent")
	agentRoutes.POST("/runs", agent.StartRun)
	agentRoutes.GET("/runs/:workflowID", agent.GetRun)

	return router
}
