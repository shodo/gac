package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shodo/gac/internal/authz/domain"
)

const (
	getResourceAttributesSQL = `SELECT a.name, a.kind, a.value
		FROM resources r
		LEFT JOIN resource_attributes a ON a.resource_id = r.id
		WHERE r.urn_tenant = $1 AND r.urn_type = $2 AND r.urn_id = $3`
	lockResourceSQL = `SELECT id FROM resources
		WHERE urn_tenant = $1 AND urn_type = $2 AND urn_id = $3
		FOR NO KEY UPDATE`
	listAttributesByResourceSQL = `SELECT name, kind, value
		FROM resource_attributes
		WHERE resource_id = $1`
	deleteAttributesSQL = `DELETE FROM resource_attributes
		WHERE resource_id = $1 AND name = ANY($2::text[])`
	upsertAttributesSQL = `INSERT INTO resource_attributes (resource_id, name, kind, value)
		SELECT $1, t.name, t.kind, t.value
		FROM unnest($2::text[], $3::text[], $4::jsonb[]) AS t(name, kind, value)
		ON CONFLICT (resource_id, name) DO UPDATE
		SET kind = EXCLUDED.kind, value = EXCLUDED.value`

	gettingAttributesErrorFormat  = "getting attributes of %s: %w"
	updatingAttributesErrorFormat = "updating attributes of %s: %w"
	storedAttributeInvalidFormat  = "stored attribute is invalid: %v"

	rollbackTimeout = 1 * time.Second
)

// ResourceAttributesRepository stores the attributes of resources in PostgreSQL.
type ResourceAttributesRepository struct {
	pool *pgxpool.Pool
}

// NewResourceAttributesRepository creates a resource attributes repository backed by pool.
func NewResourceAttributesRepository(pool *pgxpool.Pool) (*ResourceAttributesRepository, error) {
	if pool == nil {
		return nil, errors.New("creating resource attributes repository: pool is nil")
	}
	return &ResourceAttributesRepository{pool: pool}, nil
}

var _ domain.ResourceAttributesRepository = (*ResourceAttributesRepository)(nil)

// Get returns the attributes stored for urn, or domain.ErrResourceNotFound when no resource has
// that URN.
func (r *ResourceAttributesRepository) Get(ctx context.Context, urn domain.ResourceURN) (*domain.ResourceAttributes, error) {
	if urn == (domain.ResourceURN{}) {
		return nil, fmt.Errorf("getting attributes: %w: resource URN is zero", domain.ErrInvalidResourceURN)
	}
	rows, err := r.pool.Query(ctx, getResourceAttributesSQL, urn.Tenant(), urn.Type(), urn.ID())
	if err != nil {
		return nil, fmt.Errorf(gettingAttributesErrorFormat, urn, err)
	}
	defer rows.Close()

	values := make(map[domain.AttributeName]domain.AttributeValue)
	foundResource := false
	for rows.Next() {
		foundResource = true
		var name, kind, value *string
		if err := rows.Scan(&name, &kind, &value); err != nil {
			return nil, fmt.Errorf(gettingAttributesErrorFormat, urn, fmt.Errorf("scanning stored attribute: %w", err))
		}
		if name == nil || kind == nil || value == nil {
			continue
		}
		attributeName, attributeValue, err := parseStoredAttribute(*name, *kind, *value)
		if err != nil {
			return nil, fmt.Errorf(gettingAttributesErrorFormat, urn, err)
		}
		values[attributeName] = attributeValue
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(gettingAttributesErrorFormat, urn, fmt.Errorf("reading stored attributes: %w", err))
	}
	if !foundResource {
		return nil, fmt.Errorf(gettingAttributesErrorFormat, urn, domain.ErrResourceNotFound)
	}
	attributes, err := domain.NewResourceAttributes(urn, values)
	if err != nil {
		return nil, fmt.Errorf(gettingAttributesErrorFormat, urn, fmt.Errorf(storedAttributeInvalidFormat, err))
	}
	return attributes, nil
}

// Update applies change to the attributes of urn under a lock on the resource and writes the
// result atomically. A missing resource fails with domain.ErrResourceNotFound, and an error from
// change is returned unchanged without writing anything.
func (r *ResourceAttributesRepository) Update(ctx context.Context, urn domain.ResourceURN, change func(*domain.ResourceAttributes) error) error {
	if urn == (domain.ResourceURN{}) {
		return fmt.Errorf("updating attributes: %w: resource URN is zero", domain.ErrInvalidResourceURN)
	}
	if change == nil {
		return errors.New("updating attributes: change is nil")
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return fmt.Errorf(updatingAttributesErrorFormat, urn, fmt.Errorf("beginning transaction: %w", err))
	}
	defer func() {
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
		defer cancel()
		_ = tx.Rollback(rollbackCtx)
	}()

	var resourceID pgtype.UUID
	err = tx.QueryRow(ctx, lockResourceSQL, urn.Tenant(), urn.Type(), urn.ID()).Scan(&resourceID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf(updatingAttributesErrorFormat, urn, domain.ErrResourceNotFound)
		}
		return fmt.Errorf(updatingAttributesErrorFormat, urn, fmt.Errorf("locking resource: %w", err))
	}

	oldValues, err := loadStoredAttributes(ctx, tx, resourceID)
	if err != nil {
		return fmt.Errorf(updatingAttributesErrorFormat, urn, err)
	}
	attributes, err := domain.NewResourceAttributes(urn, oldValues)
	if err != nil {
		return fmt.Errorf(updatingAttributesErrorFormat, urn, fmt.Errorf(storedAttributeInvalidFormat, err))
	}

	if err := change(attributes); err != nil {
		return err
	}

	removedNames := make([]string, 0)
	for name := range oldValues {
		if _, ok := attributes.Value(name); !ok {
			removedNames = append(removedNames, name.String())
		}
	}
	if len(removedNames) > 0 {
		if _, err := tx.Exec(ctx, deleteAttributesSQL, resourceID, removedNames); err != nil {
			return fmt.Errorf(updatingAttributesErrorFormat, urn, fmt.Errorf("deleting attributes: %w", err))
		}
	}

	changedNames := make([]string, 0)
	changedKinds := make([]string, 0)
	changedValues := make([]string, 0)
	for _, name := range attributes.Names() {
		value, _ := attributes.Value(name)
		old, ok := oldValues[name]
		if ok && old.Equal(value) {
			continue
		}
		data, err := value.MarshalJSON()
		if err != nil {
			return fmt.Errorf(updatingAttributesErrorFormat, urn, fmt.Errorf("marshaling attribute %s: %v", name, err))
		}
		changedNames = append(changedNames, name.String())
		changedKinds = append(changedKinds, value.Kind().String())
		changedValues = append(changedValues, string(data))
	}
	if len(changedNames) > 0 {
		if _, err := tx.Exec(ctx, upsertAttributesSQL, resourceID, changedNames, changedKinds, changedValues); err != nil {
			return fmt.Errorf(updatingAttributesErrorFormat, urn, fmt.Errorf("upserting attributes: %w", err))
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf(updatingAttributesErrorFormat, urn, fmt.Errorf("committing transaction: %w", err))
	}
	return nil
}

func loadStoredAttributes(ctx context.Context, tx pgx.Tx, resourceID pgtype.UUID) (map[domain.AttributeName]domain.AttributeValue, error) {
	rows, err := tx.Query(ctx, listAttributesByResourceSQL, resourceID)
	if err != nil {
		return nil, fmt.Errorf("querying stored attributes: %w", err)
	}
	defer rows.Close()

	values := make(map[domain.AttributeName]domain.AttributeValue)
	for rows.Next() {
		var name, kind, value string
		if err := rows.Scan(&name, &kind, &value); err != nil {
			return nil, fmt.Errorf("scanning stored attribute: %w", err)
		}
		attributeName, attributeValue, err := parseStoredAttribute(name, kind, value)
		if err != nil {
			return nil, err
		}
		values[attributeName] = attributeValue
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading stored attributes: %w", err)
	}
	return values, nil
}

func parseStoredAttribute(name, kind, value string) (domain.AttributeName, domain.AttributeValue, error) {
	attributeName, err := domain.NewAttributeName(name)
	if err != nil {
		return domain.AttributeName{}, domain.AttributeValue{}, fmt.Errorf(storedAttributeInvalidFormat, err)
	}
	attributeValue, err := domain.ParseAttributeValue([]byte(value))
	if err != nil {
		return domain.AttributeName{}, domain.AttributeValue{}, fmt.Errorf(storedAttributeInvalidFormat, err)
	}
	if kind != attributeValue.Kind().String() {
		return domain.AttributeName{}, domain.AttributeValue{}, fmt.Errorf(storedAttributeInvalidFormat, errors.New("kind does not match its JSON value"))
	}
	return attributeName, attributeValue, nil
}
