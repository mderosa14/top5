# Multiplayer Web Game - Architecture Reference

## Game Concept: Top 5 Voting Game

A multiplayer web-based game where 2-10 players submit topics, create top-5 lists, and vote on the best lists.

### Game Flow
1. Players join a room (up to 10 players)
2. Each player submits a topic (e.g., "top 5 gas station foods")
3. Topics are randomly selected one at a time
4. All players submit their top 5 answers for the current topic
5. All lists are revealed
6. Players vote for the best list (can't vote for their own)
7. Points are tallied
8. Repeat until all topics are used
9. Player with most points wins

---

## Why WebSockets (Not gRPC)

### The Browser Problem with gRPC

**Browsers cannot speak native gRPC:**
- gRPC requires HTTP/2 features browsers don't expose to JavaScript
- Would need gRPC-Web (JavaScript library + Envoy proxy)
- Adds complexity and latency

**WebSockets work natively in browsers:**
```javascript
// Works in any browser, no special setup
const ws = new WebSocket('ws://localhost:8080/game')
```

### The "Language" Problem

**With gRPC (what you built for the task scheduler):**
```
Server (Go)              Client (Go)
- Has .proto file       - Has .proto file
- Runs protoc           - Runs protoc  
- Gets .pb.go code      - Gets .pb.go code
- Both speak "proto"    - Both speak "proto"
        ↓
They can communicate!
```

**Problem with browsers:**
```
Server (Go)              Browser (JavaScript)
- Has .pb.go code       - Just has JavaScript
- Speaks "proto"        - Can't import .pb.go
        ↓
Can't communicate!
```

**Solutions:**
1. **Ship binaries** - Friends download and run Go executable (desktop app)
2. **Use WebSockets** - Common language both understand (web app)
3. **Use gRPC-Web** - Add proxy + special JavaScript (complex)

**For a web game → WebSockets are the right choice**

---

## WebSocket Architecture

### How WebSocket Works

**Persistent, bidirectional connection:**
```
Browser ←──────────────→ Server
        WebSocket connection
        (stays open, both can send anytime)
```

**vs HTTP (request/response):**
```
Browser ──request──→ Server
Browser ←─response── Server
        (connection closes)
```

### Client-Side (JavaScript)

```javascript
// Connect to server
const ws = new WebSocket('ws://localhost:8080/game?room=abc123')

// Receive messages from server
ws.onmessage = (event) => {
    const msg = JSON.parse(event.data)
    
    if (msg.type === "progress") {
        document.getElementById('progress').innerText = msg.data
    }
}

// Send messages to server
function submitTopic(topic) {
    ws.send(JSON.stringify({
        type: "submit_topic",
        text: topic
    }))
}
```

### Server-Side (Go)

```go
import "github.com/gorilla/websocket"

var upgrader = websocket.Upgrader{
    CheckOrigin: func(r *http.Request) bool { return true },
}

func handleWebSocket(w http.ResponseWriter, r *http.Request) {
    // Upgrade HTTP connection to WebSocket
    conn, err := upgrader.Upgrade(w, r, nil)
    if err != nil {
        return
    }
    
    // Read messages from client
    for {
        var msg Message
        err := conn.ReadJSON(&msg)
        if err != nil {
            break  // Client disconnected
        }
        
        // Process message
        handleMessage(conn, msg)
    }
}
```

---

## Game State Management

### The Critical Rule: Game State in Memory (NOT Database)

**Why NOT use database for real-time game state:**

```
Bad approach (database per update):
Player moves → Write to DB → Read from DB → Send to others
              ↑ 10-50ms per operation
              ↑ At 60fps, need updates every 16ms
              ↑ IMPOSSIBLE!

Good approach (in-memory):
Player moves → Update memory → Send to others
              ↑ Microseconds
              ↑ Can handle 60+ updates/second easily
```

**Database becomes bottleneck at scale:**
- 10 players × 60 updates/sec = 600 DB ops/sec
- 1000 players = 60,000 ops/sec → Database melts

### When to Use Database vs Memory

**Database (persistent data):**
- ✅ User accounts / login credentials
- ✅ High scores / leaderboards
- ✅ Match history
- ✅ Player statistics
- ✅ Unlocked achievements

**In-Memory (game state during play):**
- ✅ Current player positions
- ✅ Active round data
- ✅ Who's in the current game
- ✅ Real-time scores during match
- ✅ Any data that updates rapidly

**The pattern:**
```
Game start:
  Load player data from DB → Game state in memory
  
During game:
  All updates in memory (no DB access)
  
Game end:
  Save final scores to DB → Free memory
```

---

## Concurrency Pattern: Single Goroutine Owns State

### The Problem You Identified

**If 1000 players all access game state concurrently:**
```
Player 1 → Read/Write game state
Player 2 → Read/Write game state  } RACE CONDITION!
Player 3 → Read/Write game state
...
```

### Solution: Channel Pattern (Recommended)

**One goroutine owns the state - no locks needed!**

```go
type GameRoom struct {
    id      string
    players map[string]*Player
    state   GameState
    
    actions chan Action  // Players send actions here
    // Only ONE goroutine reads from this channel!
}

// Single goroutine processes all actions
func (room *GameRoom) Run() {
    for {
        select {
        case action := <-room.actions:
            // Only this goroutine modifies state
            // No concurrent access possible!
            room.processAction(action)
        }
    }
}

// Players send actions (never modify state directly)
func (player *Player) SubmitList(items []string) {
    room.actions <- Action{
        Type:     "submit_list",
        PlayerID: player.id,
        Data:     items,
    }
}
```

**Why this works:**
- ✅ Only ONE goroutine touches game state
- ✅ No race conditions possible
- ✅ No mutex locks needed
- ✅ Actions queued and processed in order
- ✅ Same pattern as your gRPC worker pool!

### Alternative: Mutex Pattern

```go
type GameRoom struct {
    mu    sync.RWMutex
    state GameState
}

func (room *GameRoom) UpdateState(fn func(*GameState)) {
    room.mu.Lock()
    defer room.mu.Unlock()
    fn(&room.state)
}

func (room *GameRoom) ReadState() GameState {
    room.mu.RLock()
    defer room.mu.RUnlock()
    return room.state  // Return copy
}
```

**Channel pattern is preferred for game loops!**

---

## Game Room Architecture

### Room Isolation (Natural Sharding)

```
                WebSocket Server
                       │
       ┌───────────────┼───────────────┐
       │               │               │
   Game Room 1     Game Room 2     Game Room 3
   (in-memory)     (in-memory)     (in-memory)
       │               │               │
   Players 1-10    Players 11-20   Players 21-30
```

**Each room:**
- Runs in its own goroutine
- Has its own isolated state
- No contention with other rooms
- Can handle millions of players across thousands of rooms!

### Scaling Math

```
10 players per room:
- 100 rooms = 1,000 players
- 1,000 rooms = 10,000 players
- 10,000 rooms = 100,000 players

Each room is independent - scales horizontally!
```

---

## Data Structures

### Core Types

```go
type GameRoom struct {
    id          string
    phase       GamePhase  // Current game phase
    
    players     map[string]*Player
    
    // Topic collection
    topics      []Topic
    usedTopics  []string
    
    // Current round
    currentTopic     Topic
    currentRound     int
    totalRounds      int  // Same as player count
    submittedLists   map[string]TopFiveList
    votes            map[string]string  // voterID -> votedForPlayerID
    
    // Scoring
    scores      map[string]int  // playerID -> total score
    
    // Concurrency
    actions     chan Action
    broadcast   chan Message
}

type Player struct {
    id          string
    nickname    string
    conn        *websocket.Conn
    connected   bool
}

type Topic struct {
    text        string
    submittedBy string  // playerID
}

type TopFiveList struct {
    playerID string
    items    [5]string
}

type GamePhase int

const (
    LOBBY GamePhase = iota
    COLLECTING_TOPICS
    ROUND_ACTIVE
    VOTING
    ROUND_RESULTS
    GAME_OVER
)
```

---

## State Machine (Game Phases)

### Phase Flow

```
1. LOBBY
   - Players join
   - Set nicknames
   - Host starts game
   ↓ (all players ready)
   
2. COLLECTING_TOPICS
   - Each player submits one topic
   - Show progress: "7/10 topics submitted"
   ↓ (all topics collected)
   
3. ROUND_ACTIVE
   - Pick random unused topic
   - Display to all players
   - Players submit their top 5 lists
   - Show progress: "5/10 lists submitted"
   ↓ (all lists submitted)
   
4. VOTING
   - Display all lists
   - Players vote for best list (can't vote for own)
   - Show progress: "8/10 votes cast"
   ↓ (all votes cast)
   
5. ROUND_RESULTS
   - Tally votes
   - Update scores
   - Display results
   - Wait 5 seconds or host clicks next
   ↓ (more topics left?)
   
   YES → Back to ROUND_ACTIVE (pick new topic)
   NO  → GAME_OVER
   
6. GAME_OVER
   - Display final scores
   - Declare winner
   - Option to play again
```

### Phase Transition Example

```go
func (room *GameRoom) handleTopicSubmission(action Action) {
    // Store topic
    room.topics = append(room.topics, Topic{
        text:        action.Data.Text,
        submittedBy: action.PlayerID,
    })
    
    // Check if all players submitted
    if len(room.topics) == len(room.players) {
        room.transitionToRoundActive()
    } else {
        // Broadcast progress
        room.broadcastProgress(len(room.topics), len(room.players))
    }
}

func (room *GameRoom) transitionToRoundActive() {
    room.phase = ROUND_ACTIVE
    room.currentRound++
    
    // Pick random unused topic
    topic := room.selectRandomTopic()
    room.currentTopic = topic
    room.usedTopics = append(room.usedTopics, topic.text)
    
    // Clear previous round data
    room.submittedLists = make(map[string]TopFiveList)
    room.votes = make(map[string]string)
    
    // Notify all players
    room.broadcast <- Message{
        Type: "topic_selected",
        Data: map[string]interface{}{
            "topic":       topic.text,
            "submittedBy": topic.submittedBy,
            "round":       room.currentRound,
            "totalRounds": room.totalRounds,
        },
    }
}
```

---

## WebSocket Message Protocol

### Client → Server Messages

```javascript
// Join game
{
    type: "join",
    nickname: "Bob"
}

// Submit topic (COLLECTING_TOPICS phase)
{
    type: "submit_topic",
    text: "top 5 gas station foods"
}

// Submit list (ROUND_ACTIVE phase)
{
    type: "submit_list",
    items: ["Slim Jim", "Hot Dog", "Nachos", "Slurpee", "Energy Drink"]
}

// Vote (VOTING phase)
{
    type: "vote",
    votedFor: "player123"
}

// Host controls
{
    type: "start_game"
}

{
    type: "next_round"
}
```

### Server → Client Messages

```javascript
// Player list updated
{
    type: "player_list",
    players: [
        { id: "1", nickname: "Bob", connected: true },
        { id: "2", nickname: "Alice", connected: true }
    ]
}

// Phase change
{
    type: "phase_change",
    phase: "collecting_topics"
}

// Progress update
{
    type: "progress",
    submitted: 7,
    total: 10,
    message: "7/10 topics submitted"
}

// Topic selected for round
{
    type: "topic_selected",
    topic: "top 5 gas station foods",
    submittedBy: "Alice",
    round: 3,
    totalRounds: 10
}

// Show all lists for voting
{
    type: "show_lists",
    lists: [
        {
            playerID: "1",
            nickname: "Bob",
            items: ["Slim Jim", "Hot Dog", "Nachos", "Slurpee", "Taquitos"]
        },
        {
            playerID: "2",
            nickname: "Alice",
            items: ["Gatorade", "Chips", "Candy", "Coffee", "Donuts"]
        }
    ]
}

// Round results
{
    type: "round_results",
    winner: "Bob",
    votes: { "Bob": 5, "Alice": 3, "Charlie": 2 },
    roundScores: { "Bob": 5, "Alice": 3, "Charlie": 2 },
    totalScores: { "Bob": 12, "Alice": 8, "Charlie": 5 }
}

// Game over
{
    type: "game_over",
    finalScores: { "Bob": 28, "Alice": 22, "Charlie": 15 },
    winner: "Bob"
}
```

---

## Server Implementation Pattern

### Main Server Structure

```go
type GameServer struct {
    rooms   map[string]*GameRoom
    roomsMu sync.RWMutex
}

func (s *GameServer) GetOrCreateRoom(roomID string) *GameRoom {
    s.roomsMu.Lock()
    defer s.roomsMu.Unlock()
    
    room, exists := s.rooms[roomID]
    if !exists {
        room = &GameRoom{
            id:      roomID,
            players: make(map[string]*Player),
            actions: make(chan Action, 100),
            phase:   LOBBY,
        }
        s.rooms[roomID] = room
        go room.Run()  // Start game loop
    }
    
    return room
}

func (s *GameServer) HandleWebSocket(w http.ResponseWriter, r *http.Request) {
    conn, err := upgrader.Upgrade(w, r, nil)
    if err != nil {
        return
    }
    
    roomID := r.URL.Query().Get("room")
    room := s.GetOrCreateRoom(roomID)
    
    playerID := generateID()
    
    // Read messages from this player
    for {
        var msg Message
        err := conn.ReadJSON(&msg)
        if err != nil {
            room.actions <- Action{
                Type:     "player_disconnect",
                PlayerID: playerID,
            }
            break
        }
        
        room.actions <- Action{
            Type:     msg.Type,
            PlayerID: playerID,
            Data:     msg.Data,
            Conn:     conn,
        }
    }
}
```

### Game Room Loop

```go
func (room *GameRoom) Run() {
    for {
        select {
        case action := <-room.actions:
            switch room.phase {
            case LOBBY:
                room.handleLobbyAction(action)
            case COLLECTING_TOPICS:
                room.handleTopicSubmission(action)
            case ROUND_ACTIVE:
                room.handleListSubmission(action)
            case VOTING:
                room.handleVote(action)
            }
            
        case msg := <-room.broadcast:
            room.broadcastToAll(msg)
        }
    }
}

func (room *GameRoom) broadcastToAll(msg Message) {
    data, _ := json.Marshal(msg)
    
    for _, player := range room.players {
        if player.connected {
            player.conn.WriteMessage(websocket.TextMessage, data)
        }
    }
}
```

---

## Key Design Decisions

### 1. Player Join/Disconnect Handling

**Options:**
- **Lock room after game starts** - No new players mid-game
- **Allow spectators** - Join but can't play until next game
- **Pause on disconnect** - Wait 30 seconds for reconnect, then continue

**Recommendation:** Lock room when game starts, simple and fair

### 2. Voting Rules

**Simple approach:**
- Each player votes for one list (not their own)
- 1 vote = 1 point
- Most votes wins the round

**Advanced approach:**
- Ranked choice: Pick top 3 lists
- 1st = 3 points, 2nd = 2 points, 3rd = 1 point
- More complex but more interesting

### 3. List Visibility During Voting

**Options:**
- **Show all lists anonymously** - Vote, then reveal who wrote what
- **Show with player names** - Immediate attribution
- **Show vote counts live** - Players see votes as they come in
- **Hide counts until end** - Prevent bandwagon effect

**Recommendation:** Show names immediately (simpler), hide vote counts until all votes in

### 4. Timing

**Options:**
- **No time limits** - Wait for all players (can stall)
- **Soft time limit** - Show countdown, continue when all submit OR time expires
- **Hard time limit** - Auto-submit empty after timeout

**Recommendation:** Start with no time limit (simpler), add later if needed

### 5. Handling Slow Players

**If someone doesn't submit:**
- **Wait indefinitely** - Game stalls (bad UX)
- **Skip after timeout** - Auto-submit empty list
- **Vote to skip player** - Democratic solution

**Recommendation:** Add skip/kick button for host

---

## Understanding Browser Communication

### Common Misconception

**WRONG thinking:**
> "I'll update the HTML on the server and all players will see it"

**Reality:**
- Each player is on their own device
- Each browser is separate
- Changing HTML on server doesn't update their screens

### How It Actually Works

```
Player 1 (laptop at home)    → Running their own browser
Player 2 (phone at work)     → Running their own browser
Player 3 (desktop at school) → Running their own browser

All connected to YOUR server via WebSocket
```

**When game state changes:**

```go
// Server code
room.broadcastToAll(Message{
    Type: "progress",
    Data: "7/10 submitted",
})

// This loops through ALL players:
for _, player := range room.players {
    player.conn.WriteJSON(message)  // Send to each one!
}
```

**Each browser receives and updates independently:**

```javascript
// Running on Player 1's browser
ws.onmessage = (event) => {
    const msg = JSON.parse(event.data)
    document.getElementById('progress').innerText = msg.data
    // Updates Player 1's screen
}

// Same code running on Player 2's browser
ws.onmessage = (event) => {
    const msg = JSON.parse(event.data)
    document.getElementById('progress').innerText = msg.data
    // Updates Player 2's screen
}
```

**You MUST send to each browser separately because:**
- Each browser is on a different device
- No automatic syncing between browsers
- Server sends same message to all connected clients
- Each client updates their own display

### Mental Model

**Think of it like group chat:**
- ✅ Send message to each person's phone (WebSocket)
- ❌ NOT a shared bulletin board everyone stands in front of

**Or like a conference call:**
- ✅ You speak once, everyone hears you on their own device
- ❌ NOT everyone in the same room looking at one screen

---

## Frontend Structure

### What Players See (Screens)

**1. Lobby Screen**
```
╔════════════════════════════════════╗
║  Top 5 Game - Room: ABC123         ║
╠════════════════════════════════════╣
║  Players:                          ║
║  • Bob (you)                       ║
║  • Alice                           ║
║  • Charlie                         ║
║                                    ║
║  [Waiting for host to start...]   ║
║                                    ║
║  [Start Game] (if you're host)    ║
╚════════════════════════════════════╝
```

**2. Topic Submission**
```
╔════════════════════════════════════╗
║  Submit Your Topic                 ║
╠════════════════════════════════════╣
║  Enter a "Top 5" topic:            ║
║  ┌──────────────────────────────┐ ║
║  │ top 5 gas station foods      │ ║
║  └──────────────────────────────┘ ║
║                                    ║
║  [Submit]                          ║
║                                    ║
║  Progress: 7/10 topics submitted   ║
╚════════════════════════════════════╝
```

**3. List Submission**
```
╔════════════════════════════════════╗
║  Topic: Top 5 Gas Station Foods    ║
║  (submitted by Alice)              ║
╠════════════════════════════════════╣
║  Your Top 5:                       ║
║  1. ┌──────────────────────┐      ║
║     │ Slim Jim             │      ║
║     └──────────────────────┘      ║
║  2. ┌──────────────────────┐      ║
║     │ Hot Dog              │      ║
║     └──────────────────────┘      ║
║  3. ┌──────────────────────┐      ║
║     │ Nachos               │      ║
║     └──────────────────────┘      ║
║  4. ┌──────────────────────┐      ║
║     │ Slurpee              │      ║
║     └──────────────────────┘      ║
║  5. ┌──────────────────────┐      ║
║     │ Taquitos             │      ║
║     └──────────────────────┘      ║
║                                    ║
║  [Submit List]                     ║
║                                    ║
║  Progress: 5/10 players submitted  ║
╚════════════════════════════════════╝
```

**4. Voting Screen**
```
╔════════════════════════════════════╗
║  Vote for the Best List!           ║
╠════════════════════════════════════╣
║  ○ Bob's List:                     ║
║    • Slim Jim                      ║
║    • Hot Dog                       ║
║    • Nachos                        ║
║    • Slurpee                       ║
║    • Taquitos                      ║
║                                    ║
║  ● Alice's List:                   ║
║    • Gatorade                      ║
║    • Chips                         ║
║    • Candy                         ║
║    • Coffee                        ║
║    • Donuts                        ║
║                                    ║
║  (Your list - can't vote)          ║
║                                    ║
║  [Submit Vote]                     ║
║                                    ║
║  Votes: 8/10                       ║
╚════════════════════════════════════╝
```

**5. Results Screen**
```
╔════════════════════════════════════╗
║  Round 3 Results                   ║
╠════════════════════════════════════╣
║  🏆 Alice wins this round!         ║
║                                    ║
║  Votes:                            ║
║  • Alice: 5 votes                  ║
║  • Bob: 3 votes                    ║
║  • Charlie: 2 votes                ║
║                                    ║
║  Current Scores:                   ║
║  1. Bob: 12 points                 ║
║  2. Alice: 8 points                ║
║  3. Charlie: 5 points              ║
║                                    ║
║  [Next Round →]                    ║
╚════════════════════════════════════╝
```

### Simple HTML/JavaScript Stack

**No framework needed! Keep it simple:**

```html
<!DOCTYPE html>
<html>
<head>
    <title>Top 5 Game</title>
    <style>
        /* Simple CSS for clean UI */
    </style>
</head>
<body>
    <div id="app">
        <!-- Dynamic content here -->
    </div>
    
    <script>
        const ws = new WebSocket('ws://localhost:8080/game?room=abc123')
        
        ws.onmessage = (event) => {
            const msg = JSON.parse(event.data)
            handleMessage(msg)
        }
        
        function handleMessage(msg) {
            switch(msg.type) {
                case 'phase_change':
                    renderPhase(msg.phase)
                    break
                case 'progress':
                    updateProgress(msg.submitted, msg.total)
                    break
                // ... more cases
            }
        }
        
        function renderPhase(phase) {
            const app = document.getElementById('app')
            
            if (phase === 'collecting_topics') {
                app.innerHTML = `
                    <h2>Submit Your Topic</h2>
                    <input id="topic" type="text" placeholder="top 5...">
                    <button onclick="submitTopic()">Submit</button>
                    <p id="progress"></p>
                `
            }
            // ... more phases
        }
        
        function submitTopic() {
            const topic = document.getElementById('topic').value
            ws.send(JSON.stringify({
                type: 'submit_topic',
                text: topic
            }))
        }
    </script>
</body>
</html>
```

---

## Tech Stack Summary

### Backend (Go)
- **HTTP Server**: Standard library `net/http`
- **WebSocket**: `github.com/gorilla/websocket`
- **Game State**: In-memory structs
- **Optional**: Redis for room persistence across server restarts

### Frontend (Keep it Simple)
- **HTML/CSS/JavaScript** (no framework needed!)
- **Or**: React if you want practice (but plain JS is fine)
- **No Canvas needed** - This is UI forms, not graphics

### Infrastructure
- **Development**: Run locally, friends connect to your IP
- **Production**: Deploy to any cloud (Heroku, Railway, Fly.io)
- **Database**: Optional - only for user accounts/history

---

## What You'll Learn

This project teaches:
- ✅ WebSocket bidirectional communication
- ✅ State machines (game phases)
- ✅ Concurrent state management (channels)
- ✅ Broadcasting to multiple clients
- ✅ Turn-based coordination
- ✅ Real-time multiplayer architecture
- ✅ No complex physics (focus on logic)

**And it builds on what you learned:**
- Your gRPC project used channels for worker coordination
- This uses channels for game state coordination
- Same concurrency patterns, different protocol!

---

## Getting Started Steps

1. **Build simple WebSocket echo server**
   - Accept connections
   - Echo messages back
   - Test with multiple browsers

2. **Add room concept**
   - Multiple players connect to same room
   - Broadcast messages to all in room

3. **Implement LOBBY phase**
   - Players join with nicknames
   - Show player list
   - Host starts game

4. **Add COLLECTING_TOPICS phase**
   - Players submit topics
   - Show progress
   - Transition when all submitted

5. **Add ROUND_ACTIVE phase**
   - Display topic
   - Collect lists
   - Transition to voting

6. **Add VOTING phase**
   - Display all lists
   - Collect votes
   - Tally results

7. **Add ROUND_RESULTS phase**
   - Show winner
   - Update scores
   - Next round or game over

8. **Polish**
   - Better UI
   - Handle disconnects
   - Add time limits
   - Leaderboard

---

## Key Differences from gRPC Project

| Aspect | gRPC Task Scheduler | WebSocket Game |
|--------|---------------------|----------------|
| **Protocol** | gRPC (HTTP/2) | WebSocket |
| **Clients** | Go binaries | Web browsers |
| **Data format** | Protobuf (binary) | JSON (text) |
| **Type safety** | Compile-time (proto) | Runtime (validation) |
| **State** | Database + channel queue | In-memory game state |
| **Pattern** | Worker pool (pull) | Broadcast (push) |
| **Concurrency** | Workers pull tasks | Game loop processes actions |
| **Best for** | Backend services | Real-time web apps |

**Both teach the same core concepts:**
- Concurrent state management
- Channels for coordination
- Client-server architecture
- Go's excellent standard library

---

## Resources

### Go WebSocket Library
```bash
go get github.com/gorilla/websocket
```

### Example Projects to Study
- Chat applications (similar broadcast pattern)
- Multiplayer tic-tac-toe (simpler game to start)
- Real-time collaborative editing

### Testing
- Open multiple browser tabs to simulate players
- Use browser dev tools to inspect WebSocket messages
- Add logging to see state transitions

---

## Have Fun!

This game is:
- Actually fun to play with friends
- Great learning project
- Manageable scope
- No complex graphics or physics
- Teaches production patterns

Build it, play it, improve it!
