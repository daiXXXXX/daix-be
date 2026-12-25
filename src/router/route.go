package router

import (
	"database/sql"
	"net/http"
	"os"

	"daix-be/src/auth"
	"daix-be/src/middleware"
	"daix-be/src/repository"
	"daix-be/src/service"

	"github.com/gin-gonic/gin"
	"go.temporal.io/sdk/client"
)

func New(temporalClient client.Client, db *sql.DB, tokens *auth.Tokens) *gin.Engine {
	router := gin.Default()
	healthRoutes := router.Group("/health")
	healthRoutes.GET("", service.Health)
	healthRoutes.GET("/mysql", service.MySQLHealth(db))

	accounts := router.Group("", func(c *gin.Context) {
		if db == nil || tokens == nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "authentication not configured"})
		}
	})
	// auth 相关
	users := service.UserService{Users: repository.UserRepository{DB: db}, Tokens: tokens}
	authRoutes := accounts.Group("/auth")
	authRoutes.POST("/register", users.Register)
	authRoutes.POST("/login", users.Login)
	userRoutes := accounts.Group("/user", middleware.RequireLogin(tokens))
	userRoutes.GET("/me", users.Me)

	// 计费
	credits := service.CreditService{Credits: repository.CreditRepository{DB: db}}
	creditRoutes := accounts.Group("/credits", middleware.RequireLogin(tokens))
	creditRoutes.GET("/balance", credits.Balance)
	creditRoutes.GET("/ledger", credits.Ledger)

	// admin
	adminRoutes := accounts.Group("/admin", middleware.RequireLogin(tokens), middleware.RequireAdmin(users.Users))
	adminRoutes.POST("/credits/grant", credits.Grant)

	// projects
	projects := service.ProjectService{Projects: repository.ProjectRepository{DB: db}}
	projectRoutes := accounts.Group("/projects", middleware.RequireLogin(tokens))
	projectRoutes.POST("", projects.Create)
	projectRoutes.GET("", projects.List)
	projectRoutes.GET("/:id", projects.Get)
	projectRoutes.PUT("/:id", projects.Update)
	projectRoutes.DELETE("/:id", projects.Delete)

	// worker
	agent := service.NewAgentService(temporalClient)
	agent.Runs = credits.Credits
	agentRoutes := accounts.Group("/agent", middleware.RequireLogin(tokens))
	agentRoutes.POST("/runs", agent.StartRun)
	agentRoutes.GET("/runs/:workflowID", agent.GetRun)
	agentRoutes.GET("/streams/:runID", agent.StreamRun)

	// 接收 Worker 的流式回调。
	callbackToken, _ := os.LookupEnv("AGENT_CALLBACK_TOKEN")
	internalAgent := router.Group("/internal/agent", middleware.RequireAgentCallback(callbackToken))
	internalAgent.POST("/runs/:runID/chunks", agent.ReceiveChunk)

	return router
}
