-- +goose Up
CREATE TABLE resource_attributes (
    id          uuid NOT NULL DEFAULT uuidv7(),
    resource_id uuid NOT NULL,
    name        varchar(64) COLLATE "C" NOT NULL,
    kind        varchar(16) NOT NULL,
    value       jsonb NOT NULL,
    CONSTRAINT resource_attributes_pkey PRIMARY KEY (id),
    CONSTRAINT resource_attributes_resource_fkey FOREIGN KEY (resource_id)
        REFERENCES resources (id) ON DELETE CASCADE,
    CONSTRAINT resource_attributes_name_key UNIQUE (resource_id, name),
    CONSTRAINT resource_attributes_name_valid CHECK (name ~ '^[A-Za-z][A-Za-z0-9_]*$'),
    CONSTRAINT resource_attributes_kind_matches_value CHECK (
        (kind = 'string'  AND jsonb_typeof(value) = 'string')  OR
        (kind = 'long'    AND jsonb_typeof(value) = 'number')  OR
        (kind = 'boolean' AND jsonb_typeof(value) = 'boolean') OR
        (kind = 'set'     AND jsonb_typeof(value) = 'array')   OR
        (kind = 'record'  AND jsonb_typeof(value) = 'object'))
);

-- +goose Down
DROP TABLE resource_attributes;
