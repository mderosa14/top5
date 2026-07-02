package models

import (
	ws "github.com/gorilla/websocket"
)

type GamePhase string

const (
	LobbyPhase        GamePhase = "lobby"
	TopicPhase        GamePhase = "topics"
	ActivePhase       GamePhase = "active"
	VotingPhase       GamePhase = "voting"
	RoundResultsPhase GamePhase = "round results"
	GameResultsPhase  GamePhase = "game results"
	FinishedPhase     GamePhase = "game over"
)

type Player struct {
	ID         string
	Nickname   string
	Conn       *ws.Conn
	ConnStatus bool
}

type Topic struct {
	Text           string
	SubmittedBy    string
}

type TopFiveList struct {
	PlayerID string
	Items    [5]string
}

type ActionType string

const (
	PlayerJoin       ActionType = "player_join"
	PlayerDisconnect ActionType = "player_disconnect"
	StartGame        ActionType = "start_game"
	SubmitTopic      ActionType = "submit_topic"
	SubmitList       ActionType = "submit_list"
	SubmitVote       ActionType = "submit_vote"
	NextRound        ActionType = "next_round"
	KickPlayer       ActionType = "kick_player"
)

type Action struct {
	Type     ActionType
	PlayerID string
	Data     any
	Conn     *ws.Conn
}

type Messages struct {
	Type string
	Data any
}
