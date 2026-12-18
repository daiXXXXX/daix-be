package service

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"daix-be/src/middleware"
	"daix-be/src/repository"

	"github.com/gin-gonic/gin"
)

type ProjectService struct {
	Projects repository.ProjectRepository
}

type projectInput struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
	RepoURL     *string `json:"repo_url"`
}

func projectID(c *gin.Context) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid project ID"})
		return 0, false
	}
	return id, true
}

func (s ProjectService) Create(c *gin.Context) {
	s.save(c, 0, http.StatusCreated)
}

func (s ProjectService) Update(c *gin.Context) {
	id, ok := projectID(c)
	if ok {
		s.save(c, id, http.StatusOK)
	}
}

func (s ProjectService) save(c *gin.Context, id uint64, status int) {
	var input projectInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10)
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid project data"})
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 128 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name must contain 1 to 128 characters"})
		return
	}
	if input.Description != nil && len(*input.Description) > 65535 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "description exceeds 65535 bytes"})
		return
	}
	if input.RepoURL != nil && utf8.RuneCountInString(*input.RepoURL) > 2048 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "repo_url exceeds 2048 characters"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	project, err := s.Projects.Save(ctx, repository.Project{
		ID: id, OwnerID: c.GetUint64(middleware.UserIDKey),
		Name: input.Name, Description: input.Description, RepoURL: input.RepoURL,
	})
	if err != nil {
		projectError(c, err)
		return
	}
	c.JSON(status, project)
}

func (s ProjectService) List(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	projects, err := s.Projects.List(ctx, c.GetUint64(middleware.UserIDKey))
	if err != nil {
		projectError(c, err)
		return
	}
	c.JSON(http.StatusOK, projects)
}

func (s ProjectService) Get(c *gin.Context) {
	id, ok := projectID(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	project, err := s.Projects.Get(ctx, c.GetUint64(middleware.UserIDKey), id)
	if err != nil {
		projectError(c, err)
		return
	}
	c.JSON(http.StatusOK, project)
}

func (s ProjectService) Delete(c *gin.Context) {
	id, ok := projectID(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	if err := s.Projects.Delete(ctx, c.GetUint64(middleware.UserIDKey), id); err != nil {
		projectError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func projectError(c *gin.Context, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "project not found"})
		return
	}
	log.Printf("project storage %s %s: %v", c.Request.Method, c.FullPath(), err)
	c.JSON(http.StatusServiceUnavailable, gin.H{"error": "project storage unavailable"})
}
