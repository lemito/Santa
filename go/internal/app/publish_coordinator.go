package app

import (
	"context"
	"sync"

	"github.com/google/uuid"
)

type publishLock struct {
	gate chan struct{}
	refs int
}

// PublishCoordinator serializes publication attempts for the same game within
// one service process. Database uniqueness still protects the final commit.
type PublishCoordinator struct {
	mu    sync.Mutex
	locks map[uuid.UUID]*publishLock
}

func (c *PublishCoordinator) Acquire(ctx context.Context, gameID uuid.UUID) (func(), error) {
	c.mu.Lock()
	if c.locks == nil {
		c.locks = make(map[uuid.UUID]*publishLock)
	}
	lock := c.locks[gameID]
	if lock == nil {
		lock = &publishLock{gate: make(chan struct{}, 1)}
		c.locks[gameID] = lock
	}
	lock.refs++
	c.mu.Unlock()

	select {
	case lock.gate <- struct{}{}:
		return func() {
			<-lock.gate
			c.mu.Lock()
			lock.refs--
			if lock.refs == 0 {
				delete(c.locks, gameID)
			}
			c.mu.Unlock()
		}, nil
	case <-ctx.Done():
		c.mu.Lock()
		lock.refs--
		if lock.refs == 0 {
			delete(c.locks, gameID)
		}
		c.mu.Unlock()
		return nil, ctx.Err()
	}
}
