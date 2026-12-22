package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/shodo/gac/internal/authz/app"
	"github.com/shodo/gac/internal/authz/domain"
)

type fakeListRepository struct {
	gotRequest domain.ResourcePageRequest
	called     bool
	page       domain.ResourcePage
	err        error
}

func (f *fakeListRepository) Add(context.Context, *domain.Resource) error { return nil }

func (f *fakeListRepository) Get(context.Context, domain.ResourceURN) (*domain.Resource, error) {
	return nil, nil
}

func (f *fakeListRepository) Delete(context.Context, domain.ResourceURN) error { return nil }

func (f *fakeListRepository) List(_ context.Context, request domain.ResourcePageRequest) (domain.ResourcePage, error) {
	f.called = true
	f.gotRequest = request
	return f.page, f.err
}

func stringPointer(value string) *string { return &value }

// TestNewListResourcesRejectsNilRepository verifies the constructor rejects a nil repository, so
// the use case always has a repository to call.
func TestNewListResourcesRejectsNilRepository(t *testing.T) {
	// SUT
	useCase, err := app.NewListResources(nil)

	// Assert
	if err == nil {
		t.Fatal("NewListResources accepted a nil repository")
	}
	if useCase != nil {
		t.Errorf("NewListResources returned a use case alongside the error: %v", useCase)
	}
}

// TestDefaultPageAndPageSize verifies missing page fields request page 1 of size 100 and the
// result echoes the page number and size used.
func TestDefaultPageAndPageSize(t *testing.T) {
	// Setup
	page, err := domain.NewResourcePage(nil, 101)
	if err != nil {
		t.Fatalf("NewResourcePage: %v", err)
	}
	repo := &fakeListRepository{page: page}
	useCase, err := app.NewListResources(repo)
	if err != nil {
		t.Fatalf("NewListResources: %v", err)
	}
	wantRequest, err := domain.NewResourcePageRequest(1, 100)
	if err != nil {
		t.Fatalf("NewResourcePageRequest: %v", err)
	}

	// SUT
	result, err := useCase.Execute(context.Background(), app.ListResourcesQuery{})

	// Assert
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if repo.gotRequest != wantRequest {
		t.Errorf("repository got page %d of size %d, want page 1 of size 100",
			repo.gotRequest.Number(), repo.gotRequest.Size())
	}
	if result.Page != 1 || result.PageSize != 100 {
		t.Errorf("result echoes page %d of size %d, want page 1 of size 100", result.Page, result.PageSize)
	}
	if result.TotalCount != 101 {
		t.Errorf("TotalCount = %d, want 101", result.TotalCount)
	}
}

// TestLimitsAreAccepted verifies the maximum page size and maximum page number are accepted.
func TestLimitsAreAccepted(t *testing.T) {
	cases := []struct {
		name       string
		query      app.ListResourcesQuery
		wantNumber int
		wantSize   int
	}{
		{
			name:       "maximum page size",
			query:      app.ListResourcesQuery{PageSize: stringPointer("1000")},
			wantNumber: 1,
			wantSize:   1000,
		},
		{
			name:       "maximum page number",
			query:      app.ListResourcesQuery{Page: stringPointer("1000000")},
			wantNumber: 1000000,
			wantSize:   100,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			page, err := domain.NewResourcePage(nil, 0)
			if err != nil {
				t.Fatalf("NewResourcePage: %v", err)
			}
			repo := &fakeListRepository{page: page}
			useCase, err := app.NewListResources(repo)
			if err != nil {
				t.Fatalf("NewListResources: %v", err)
			}
			wantRequest, err := domain.NewResourcePageRequest(tc.wantNumber, tc.wantSize)
			if err != nil {
				t.Fatalf("NewResourcePageRequest: %v", err)
			}

			// SUT
			result, err := useCase.Execute(context.Background(), tc.query)

			// Assert
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if repo.gotRequest != wantRequest {
				t.Errorf("repository got page %d of size %d, want page %d of size %d",
					repo.gotRequest.Number(), repo.gotRequest.Size(), tc.wantNumber, tc.wantSize)
			}
			if result.Page != tc.wantNumber || result.PageSize != tc.wantSize {
				t.Errorf("result echoes page %d of size %d, want page %d of size %d",
					result.Page, result.PageSize, tc.wantNumber, tc.wantSize)
			}
		})
	}
}

// TestOutOfRangeOrMalformedPageIsRejected verifies invalid page values are rejected as invalid
// input with the page message and never reach the repository.
func TestOutOfRangeOrMalformedPageIsRejected(t *testing.T) {
	cases := []struct {
		name  string
		value string
	}{
		{"zero", "0"},
		{"above maximum", "1000001"},
		{"negative", "-1"},
		{"not a number", "abc"},
		{"decimal", "1.5"},
		{"empty", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			repo := &fakeListRepository{}
			useCase, err := app.NewListResources(repo)
			if err != nil {
				t.Fatalf("NewListResources: %v", err)
			}

			// SUT
			result, err := useCase.Execute(context.Background(), app.ListResourcesQuery{
				Page: stringPointer(tc.value),
			})

			// Assert
			assertAppError(t, err, app.KindInvalidInput, "invalid page")
			if repo.called {
				t.Error("repository was called for an invalid page")
			}
			if result.Page != 0 || result.PageSize != 0 || result.TotalCount != 0 {
				t.Errorf("Execute returned a result alongside the error: %+v", result)
			}
		})
	}
}

// TestOutOfRangeOrMalformedPageSizeIsRejected verifies invalid page_size values are rejected as
// invalid input with the page size message and never reach the repository.
func TestOutOfRangeOrMalformedPageSizeIsRejected(t *testing.T) {
	cases := []struct {
		name  string
		value string
	}{
		{"zero", "0"},
		{"above maximum", "1001"},
		{"negative", "-1"},
		{"not a number", "abc"},
		{"decimal", "1.5"},
		{"empty", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			repo := &fakeListRepository{}
			useCase, err := app.NewListResources(repo)
			if err != nil {
				t.Fatalf("NewListResources: %v", err)
			}

			// SUT
			result, err := useCase.Execute(context.Background(), app.ListResourcesQuery{
				PageSize: stringPointer(tc.value),
			})

			// Assert
			assertAppError(t, err, app.KindInvalidInput, "invalid page size")
			if repo.called {
				t.Error("repository was called for an invalid page size")
			}
			if result.Page != 0 || result.PageSize != 0 || result.TotalCount != 0 {
				t.Errorf("Execute returned a result alongside the error: %+v", result)
			}
		})
	}
}

// TestInvalidPageIsReportedFirst verifies that when both page and page_size are invalid, the page
// error is reported.
func TestInvalidPageIsReportedFirst(t *testing.T) {
	// Setup
	repo := &fakeListRepository{}
	useCase, err := app.NewListResources(repo)
	if err != nil {
		t.Fatalf("NewListResources: %v", err)
	}

	// SUT
	_, err = useCase.Execute(context.Background(), app.ListResourcesQuery{
		Page:     stringPointer("0"),
		PageSize: stringPointer("0"),
	})

	// Assert
	assertAppError(t, err, app.KindInvalidInput, "invalid page")
	if repo.called {
		t.Error("repository was called for an invalid page")
	}
}

// TestListResourcesReturnsTheRepositoryPage verifies Execute passes the page request to the
// repository unchanged and returns the page's resources and total with the page used.
func TestListResourcesReturnsTheRepositoryPage(t *testing.T) {
	// Setup
	urn, err := domain.NewResourceURN("acme", "document", "42")
	if err != nil {
		t.Fatalf("NewResourceURN: %v", err)
	}
	resource, err := domain.NewResource(urn)
	if err != nil {
		t.Fatalf("NewResource: %v", err)
	}
	page, err := domain.NewResourcePage([]*domain.Resource{resource}, 51)
	if err != nil {
		t.Fatalf("NewResourcePage: %v", err)
	}
	repo := &fakeListRepository{page: page}
	useCase, err := app.NewListResources(repo)
	if err != nil {
		t.Fatalf("NewListResources: %v", err)
	}
	wantRequest, err := domain.NewResourcePageRequest(2, 50)
	if err != nil {
		t.Fatalf("NewResourcePageRequest: %v", err)
	}

	// SUT
	result, err := useCase.Execute(context.Background(), app.ListResourcesQuery{
		Page:     stringPointer("2"),
		PageSize: stringPointer("50"),
	})

	// Assert
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if repo.gotRequest != wantRequest {
		t.Errorf("repository got page %d of size %d, want page 2 of size 50",
			repo.gotRequest.Number(), repo.gotRequest.Size())
	}
	if result.Page != 2 || result.PageSize != 50 || result.TotalCount != 51 {
		t.Errorf("result = page %d size %d total %d, want page 2 size 50 total 51",
			result.Page, result.PageSize, result.TotalCount)
	}
	if len(result.Resources) != 1 || result.Resources[0].URN() != urn {
		t.Errorf("result resources = %v, want only %s", result.Resources, urn)
	}
}

// TestListResourcesWrapsRepositoryErrors verifies repository failures are not an *app.Error and
// still wrap the cause.
func TestListResourcesWrapsRepositoryErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"invalid page", domain.ErrInvalidPageNumber},
		{"other failure", errors.New("database down")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Setup
			repo := &fakeListRepository{err: tc.err}
			useCase, err := app.NewListResources(repo)
			if err != nil {
				t.Fatalf("NewListResources: %v", err)
			}

			// SUT
			result, err := useCase.Execute(context.Background(), app.ListResourcesQuery{
				Page:     stringPointer("1"),
				PageSize: stringPointer("10"),
			})

			// Assert
			var appErr *app.Error
			if errors.As(err, &appErr) {
				t.Errorf("error = %v, want a plain error", err)
			}
			if !errors.Is(err, tc.err) {
				t.Errorf("error = %v, want it to wrap %v", err, tc.err)
			}
			if len(result.Resources) != 0 || result.Page != 0 || result.PageSize != 0 || result.TotalCount != 0 {
				t.Errorf("Execute returned a result alongside the error: %+v", result)
			}
		})
	}
}
