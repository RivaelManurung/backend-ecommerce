package domain

import (
	"context"
	"time"
)

// Audit action constants.
const (
	ActionCreate       = "create"
	ActionUpdate       = "update"
	ActionDelete       = "delete"
	ActionStatusChange = "status_change"
	ActionLogin        = "login"
	ActionLogout       = "logout"
)

type AuditLog struct {
	ID         string    `json:"id" bson:"_id"`
	ActorID    string    `json:"actorId" bson:"actorId"`
	ActorEmail string    `json:"actorEmail" bson:"actorEmail"`
	Action     string    `json:"action" bson:"action"`
	Entity     string    `json:"entity" bson:"entity"`
	EntityID   string    `json:"entityId" bson:"entityId"`
	Summary    string    `json:"summary" bson:"summary"`
	CreatedAt  time.Time `json:"createdAt" bson:"createdAt"`
}

type AuditFilter struct {
	Action  string
	Entity  string
	ActorID string     // filter to one actor's activity (e.g. a customer's timeline)
	From    *time.Time // inclusive lower bound on CreatedAt
	To      *time.Time // exclusive upper bound on CreatedAt
	Limit   int
	Offset  int
}

type AuditLogRepository interface {
	Create(ctx context.Context, l *AuditLog) error
	List(ctx context.Context, f AuditFilter) ([]AuditLog, int, error)
}
