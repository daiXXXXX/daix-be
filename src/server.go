package main

import (
	"errors"
	"os"

	"daix-be/src/auth"
	"daix-be/src/database"
	"daix-be/src/router"

	"github.com/joho/godotenv"
	"go.temporal.io/sdk/client"
)

func run() error {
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

	return router.New(temporalClient, db, tokens).Run("127.0.0.1:8080")
}
