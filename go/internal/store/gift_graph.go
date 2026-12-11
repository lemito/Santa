package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/lemito/Santa/go/internal/app"
)

const giftGraphVersion = 1

type giftGraphSnapshot struct {
	Version int            `json:"version"`
	Cycles  app.GiftCycles `json:"cycles"`
}

type giftAssignment struct {
	giver, recipient uuid.UUID
	name             string
}

func (s *Store) Close(ctx context.Context, actor, id uuid.UUID, visibility app.GiftGraphVisibility) error {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var state string
	err = tx.QueryRowContext(ctx, `SELECT "State" FROM "Games" WHERE "Id"=$1 AND "OwnerId"=$2 FOR UPDATE`, id, actor).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if state != string(app.Published) {
		return ErrConflict
	}

	assignments, err := giftAssignments(ctx, tx, id)
	if err != nil {
		return err
	}
	cycles, err := giftCycles(assignments)
	if err != nil {
		return err
	}
	snapshot, err := json.Marshal(giftGraphSnapshot{Version: giftGraphVersion, Cycles: cycles})
	if err != nil {
		return err
	}
	var inserted int
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO "GameGiftGraphs" ("GameId","Visibility","Snapshot") VALUES ($1,$2,$3)
		RETURNING 1`, id, visibility, snapshot).Scan(&inserted); err != nil {
		return fmt.Errorf("save gift graph: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `
		UPDATE "Games" SET "State"='Closed' WHERE "Id"=$1 RETURNING "State"`, id).Scan(&state); err != nil {
		return fmt.Errorf("close game: %w", err)
	}
	if state != string(app.Closed) {
		return app.ErrInternal
	}
	return tx.Commit()
}

func giftAssignments(ctx context.Context, tx *sql.Tx, id uuid.UUID) ([]giftAssignment, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT p."AccountId", a."ReceiverId", u."DisplayName"
		FROM "Participants" p
		JOIN "AspNetUsers" u ON u."Id"=p."AccountId"
		LEFT JOIN "Assignments" a ON a."GameId"=p."GameId" AND a."GiverId"=p."AccountId"
		WHERE p."GameId"=$1 ORDER BY p."AccountId"`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var assignments []giftAssignment
	for rows.Next() {
		var a giftAssignment
		var recipient uuid.NullUUID
		if err := rows.Scan(&a.giver, &recipient, &a.name); err != nil {
			return nil, err
		}
		if !recipient.Valid {
			return nil, app.ErrInvalidEngineResult
		}
		a.recipient = recipient.UUID
		assignments = append(assignments, a)
	}
	return assignments, rows.Err()
}

func giftCycles(assignments []giftAssignment) (app.GiftCycles, error) {
	if len(assignments) < 2 {
		return nil, app.ErrInvalidEngineResult
	}

	index := make(map[uuid.UUID]int, len(assignments))
	nodes := make([]app.GiftNode, len(assignments))
	names := make(map[string]int, len(assignments))
	for i, a := range assignments {
		index[a.giver] = i
		label := strings.TrimSpace(a.name)
		if strings.ContainsAny(label, "@＠") {
			label = ""
		}
		names[strings.ToLower(label)]++
		nodes[i] = app.GiftNode{ID: i + 1, Label: label}
	}
	for i, node := range nodes {
		if node.Label != "" && names[strings.ToLower(node.Label)] == 1 {
			continue
		}
		base := node.Label
		if base == "" {
			base = "Участник"
		}
		label := fmt.Sprintf("%s · %d", base, node.ID)
		for names[strings.ToLower(label)] != 0 {
			label += fmt.Sprintf(" · %d", node.ID)
		}
		names[strings.ToLower(label)] = 1
		nodes[i].Label = label
	}

	var cycles app.GiftCycles
	visited := make([]bool, len(nodes))
	for i := range nodes {
		if visited[i] {
			continue
		}
		var cycle []app.GiftNode
		next := i
		for !visited[next] {
			visited[next] = true
			cycle = append(cycle, nodes[next])
			var ok bool
			next, ok = index[assignments[next].recipient]
			if !ok {
				return nil, app.ErrInvalidEngineResult
			}
		}
		if next != i || len(cycle) < 2 {
			return nil, app.ErrInvalidEngineResult
		}
		cycles = append(cycles, cycle)
	}
	return cycles, nil
}

func (s *Store) GiftGraph(ctx context.Context, actor, id uuid.UUID) (app.GiftCycles, error) {
	var raw []byte
	err := s.DB.QueryRowContext(ctx, `
		SELECT graph."Snapshot" FROM "GameGiftGraphs" graph
		JOIN "Games" g ON g."Id"=graph."GameId"
		WHERE g."Id"=$1 AND g."State"='Closed' AND
			(g."OwnerId"=$2 OR (graph."Visibility"='participants' AND EXISTS (
				SELECT 1 FROM "Participants" p WHERE p."GameId"=g."Id" AND p."AccountId"=$2
			)))`, id, actor).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var snapshot giftGraphSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return nil, err
	}
	if snapshot.Version != giftGraphVersion {
		return nil, fmt.Errorf("unsupported gift graph version %d", snapshot.Version)
	}
	if !validGiftCycles(snapshot.Cycles) {
		return nil, errors.New("invalid gift graph snapshot")
	}
	return snapshot.Cycles, nil
}

func validGiftCycles(cycles app.GiftCycles) bool {
	nodeCount := 0
	for _, cycle := range cycles {
		if len(cycle) < 2 {
			return false
		}
		nodeCount += len(cycle)
	}
	if nodeCount == 0 {
		return false
	}
	seen := make([]bool, nodeCount)
	for _, cycle := range cycles {
		for _, node := range cycle {
			if node.ID < 1 || node.ID > nodeCount || seen[node.ID-1] ||
				strings.TrimSpace(node.Label) == "" || strings.ContainsAny(node.Label, "@＠") {
				return false
			}
			seen[node.ID-1] = true
		}
	}
	return true
}
