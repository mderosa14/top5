package game

import (
	"encoding/json"
	"fmt"
	"log"
	"math/rand"

	models "smallgame/internal/models"

	"github.com/gorilla/websocket"
)

type GameRoom struct {
	ID    string
	Phase models.GamePhase

	Players map[string]*models.Player

	Topics     []models.Topic
	UsedTopics []string

	CurrentTopic   models.Topic
	CurrentRound   int
	TotalRounds    int // Same as player count
	SubmittedLists map[string]models.TopFiveList
	Votes          map[string]string // voterID -> votedForPlayerID

	// Scoring
	Scores map[string]int // playerID -> total score

	// Coordination
	Actions   chan models.Action
	Broadcast chan models.Messages
}

// - Run()                    // Main game loop
func (room *GameRoom) Run() {
	log.Printf("game room started: %v", room.ID)
	for {
		select {
		case action := <-room.Actions:
			// Process action based on type
			room.ProcessAction(action)

		case msg := <-room.Broadcast:
			// Send message to all connected players
			room.BroadcastToAll(msg)
		}
	}
}

func (room *GameRoom) ProcessAction(action models.Action) {
	switch action.Type {
	case models.PlayerJoin:
		room.HandlePlayerJoin(action)

	case models.PlayerDisconnect:
		room.HandlePlayerDisconnect(action)

	case models.StartGame:
		room.HandleStartGame(action)

	case models.SubmitTopic:
		room.HandleSubmitTopic(action)

	case models.SubmitList:
		room.HandleSubmitList(action)

	case models.SubmitVote:
		room.HandleSubmitVote(action)

	case models.NextRound:
		room.HandleNextRound(action)

	default:
		log.Printf("Unknown action type: %s", action.Type)
	}
}

func (room *GameRoom) HandleNextRound(action models.Action) {
	// Validate we're in results phase
	if room.Phase != models.RoundResultsPhase {
		log.Printf("Cannot advance - not in results phase")
		return
	}

	// Check if there are more rounds to play
	if len(room.Topics) > 0 {
		// More topics available - start next round
		log.Printf("Starting round %d/%d in room %s",
			room.CurrentRound+1, room.TotalRounds, room.ID)
		room.startNewRound() // You already have this helper!
	} else {
		// All topics used - game over!
		log.Printf("All rounds complete in room %s", room.ID)
		room.endGame()
	}
}

func (room *GameRoom) HandleSubmitVote(action models.Action) {
	// Validate phase
	if room.Phase != models.VotingPhase {
		log.Printf("Cannot submit vote - not in voting phase")
		return
	}

	// Extract who they voted for
	votedForPlayerID := action.Data.(string)

	// Prevent self-voting
	if votedForPlayerID == action.PlayerID {
		// Optional: send error message so they know what happened
		room.Broadcast <- models.Messages{
			Type: "error",
			Data: "You cannot vote for your own list",
		}

		return // Don't count the vote
	}

	// Store vote
	room.Votes[action.PlayerID] = votedForPlayerID

	log.Printf("Player %s voted for %s", action.PlayerID, votedForPlayerID)

	// Broadcast progress
	room.Broadcast <- models.Messages{
		Type: "progress",
		Data: map[string]interface{}{
			"submitted": len(room.Votes),
			"total":     len(room.Players),
			"message":   fmt.Sprintf("%d/%d votes cast", len(room.Votes), len(room.Players)),
		},
	}

	// Check if all voted
	if len(room.Votes) == len(room.Players) {
		room.showResults()
	}
}

func (room *GameRoom) HandleSubmitList(action models.Action) {
	// Validate phase
	if room.Phase != models.ActivePhase {
		log.Printf("Cannot submit list - not in active phase")
		return
	}

	// Extract list from Data
	// Data could be a []string or []interface{} depending on how browser sends it
	listData := action.Data.([]interface{}) // JSON arrays come as []interface{}

	// Convert to [5]string
	var items [5]string
	for i := 0; i < 5 && i < len(listData); i++ {
		items[i] = listData[i].(string)
	}

	// Create and store list
	list := models.TopFiveList{
		PlayerID: action.PlayerID,
		Items:    items,
	}
	room.SubmittedLists[action.PlayerID] = list

	log.Printf("Player %s submitted list for topic '%s'", action.PlayerID, room.CurrentTopic.Text)

	// Broadcast progress
	room.Broadcast <- models.Messages{
		Type: "progress",
		Data: map[string]interface{}{
			"submitted": len(room.SubmittedLists),
			"total":     len(room.Players),
			"message":   fmt.Sprintf("%d/%d lists submitted", len(room.SubmittedLists), len(room.Players)),
		},
	}

	// Check if all submitted
	if len(room.SubmittedLists) == len(room.Players) {
		room.startVoting()
	}
}

func (room *GameRoom) HandleSubmitTopic(action models.Action) {
	// Validate we're in the right phase
	if room.Phase != models.TopicPhase {
		log.Printf("Cannot submit topic - not in topic phase")
		return
	}

	// Extract topic text from action.Data
	topicText := action.Data.(string)

	// Create and store topic
	topic := models.Topic{
		Text:        topicText,
		SubmittedBy: action.PlayerID,
	}
	room.Topics = append(room.Topics, topic)

	log.Printf("Player %s submitted topic: %s", action.PlayerID, topicText)

	// Broadcast progress
	room.Broadcast <- models.Messages{
		Type: "progress",
		Data: map[string]interface{}{
			"submitted": len(room.Topics),
			"total":     len(room.Players),
			"message":   fmt.Sprintf("%d/%d topics submitted", len(room.Topics), len(room.Players)),
		},
	}

	// Check if all players submitted
	if len(room.Topics) == len(room.Players) {
		// All topics collected! Start first round
		room.startNewRound()
	}
}

func (room *GameRoom) HandleStartGame(action models.Action) {
	// Validate minimum players
	if len(room.Players) < 3 {
		log.Printf("Cannot start game - only %d players", len(room.Players))
		numPlayers := len(room.Players)
		neededPlayers := 3 - numPlayers
		room.Broadcast <- models.Messages{
			Type: "error",
			Data: fmt.Sprintf("There are not enough players. Wait for %d more.", neededPlayers),
		}
		return
	}

	// Check we're in the right phase
	if room.Phase != models.LobbyPhase {
		log.Printf("Cannot start game - not in lobby phase (current: %s)", room.Phase)
		return
	}

	log.Printf("Starting game in room %s with %d players", room.ID, len(room.Players))

	// Set total rounds (one per player)
	room.TotalRounds = len(room.Players)

	// Transition to topic collection phase
	room.Phase = models.TopicPhase

	// Broadcast phase change
	room.Broadcast <- models.Messages{
		Type: "phase_change",
		Data: map[string]interface{}{
			"phase":       room.Phase,
			"totalRounds": room.TotalRounds,
			"message":     "Game starting! Submit your topic.",
		},
	}
}

func (room *GameRoom) HandlePlayerDisconnect(action models.Action) {
	// Get the player (to log their nickname)
	player, exists := room.Players[action.PlayerID]
	if !exists {
		// Already gone, nothing to do
		return
	}

	log.Printf("Player %s (%s) disconnected from room %s",
		player.Nickname, action.PlayerID, room.ID)

	// Remove from map
	delete(room.Players, action.PlayerID)

	// Build updated player list (same code as HandlePlayerJoin!)
	playerList := []map[string]interface{}{}
	for _, p := range room.Players {
		playerList = append(playerList, map[string]interface{}{
			"id":       p.ID,
			"nickname": p.Nickname,
		})
	}

	// Broadcast updated list
	room.Broadcast <- models.Messages{
		Type: "player_list",
		Data: playerList,
	}
}

func (room *GameRoom) HandlePlayerJoin(action models.Action) {
	// Extract nickname (action.Data contains it)
	nickname := action.Data.(string) // Type assertion

	// Create player
	room.Players[action.PlayerID] = &models.Player{
		ID:         action.PlayerID,
		Nickname:   nickname,
		Conn:       action.Conn,
		ConnStatus: true,
	}

	log.Printf("Player %s (%s) joined room %s", nickname, action.PlayerID, room.ID)

	// Build player list
	playerList := []map[string]interface{}{}
	for _, player := range room.Players {
		if player.ConnStatus { // Only include connected players
			playerList = append(playerList, map[string]interface{}{
				"nickname": player.Nickname,
				"id":       player.ID,
			})
		}
	}

	// Broadcast player list to everyone
	room.Broadcast <- models.Messages{
		Type: "player_list",
		Data: playerList,
	}
}

func (room *GameRoom) BroadcastToAll(msg models.Messages) {
	jsonData, err := json.Marshal(msg)
	if err != nil {
		log.Printf("json marshal error: %v", err)
		return
	}
	for playerID, player := range room.Players {
		if player.ConnStatus {
			err := player.Conn.WriteMessage(websocket.TextMessage, jsonData)
			if err != nil {
				log.Printf("Failed to send to player %s: %v", playerID, err)
			}
		}
	}
}

func (room *GameRoom) startNewRound() {
	// Pick random topic from unused ones
	topicIndex := rand.Intn(len(room.Topics))
	room.CurrentTopic = room.Topics[topicIndex]

	// Mark as used (remove from topics, add to usedTopics)
	room.UsedTopics = append(room.UsedTopics, room.CurrentTopic.Text)
	room.Topics = append(room.Topics[:topicIndex], room.Topics[topicIndex+1:]...)

	// Increment round
	room.CurrentRound++

	// Transition to active phase
	room.Phase = models.ActivePhase

	// Clear previous round data
	room.SubmittedLists = make(map[string]models.TopFiveList)

	// Broadcast topic
	room.Broadcast <- models.Messages{
		Type: "topic_selected",
		Data: map[string]interface{}{
			"topic":       room.CurrentTopic.Text,
			"submittedBy": room.CurrentTopic.SubmittedBy,
			"round":       room.CurrentRound,
			"totalRounds": room.TotalRounds,
		},
	}
}

func (room *GameRoom) startVoting() {
	// Transition to voting phase
	room.Phase = models.VotingPhase

	// Clear previous votes
	room.Votes = make(map[string]string)

	// Build list of all submitted lists with player nicknames
	lists := []map[string]interface{}{}
	for playerID, list := range room.SubmittedLists {
		player := room.Players[playerID]
		lists = append(lists, map[string]interface{}{
			"playerID": playerID,
			"nickname": player.Nickname,
			"items":    list.Items,
		})
	}

	// Broadcast all lists for voting
	room.Broadcast <- models.Messages{
		Type: "show_lists",
		Data: map[string]interface{}{
			"lists": lists,
			"topic": room.CurrentTopic.Text,
		},
	}
}

func (room *GameRoom) showResults() {
	// Transition to results phase
	room.Phase = models.RoundResultsPhase

	// Tally votes
	voteCount := make(map[string]int) // playerID -> number of votes received
	for _, playerID := range room.Votes {
		voteCount[playerID]++
	}

	// Update total scores
	for playerID, votes := range voteCount {
		room.Scores[playerID] += votes
	}

	// Find winner of this round (most votes)
	var roundWinner string
	maxVotes := 0
	for playerID, votes := range voteCount {
		if votes > maxVotes {
			maxVotes = votes
			roundWinner = playerID
		}
	}

	// Build results data
	results := map[string]interface{}{
		"round":       room.CurrentRound,
		"topic":       room.CurrentTopic.Text,
		"voteCount":   voteCount,
		"totalScores": room.Scores,
	}

	if roundWinner != "" {
		results["winnerID"] = roundWinner
	}

	log.Printf("Round %d complete. Winner: %s with %d votes",
		room.CurrentRound, roundWinner, maxVotes)

	// Broadcast results
	room.Broadcast <- models.Messages{
		Type: "round_results",
		Data: results,
	}
}

func (room *GameRoom) endGame() {
	// Transition to finished phase
	room.Phase = models.FinishedPhase

	// Find overall winner (highest total score)
	var winner string
	maxScore := 0
	for playerID, score := range room.Scores {
		if score > maxScore {
			maxScore = score
			winner = playerID
		}
	}

	// Handle case where no one got any votes (all zeros)
	winnerNickname := "No one"
	if winner != "" {
		winnerNickname = room.Players[winner].Nickname
	}

	log.Printf("Game over in room %s. Winner: %s with %d points",
		room.ID, winnerNickname, maxScore)

	// Broadcast game over
	room.Broadcast <- models.Messages{
		Type: "game_over",
		Data: map[string]interface{}{
			"finalScores": room.Scores,
			"winner":      winnerNickname,
			"winnerID":    winner,
			"totalRounds": room.TotalRounds,
		},
	}
}

func (room *GameRoom) GetNickname(playerID string) string {
	if player, exists := room.Players[playerID]; exists {
		return player.Nickname
	}
	return "Unknown Player" // Fallback for disconnected players
}
