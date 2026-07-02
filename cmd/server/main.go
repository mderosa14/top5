package main

import (
	"log"
	"net/http"

	"smallgame/internal/handlers"
)

func main() {

	mux := http.NewServeMux()

	mux.HandleFunc("/game", handlers.HandleWebSocket)

	fileServer := http.FileServer(http.Dir("./web"))
	mux.Handle("/", fileServer)

	log.Println("Server starting on :8080")
	log.Fatal(http.ListenAndServe(":8080", mux))

	log.Println("Server stopped")
}
