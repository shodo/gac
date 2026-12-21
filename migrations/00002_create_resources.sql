-- +goose Up
CREATE TABLE resources (
    id         uuid NOT NULL DEFAULT uuidv7(),
    urn_tenant varchar(64) COLLATE "C" NOT NULL,
    urn_type   varchar(64) COLLATE "C" NOT NULL,
    urn_id     varchar(64) COLLATE "C" NOT NULL,
    CONSTRAINT resources_pkey PRIMARY KEY (id),
    CONSTRAINT resources_urn_key UNIQUE (urn_tenant, urn_type, urn_id),
    CONSTRAINT resources_urn_tenant_not_empty CHECK (urn_tenant <> ''),
    CONSTRAINT resources_urn_type_not_empty   CHECK (urn_type <> ''),
    CONSTRAINT resources_urn_id_not_empty     CHECK (urn_id <> '')
);

-- +goose Down
DROP TABLE resources;
