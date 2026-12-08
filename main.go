package main

import (
	"log"

	"go.temporal.io/sdk/client"
)

func main() {
	temporalClient, err := client.NewLazyClient(client.Options{
		HostPort:  "localhost:7233",
		Namespace: "default",
	})
	if err != nil {
		log.Fatal(err)
	}
	defer temporalClient.Close()

	router := newRouter(temporalClient)
	if err := router.Run("127.0.0.1:8080"); err != nil {
		log.Fatal(err)
	}
}
