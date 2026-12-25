//go:build servicetest

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shodo/gac/internal/authz/domain"
	"github.com/shodo/gac/internal/authz/infra/postgres"
)

const ungrantedLocksInCurrentDatabaseSQL = `SELECT count(*)
	FROM pg_locks
	WHERE NOT granted
	  AND pid IN (SELECT pid FROM pg_stat_activity WHERE datname = current_database())`

const (
	lockWaitPollInterval = 10 * time.Millisecond
	lockWaitTimeout      = 5 * time.Second
)

func mustStoreAttributesRepository(t *testing.T, pool *pgxpool.Pool) *postgres.ResourceAttributesRepository {
	t.Helper()
	repo, err := postgres.NewResourceAttributesRepository(pool)
	if err != nil {
		t.Fatalf("NewResourceAttributesRepository: %v", err)
	}
	return repo
}

func mustTestAttributeName(t *testing.T, raw string) domain.AttributeName {
	t.Helper()
	name, err := domain.NewAttributeName(raw)
	if err != nil {
		t.Fatalf("NewAttributeName(%q): %v", raw, err)
	}
	return name
}

func mustTestAttributeValue(t *testing.T, text string) domain.AttributeValue {
	t.Helper()
	value, err := domain.ParseAttributeValue([]byte(text))
	if err != nil {
		t.Fatalf("ParseAttributeValue(%s): %v", text, err)
	}
	return value
}

func mustTestAttributeChanges(t *testing.T, changes ...domain.AttributeChange) domain.AttributeChanges {
	t.Helper()
	set, err := domain.NewAttributeChanges(changes...)
	if err != nil {
		t.Fatalf("NewAttributeChanges: %v", err)
	}
	return set
}

func updateTestAttributes(t *testing.T, ctx context.Context, repo *postgres.ResourceAttributesRepository, urn domain.ResourceURN, changes ...domain.AttributeChange) error {
	t.Helper()
	set := mustTestAttributeChanges(t, changes...)
	return repo.Update(ctx, urn, func(attributes *domain.ResourceAttributes) error {
		return attributes.Apply(set)
	})
}

func assertTestAttributes(t *testing.T, attributes *domain.ResourceAttributes, want map[string]string) {
	t.Helper()
	names := attributes.Names()
	if len(names) != len(want) {
		t.Fatalf("attributes hold %d names, want %d", len(names), len(want))
	}
	for _, name := range names {
		value, _ := attributes.Value(name)
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("MarshalJSON(%s): %v", name, err)
		}
		if got, expected := string(data), want[name.String()]; got != expected {
			t.Errorf("attribute %s = %s, want %s", name, got, expected)
		}
	}
}

func assertAttributeErrorIsOtherFailure(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("operation succeeded, want an other failure")
	}
	for _, sentinel := range []error{
		domain.ErrInvalidResourceURN,
		domain.ErrResourceNotFound,
		domain.ErrInvalidAttributeName,
		domain.ErrInvalidAttributeValue,
	} {
		if errors.Is(err, sentinel) {
			t.Errorf("error = %v, must not match %v", err, sentinel)
		}
	}
}

// TestResourceAttributes_NewResourceHasNoAttributes verifies a freshly added resource reads an
// empty attribute set.
func TestResourceAttributes_NewResourceHasNoAttributes(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	pool := newDatabase(t)
	resources := mustStoreRepository(t, pool)
	attributes := mustStoreAttributesRepository(t, pool)
	urn := mustTestURN(t, "acme", "document", "42")
	if err := resources.Add(ctx, mustTestResource(t, urn)); err != nil {
		t.Fatalf("Add: %v", err)
	}

	// SUT
	got, err := attributes.Get(ctx, urn)

	// Assert
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.URN() != urn {
		t.Errorf("URN() = %v, want %v", got.URN(), urn)
	}
	if len(got.Names()) != 0 {
		t.Errorf("Names() = %v, want empty", got.Names())
	}
}

// TestResourceAttributes_AttributesOfUnknownResourceAreNotFound verifies reading attributes of a
// URN with no stored resource fails with "resource not found".
func TestResourceAttributes_AttributesOfUnknownResourceAreNotFound(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	attributes := mustStoreAttributesRepository(t, newDatabase(t))
	urn := mustTestURN(t, "acme", "document", "404")

	// SUT
	got, err := attributes.Get(ctx, urn)

	// Assert
	if !errors.Is(err, domain.ErrResourceNotFound) {
		t.Fatalf("Get error = %v, want ErrResourceNotFound", err)
	}
	if got != nil {
		t.Errorf("Get returned attributes alongside the error: %v", got)
	}
}

// TestResourceAttributes_ChangingAttributesOfUnknownResourceIsNotFound verifies changing attributes
// of a URN with no stored resource fails with "resource not found" without calling change.
func TestResourceAttributes_ChangingAttributesOfUnknownResourceIsNotFound(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	attributes := mustStoreAttributesRepository(t, newDatabase(t))
	urn := mustTestURN(t, "acme", "document", "404")
	changes := mustTestAttributeChanges(t,
		domain.SetAttribute(mustTestAttributeName(t, "team"), mustTestAttributeValue(t, `"A"`)),
	)
	called := false

	// SUT
	err := attributes.Update(ctx, urn, func(attributes *domain.ResourceAttributes) error {
		called = true
		return attributes.Apply(changes)
	})

	// Assert
	if !errors.Is(err, domain.ErrResourceNotFound) {
		t.Fatalf("Update error = %v, want ErrResourceNotFound", err)
	}
	if called {
		t.Error("Update called change for an unknown resource")
	}
}

// TestResourceAttributes_SetThenGetRoundTripOfEveryKind verifies every value kind survives a write
// and read through the jsonb column in canonical form, including a record nested 32 levels deep.
func TestResourceAttributes_SetThenGetRoundTripOfEveryKind(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	pool := newDatabase(t)
	resources := mustStoreRepository(t, pool)
	attributes := mustStoreAttributesRepository(t, pool)
	urn := mustTestURN(t, "acme", "document", "42")
	if err := resources.Add(ctx, mustTestResource(t, urn)); err != nil {
		t.Fatalf("Add: %v", err)
	}
	deepRecord := strings.Repeat(`{"field":`, 32) + `"leaf"` + strings.Repeat(`}`, 32)
	want := map[string]string{
		"classification": `"confidential"`,
		"count":          `9007199254740991`,
		"draft":          `true`,
		"zones":          `["eu","us"]`,
		"meta":           `{"geo":{"country":"IT"},"tags":["a","b"]}`,
		"deep":           deepRecord,
	}
	err := updateTestAttributes(t, ctx, attributes, urn,
		domain.SetAttribute(mustTestAttributeName(t, "classification"), mustTestAttributeValue(t, want["classification"])),
		domain.SetAttribute(mustTestAttributeName(t, "count"), mustTestAttributeValue(t, want["count"])),
		domain.SetAttribute(mustTestAttributeName(t, "draft"), mustTestAttributeValue(t, want["draft"])),
		domain.SetAttribute(mustTestAttributeName(t, "zones"), mustTestAttributeValue(t, `["us","eu"]`)),
		domain.SetAttribute(mustTestAttributeName(t, "meta"), mustTestAttributeValue(t, `{"tags":["b","a"],"geo":{"country":"IT"}}`)),
		domain.SetAttribute(mustTestAttributeName(t, "deep"), mustTestAttributeValue(t, deepRecord)),
	)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}

	// SUT
	got, err := attributes.Get(ctx, urn)

	// Assert
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	assertTestAttributes(t, got, want)
}

// TestResourceAttributes_SeveralAttributesChangeAtOnce verifies applying overwrites and removals
// in one call updates the stored resource atomically and leaves exactly the expected attributes.
func TestResourceAttributes_SeveralAttributesChangeAtOnce(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	pool := newDatabase(t)
	resources := mustStoreRepository(t, pool)
	attributes := mustStoreAttributesRepository(t, pool)
	urn := mustTestURN(t, "acme", "document", "42")
	if err := resources.Add(ctx, mustTestResource(t, urn)); err != nil {
		t.Fatalf("Add: %v", err)
	}
	team := mustTestAttributeName(t, "team")
	classification := mustTestAttributeName(t, "classification")
	draft := mustTestAttributeName(t, "draft")
	if err := updateTestAttributes(t, ctx, attributes, urn,
		domain.SetAttribute(team, mustTestAttributeValue(t, `"A"`)),
		domain.SetAttribute(classification, mustTestAttributeValue(t, `"confidential"`)),
		domain.SetAttribute(draft, mustTestAttributeValue(t, `true`)),
	); err != nil {
		t.Fatalf("initial Update: %v", err)
	}

	// SUT
	err := updateTestAttributes(t, ctx, attributes, urn,
		domain.SetAttribute(team, mustTestAttributeValue(t, `"B"`)),
		domain.SetAttribute(classification, mustTestAttributeValue(t, `"public"`)),
		domain.RemoveAttribute(draft),
	)

	// Assert
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	got, err := attributes.Get(ctx, urn)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	assertTestAttributes(t, got, map[string]string{
		"team":           `"B"`,
		"classification": `"public"`,
	})
}

// TestResourceAttributes_RemovingAnAttribute verifies removing one attribute from a stored
// resource deletes it and leaves the other attributes unchanged.
func TestResourceAttributes_RemovingAnAttribute(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	pool := newDatabase(t)
	resources := mustStoreRepository(t, pool)
	attributes := mustStoreAttributesRepository(t, pool)
	urn := mustTestURN(t, "acme", "document", "42")
	if err := resources.Add(ctx, mustTestResource(t, urn)); err != nil {
		t.Fatalf("Add: %v", err)
	}
	team := mustTestAttributeName(t, "team")
	draft := mustTestAttributeName(t, "draft")
	if err := updateTestAttributes(t, ctx, attributes, urn,
		domain.SetAttribute(team, mustTestAttributeValue(t, `"A"`)),
		domain.SetAttribute(draft, mustTestAttributeValue(t, `true`)),
	); err != nil {
		t.Fatalf("initial Update: %v", err)
	}

	// SUT
	err := updateTestAttributes(t, ctx, attributes, urn, domain.RemoveAttribute(draft))

	// Assert
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	got, err := attributes.Get(ctx, urn)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	assertTestAttributes(t, got, map[string]string{"team": `"A"`})
}

// TestResourceAttributes_ChangingManyAttributesAtOnce verifies a resource has no attribute limit,
// so changes setting 1000 distinct names are stored and read back.
func TestResourceAttributes_ChangingManyAttributesAtOnce(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	pool := newDatabase(t)
	resources := mustStoreRepository(t, pool)
	attributes := mustStoreAttributesRepository(t, pool)
	urn := mustTestURN(t, "acme", "document", "42")
	if err := resources.Add(ctx, mustTestResource(t, urn)); err != nil {
		t.Fatalf("Add: %v", err)
	}
	rawChanges := make([]domain.AttributeChange, 1000)
	want := make(map[string]string, len(rawChanges))
	for i := range rawChanges {
		name := fmt.Sprintf("attribute%d", i)
		rawChanges[i] = domain.SetAttribute(mustTestAttributeName(t, name), mustTestAttributeValue(t, `"value"`))
		want[name] = `"value"`
	}

	// SUT
	err := updateTestAttributes(t, ctx, attributes, urn, rawChanges...)

	// Assert
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	got, err := attributes.Get(ctx, urn)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	assertTestAttributes(t, got, want)
}

// TestResourceAttributes_DatabaseFailureAfterDeleteLeavesOriginalAttributes verifies a database
// failure on the upsert rolls the whole transaction back, so attributes deleted before it remain.
func TestResourceAttributes_DatabaseFailureAfterDeleteLeavesOriginalAttributes(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	pool := newDatabase(t)
	resources := mustStoreRepository(t, pool)
	attributes := mustStoreAttributesRepository(t, pool)
	urn := mustTestURN(t, "acme", "document", "42")
	if err := resources.Add(ctx, mustTestResource(t, urn)); err != nil {
		t.Fatalf("Add: %v", err)
	}
	team := mustTestAttributeName(t, "team")
	draft := mustTestAttributeName(t, "draft")
	if err := updateTestAttributes(t, ctx, attributes, urn,
		domain.SetAttribute(team, mustTestAttributeValue(t, `"A"`)),
		domain.SetAttribute(draft, mustTestAttributeValue(t, `true`)),
	); err != nil {
		t.Fatalf("initial Update: %v", err)
	}
	if _, err := pool.Exec(ctx, `CREATE FUNCTION reject_resource_attribute_upsert() RETURNS trigger AS $$
		BEGIN
			RAISE EXCEPTION 'rejecting attribute upsert';
		END;
		$$ LANGUAGE plpgsql`); err != nil {
		t.Fatalf("creating rejecting function: %v", err)
	}
	if _, err := pool.Exec(ctx, `CREATE TRIGGER reject_resource_attribute_upsert
		BEFORE INSERT OR UPDATE ON resource_attributes
		FOR EACH ROW EXECUTE FUNCTION reject_resource_attribute_upsert()`); err != nil {
		t.Fatalf("creating rejecting trigger: %v", err)
	}
	changes := mustTestAttributeChanges(t,
		domain.SetAttribute(team, mustTestAttributeValue(t, `"B"`)),
		domain.RemoveAttribute(draft),
	)

	// SUT
	err := attributes.Update(ctx, urn, func(aggregate *domain.ResourceAttributes) error {
		return aggregate.Apply(changes)
	})

	// Assert
	assertAttributeErrorIsOtherFailure(t, err)
	got, err := attributes.Get(ctx, urn)
	if err != nil {
		t.Fatalf("Get after failed Update: %v", err)
	}
	assertTestAttributes(t, got, map[string]string{
		"team":  `"A"`,
		"draft": `true`,
	})
}

// TestResourceAttributes_ErrorFromChangeWritesNothingAndReachesTheCaller verifies an error returned
// by change rolls the transaction back, leaves stored attributes unchanged, and reaches the caller
// unchanged.
func TestResourceAttributes_ErrorFromChangeWritesNothingAndReachesTheCaller(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	pool := newDatabase(t)
	resources := mustStoreRepository(t, pool)
	attributes := mustStoreAttributesRepository(t, pool)
	urn := mustTestURN(t, "acme", "document", "42")
	if err := resources.Add(ctx, mustTestResource(t, urn)); err != nil {
		t.Fatalf("Add: %v", err)
	}
	team := mustTestAttributeName(t, "team")
	if err := updateTestAttributes(t, ctx, attributes, urn,
		domain.SetAttribute(team, mustTestAttributeValue(t, `"A"`)),
	); err != nil {
		t.Fatalf("initial Update: %v", err)
	}
	changeErr := errors.New("change was rejected")
	changes := mustTestAttributeChanges(t,
		domain.SetAttribute(team, mustTestAttributeValue(t, `"B"`)),
	)

	// SUT
	err := attributes.Update(ctx, urn, func(attributes *domain.ResourceAttributes) error {
		if err := attributes.Apply(changes); err != nil {
			return err
		}
		return changeErr
	})

	// Assert
	if !errors.Is(err, changeErr) {
		t.Fatalf("Update error = %v, want change's error", err)
	}
	got, err := attributes.Get(ctx, urn)
	if err != nil {
		t.Fatalf("Get after failed Update: %v", err)
	}
	assertTestAttributes(t, got, map[string]string{"team": `"A"`})
}

// TestResourceAttributes_ConcurrentChangesToDifferentAttributesBothSurvive verifies two simultaneous
// changes to different attributes of one resource are applied one after the other instead of one
// overwriting the other, proving the second waits for the first's resource lock.
func TestResourceAttributes_ConcurrentChangesToDifferentAttributesBothSurvive(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	pool := newDatabase(t)
	resources := mustStoreRepository(t, pool)
	attributes := mustStoreAttributesRepository(t, pool)
	urn := mustTestURN(t, "acme", "document", "42")
	if err := resources.Add(ctx, mustTestResource(t, urn)); err != nil {
		t.Fatalf("Add: %v", err)
	}
	firstChanges := mustTestAttributeChanges(t,
		domain.SetAttribute(mustTestAttributeName(t, "team"), mustTestAttributeValue(t, `"A"`)),
	)
	secondChanges := mustTestAttributeChanges(t,
		domain.SetAttribute(mustTestAttributeName(t, "owner"), mustTestAttributeValue(t, `"alice"`)),
	)
	firstEntered := make(chan struct{})
	secondDone := make(chan struct{})
	firstResult := make(chan error, 1)
	secondResult := make(chan error, 1)

	// SUT
	go func() {
		firstResult <- attributes.Update(ctx, urn, func(aggregate *domain.ResourceAttributes) error {
			close(firstEntered)
			if err := waitForUngrantedLock(ctx, pool); err != nil {
				return err
			}
			select {
			case <-secondDone:
				return errors.New("second Update completed while the first held the resource lock")
			default:
			}
			return aggregate.Apply(firstChanges)
		})
	}()
	<-firstEntered
	go func() {
		secondResult <- attributes.Update(ctx, urn, func(aggregate *domain.ResourceAttributes) error {
			return aggregate.Apply(secondChanges)
		})
		close(secondDone)
	}()
	firstErr := <-firstResult
	secondErr := <-secondResult

	// Assert
	if firstErr != nil {
		t.Errorf("first Update error: %v", firstErr)
	}
	if secondErr != nil {
		t.Errorf("second Update error: %v", secondErr)
	}
	got, err := attributes.Get(ctx, urn)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	assertTestAttributes(t, got, map[string]string{
		"team":  `"A"`,
		"owner": `"alice"`,
	})
}

func waitForUngrantedLock(ctx context.Context, pool *pgxpool.Pool) error {
	deadline := time.Now().Add(lockWaitTimeout)
	for {
		var waiting int
		if err := pool.QueryRow(ctx, ungrantedLocksInCurrentDatabaseSQL).Scan(&waiting); err != nil {
			return fmt.Errorf("checking pg_locks: %w", err)
		}
		if waiting > 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("timed out waiting for the second Update to wait for a lock")
		}
		time.Sleep(lockWaitPollInterval)
	}
}

// TestResourceAttributes_ReAddedResourceHasNoAttributes verifies deleting a resource deletes its
// attributes, so adding the same URN again starts with an empty set.
func TestResourceAttributes_ReAddedResourceHasNoAttributes(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	pool := newDatabase(t)
	resources := mustStoreRepository(t, pool)
	attributes := mustStoreAttributesRepository(t, pool)
	urn := mustTestURN(t, "acme", "document", "42")
	resource := mustTestResource(t, urn)
	if err := resources.Add(ctx, resource); err != nil {
		t.Fatalf("first Add: %v", err)
	}
	if err := updateTestAttributes(t, ctx, attributes, urn,
		domain.SetAttribute(mustTestAttributeName(t, "team"), mustTestAttributeValue(t, `"A"`)),
	); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if err := resources.Delete(ctx, urn); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := resources.Add(ctx, resource); err != nil {
		t.Fatalf("second Add: %v", err)
	}

	// SUT
	got, err := attributes.Get(ctx, urn)

	// Assert
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(got.Names()) != 0 {
		t.Errorf("Names() = %v, want empty", got.Names())
	}
}

// TestResourceAttributes_StoredRowBreakingRulesIsOtherFailure verifies a directly stored row whose
// kind mismatches its value or whose value breaks a value rule (a set of mixed kinds) is reported
// as an other failure, matching no domain sentinel.
func TestResourceAttributes_StoredRowBreakingRulesIsOtherFailure(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(t *testing.T, ctx context.Context, pool *pgxpool.Pool, resourceID any)
	}{
		{
			name: "mismatched kind",
			setup: func(t *testing.T, ctx context.Context, pool *pgxpool.Pool, resourceID any) {
				if _, err := pool.Exec(ctx, "ALTER TABLE resource_attributes DROP CONSTRAINT resource_attributes_kind_matches_value"); err != nil {
					t.Fatalf("dropping kind constraint: %v", err)
				}
				if _, err := pool.Exec(ctx, insertTestAttributeSQL, resourceID, "team", "long", `"42"`); err != nil {
					t.Fatalf("inserting mismatched row: %v", err)
				}
			},
		},
		{
			name: "invalid value",
			setup: func(t *testing.T, ctx context.Context, pool *pgxpool.Pool, resourceID any) {
				if _, err := pool.Exec(ctx, insertTestAttributeSQL, resourceID, "team", "set", `["a",1]`); err != nil {
					t.Fatalf("inserting invalid row: %v", err)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			ctx := testContext(t)
			pool := newDatabase(t)
			attributes := mustStoreAttributesRepository(t, pool)
			urn := mustTestURN(t, "acme", "document", "42")
			resourceID := insertTestResourceReturningID(t, ctx, pool, urn)
			tc.setup(t, ctx, pool, resourceID)

			// SUT
			_, err := attributes.Get(ctx, urn)

			// Assert
			assertAttributeErrorIsOtherFailure(t, err)
		})
	}
}

// TestResourceAttributes_ErrorsAreNotMixed verifies the resource-not-found outcomes of reading and
// changing attributes match exactly that sentinel and none of the others.
func TestResourceAttributes_ErrorsAreNotMixed(t *testing.T) {
	t.Parallel()
	urn := mustTestURN(t, "acme", "document", "404")
	sentinels := []struct {
		name string
		err  error
	}{
		{"invalid resource URN", domain.ErrInvalidResourceURN},
		{"resource not found", domain.ErrResourceNotFound},
		{"invalid attribute name", domain.ErrInvalidAttributeName},
		{"invalid attribute value", domain.ErrInvalidAttributeValue},
	}
	cases := []struct {
		name string
		run  func(context.Context, *postgres.ResourceAttributesRepository) error
		want error
	}{
		{
			name: "get unknown URN",
			run: func(ctx context.Context, repo *postgres.ResourceAttributesRepository) error {
				_, err := repo.Get(ctx, urn)
				return err
			},
			want: domain.ErrResourceNotFound,
		},
		{
			name: "change unknown URN",
			run: func(ctx context.Context, repo *postgres.ResourceAttributesRepository) error {
				changes := mustTestAttributeChanges(t,
					domain.SetAttribute(mustTestAttributeName(t, "team"), mustTestAttributeValue(t, `"A"`)),
				)
				return repo.Update(ctx, urn, func(aggregate *domain.ResourceAttributes) error {
					return aggregate.Apply(changes)
				})
			},
			want: domain.ErrResourceNotFound,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			ctx := testContext(t)
			repo := mustStoreAttributesRepository(t, newDatabase(t))

			// SUT
			err := tc.run(ctx, repo)

			// Assert
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
			for _, other := range sentinels {
				if other.err == tc.want {
					continue
				}
				if errors.Is(err, other.err) {
					t.Errorf("error = %v, must not match %s", err, other.name)
				}
			}
		})
	}
}

// TestResourceAttributes_DatabaseFailureIsNotReportedAsADomainError verifies a closed pool makes
// both Get and Update fail with an other failure matching none of the domain sentinels.
func TestResourceAttributes_DatabaseFailureIsNotReportedAsADomainError(t *testing.T) {
	t.Parallel()
	// Setup
	ctx := testContext(t)
	pool := newDatabase(t)
	repo := mustStoreAttributesRepository(t, pool)
	pool.Close()
	urn := mustTestURN(t, "acme", "document", "42")

	// SUT
	_, getErr := repo.Get(ctx, urn)
	updateErr := repo.Update(ctx, urn, func(*domain.ResourceAttributes) error { return nil })

	// Assert
	assertAttributeErrorIsOtherFailure(t, getErr)
	assertAttributeErrorIsOtherFailure(t, updateErr)
}
