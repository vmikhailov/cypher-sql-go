package compiler

// PropertyType declares the canonical data type of a JSON property so dialects with
// text-returning JSON extraction (e.g. PostgreSQL `->>`) emit native typed SQL casts
// across projections, comparisons, aggregations (SUM/AVG/MIN/MAX), and ORDER BY.
type PropertyType string

const (
	PropString   PropertyType = "string"
	PropNumber   PropertyType = "number"
	PropInteger  PropertyType = "integer"
	PropBoolean  PropertyType = "boolean"
	PropDate     PropertyType = "date"
	PropDateTime PropertyType = "datetime"
)

// SchemaConfig defines physical table and column mappings for Cypher to SQL compilation.
type SchemaConfig struct {
	// Dialect is the database dialect for SQL generation (default: SQLiteDialect()).
	Dialect Dialect
	// NodesTable is the table name for vertices (default: "nodes").
	NodesTable string
	// EdgesTable is the table name for relationships (default: "edges").
	EdgesTable string
	// NodeIDCol is the primary key column for nodes (default: "id").
	NodeIDCol string
	// NodeKindCol is the label/type column for nodes (default: "kind").
	NodeKindCol string
	// NodePropsCol is the JSON properties column for nodes (default: "properties").
	NodePropsCol string
	// EdgeFromCol is the source vertex ID column for edges (default: "from_id").
	EdgeFromCol string
	// EdgeToCol is the target vertex ID column for edges (default: "to_id").
	EdgeToCol string
	// EdgeKindCol is the relationship type column for edges (default: "kind").
	EdgeKindCol string
	// EdgePropsCol is the JSON properties column for edges (default: "properties").
	EdgePropsCol string
	// NodePromotedProps maps Cypher property names (e.g. "rating", "quality") to physical columns
	// on NodesTable so the compiler emits direct column references instead of JSON extraction.
	NodePromotedProps map[string]string
	// EdgePromotedProps maps Cypher relationship property names (e.g. "weight") to physical columns
	// on EdgesTable so the compiler emits direct column references instead of JSON extraction.
	EdgePromotedProps map[string]string
	// PropertyTypes maps JSON property names (e.g. "forecasted_revenue_usd", "last_timesheet")
	// to their canonical PropertyType for schema-aware typed SQL extraction (e.g. PostgreSQL JSONB casts).
	PropertyTypes map[string]PropertyType
	// LabelResolver provides an optional hook to override SQL predicates for node labels.
	LabelResolver func(nodeVar, label string) (string, bool)
	// MaxPathTraversals caps the maximum number of recursive CTE rows for variable-length paths (default: 50000; <0 disables).
	MaxPathTraversals int
}

// DefaultMaxPathTraversals is the default safeguard cap on variable-length path expansion.
const DefaultMaxPathTraversals = 50000

// DefaultSchemaConfig returns the standard Universal Property Graph schema configuration for SQLite.
func DefaultSchemaConfig() SchemaConfig {
	return SchemaConfig{
		Dialect:           SQLiteDialect(),
		NodesTable:        "nodes",
		EdgesTable:        "edges",
		NodeIDCol:         "id",
		NodeKindCol:       "kind",
		NodePropsCol:      "properties",
		EdgeFromCol:       "from_id",
		EdgeToCol:         "to_id",
		EdgeKindCol:       "kind",
		EdgePropsCol:      "properties",
		MaxPathTraversals: DefaultMaxPathTraversals,
	}
}

// ClickHouseSchemaConfig returns a standard SchemaConfig tuned for ClickHouse.
func ClickHouseSchemaConfig() SchemaConfig {
	return SchemaConfig{
		Dialect:           ClickHouseDialect(),
		NodesTable:        "nodes",
		EdgesTable:        "edges",
		NodeIDCol:         "id",
		NodeKindCol:       "kind",
		NodePropsCol:      "properties",
		EdgeFromCol:       "from_id",
		EdgeToCol:         "to_id",
		EdgeKindCol:       "kind",
		EdgePropsCol:      "properties",
		MaxPathTraversals: DefaultMaxPathTraversals,
	}
}

// PostgresSchemaConfig returns a standard SchemaConfig tuned for PostgreSQL (JSONB).
func PostgresSchemaConfig() SchemaConfig {
	return SchemaConfig{
		Dialect:           PostgresDialect(),
		NodesTable:        "nodes",
		EdgesTable:        "edges",
		NodeIDCol:         "id",
		NodeKindCol:       "kind",
		NodePropsCol:      "properties",
		EdgeFromCol:       "from_id",
		EdgeToCol:         "to_id",
		EdgeKindCol:       "kind",
		EdgePropsCol:      "properties",
		MaxPathTraversals: DefaultMaxPathTraversals,
	}
}
