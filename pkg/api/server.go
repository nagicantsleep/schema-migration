package api

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"kantok-migration-worker/internal/config"
	"kantok-migration-worker/internal/db"
	"kantok-migration-worker/internal/logger"
	"kantok-migration-worker/internal/migration"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Server struct {
	router     *gin.Engine
	cfg        *config.Config
	connMgr    *db.ConnectionManager
	jobs       map[string]*JobStatus
	jobsMutex  sync.RWMutex
}

type JobStatus struct {
	ID        string                     `json:"id"`
	Status    string                     `json:"status"`
	Mode      string                     `json:"mode"`
	Tables    []string                   `json:"tables"`
	StartTime time.Time                  `json:"start_time"`
	EndTime   *time.Time                 `json:"end_time,omitempty"`
	Result    *migration.MigrationResult `json:"result,omitempty"`
	Error     string                     `json:"error,omitempty"`
}

type MigrateRequest struct {
	Mode   string   `json:"mode" binding:"required"`
	Tables []string `json:"tables"`
	DryRun bool     `json:"dry_run"`
}

type Response struct {
	Success bool        `json:"success"`
	Message string      `json:"message,omitempty"`
	Data    interface{} `json:"data,omitempty"`
	Error   string      `json:"error,omitempty"`
}

func NewServer(cfg *config.Config, connMgr *db.ConnectionManager) *Server {
	gin.SetMode(gin.ReleaseMode)
	
	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(ginLogger())

	server := &Server{
		router:  router,
		cfg:     cfg,
		connMgr: connMgr,
		jobs:    make(map[string]*JobStatus),
	}

	server.setupRoutes()
	return server
}

func (s *Server) setupRoutes() {
	api := s.router.Group("/api/v1")
	api.Use(s.authMiddleware())
	
	api.POST("/migrate", s.handleMigrate)
	api.GET("/migrate/status/:job_id", s.handleStatus)
	api.GET("/migrate/history", s.handleHistory)
	api.GET("/health", s.handleHealth)
}

func (s *Server) authMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		authKey := c.GetHeader("X-API-Key")
		if authKey == "" {
			authKey = c.Query("api_key")
		}

		if authKey != s.cfg.API.AuthKey {
			c.JSON(http.StatusUnauthorized, Response{
				Success: false,
				Error:   "Invalid or missing API key",
			})
			c.Abort()
			return
		}

		c.Next()
	}
}

func ginLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		query := c.Request.URL.RawQuery

		c.Next()

		latency := time.Since(start)
		statusCode := c.Writer.Status()

		logger.Log.Infow("API request",
			"method", c.Request.Method,
			"path", path,
			"query", query,
			"status", statusCode,
			"latency_ms", latency.Milliseconds(),
			"ip", c.ClientIP(),
		)
	}
}

func (s *Server) handleMigrate(c *gin.Context) {
	var req MigrateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, Response{
			Success: false,
			Error:   fmt.Sprintf("Invalid request: %v", err),
		})
		return
	}

	if req.Mode != "full" && req.Mode != "incremental" {
		c.JSON(http.StatusBadRequest, Response{
			Success: false,
			Error:   "Mode must be 'full' or 'incremental'",
		})
		return
	}

	jobID := uuid.New().String()
	job := &JobStatus{
		ID:        jobID,
		Status:    "pending",
		Mode:      req.Mode,
		Tables:    req.Tables,
		StartTime: time.Now(),
	}

	s.jobsMutex.Lock()
	s.jobs[jobID] = job
	s.jobsMutex.Unlock()

	go s.executeMigration(jobID, req)

	c.JSON(http.StatusAccepted, Response{
		Success: true,
		Message: "Migration job started",
		Data: map[string]string{
			"job_id": jobID,
		},
	})
}

func (s *Server) executeMigration(jobID string, req MigrateRequest) {
	s.updateJobStatus(jobID, "running", nil, "")

	ctx := context.Background()
	migrationMgr := migration.NewManager(s.connMgr, s.cfg)

	var result *migration.MigrationResult
	var err error

	if req.DryRun {
		err = migrationMgr.Validate(ctx, req.Tables)
		if err == nil {
			result = &migration.MigrationResult{
				Success: true,
				Stats:   []migration.MigrationStats{},
			}
		}
	} else {
		if req.Mode == "full" {
			result, err = migrationMgr.MigrateFull(ctx, req.Tables)
		} else {
			result, err = migrationMgr.MigrateIncremental(ctx, req.Tables)
		}
	}

	if err != nil {
		s.updateJobStatus(jobID, "failed", nil, err.Error())
	} else if result != nil && !result.Success {
		s.updateJobStatus(jobID, "completed_with_errors", result, "Some tables failed to migrate")
	} else {
		s.updateJobStatus(jobID, "completed", result, "")
	}
}

func (s *Server) updateJobStatus(jobID, status string, result *migration.MigrationResult, errorMsg string) {
	s.jobsMutex.Lock()
	defer s.jobsMutex.Unlock()

	if job, exists := s.jobs[jobID]; exists {
		job.Status = status
		job.Result = result
		job.Error = errorMsg
		if status == "completed" || status == "failed" || status == "completed_with_errors" {
			now := time.Now()
			job.EndTime = &now
		}
	}
}

func (s *Server) handleStatus(c *gin.Context) {
	jobID := c.Param("job_id")

	s.jobsMutex.RLock()
	job, exists := s.jobs[jobID]
	s.jobsMutex.RUnlock()

	if !exists {
		c.JSON(http.StatusNotFound, Response{
			Success: false,
			Error:   "Job not found",
		})
		return
	}

	c.JSON(http.StatusOK, Response{
		Success: true,
		Data:    job,
	})
}

func (s *Server) handleHistory(c *gin.Context) {
	s.jobsMutex.RLock()
	defer s.jobsMutex.RUnlock()

	jobs := make([]*JobStatus, 0, len(s.jobs))
	for _, job := range s.jobs {
		jobs = append(jobs, job)
	}

	c.JSON(http.StatusOK, Response{
		Success: true,
		Data:    jobs,
	})
}

func (s *Server) handleHealth(c *gin.Context) {
	ctx := context.Background()
	err := s.connMgr.HealthCheck(ctx)
	
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, Response{
			Success: false,
			Error:   fmt.Sprintf("Health check failed: %v", err),
		})
		return
	}

	c.JSON(http.StatusOK, Response{
		Success: true,
		Message: "Service is healthy",
		Data: map[string]string{
			"status": "healthy",
		},
	})
}

func (s *Server) Start() error {
	addr := fmt.Sprintf(":%d", s.cfg.API.Port)
	logger.Log.Infow("Starting API server", "address", addr)
	return s.router.Run(addr)
}
