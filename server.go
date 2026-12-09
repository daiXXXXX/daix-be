package main

import (
	"errors"
	"os"

	"daix-be/internal/database"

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

	temporalClient, err := client.NewLazyClient(client.Options{
		HostPort:  "localhost:7233",
		Namespace: "default",
	})
	if err != nil {
		return err
	}
	defer temporalClient.Close()

	return newRouter(temporalClient, db).Run("127.0.0.1:8080")
}
