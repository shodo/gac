package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shodo/gac/internal/health/app"
)

type pingerFunc func(context.Context) error

func (f pingerFunc) Ping(ctx context.Context) error { return f(ctx) }

func up(context.Context) error { return nil }

// The constructor refuses arguments that would make every check fail or panic: without a pinger
// there is nothing to check, and a timeout of zero would expire before the ping starts.
func TestNewCheckReadinessRejectsInvalidArguments(t *testing.T) {
	tests := []struct {
		name     string
		database app.Pinger
		timeout  time.Duration
	}{
		{name: "nil pinger", database: nil, timeout: time.Second},
		{name: "zero timeout", database: pingerFunc(up), timeout: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// SUT
			_, err := app.NewCheckReadiness(tt.database, tt.timeout)

			// Assert
			if err == nil {
				t.Errorf("NewCheckReadiness accepted a %s", tt.name)
			}
		})
	}
}

// A database that answers the ping makes gac ready, with no cause to log.
func TestCheckReadinessReportsOkWhenTheDatabaseIsUp(t *testing.T) {
	// Setup
	uc, err := app.NewCheckReadiness(pingerFunc(up), time.Second)
	if err != nil {
		t.Fatal(err)
	}

	// SUT
	report := uc.Execute(context.Background(), app.CheckReadinessQuery{})

	// Assert
	if !report.Ready() || report.Database() != app.StatusOK || report.Cause() != nil {
		t.Errorf("report = ready %v, database %q, cause %v; want ready ok", report.Ready(), report.Database(), report.Cause())
	}
}

// A failed ping makes gac unavailable, and the report keeps the error so the handler can log it.
func TestCheckReadinessReportsUnavailableWhenTheDatabaseIsDown(t *testing.T) {
	// Setup
	down := errors.New("connection refused")
	uc, err := app.NewCheckReadiness(pingerFunc(func(context.Context) error { return down }), time.Second)
	if err != nil {
		t.Fatal(err)
	}

	// SUT
	report := uc.Execute(context.Background(), app.CheckReadinessQuery{})

	// Assert
	if report.Ready() || report.Database() != app.StatusUnavailable || !errors.Is(report.Cause(), down) {
		t.Errorf("report = ready %v, database %q, cause %v; want unavailable", report.Ready(), report.Database(), report.Cause())
	}
}

// A ping that hangs must not hang the check: the timeout ends it and gac reports unavailable.
func TestCheckReadinessReportsUnavailableWhenTheDatabaseIsTooSlow(t *testing.T) {
	// Setup
	blocked := pingerFunc(func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	})
	uc, err := app.NewCheckReadiness(blocked, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}

	// SUT
	report := uc.Execute(context.Background(), app.CheckReadinessQuery{})

	// Assert
	if report.Ready() || !errors.Is(report.Cause(), context.DeadlineExceeded) {
		t.Errorf("report = ready %v, cause %v; want unavailable on deadline", report.Ready(), report.Cause())
	}
}
