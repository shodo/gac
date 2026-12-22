package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shodo/gac/internal/authz/domain"
)

const (
	addResourceSQL = `INSERT INTO resources (urn_tenant, urn_type, urn_id)
		VALUES ($1, $2, $3)
		ON CONFLICT (urn_tenant, urn_type, urn_id) DO NOTHING`
	getResourceSQL = `SELECT urn_tenant, urn_type, urn_id FROM resources
		WHERE urn_tenant = $1 AND urn_type = $2 AND urn_id = $3`
	deleteResourceSQL = `DELETE FROM resources
		WHERE urn_tenant = $1 AND urn_type = $2 AND urn_id = $3`
	countResourcesSQL = `SELECT count(*) FROM resources`
	listResourcesSQL  = `SELECT urn_tenant, urn_type, urn_id FROM resources
		ORDER BY urn_tenant, urn_type, urn_id
		LIMIT $1 OFFSET $2`

	getResourceErrorFormat                 = "getting resource %s: %w"
	invalidStoredResourceErrorFormat       = "getting resource %s: stored resource is invalid: %v"
	listResourceErrorFormat                = "listing resources: %w"
	invalidStoredListedResourceErrorFormat = "listing resources: stored resource is invalid: %v"
)

// ResourceRepository stores resources in PostgreSQL, each under its resource URN.
type ResourceRepository struct {
	pool *pgxpool.Pool
}

// NewResourceRepository creates a resource repository backed by pool.
func NewResourceRepository(pool *pgxpool.Pool) (*ResourceRepository, error) {
	if pool == nil {
		return nil, errors.New("creating resource repository: pool is nil")
	}
	return &ResourceRepository{pool: pool}, nil
}

var _ domain.ResourceRepository = (*ResourceRepository)(nil)

// Add stores resource under its resource URN. It fails with
// domain.ErrResourceAlreadyExists when a resource with the same URN is already stored.
func (r *ResourceRepository) Add(ctx context.Context, resource *domain.Resource) error {
	if resource == nil {
		return errors.New("adding resource: resource is nil")
	}
	urn := resource.URN()
	if urn == (domain.ResourceURN{}) {
		return fmt.Errorf("adding resource: %w: resource URN is zero", domain.ErrInvalidResourceURN)
	}
	tag, err := r.pool.Exec(ctx, addResourceSQL, urn.Tenant(), urn.Type(), urn.ID())
	if err != nil {
		return fmt.Errorf("adding resource %s: %w", urn, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("adding resource %s: %w", urn, domain.ErrResourceAlreadyExists)
	}
	return nil
}

// Get returns the resource stored under urn, or a domain.ErrResourceNotFound error.
func (r *ResourceRepository) Get(ctx context.Context, urn domain.ResourceURN) (*domain.Resource, error) {
	if urn == (domain.ResourceURN{}) {
		return nil, fmt.Errorf("getting resource: %w: resource URN is zero", domain.ErrInvalidResourceURN)
	}
	var tenant, resourceType, id string
	err := r.pool.QueryRow(ctx, getResourceSQL, urn.Tenant(), urn.Type(), urn.ID()).Scan(&tenant, &resourceType, &id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf(getResourceErrorFormat, urn, domain.ErrResourceNotFound)
		}
		return nil, fmt.Errorf(getResourceErrorFormat, urn, err)
	}
	storedURN, err := domain.NewResourceURN(tenant, resourceType, id)
	if err != nil {
		return nil, fmt.Errorf(invalidStoredResourceErrorFormat, urn, err)
	}
	resource, err := domain.NewResource(storedURN)
	if err != nil {
		return nil, fmt.Errorf(invalidStoredResourceErrorFormat, urn, err)
	}
	return resource, nil
}

// Delete removes the resource stored under urn, or fails with domain.ErrResourceNotFound.
func (r *ResourceRepository) Delete(ctx context.Context, urn domain.ResourceURN) error {
	if urn == (domain.ResourceURN{}) {
		return fmt.Errorf("deleting resource: %w: resource URN is zero", domain.ErrInvalidResourceURN)
	}
	tag, err := r.pool.Exec(ctx, deleteResourceSQL, urn.Tenant(), urn.Type(), urn.ID())
	if err != nil {
		return fmt.Errorf("deleting resource %s: %w", urn, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("deleting resource %s: %w", urn, domain.ErrResourceNotFound)
	}
	return nil
}

// List returns one page of stored resources in URN order, with the total number stored.
func (r *ResourceRepository) List(ctx context.Context, request domain.ResourcePageRequest) (domain.ResourcePage, error) {
	if _, err := domain.NewResourcePageRequest(request.Number(), request.Size()); err != nil {
		return domain.ResourcePage{}, fmt.Errorf(listResourceErrorFormat, err)
	}

	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return domain.ResourcePage{}, fmt.Errorf("listing resources: beginning transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var totalCount int64
	if err := tx.QueryRow(ctx, countResourcesSQL).Scan(&totalCount); err != nil {
		return domain.ResourcePage{}, fmt.Errorf("listing resources: counting resources: %w", err)
	}

	rows, err := tx.Query(ctx, listResourcesSQL, request.Size(), request.Offset())
	if err != nil {
		return domain.ResourcePage{}, fmt.Errorf("listing resources: querying page: %w", err)
	}
	defer rows.Close()

	resources := make([]*domain.Resource, 0, request.Size())
	for rows.Next() {
		var tenant, resourceType, id string
		if err := rows.Scan(&tenant, &resourceType, &id); err != nil {
			return domain.ResourcePage{}, fmt.Errorf("listing resources: scanning row: %w", err)
		}
		urn, err := domain.NewResourceURN(tenant, resourceType, id)
		if err != nil {
			return domain.ResourcePage{}, fmt.Errorf(invalidStoredListedResourceErrorFormat, err)
		}
		resource, err := domain.NewResource(urn)
		if err != nil {
			return domain.ResourcePage{}, fmt.Errorf(invalidStoredListedResourceErrorFormat, err)
		}
		resources = append(resources, resource)
	}
	if err := rows.Err(); err != nil {
		return domain.ResourcePage{}, fmt.Errorf("listing resources: reading rows: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.ResourcePage{}, fmt.Errorf("listing resources: committing transaction: %w", err)
	}

	page, err := domain.NewResourcePage(resources, totalCount)
	if err != nil {
		return domain.ResourcePage{}, fmt.Errorf(listResourceErrorFormat, err)
	}
	return page, nil
}
