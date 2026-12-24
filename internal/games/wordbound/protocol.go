package wordbound

import (
	"strings"
	"unicode"
)

// Messages between a player and the server, as JSON. Players only say what they want to do; the server decides
// what happens and sends the result.

// protocol is the message format version.
const protocol = 2

// Timing defaults.
const (
	turnMS = 30_000
	// How long a player who lost connection may take to come back.
	reconnectMS = 30_000
	// Missed turns in a row before a player who isn't doing anything loses.
	maxMissedTurns = 3
	maxNickname    = 14
)

// betOptions is the gold a room's host can put on a match. 0 is a free match.
var betOptions = []int{0, 25, 50, 100, 250, 500}

// Errors the room sends, besides the core's.
const (
	errNotYourTurn = "notYourTurn"
	// A gold match needs both players logged in, with enough gold.
	errBet = "bet"
)

// Why a room lets a player go.
const (
	byeLeft     = "left"
	byeIdle     = "idle"
	byeRestart  = "restart"
	byeReplaced = "replaced"
)

// Room phases. lobby: before the first match · playing · break: between two rounds · over: the match has a winner.
const (
	phaseLobby   = "lobby"
	phasePlaying = "playing"
	phaseBreak   = "break"
	phaseOver    = "over"
)

// How a round ended.
const (
	endKO           = "ko"
	endLeft         = "left"
	endDisconnected = "disconnected"
	endIdle         = "idle"
)

/* ---------------------------------------------------------------- events */

// Event is something that happened in a round. `hp` is both players' HP right after it.
type Event interface {
	eventType() string
}

// WordEvent: a word was played.
type WordEvent struct {
	Type   string     `json:"type"`
	By     Seat       `json:"by"`
	Word   string     `json:"word"`
	Damage int        `json:"damage"`
	Crit   bool       `json:"crit"`
	Attrs  AttrCounts `json:"attrs"`
	// The enchantment added by the character's passive skill.
	Passive Attribute `json:"passive"`
	// The other player dodged: no damage, and no effects on them.
	Dodged   bool `json:"dodged"`
	Healed   int  `json:"healed"`
	Poisoned int  `json:"poisoned"`
	// "frozen", "resisted" or null.
	Freeze      *string `json:"freeze"`
	DodgeGained int     `json:"dodgeGained"`
	// The attacker's charms that triggered with this word.
	Charms []CharmID `json:"charms"`
	// The other player's charms that triggered against it.
	Guards    []CharmID `json:"guards"`
	Reflected int       `json:"reflected"`
	Shielded  bool      `json:"shielded"`
	HP        [2]int    `json:"hp"`
}

// CharmEvent: a start-of-turn charm (Sun Amulet heals, Cleansing Bell cures).
type CharmEvent struct {
	Type   string  `json:"type"`
	By     Seat    `json:"by"`
	Charm  CharmID `json:"charm"`
	Healed int     `json:"healed"`
	HP     [2]int  `json:"hp"`
}

// PetEvent: a pet acted at the start of its player's turn.
type PetEvent struct {
	Type      string  `json:"type"`
	By        Seat    `json:"by"`
	Pet       PetID   `json:"pet"`
	Damage    int     `json:"damage"`
	Burn      bool    `json:"burn"`
	Enchanted int     `json:"enchanted"`
	Shield    float64 `json:"shield"`
	HP        [2]int  `json:"hp"`
}

// PoisonEvent: poison ticked.
type PoisonEvent struct {
	Type   string `json:"type"`
	Target Seat   `json:"target"`
	Damage int    `json:"damage"`
	HP     [2]int `json:"hp"`
}

// SkipEvent: a turn was lost, "frozen" or "timeout".
type SkipEvent struct {
	Type   string `json:"type"`
	Target Seat   `json:"target"`
	Reason string `json:"reason"`
}

// SimpleEvent is "swap" (passed the turn for new letters) or "reshuffle" (the board had no possible word, so it
// was reshuffled for free; only sent to that player).
type SimpleEvent struct {
	Type string `json:"type"`
	By   Seat   `json:"by"`
}

func (WordEvent) eventType() string {
	return "word"
}

func (CharmEvent) eventType() string {
	return "charm"
}

func (PetEvent) eventType() string {
	return "pet"
}

func (PoisonEvent) eventType() string {
	return "poison"
}

func (e SkipEvent) eventType() string {
	return e.Type
}

func (e SimpleEvent) eventType() string {
	return e.Type
}

func nullString(s string) *string {
	if s == "" {
		return nil
	}

	return &s
}

/* ---------------------------------------------------------------- server messages */

type welcomeMessage struct {
	Type  string `json:"type"`
	Token string `json:"token"`
	Code  string `json:"code"`
}

type roomMessage struct {
	Type   string   `json:"type"`
	Room   RoomView `json:"room"`
	Events []Event  `json:"events"`
}

type errorMessage struct {
	Type  string `json:"type"`
	Error string `json:"error"`
}

// A gold match was paid out. Gold is the player's gold now, or null if the account couldn't be updated.
type settledMessage struct {
	Type string   `json:"type"`
	Gold *float64 `json:"gold"`
	Won  bool     `json:"won"`
	Bet  int      `json:"bet"`
}

// PlayerView is what both players see of a player.
type PlayerView struct {
	Nickname  string `json:"nickname"`
	Hero      HeroID `json:"hero"`
	Ready     bool   `json:"ready"`
	Connected bool   `json:"connected"`
	// Logged in: brings a loadout and can play for gold.
	Account bool `json:"account"`
	// Gold on the account, only for the player themselves; null otherwise.
	Gold    *float64 `json:"gold"`
	Loadout Loadout  `json:"loadout"`
}

// RoomView is everything one player may know about the room.
type RoomView struct {
	Code    string         `json:"code"`
	Lang    Lang           `json:"lang"`
	BestOf  int            `json:"bestOf"`
	Bet     int            `json:"bet"`
	Phase   string         `json:"phase"`
	You     Seat           `json:"you"`
	Host    Seat           `json:"host"`
	Players [2]*PlayerView `json:"players"`
	Match   *MatchView     `json:"match"`
}

// FighterView is what both players can see of a fighter. The board is left out on purpose: it's secret.
type FighterView struct {
	Nickname      string     `json:"nickname"`
	Hero          HeroID     `json:"hero"`
	HP            int        `json:"hp"`
	MaxHP         int        `json:"maxHp"`
	Poison        *DotStatus `json:"poison"`
	Shatter       int        `json:"shatter"`
	ShatterStacks int        `json:"shatterStacks"`
	Frozen        bool       `json:"frozen"`
	Dodge         int        `json:"dodge"`
	Charms        []Charm    `json:"charms"`
	Pet           *Pet       `json:"pet"`
	PetCD         int        `json:"petCd"`
	Shield        *Shield    `json:"shield"`
	Words         int        `json:"words"`
	LongestWord   string     `json:"longestWord"`
	BiggestHit    int        `json:"biggestHit"`
}

// MatchView is the match, as one player sees it.
type MatchView struct {
	// Changes with every new match and round, so clients know when to start a fresh fight.
	ID    int     `json:"id"`
	Round int     `json:"round"`
	Wins  [2]int  `json:"wins"`
	Stage StageID `json:"stage"`
	First Seat    `json:"first"`
	Turn  Seat    `json:"turn"`
	// Milliseconds until this turn runs out, or until the next round during a break.
	TimeLeft int64          `json:"timeLeft"`
	Fighters [2]FighterView `json:"fighters"`
	// Your own letters.
	Board       []Tile  `json:"board"`
	RoundWinner *Seat   `json:"roundWinner"`
	RoundEnd    *string `json:"roundEnd"`
	Winner      *Seat   `json:"winner"`
}

/* ---------------------------------------------------------------- client messages */

// clientMessage is the body of a message a player sends: one of the types below.
type clientMessage interface {
	isClientMessage()
}

type (
	createMessage struct {
		Nickname string
		Hero     HeroID
		Lang     Lang
		BestOf   int
	}

	joinMessage struct {
		Nickname string
		Hero     HeroID
	}

	rejoinMessage struct{}
	bestOfMessage struct {
		BestOf int
	}

	betMessage struct {
		Bet int
	}

	heroMessage struct {
		Hero HeroID
	}

	readyMessage struct {
		Ready bool
	}

	wordMessage struct {
		Tiles []int
	}

	swapMessage  struct{}
	leaveMessage struct{}
)

func (createMessage) isClientMessage() {
}

func (joinMessage) isClientMessage() {
}

func (rejoinMessage) isClientMessage() {
}

func (bestOfMessage) isClientMessage() {
}

func (betMessage) isClientMessage() {
}

func (heroMessage) isClientMessage() {
}

func (readyMessage) isClientMessage() {
}

func (wordMessage) isClientMessage() {
}

func (swapMessage) isClientMessage() {
}

func (leaveMessage) isClientMessage() {
}

// cleanNickname trims a nickname, turns every run of spaces and invisible characters into one space, and cuts
// it to maxNickname characters. "" means not allowed.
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

// cleanCode turns what a player typed into a room code: its first 5 letters A to Z, in upper case.
func cleanCode(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if r >= 'A' && r <= 'Z' && b.Len() < 5 {
			b.WriteRune(r)
		}
	}

	return b.String()
}

func isBet(bet int) bool {
	for _, b := range betOptions {
		if b == bet {
			return true
		}
	}

	return false
}
