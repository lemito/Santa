package app

type GiftGraphVisibility string

const (
	GiftGraphOwner        GiftGraphVisibility = "owner"
	GiftGraphParticipants GiftGraphVisibility = "participants"
)

type GiftNode struct {
	ID    int    `json:"id"`
	Label string `json:"label"`
}

// GiftCycles stores each giver immediately before their recipient, with wraparound.
type GiftCycles [][]GiftNode
