# resources Specification

## Purpose

Defines the resources gac authorizes users on: how a resource is identified by a URN made of a
tenant, a type and an id, and how that URN is validated, compared and written as text.

## Requirements

### Requirement: Resource URN parts
A resource URN SHALL be made of three parts: tenant, type and id. Each part SHALL be 1 to 64
characters long and contain only ASCII letters (`A`–`Z`, `a`–`z`), digits (`0`–`9`) and hyphens
(`-`). Any value meeting these rules is accepted: gac keeps no registry of tenants or types.

#### Scenario: Valid parts are accepted
- **WHEN** a resource URN is built from tenant `acme`, type `document` and id `Q3-report-2026`
- **THEN** it is created, with tenant `acme`, type `document` and id `Q3-report-2026`

#### Scenario: Parts of maximum length are accepted
- **WHEN** a resource URN is built from three parts of 64 characters each
- **THEN** it is created

#### Scenario: Unknown tenant and type are accepted
- **WHEN** a resource URN is built from tenant `t-never-seen`, type `x-unknown-kind` and id `1`
- **THEN** it is created

#### Scenario: Empty part is rejected
- **WHEN** a resource URN is built with an empty tenant, type or id
- **THEN** it is rejected with an error that names that part (`tenant`, `type` or `id`)

#### Scenario: Part longer than 64 characters is rejected
- **WHEN** a resource URN is built with a tenant, type or id of 65 characters
- **THEN** it is rejected with an error that names that part

#### Scenario: Part with a forbidden character is rejected
- **WHEN** a resource URN is built with a tenant, type or id containing `:`, `_`, `.`, `/`, a
  space or a non-ASCII letter such as `é`
- **THEN** it is rejected with an error that names that part

#### Scenario: First invalid part is named
- **WHEN** a resource URN is built with both an invalid tenant and an invalid id
- **THEN** it is rejected with an error that names `tenant`

### Requirement: Resource URN identity
Two resource URNs SHALL be equal if and only if their tenants, types and ids are equal.
Comparison SHALL be case-sensitive.

#### Scenario: Same parts are equal
- **WHEN** two resource URNs are built from tenant `acme`, type `document` and id `42`
- **THEN** they are equal

#### Scenario: Different part is not equal
- **WHEN** two resource URNs differ only in their tenant, only in their type, or only in their id
- **THEN** they are not equal

#### Scenario: Case matters
- **WHEN** one resource URN has type `document` and another has type `Document`, all other parts
  being equal
- **THEN** they are not equal

### Requirement: Resource URN text form
A resource URN SHALL format as `urn:gac:<tenant>:<type>:<id>`, with its parts unchanged.

#### Scenario: Canonical text form
- **WHEN** the resource URN with tenant `acme`, type `document` and id `Q3-report` is formatted
- **THEN** the text is `urn:gac:acme:document:Q3-report`

### Requirement: Parsing a resource URN
gac SHALL parse a text of the form `urn:gac:<tenant>:<type>:<id>` into a resource URN, applying the
part rules. The prefix `urn:gac:` SHALL match exactly, in lowercase. A text that does not parse
SHALL be rejected with an error naming the offending element: `prefix`, `tenant`, `type` or `id`.

#### Scenario: Valid text is parsed
- **WHEN** the text `urn:gac:acme:document:42` is parsed
- **THEN** the result has tenant `acme`, type `document` and id `42`

#### Scenario: Round trip
- **WHEN** a valid resource URN is formatted and the text is parsed back
- **THEN** the result is equal to the original resource URN

#### Scenario: Wrong prefix is rejected
- **WHEN** a text such as `urn:other:acme:document:42`, `URN:GAC:acme:document:42` or
  `acme:document:42` is parsed
- **THEN** it is rejected with an error that names `prefix`

#### Scenario: Missing part is rejected
- **WHEN** the text `urn:gac:acme:document` is parsed
- **THEN** it is rejected with an error that names `id`

#### Scenario: Empty part is rejected when parsing
- **WHEN** the text `urn:gac::document:42` is parsed
- **THEN** it is rejected with an error that names `tenant`

#### Scenario: Extra segment is rejected
- **WHEN** the text `urn:gac:acme:document:42:extra` is parsed
- **THEN** it is rejected with an error that names `id`

#### Scenario: Invalid part is rejected when parsing
- **WHEN** the text `urn:gac:acme:my_doc:42` is parsed
- **THEN** it is rejected with an error that names `type`

### Requirement: Resource identified by its URN
A resource SHALL be identified by a valid resource URN, which SHALL NOT change for the life of the
resource. A resource SHALL NOT exist without a valid resource URN.

#### Scenario: Resource is created from a URN
- **WHEN** a resource is created from the resource URN `urn:gac:acme:document:42`
- **THEN** the resource's URN is equal to `urn:gac:acme:document:42`

#### Scenario: Resource without a URN is rejected
- **WHEN** a resource is created from a resource URN that was never built or parsed (an empty
  identifier)
- **THEN** it is rejected with an error

### Requirement: Adding a resource
gac SHALL store a resource so that it can later be retrieved by its resource URN. Each resource URN
SHALL be stored at most once. Adding a resource whose resource URN is already stored SHALL fail with
a "resource already exists" error and SHALL leave the stored resource unchanged.

#### Scenario: Added resource can be retrieved
- **GIVEN** no resource with the URN `urn:gac:acme:document:42` is stored
- **WHEN** the resource `urn:gac:acme:document:42` is added
- **THEN** getting the resource `urn:gac:acme:document:42` returns a resource with that URN

#### Scenario: Adding a stored URN is rejected
- **GIVEN** the resource `urn:gac:acme:document:42` is stored
- **WHEN** a resource with the URN `urn:gac:acme:document:42` is added again
- **THEN** it fails with a "resource already exists" error
- **AND** the resource `urn:gac:acme:document:42` is still stored

#### Scenario: Concurrent adds of the same URN
- **GIVEN** no resource with the URN `urn:gac:acme:document:42` is stored
- **WHEN** two adds of the resource `urn:gac:acme:document:42` run at the same time
- **THEN** exactly one succeeds and the other fails with a "resource already exists" error

#### Scenario: URNs differing only in case are distinct resources
- **GIVEN** the resource `urn:gac:acme:document:42` is stored
- **WHEN** the resource `urn:gac:acme:Document:42` is added
- **THEN** it succeeds, and both resources can be retrieved by their own URN

#### Scenario: Parts of maximum length are stored
- **WHEN** a resource whose tenant, type and id are 64 characters each is added
- **THEN** getting it by its URN returns a resource with exactly that URN

### Requirement: Getting a resource by URN
gac SHALL return the stored resource whose resource URN is equal to the requested one. When no
resource with that URN is stored, gac SHALL fail with a "resource not found" error.

#### Scenario: Unknown URN is not found
- **GIVEN** no resource with the URN `urn:gac:acme:document:404` is stored
- **WHEN** the resource `urn:gac:acme:document:404` is requested
- **THEN** it fails with a "resource not found" error

#### Scenario: Only the requested resource is returned
- **GIVEN** the resources `urn:gac:acme:document:1` and `urn:gac:acme:document:2` are stored
- **WHEN** the resource `urn:gac:acme:document:2` is requested
- **THEN** the returned resource has the URN `urn:gac:acme:document:2`

### Requirement: Deleting a resource by URN
gac SHALL delete the stored resource whose resource URN is equal to the given one, and only that
resource. When no resource with that URN is stored, gac SHALL fail with a "resource not found"
error.

#### Scenario: Deleted resource is no longer found
- **GIVEN** the resources `urn:gac:acme:document:1` and `urn:gac:acme:document:2` are stored
- **WHEN** the resource `urn:gac:acme:document:1` is deleted
- **THEN** getting `urn:gac:acme:document:1` fails with a "resource not found" error
- **AND** getting `urn:gac:acme:document:2` still returns that resource

#### Scenario: Deleting an unknown URN is rejected
- **GIVEN** no resource with the URN `urn:gac:acme:document:404` is stored
- **WHEN** the resource `urn:gac:acme:document:404` is deleted
- **THEN** it fails with a "resource not found" error

#### Scenario: Deleted resource can be added again
- **GIVEN** the resource `urn:gac:acme:document:42` was added and then deleted
- **WHEN** the resource `urn:gac:acme:document:42` is added
- **THEN** it succeeds

### Requirement: Every storage failure has exactly one kind
When adding, getting or deleting a resource fails, gac SHALL report exactly one of these kinds of
error:

- "invalid resource URN": the given resource URN is not valid;
- "resource not found": no resource with the given URN is stored;
- "resource already exists": a resource with the given URN is already stored;
- "other failure": anything else, such as an unreachable database.

An error of one kind SHALL NOT also be recognisable as another kind.

#### Scenario: Errors are not mixed
- **GIVEN** only the resource `urn:gac:acme:document:42` is stored
- **WHEN** an operation fails as in the table
- **THEN** its error is of the listed kind and of no other kind

| Operation | Kind |
| --- | --- |
| get `urn:gac:acme:document:404` | resource not found |
| delete `urn:gac:acme:document:404` | resource not found |
| add `urn:gac:acme:document:42` | resource already exists |
| get, delete or add with an empty URN | invalid resource URN |

#### Scenario: Database failure is not reported as not found
- **GIVEN** the database cannot be reached
- **WHEN** a resource is requested
- **THEN** it fails with an error that is neither "resource not found", nor "resource already
  exists", nor "invalid resource URN"

### Requirement: Stored resource data obeys the URN limits
The database SHALL store the tenant, type and id of a resource separately and SHALL refuse a
resource whose tenant, type or id is empty or longer than 64 characters, even when the data does
not come from gac's domain code. Comparison of stored parts SHALL be case-sensitive.

#### Scenario: Database refuses a part that is too long
- **GIVEN** a database migrated by gac
- **WHEN** a resource with a tenant, type or id of 65 characters is written to it directly
- **THEN** the database refuses the write

#### Scenario: Database refuses an empty part
- **GIVEN** a database migrated by gac
- **WHEN** a resource with an empty tenant, type or id is written to it directly
- **THEN** the database refuses the write

#### Scenario: Database refuses a duplicate URN
- **GIVEN** a database migrated by gac that stores the resource `urn:gac:acme:document:42`
- **WHEN** a second resource with tenant `acme`, type `document` and id `42` is written to it
  directly
- **THEN** the database refuses the write

### Requirement: URN order
Resources SHALL be ordered by tenant, then type, then id, each part compared byte by byte (so an
uppercase letter comes before every lowercase letter, and a digit and `-` before both).

#### Scenario: Parts are compared in turn
- **WHEN** the resource URNs `urn:gac:beta:a:1`, `urn:gac:acme:document:2` and
  `urn:gac:acme:Document:3` are put in URN order
- **THEN** the order is `urn:gac:acme:Document:3`, `urn:gac:acme:document:2`, `urn:gac:beta:a:1`

#### Scenario: A shorter part comes before a longer one it starts
- **WHEN** the resource URNs `urn:gac:acme:doc-x:1` and `urn:gac:acme:doc:9` are put in URN order
- **THEN** the order is `urn:gac:acme:doc:9`, `urn:gac:acme:doc-x:1`

### Requirement: Listing resources in pages
gac SHALL list stored resources in URN order, one numbered page at a time: page `n` (from 1 to
1000000) of size `s` (from 1 to 1000) holds the resources at positions `(n-1)×s+1` to `n×s`. Each
page SHALL also give the number of resources stored, counted at the same moment as the page.

#### Scenario: First page
- **GIVEN** the resources `urn:gac:acme:document:1` to `urn:gac:acme:document:3` are stored
- **WHEN** page 1 of size 2 is listed
- **THEN** the page holds `urn:gac:acme:document:1` and `urn:gac:acme:document:2`, and the total
  count is 3

#### Scenario: Later page
- **GIVEN** the resources `urn:gac:acme:document:1` to `urn:gac:acme:document:3` are stored
- **WHEN** page 2 of size 2 is listed
- **THEN** the page holds only `urn:gac:acme:document:3`, and the total count is 3

#### Scenario: Page after the last one
- **GIVEN** the resources `urn:gac:acme:document:1` to `urn:gac:acme:document:3` are stored
- **WHEN** page 3 of size 2 is listed
- **THEN** the page is empty, and the total count is 3

#### Scenario: Listing an empty store
- **GIVEN** no resource is stored
- **WHEN** page 1 of size 10 is listed
- **THEN** the page is empty, and the total count is 0

#### Scenario: Page size out of range is rejected
- **WHEN** a page of size 0 or 1001 is requested
- **THEN** it is rejected with an "invalid page size" error

#### Scenario: Page number out of range is rejected
- **WHEN** page 0 or page 1000001 is requested
- **THEN** it is rejected with an "invalid page number" error

#### Scenario: Database failure while listing
- **GIVEN** the database cannot be reached
- **WHEN** resources are listed
- **THEN** it fails with an error that is neither "resource not found", nor "resource already
  exists", nor "invalid resource URN"
