package wordbound

import (
	"encoding/json"

	"github.com/RizqiPangestu/game-room-server/internal/core/port"
)

// incoming holds every field a player's message may have. A message type ignores the fields it doesn't use,
// but a field with the wrong JSON type makes the whole message invalid.
type incoming struct {
	Type     string  `json:"type"`
	V        int     `json:"v"`
	Nickname string  `json:"nickname"`
	Hero     HeroID  `json:"hero"`
	Lang     Lang    `json:"lang"`
	BestOf   int     `json:"bestOf"`
	Bet      *int    `json:"bet"`
	Ready    *bool   `json:"ready"`
	Tiles    []int   `json:"tiles"`
	Code     string  `json:"code"`
	Token    *string `json:"token"`
	Auth     *struct {
		Username string `json:"username"`
		Token    string `json:"token"`
	} `json:"auth"`
}

// parseMessage checks every field of a message. Anyone can connect to the server, so nothing in it can be
// trusted.
func parseMessage(raw []byte) (port.Message[clientMessage], bool) {
	var m incoming
	if err := json.Unmarshal(raw, &m); err != nil {
		return port.Message[clientMessage]{}, false
	}

	// An optional login. Longer ones can't be valid: they are cut so a huge one costs nothing.
	var auth *port.Auth
	if m.Auth != nil {
		auth = &port.Auth{Username: m.Auth.Username, Token: m.Auth.Token}
		if len(auth.Username) > 32 {
			auth.Username = auth.Username[:32]
		}

		if len(auth.Token) > 128 {
			auth.Token = auth.Token[:128]
		}
	}

	nickname := cleanNickname(m.Nickname)
	switch m.Type {
	case "create":
		if nickname == "" || !isHero(m.Hero) || (m.Lang != english && m.Lang != indonesian) || (m.BestOf != 1 && m.BestOf != 3) {
			return port.Message[clientMessage]{}, false
		}

		return port.Message[clientMessage]{
			Entry: &port.Entry{Kind: port.Create, Version: m.V, Auth: auth},
			Body:  createMessage{Nickname: nickname, Hero: m.Hero, Lang: m.Lang, BestOf: m.BestOf},
		}, true

	case "join":
		if nickname == "" || !isHero(m.Hero) {
			return port.Message[clientMessage]{}, false
		}

		return port.Message[clientMessage]{
			Entry: &port.Entry{Kind: port.Join, Version: m.V, Code: cleanCode(m.Code), Auth: auth},
			Body:  joinMessage{Nickname: nickname, Hero: m.Hero},
		}, true

	case "rejoin":
		if m.Token == nil {
			return port.Message[clientMessage]{}, false
		}

		token := *m.Token
		if len(token) > 64 {
			token = token[:64]
		}

		return port.Message[clientMessage]{
			Entry: &port.Entry{Kind: port.Rejoin, Version: m.V, Code: cleanCode(m.Code), Token: token},
			Body:  rejoinMessage{},
		}, true

	case "bestOf":
		if m.BestOf == 1 || m.BestOf == 3 {
			return port.Message[clientMessage]{Body: bestOfMessage{BestOf: m.BestOf}}, true
		}

	case "bet":
		if m.Bet != nil && isBet(*m.Bet) {
			return port.Message[clientMessage]{Body: betMessage{Bet: *m.Bet}}, true
		}

	case "hero":
		if isHero(m.Hero) {
			return port.Message[clientMessage]{Body: heroMessage{Hero: m.Hero}}, true
		}

	case "ready":
		if m.Ready != nil {
			return port.Message[clientMessage]{Body: readyMessage{Ready: *m.Ready}}, true
		}

	case "word":
		if m.Tiles != nil && len(m.Tiles) <= boardSize {
			return port.Message[clientMessage]{Body: wordMessage{Tiles: m.Tiles}}, true
		}

	case "swap":
		return port.Message[clientMessage]{Body: swapMessage{}}, true
	case "leave":
		return port.Message[clientMessage]{Body: leaveMessage{}}, true
	}

	return port.Message[clientMessage]{}, false
}
