// Package app holds the health use cases.
package app

import (
	"context"
	"errors"
	"time"
)

// DefaultCheckTimeout bounds how long the database check of a readiness check may take.
const DefaultCheckTimeout = 2 * time.Second

// Pinger is a dependency that can tell whether it is reachable. *pgxpool.Pool satisfies it.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Status is the state of one checked dependency.
type Status string

// Statuses reported by a readiness check.
const (
	StatusOK          Status = "ok"
	StatusUnavailable Status = "unavailable"
)

// Report is the outcome of a readiness check.
type Report struct {
	database Status
	cause    error
}

// Ready tells whether gac can serve traffic.
func (r Report) Ready() bool { return r.database == StatusOK }

// Database is the status of the PostgreSQL check.
func (r Report) Database() Status { return r.database }

// Cause is why the check failed, nil when ready. It is meant for logs, never for clients.
func (r Report) Cause() error { return r.cause }

// CheckReadinessQuery is the input of CheckReadiness. It is empty: the check needs nothing from
// the caller.
type CheckReadinessQuery struct{}

// CheckReadiness checks whether gac is ready to serve traffic.
type CheckReadiness struct {
	database Pinger
	timeout  time.Duration
}

// NewCheckReadiness builds a readiness check that pings database within timeout.
func NewCheckReadiness(database Pinger, timeout time.Duration) (*CheckReadiness, error) {
	if database == nil {
		return nil, errors.New("check readiness: database pinger is required")
	}
	if timeout <= 0 {
		return nil, errors.New("check readiness: timeout must be positive")
	}
	return &CheckReadiness{database: database, timeout: timeout}, nil
}

// Execute pings the database. A ping that fails or does not answer within the timeout makes the
// report unavailable.
func (uc *CheckReadiness) Execute(ctx context.Context, _ CheckReadinessQuery) Report {
	ctx, cancel := context.WithTimeout(ctx, uc.timeout)
	defer cancel()
	if err := uc.database.Ping(ctx); err != nil {
		return Report{database: StatusUnavailable, cause: err}
	}
	return Report{database: StatusOK}
}
