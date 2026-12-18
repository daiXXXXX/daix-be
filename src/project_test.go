package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"strconv"
	"testing"

	"daix-be/src/auth"
	"daix-be/src/repository"

	"github.com/gin-gonic/gin"
)

func TestPanicLogging(t *testing.T) {
	var logs bytes.Buffer
	previous := gin.DefaultErrorWriter
	gin.DefaultErrorWriter = &logs
	t.Cleanup(func() { gin.DefaultErrorWriter = previous })
	router := newRouter(nil, nil, nil)
	router.GET("/test-panic", func(c *gin.Context) { panic("test panic") })
	request := testRequest(t, router)
	request("GET", "/test-panic", "", "", 500)
	if !bytes.Contains(logs.Bytes(), []byte("test panic")) || !bytes.Contains(logs.Bytes(), []byte("project_test.go")) {
		t.Fatal("missing panic or stack trace")
	}
	request("GET", "/health", "", "", 200)
}

func TestProjectMySQL(t *testing.T) {
	db := testMySQL(t)
	// 从已迁移的表复制结构，通过不同的临时表名避免 MySQL 同名冲突。
	if _, err := db.Exec("CREATE TEMPORARY TABLE project_template LIKE code_project"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TEMPORARY TABLE code_project LIKE project_template"); err != nil {
		t.Fatal(err)
	}
	tokens, err := auth.NewTokens(rand.Text() + rand.Text())
	if err != nil {
		t.Fatal(err)
	}
	owner, err := tokens.Issue(101)
	if err != nil {
		t.Fatal(err)
	}
	other, err := tokens.Issue(102)
	if err != nil {
		t.Fatal(err)
	}
	request := testRequest(t, newRouter(nil, db, tokens))
	const body = `{"name":"  测试项目  ","repo_url":"https://github.com/Ybqac/agent-forge","owner_id":102}`
	request("GET", "/projects", "", "", 401)
	request("POST", "/projects", body, "invalid", 401)
	request("POST", "/projects", `{"name":" "}`, owner, 400)
	request("PUT", "/projects/0", body, owner, 400)
	request("GET", "/projects/bad", "", owner, 400)
	var created repository.Project
	if err := json.Unmarshal(request("POST", "/projects", body, owner, 201), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == 0 || created.OwnerID != 101 || created.Name != "测试项目" || created.RepoURL == nil || created.CreatedAt.IsZero() {
		t.Fatalf("unexpected created project: %+v", created)
	}
	path := "/projects/" + strconv.FormatUint(created.ID, 10)
	if got := string(request("GET", "/projects?owner_id=101", "", other, 200)); got != "[]" {
		t.Fatalf("another user's projects returned: %s", got)
	}
	request("GET", path, "", other, 404)
	request("PUT", path, `{"name":"unauthorized"}`, other, 404)
	request("DELETE", path, "", other, 404)
	var list []repository.Project
	if err := json.Unmarshal(request("GET", "/projects", "", owner, 200), &list); err != nil || len(list) != 1 || list[0].Name != created.Name {
		t.Fatal("unexpected project list")
	}
	const update = `{"name":"updated","description":"介绍","owner_id":102}`
	request("PUT", path, update, owner, 200)
	request("PUT", path, update, owner, 200)
	var updated repository.Project
	if err := json.Unmarshal(request("GET", path, "", owner, 200), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.OwnerID != 101 || updated.Name != "updated" || updated.RepoURL != nil || updated.Description == nil || *updated.Description != "介绍" {
		t.Fatalf("unexpected updated project: %+v", updated)
	}
	request("DELETE", path, "", owner, 204)
	request("GET", path, "", owner, 404)
	request("DELETE", path, "", owner, 404)
}
