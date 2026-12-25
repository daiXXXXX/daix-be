package main

import (
	"context"
	"errors"
	"os"

	"daix-be/src/auth"
	"daix-be/src/database"
	"daix-be/src/repository"
	"daix-be/src/router"
	"daix-be/src/service"

	"github.com/joho/godotenv"
	"go.temporal.io/sdk/client"
)

func run() error {
	// 不允许从本地文件补入回调密钥，缺失时仅禁用内部回调。
	if _, ok := os.LookupEnv("AGENT_CALLBACK_TOKEN"); !ok {
		if err := os.Setenv("AGENT_CALLBACK_TOKEN", ""); err != nil {
			return err
		}
	}
	if err := godotenv.Load(".env"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("cannot load .env: check file permissions and KEY=value syntax")
	}

	db, err := database.OpenMySQLFromEnv()
	if err != nil {
		return err
	}
	if db != nil {
		defer db.Close()
	}

	var tokens *auth.Tokens
	if secret := os.Getenv("JWT_SECRET"); secret != "" {
		tokens, err = auth.NewTokens(secret)
		if err != nil {
			return err
		}
	}

	temporalClient, err := client.NewLazyClient(client.Options{
		HostPort:  "localhost:7233",
		Namespace: "default",
	})
	if err != nil {
		return err
	}
	defer temporalClient.Close()

	if db != nil {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go service.ReconcileRefunds(ctx, temporalClient, repository.CreditRepository{DB: db})
	}

	return router.New(temporalClient, db, tokens).Run("127.0.0.1:8080")
}
