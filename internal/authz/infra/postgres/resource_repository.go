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

	getResourceErrorFormat           = "getting resource %s: %w"
	invalidStoredResourceErrorFormat = "getting resource %s: stored resource is invalid: %v"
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
