package handlers

import (
	"fmt"
	"log"
	"net/http"
	"time"

	"smallgame/internal/game"
	"smallgame/internal/models"

	"github.com/gorilla/websocket"
)

// Package-level GameServer (one for entire app)
var gameServer *game.GameServer

func init() {
	gameServer = game.NewGameServer()
}

func generatePlayerID() string {
	return fmt.Sprintf("player_%d", time.Now().UnixNano())
}

// HandleWebSocket(w, r)    // Upgrade and manage connection
func HandleWebSocket(w http.ResponseWriter, r *http.Request) {
	roomID := r.URL.Query().Get("room")
	if roomID == "" {
		roomID = "default"
	}

	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool {
			return true
		},
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("connection error %v", err)
		return
	}
	defer conn.Close()

	log.Println("Client connected")

	room := gameServer.GetOrCreateRoom(roomID)

	playerID := generatePlayerID()

	log.Printf("Player %s connecting to room %s", playerID, roomID)

	for {
		// Read JSON from browser
		var msg struct {
			Type string      `json:"type"`
			Data interface{} `json:"data"`
		}

		err := conn.ReadJSON(&msg)
		if err != nil {
			// Player disconnected
			room.Actions <- models.Action{
				Type:     models.PlayerDisconnect,
				PlayerID: playerID,
			}
			log.Printf("Player %s disconnected from room %s", playerID, roomID)
			break
		}

		log.Printf("Received action from %s: %s", playerID, msg.Type)

		// Forward to game room as Action
		room.Actions <- models.Action{
			Type:     models.ActionType(msg.Type),
			PlayerID: playerID,
			Data:     msg.Data,
			Conn:     conn, // Include connection for PlayerJoin
		}
	}
}
