# Spec Delta

## Purpose

Defines the attributes of resources that future policies will read: named, typed values, their JSON
form, their limits, how the attributes of a resource are read and changed atomically, and how they
are stored.

## ADDED Requirements

### Requirement: Attribute names
An attribute name SHALL be 1 to 64 characters long, start with an ASCII letter (`A`–`Z`,
`a`–`z`) and contain only ASCII letters, digits (`0`–`9`) and underscores (`_`). Names SHALL be
compared case-sensitively and SHALL never be normalized.

#### Scenario: Valid names are accepted
- **WHEN** attribute names `team`, `costCenter`, `max_level_2` and a name of 64 characters are built
- **THEN** each is created, unchanged

#### Scenario: Invalid names are rejected
- **WHEN** an attribute name is built that is empty, is 65 characters long, starts with a digit or
  `_`, or contains `-`, `.`, `:`, a space or a non-ASCII letter such as `é`
- **THEN** it is rejected with an "invalid attribute name" error

#### Scenario: Names differing only in case are distinct
- **WHEN** the attribute names `owner` and `Owner` are compared
- **THEN** they are not equal

### Requirement: Scalar attribute values
An attribute value SHALL be of one of the kinds `string`, `long`, `boolean`, `set` or `record`.
The scalar kinds are `string` (valid UTF-8 without the character U+0000), `long` (an integer from
-9007199254740991 to 9007199254740991, that is ±(2^53-1)) and `boolean`. Any other scalar SHALL be
rejected with an "invalid attribute value" error.

#### Scenario: Scalars within the rules are accepted
- **WHEN** the values string `""`, string `"R&D"`, long `9007199254740991`, long
  `-9007199254740991` and boolean `false` are built
- **THEN** each is created with its kind and value

#### Scenario: Long out of range is rejected
- **WHEN** a long value of `9007199254740992` or `-9007199254740992` is built
- **THEN** it is rejected with an "invalid attribute value" error

#### Scenario: String with U+0000 or invalid UTF-8 is rejected
- **WHEN** a string value containing U+0000, or a byte sequence that is not valid UTF-8, is built
- **THEN** it is rejected with an "invalid attribute value" error

### Requirement: Set attribute values
A `set` SHALL hold 0 to 100 distinct elements, all scalars of the same kind. Two sets SHALL be equal
when they hold the same elements, whatever their order.

#### Scenario: Set of one scalar kind is accepted
- **WHEN** sets of the strings `"a"` and `"b"`, of the longs `1` and `2`, and an empty set are built
- **THEN** each is created

#### Scenario: Mixed or nested set is rejected
- **WHEN** a set holding the string `"a"` and the long `1`, or holding a set or a record, is built
- **THEN** it is rejected with an "invalid attribute value" error

#### Scenario: Duplicate elements are rejected
- **WHEN** a set holding the string `"a"` twice is built
- **THEN** it is rejected with an "invalid attribute value" error

#### Scenario: Set of more than 100 elements is rejected
- **WHEN** a set of 101 distinct longs is built
- **THEN** it is rejected with an "invalid attribute value" error, while a set of 100 is created

#### Scenario: Order does not matter
- **WHEN** a set built from `"b"`, `"a"` is compared with a set built from `"a"`, `"b"`
- **THEN** they are equal

### Requirement: Record attribute values
A `record` SHALL map 0 or more field names to values of any kind, scalars, sets and records
included. Field names SHALL follow the attribute name rules. Records SHALL be nested at most 4
levels deep: a record is level 1, a record inside it level 2.

#### Scenario: Nested record is accepted
- **WHEN** a record with the field `geo` holding a record with the field `country` set to the string
  `"IT"` and the field `zones` set to a set of strings is built
- **THEN** it is created

#### Scenario: Empty record is accepted
- **WHEN** a record with no field is built
- **THEN** it is created

#### Scenario: Invalid field name is rejected
- **WHEN** a record with the field name `cost-center` is built
- **THEN** it is rejected with an "invalid attribute value" error

#### Scenario: Record nested too deep is rejected
- **WHEN** a record nested 5 levels deep is built
- **THEN** it is rejected with an "invalid attribute value" error, while one nested 4 levels deep
  is created

### Requirement: Attribute value size
An attribute value SHALL be at most 4096 bytes long in its JSON form. A larger value SHALL be
rejected with an "invalid attribute value" error.

#### Scenario: Value at the limit is accepted
- **WHEN** a string value whose JSON form is exactly 4096 bytes long is built
- **THEN** it is created

#### Scenario: Value over the limit is rejected
- **WHEN** a string value whose JSON form is 4097 bytes long, or a record whose JSON form exceeds
  4096 bytes, is built
- **THEN** it is rejected with an "invalid attribute value" error

### Requirement: Parsing an attribute value from JSON
gac SHALL parse a JSON text into an attribute value, inferring its kind: a JSON string is a
`string`, an integer literal a `long`, `true` or `false` a `boolean`, an array a `set`, an object a
`record`, applying the value rules. `null`, a number with a fraction or exponent, and an object with
a duplicate field name SHALL be rejected with an "invalid attribute value" error.

#### Scenario: Kinds are inferred from the JSON
- **WHEN** the JSON texts `"acme"`, `42`, `-7`, `true`, `["a","b"]` and `{"country":"IT"}` are parsed
- **THEN** the values are of kind `string`, `long`, `long`, `boolean`, `set` and `record`

#### Scenario: A quoted number stays a string
- **WHEN** the JSON text `"42"` is parsed
- **THEN** the value is the string `42`, not a long

#### Scenario: Null and non-integer numbers are rejected
- **WHEN** the JSON texts `null`, `3.0`, `3e0`, `1.5` and `-0.0` are parsed
- **THEN** each is rejected with an "invalid attribute value" error

#### Scenario: Duplicate field name is rejected
- **WHEN** the JSON text `{"a":1,"a":2}`, or `{"geo":{"a":1,"a":2}}`, is parsed
- **THEN** it is rejected with an "invalid attribute value" error

#### Scenario: Malformed JSON is rejected
- **WHEN** the JSON texts `{`, an empty text, and `1 2` are parsed
- **THEN** each is rejected with an "invalid attribute value" error

### Requirement: JSON form of an attribute value
gac SHALL write an attribute value as compact JSON: a set's elements sorted (strings byte by byte,
longs numerically, `false` before `true`) and a record's fields sorted by name byte by byte.
Parsing the JSON form of a value SHALL give back an equal value.

#### Scenario: Canonical form
- **WHEN** the value parsed from `{ "b" : ["y","x"], "a" : 1 }` is written as JSON
- **THEN** the text is `{"a":1,"b":["x","y"]}`

#### Scenario: Round trip
- **WHEN** a valid value of each kind is written as JSON and the text is parsed back
- **THEN** the result is equal to the original value

### Requirement: Attributes of a resource
gac SHALL keep for each stored resource a set of attributes, each a value under a distinct name, at
most 100 of them. A resource that has never had attributes SHALL have an empty set. Getting the
attributes of a resource URN that is not stored SHALL fail with a "resource not found" error.

#### Scenario: New resource has no attributes
- **GIVEN** the resource `urn:gac:acme:document:42` was just added
- **WHEN** its attributes are requested
- **THEN** they are empty

#### Scenario: Attributes of an unknown resource are not found
- **GIVEN** no resource with the URN `urn:gac:acme:document:404` is stored
- **WHEN** its attributes are requested
- **THEN** it fails with a "resource not found" error

### Requirement: Changing the attributes of a resource
gac SHALL change the attributes of a stored resource by applying a set of changes, each setting a
name to a value or removing a name. Either every change is applied, or none is and the error says
why. Removing an absent name SHALL be accepted. A set of changes that names an attribute twice SHALL
be rejected.

#### Scenario: Several attributes change at once
- **GIVEN** the resource `urn:gac:acme:document:42` has `team` `"A"` and `classification`
  `"confidential"`
- **WHEN** the changes "set `team` to `"B"`, set `classification` to `"public"`, remove `draft`"
  are applied
- **THEN** its attributes are exactly `team` `"B"` and `classification` `"public"`

#### Scenario: Removing an attribute
- **GIVEN** the resource `urn:gac:acme:document:42` has `team` `"A"` and `draft` `true`
- **WHEN** the change "remove `draft`" is applied
- **THEN** its attributes are exactly `team` `"A"`

#### Scenario: Too many attributes are rejected and nothing changes
- **GIVEN** the resource `urn:gac:acme:document:42` has 99 attributes
- **WHEN** changes setting two new attribute names are applied
- **THEN** it fails with a "too many attributes" error
- **AND** the resource still has exactly its 99 attributes, unchanged

#### Scenario: Setting and removing in one set of changes counts the result
- **GIVEN** the resource `urn:gac:acme:document:42` has 100 attributes
- **WHEN** changes removing one of them and setting one new name are applied
- **THEN** they are applied, and the resource has 100 attributes

#### Scenario: Name changed twice is rejected
- **WHEN** a set of changes both sets and removes `team`, or sets `team` twice
- **THEN** it is rejected with an "invalid attribute name" error, and nothing changes

#### Scenario: Changing the attributes of an unknown resource is not found
- **GIVEN** no resource with the URN `urn:gac:acme:document:404` is stored
- **WHEN** changes are applied to its attributes
- **THEN** it fails with a "resource not found" error

### Requirement: Concurrent changes are not lost
When two sets of changes are applied to the attributes of the same resource at the same time, gac
SHALL apply them one after the other: the result SHALL be the same as applying them in some order,
and the 100-attribute limit SHALL hold.

#### Scenario: Concurrent changes to different attributes both survive
- **GIVEN** the resource `urn:gac:acme:document:42` has no attributes
- **WHEN** "set `team` to `"A"`" and "set `owner` to `"alice"`" are applied at the same time
- **THEN** the resource has both `team` `"A"` and `owner` `"alice"`

#### Scenario: Concurrent changes cannot exceed the limit
- **GIVEN** the resource `urn:gac:acme:document:42` has 99 attributes
- **WHEN** two sets of changes, each setting a different new name, are applied at the same time
- **THEN** exactly one succeeds and the other fails with a "too many attributes" error

### Requirement: Attributes are deleted with their resource
Deleting a resource SHALL delete its attributes. A resource added again under the same URN SHALL
start with no attributes.

#### Scenario: Re-added resource has no attributes
- **GIVEN** the resource `urn:gac:acme:document:42` had the attribute `team` `"A"`, and was deleted
- **WHEN** the resource `urn:gac:acme:document:42` is added again and its attributes are requested
- **THEN** they are empty

### Requirement: Every attribute failure has exactly one kind
When reading or changing attributes fails, gac SHALL report exactly one of these kinds of error:
"invalid resource URN", "resource not found", "invalid attribute name", "invalid attribute value",
"too many attributes" or "other failure", such as an unreachable database.

#### Scenario: Errors are not mixed
- **WHEN** an operation fails as in the table
- **THEN** its error is of the listed kind and of no other kind

| Operation | Kind |
| --- | --- |
| get or change the attributes of `urn:gac:acme:document:404` (not stored) | resource not found |
| build the name `1team` | invalid attribute name |
| parse the JSON `3.0` | invalid attribute value |
| set a 101st attribute | too many attributes |

#### Scenario: Database failure is not reported as a domain error
- **GIVEN** the database cannot be reached
- **WHEN** the attributes of a resource are requested or changed
- **THEN** it fails with an error of none of the other kinds

### Requirement: Stored attribute data obeys the rules
The database SHALL refuse an attribute row whose name breaks the attribute name rules, whose JSON
type does not match its kind, that duplicates a name of the same resource, or that belongs to no
stored resource, even when the write does not come from gac's domain code.

#### Scenario: Database refuses an invalid name
- **GIVEN** a database migrated by gac that stores a resource
- **WHEN** an attribute of that resource named `cost-center`, or with an empty name, is written to
  it directly
- **THEN** the database refuses the write

#### Scenario: Database refuses a kind that does not match the value
- **GIVEN** a database migrated by gac that stores a resource
- **WHEN** an attribute of kind `long` with the JSON value `"42"` is written to it directly
- **THEN** the database refuses the write

#### Scenario: Database refuses a duplicate name
- **GIVEN** a database migrated by gac that stores a resource with the attribute `team`
- **WHEN** a second attribute `team` of the same resource is written to it directly
- **THEN** the database refuses the write

#### Scenario: Database refuses an attribute without a resource
- **GIVEN** a database migrated by gac
- **WHEN** an attribute that references no stored resource is written to it directly
- **THEN** the database refuses the write
