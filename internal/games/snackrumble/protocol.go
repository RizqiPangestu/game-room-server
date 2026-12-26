package snackrumble

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode"

	"github.com/RizqiPangestu/game-room-server/internal/core/port"
)

// Room phases. lobby: before a match · howto: the next minigame is explained until everyone is ready ·
// intro: the countdown · playing · results: standings after a
// round · over: the match is done.
const (
	phaseLobby   = "lobby"
	phaseHowTo   = "howto"
	phaseIntro   = "intro"
	phasePlaying = "playing"
	phaseResults = "results"
	phaseOver    = "over"
)

// Why a room lets a player go.
const (
	byeLeft     = "left"
	byeIdle     = "idle"
	byeReplaced = "replaced"
)

/* ---------------------------------------------------------------- server messages */

type welcomeMessage struct {
	Type  string `json:"type"`
	Token string `json:"token"`
	Code  string `json:"code"`
}

type roomMessage struct {
	Type string   `json:"type"`
	Room roomView `json:"room"`
}

// scoresMessage is every seat's score so far in this round.
type scoresMessage struct {
	Type   string          `json:"type"`
	Scores [maxPlayers]int `json:"scores"`
}

type playerView struct {
	Nickname  string `json:"nickname"`
	Hero      int    `json:"hero"`
	Connected bool   `json:"connected"`
	Ready     bool   `json:"ready"`
	Finished  bool   `json:"finished"`
	// Score in this round, the points it earned, and all points in the match.
	Score  int `json:"score"`
	Gained int `json:"gained"`
	Total  int `json:"total"`
}

type roomView struct {
	Code    string                  `json:"code"`
	Phase   string                  `json:"phase"`
	You     port.Seat               `json:"you"`
	Host    port.Seat               `json:"host"`
	Players [maxPlayers]*playerView `json:"players"`
	Rounds  int                     `json:"rounds"`
	// Match and Round together change with every new round. Round counts from 1.
	Match int    `json:"match"`
	Round int    `json:"round"`
	Game  string `json:"game"`
	Seed  int32  `json:"seed"`
	// Milliseconds until this phase ends.
	TimeLeft int64 `json:"timeLeft"`
	PlayMS   int64 `json:"playMs"`
}

/* ---------------------------------------------------------------- client messages */

// clientMessage is the body of a message a player sends: one of the types below.
type clientMessage interface {
	isClientMessage()
}

type (
	// enterMessage is create and join.
	enterMessage struct {
		Nickname string
		Hero     int
	}

	rejoinMessage struct{}
	roundsMessage struct {
		Rounds int
	}

	startMessage struct{}
	// readyMessage says the player has read how to play this round's minigame.
	readyMessage struct {
		Round int
	}

	scoreMessage struct {
		Round int
		Score int
		Final bool
	}

	// againMessage takes a finished match back to the lobby.
	againMessage struct{}
	leaveMessage struct{}
)

func (enterMessage) isClientMessage() {
}

func (rejoinMessage) isClientMessage() {
}

func (roundsMessage) isClientMessage() {
}

func (startMessage) isClientMessage() {
}

func (readyMessage) isClientMessage() {
}

func (scoreMessage) isClientMessage() {
}

func (againMessage) isClientMessage() {
}

func (leaveMessage) isClientMessage() {
}

// incoming holds every field a player's message may have. A field with the wrong JSON type makes the whole
// message invalid.
type incoming struct {
	Type     string `json:"type"`
	V        int    `json:"v"`
	Code     string `json:"code"`
	Token    string `json:"token"`
	Nickname string `json:"nickname"`
	Hero     int    `json:"hero"`
	Rounds   int    `json:"rounds"`
	Round    int    `json:"round"`
	Score    int    `json:"score"`
	Final    bool   `json:"final"`
}

// parseMessage checks every field of a message. Anyone can connect, so nothing in it can be trusted.
func parseMessage(raw []byte) (port.Message[clientMessage], bool) {
	var none port.Message[clientMessage]
	var m incoming
	if err := json.Unmarshal(raw, &m); err != nil {
		return none, false
	}

	code := strings.ToUpper(strings.TrimSpace(m.Code))
	switch m.Type {
	case "create", "join":
		nickname := cleanNickname(m.Nickname)
		if nickname == "" || m.Hero < 0 || m.Hero >= heroCount {
			return none, false
		}

		entry := &port.Entry{Kind: port.Create, Version: m.V}
		if m.Type == "join" {
			entry.Kind, entry.Code = port.Join, code
		}

		return port.Message[clientMessage]{Entry: entry, Body: enterMessage{Nickname: nickname, Hero: m.Hero}}, true
	case "rejoin":
		if m.Token == "" {
			return none, false
		}

		entry := &port.Entry{Kind: port.Rejoin, Version: m.V, Code: code, Token: m.Token}
		return port.Message[clientMessage]{Entry: entry, Body: rejoinMessage{}}, true
	case "rounds":
		if !slices.Contains(roundOptions, m.Rounds) {
			return none, false
		}

		return port.Message[clientMessage]{Body: roundsMessage{Rounds: m.Rounds}}, true
	case "score":
		if m.Score < 0 || m.Score > maxScore {
			return none, false
		}

		return port.Message[clientMessage]{Body: scoreMessage{Round: m.Round, Score: m.Score, Final: m.Final}}, true
	case "start":
		return port.Message[clientMessage]{Body: startMessage{}}, true
	case "ready":
		return port.Message[clientMessage]{Body: readyMessage{Round: m.Round}}, true
	case "again":
		return port.Message[clientMessage]{Body: againMessage{}}, true
	case "leave":
		return port.Message[clientMessage]{Body: leaveMessage{}}, true
	}

	return none, false
}

// cleanNickname turns every run of spaces and invisible characters into one space, and cuts the name to
// maxNickname characters. "" means not allowed.
func cleanNickname(s string) string {
	words := strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || !unicode.IsGraphic(r)
	})

	name := []rune(strings.Join(words, " "))
	if len(name) > maxNickname {
		name = name[:maxNickname]
	}

	return strings.TrimSpace(string(name))
}
