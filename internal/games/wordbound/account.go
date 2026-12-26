package wordbound

import (
	"github.com/RizqiPangestu/game-room-server/internal/core/port"
)

// saveVersion is the only save format the server reads.
const saveVersion = 7

// Save is the part of a player's saved adventure that PvP reads. The rest of the save is left alone.
type Save struct {
	Version int     `json:"version"`
	Hero    HeroID  `json:"hero"`
	Gold    float64 `json:"gold"`
	// Owned charms, with their rank.
	Charms map[CharmID]int `json:"charms"`
	// Charms the player takes into battle, in order.
	Equipped []CharmID `json:"equipped"`
	// Owned pets, with their level.
	Pets map[PetID]int `json:"pets"`
	// The pet that comes along; "" for none.
	Pet PetID `json:"pet"`
	// The adventure's stats. Consumable items (heal, purity, swap) don't come along, so they aren't read.
	Level int     `json:"level"`
	MaxHP float64 `json:"maxHp"`
	Power float64 `json:"power"`
	Armor float64 `json:"armor"`
	Crit  float64 `json:"crit"`
	Luck  float64 `json:"luck"`
}

// stats is what a save brings to PvP besides charms and the pet.
func stats(save Save) *Stats {
	return &Stats{Level: save.Level, MaxHP: save.MaxHP, Power: save.Power, Armor: save.Armor, Crit: save.Crit, Luck: save.Luck}
}

// Profile is a logged-in player, as the server read them from their account.
type Profile struct {
	Username string
	Gold     float64
	// The adventure's hero: a logged-in player always fights as it.
	Hero    HeroID
	Loadout Loadout
	Auth    port.Auth
}

// equippedCharms is up to maxEquipped equipped charms that the player owns at rank 1 to 3.
func equippedCharms(save Save) []Charm {
	out := []Charm{}
	for _, id := range save.Equipped {
		rank := save.Charms[id]
		if rank < 1 || rank > 3 {
			continue
		}

		out = append(out, Charm{ID: id, Rank: rank})
		if len(out) == maxEquipped {
			break
		}
	}

	return out
}

// activePet is the pet that comes along, with its level, or nil.
func activePet(save Save) *Pet {
	level := save.Pets[save.Pet]
	if !isPet(save.Pet) || level < 1 || level > 3 {
		return nil
	}

	return &Pet{ID: save.Pet, Level: level}
}
