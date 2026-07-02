package game

import (
	"sync"

	models "smallgame/internal/models"
)

// game server is a list of pointers pointing to different game rooms and mutex
type GameServer struct {
	Rooms   map[string]*GameRoom
	RoomsMu sync.RWMutex
}

// empty blank room
func NewGameServer() *GameServer {
	return &GameServer{
		Rooms: make(map[string]*GameRoom),
	}
}

func NewGameRoom(id string) *GameRoom {
	room := &GameRoom{
		ID:    id,                // From input
		Phase: models.LobbyPhase, // Initial state

		// Initialize all maps
		Players:        make(map[string]*models.Player),
		Topics:         []models.Topic{},
		UsedTopics:     []string{},
		SubmittedLists: make(map[string]models.TopFiveList),
		Votes:          make(map[string]string),
		Scores:         make(map[string]int),

		// Initialize channels (buffered!)
		Actions:   make(chan models.Action, 100), // Buffer prevents blocking
		Broadcast: make(chan models.Messages, 100),

		// Counters
		CurrentRound: 0,
		TotalRounds:  0,
	}

	// Start the game loop in a goroutine
	go room.Run()

	return room
}

// - GetOrCreateRoom(roomID)
func (s *GameServer) GetOrCreateRoom(roomID string) *GameRoom {
	s.RoomsMu.Lock()
	defer s.RoomsMu.Unlock()

	room, exists := s.Rooms[roomID]
	if exists {
		return room
	}

	// Create new room (this calls NewGameRoom internally)
	room = NewGameRoom(roomID)
	s.Rooms[roomID] = room

	return room
}

//   - RemoveRoom(roomID)

//   - CleanupEmptyRooms()
