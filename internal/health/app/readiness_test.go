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

func TestNewReadinessRejectsInvalidArguments(t *testing.T) {
	ok := pingerFunc(func(context.Context) error { return nil })
	if _, err := app.NewReadiness(nil, time.Second); err == nil {
		t.Error("NewReadiness accepted a nil pinger")
	}
	if _, err := app.NewReadiness(ok, 0); err == nil {
		t.Error("NewReadiness accepted a zero timeout")
	}
}

func TestReadinessReportsOkWhenTheDatabaseIsUp(t *testing.T) {
	r, _ := app.NewReadiness(pingerFunc(func(context.Context) error { return nil }), time.Second)
	report := r.Check(context.Background())
	if !report.Ready() || report.Database() != app.StatusOK || report.Cause() != nil {
		t.Errorf("report = ready %v, database %q, cause %v; want ready ok", report.Ready(), report.Database(), report.Cause())
	}
}

func TestReadinessReportsUnavailableWhenTheDatabaseIsDown(t *testing.T) {
	down := errors.New("connection refused")
	r, _ := app.NewReadiness(pingerFunc(func(context.Context) error { return down }), time.Second)
	report := r.Check(context.Background())
	if report.Ready() || report.Database() != app.StatusUnavailable || !errors.Is(report.Cause(), down) {
		t.Errorf("report = ready %v, database %q, cause %v; want unavailable", report.Ready(), report.Database(), report.Cause())
	}
}

func TestReadinessReportsUnavailableWhenTheDatabaseIsTooSlow(t *testing.T) {
	blocked := pingerFunc(func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	})
	r, _ := app.NewReadiness(blocked, 50*time.Millisecond)
	report := r.Check(context.Background())
	if report.Ready() || !errors.Is(report.Cause(), context.DeadlineExceeded) {
		t.Errorf("report = ready %v, cause %v; want unavailable on deadline", report.Ready(), report.Cause())
	}
}
