package httpapi

import (
	"context"
	"net/http"

	"github.com/lemito/Santa/go/internal/app"
	"go.uber.org/zap"
)

func (s *Server) closeGame(ctx context.Context, user *User, id string, visibility app.GiftGraphVisibility) error {
	err := s.Games.Close(ctx, user, id, visibility)
	if err != nil && statusFor(err) == http.StatusInternalServerError && s.Logger != nil {
		s.Logger.Error("game_close_failed", zap.String("request_id", requestIDFromContext(ctx)))
	}
	return err
}

type giftTransfer struct {
	Giver, Recipient app.GiftNode
}

func giftTransfers(cycles app.GiftCycles) [][]giftTransfer {
	transfers := make([][]giftTransfer, 0, len(cycles))
	for _, cycle := range cycles {
		list := make([]giftTransfer, len(cycle))
		for i, giver := range cycle {
			list[i] = giftTransfer{Giver: giver, Recipient: cycle[(i+1)%len(cycle)]}
		}
		transfers = append(transfers, list)
	}
	return transfers
}
