package compiler

import (
	"strconv"
	"strings"
)

// Dialect abstracts SQL differences between database engines (SQLite, ClickHouse, etc.).
type Dialect interface {
	// Name returns the dialect identifier ("sqlite", "clickhouse").
	Name() string

	// JSONExtract returns an expression extracting a property from a JSON column.
	JSONExtract(column, property string) string

	// JSONExtractNumber returns a numeric expression extracting a number property from a JSON column.
	JSONExtractNumber(column, property string) string

	// JSONExtractTyped returns a typed SQL expression extracting a property from a JSON column
	// according to its declared PropertyType (falling back to JSONExtract for strings/unknown).
	JSONExtractTyped(column, property string, typ PropertyType) string

	// ArrayAgg returns an aggregation expression collecting elements into an array.
	ArrayAgg(expr string, filter string, distinct bool) string

	// ArrayLiteral returns a literal array expression.
	ArrayLiteral(items ...string) string

	// JSONValid returns an expression checking if a string contains valid JSON.
	JSONValid(expr string) string

	// ArrayLength returns an expression measuring array length or string length.
	ArrayLength(expr string) string

	// ParamPlaceholder returns a parameter placeholder for query parameters.
	ParamPlaceholder(name string, index int) string

	// RenderCollectSubquery renders a correlated subquery collecting array items.
	RenderCollectSubquery(m *SubqueryModel) string

	// RenderQuantifier renders an any/all/none/single quantifier expression.
	RenderQuantifier(m *QuantifierModel) string

	// RenderListComprehension renders a list comprehension expression.
	RenderListComprehension(m *ListCompModel) string

	// InArray returns an expression testing if val is an element of array/list expr.
	InArray(val, list string) string

	// JSONObject returns an expression creating a JSON object or map from key-value pairs.
	JSONObject(pairs []KeyValuePair) string

	// RenderUnwind returns the table expression and join type for an UNWIND clause.
	RenderUnwind(expr, alias string, isFirst bool) (table, joinType string)
}

// KeyValuePair represents a key-value mapping for object/map constructors.
type KeyValuePair struct {
	Key   string
	Value string
}

// --- SQLite Dialect ---

type sqliteDialect struct{}

// SQLiteDialect returns the standard SQLite dialect.
func SQLiteDialect() Dialect {
	return &sqliteDialect{}
}

func (d *sqliteDialect) Name() string {
	return "sqlite"
}

func (d *sqliteDialect) JSONExtract(column, property string) string {
	return "json_extract(" + column + ", '$." + property + "')"
}

func (d *sqliteDialect) JSONExtractNumber(column, property string) string {
	return "json_extract(" + column + ", '$." + property + "')"
}

func (d *sqliteDialect) JSONExtractTyped(column, property string, typ PropertyType) string {
	return d.JSONExtract(column, property)
}

func (d *sqliteDialect) ArrayAgg(expr string, filter string, distinct bool) string {
	distinctStr := ""
	if distinct {
		distinctStr = "DISTINCT "
	}
	if filter != "" {
		return "json_group_array(" + distinctStr + expr + ") FILTER (WHERE " + filter + ")"
	}
	return "json_group_array(" + distinctStr + expr + ")"
}

func (d *sqliteDialect) ArrayLiteral(items ...string) string {
	return "json_array(" + strings.Join(items, ", ") + ")"
}

func (d *sqliteDialect) JSONValid(expr string) string {
	return "json_valid(" + expr + ")"
}

func (d *sqliteDialect) ArrayLength(expr string) string {
	return "CASE WHEN json_valid(" + expr + ") THEN json_array_length(" + expr + ") ELSE length(" + expr + ") END"
}

func (d *sqliteDialect) ParamPlaceholder(name string, index int) string {
	return "@" + name
}

func (d *sqliteDialect) InArray(val, list string) string {
	return val + " IN (SELECT value FROM json_each(" + list + "))"
}

func (d *sqliteDialect) RenderCollectSubquery(m *SubqueryModel) string {
	return renderTemplate(collectSubqueryTemplate, m)
}

func (d *sqliteDialect) RenderQuantifier(m *QuantifierModel) string {
	return renderTemplate(quantifierTemplate, m)
}

func (d *sqliteDialect) RenderListComprehension(m *ListCompModel) string {
	return renderTemplate(listCompTemplate, m)
}

func (d *sqliteDialect) JSONObject(pairs []KeyValuePair) string {
	var parts []string
	for _, p := range pairs {
		parts = append(parts, "'"+p.Key+"'", p.Value)
	}
	return "json_object(" + strings.Join(parts, ", ") + ")"
}

func (d *sqliteDialect) RenderUnwind(expr, alias string, isFirst bool) (table, joinType string) {
	if isFirst {
		return "json_each(" + expr + ")", ""
	}
	return "json_each(" + expr + ")", "CROSS JOIN"
}

// --- ClickHouse Dialect ---

type clickhouseDialect struct{}

// ClickHouseDialect returns a high-performance ClickHouse dialect.
func ClickHouseDialect() Dialect {
	return &clickhouseDialect{}
}

func (d *clickhouseDialect) Name() string {
	return "clickhouse"
}

func (d *clickhouseDialect) JSONExtract(column, property string) string {
	return "JSONExtractString(" + column + ", '" + property + "')"
}

func (d *clickhouseDialect) JSONExtractNumber(column, property string) string {
	return "JSONExtractFloat(" + column + ", '" + property + "')"
}

func (d *clickhouseDialect) JSONExtractTyped(column, property string, typ PropertyType) string {
	switch typ {
	case PropNumber, PropInteger:
		return d.JSONExtractNumber(column, property)
	case PropBoolean:
		return "JSONExtractBool(" + column + ", '" + property + "')"
	default:
		return d.JSONExtract(column, property)
	}
}

func (d *clickhouseDialect) ArrayAgg(expr string, filter string, distinct bool) string {
	if distinct {
		if filter != "" {
			return "groupArrayDistinctIf(" + expr + ", " + filter + ")"
		}
		return "groupArrayDistinct(" + expr + ")"
	}
	if filter != "" {
		return "groupArrayIf(" + expr + ", " + filter + ")"
	}
	return "groupArray(" + expr + ")"
}

func (d *clickhouseDialect) ArrayLiteral(items ...string) string {
	return "[" + strings.Join(items, ", ") + "]"
}

func (d *clickhouseDialect) JSONValid(expr string) string {
	return "isValidJSON(" + expr + ")"
}

func (d *clickhouseDialect) ArrayLength(expr string) string {
	return "length(" + expr + ")"
}

func (d *clickhouseDialect) ParamPlaceholder(name string, index int) string {
	return "{" + name + ":String}"
}

func (d *clickhouseDialect) InArray(val, list string) string {
	trimmed := strings.TrimSpace(list)
	if strings.HasPrefix(trimmed, "[") {
		return "has(" + trimmed + ", " + val + ")"
	}
	return "has(JSONExtract(" + list + ", 'Array(String)'), toString(" + val + "))"
}

func (d *clickhouseDialect) RenderCollectSubquery(m *SubqueryModel) string {
	distinctStr := ""
	if m.Distinct {
		distinctStr = "Distinct"
	}
	agg := "groupArray" + distinctStr + "If(" + m.Projection + ", " + m.Projection + " != '')"
	whereClause := ""
	if m.Where != "" {
		whereClause = " WHERE " + m.Where
	}
	return "(SELECT " + agg + " FROM " + m.FromJoins + whereClause + ")"
}

func (d *clickhouseDialect) RenderQuantifier(m *QuantifierModel) string {
	switch m.Quantifier {
	case "any":
		return "(EXISTS (SELECT 1 FROM (SELECT arrayJoin(JSONExtract(" + m.List +
			", 'Array(String)')) AS " + m.Var + ") WHERE " + m.Predicate + "))"
	case "none":
		return "(NOT EXISTS (SELECT 1 FROM (SELECT arrayJoin(JSONExtract(" + m.List +
			", 'Array(String)')) AS " + m.Var + ") WHERE " + m.Predicate + "))"
	case "all":
		return "(NOT EXISTS (SELECT 1 FROM (SELECT arrayJoin(JSONExtract(" + m.List +
			", 'Array(String)')) AS " + m.Var + ") WHERE NOT (" + m.Predicate + ")))"
	case "single":
		return "((SELECT count(1) FROM (SELECT arrayJoin(JSONExtract(" + m.List +
			", 'Array(String)')) AS " + m.Var + ") WHERE " + m.Predicate + ") = 1)"
	default:
		return "(EXISTS (SELECT 1 FROM (SELECT arrayJoin(JSONExtract(" + m.List +
			", 'Array(String)')) AS " + m.Var + ") WHERE " + m.Predicate + "))"
	}
}

func (d *clickhouseDialect) RenderListComprehension(m *ListCompModel) string {
	filterClause := ""
	if m.Filter != "" {
		filterClause = " WHERE " + m.Filter
	}
	return "(SELECT groupArray(" + m.Projection + ") FROM " +
		"(SELECT arrayJoin(JSONExtract(" + m.List + ", 'Array(String)')) AS " +
		m.Var + ")" + filterClause + ")"
}

func (d *clickhouseDialect) JSONObject(pairs []KeyValuePair) string {
	var parts []string
	for _, p := range pairs {
		parts = append(parts, "'"+p.Key+"'", "toString("+p.Value+")")
	}
	return "map(" + strings.Join(parts, ", ") + ")"
}

func (d *clickhouseDialect) RenderUnwind(expr, alias string, isFirst bool) (table, joinType string) {
	subq := "(SELECT arrayJoin(" + expr + ") AS " + alias + ")"
	if isFirst {
		return subq, ""
	}
	return subq, "CROSS JOIN"
}

// --- PostgreSQL Dialect ---

type postgresDialect struct{}

// PostgresDialect returns the PostgreSQL (JSONB) dialect implementation.
func PostgresDialect() Dialect {
	return &postgresDialect{}
}

func (d *postgresDialect) Name() string {
	return "postgres"
}

func (d *postgresDialect) JSONExtract(column, property string) string {
	return "((" + column + ")::jsonb->>'" + property + "')"
}

func (d *postgresDialect) JSONExtractNumber(column, property string) string {
	raw := d.JSONExtract(column, property)
	return "CASE WHEN " + raw + " ~ '^-?[0-9]+(\\.[0-9]+)?$' THEN (" + raw + ")::double precision END"
}

func (d *postgresDialect) JSONExtractTyped(column, property string, typ PropertyType) string {
	raw := d.JSONExtract(column, property)
	switch typ {
	case PropNumber, PropInteger:
		return d.JSONExtractNumber(column, property)
	case PropDate:
		return "CASE WHEN " + raw + " ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}' THEN LEFT(" + raw + ", 10)::date END"
	case PropDateTime:
		return "CASE WHEN " + raw + " ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}' THEN (" + raw + ")::timestamptz END"
	case PropBoolean:
		return "CASE WHEN LOWER(" + raw + ") IN ('true','false') THEN (" + raw + ")::boolean END"
	default:
		return raw
	}
}

func (d *postgresDialect) ArrayAgg(expr string, filter string, distinct bool) string {
	distinctStr := ""
	if distinct {
		distinctStr = "DISTINCT "
	}
	if filter != "" {
		return "COALESCE(jsonb_agg(" + distinctStr + expr + ") FILTER (WHERE " + filter + "), '[]'::jsonb)"
	}
	return "COALESCE(jsonb_agg(" + distinctStr + expr + "), '[]'::jsonb)"
}

func (d *postgresDialect) ArrayLiteral(items ...string) string {
	return "jsonb_build_array(" + strings.Join(items, ", ") + ")"
}

func (d *postgresDialect) JSONValid(expr string) string {
	return "(pg_typeof(" + expr + ")::text IN ('json', 'jsonb'))"
}

func (d *postgresDialect) ArrayLength(expr string) string {
	return "CASE WHEN jsonb_typeof(to_jsonb(" + expr + ")) = 'array' THEN jsonb_array_length(to_jsonb(" + expr + ")) ELSE length((" + expr + ")::text) END"
}

func (d *postgresDialect) ParamPlaceholder(name string, index int) string {
	return "$" + strconv.Itoa(index)
}

func (d *postgresDialect) InArray(val, list string) string {
	return "CAST(" + val + " AS TEXT) IN (SELECT jsonb_array_elements_text((" + list + ")::jsonb))"
}

func (d *postgresDialect) RenderCollectSubquery(m *SubqueryModel) string {
	distinctStr := ""
	if m.Distinct {
		distinctStr = "DISTINCT "
	}
	whereClause := ""
	if m.Where != "" {
		whereClause = " WHERE " + m.Where
	}
	return "(SELECT COALESCE(jsonb_agg(" + distinctStr + m.Projection + ") FILTER (WHERE " + m.Projection + " IS NOT NULL), '[]'::jsonb) FROM " + m.FromJoins + whereClause + ")"
}

func (d *postgresDialect) RenderQuantifier(m *QuantifierModel) string {
	from := "jsonb_array_elements_text(CASE WHEN jsonb_typeof((" + m.List + ")::jsonb) = 'array' THEN (" + m.List + ")::jsonb ELSE '[]'::jsonb END) AS " + m.Var + "(value)"
	switch m.Quantifier {
	case "any":
		return "(EXISTS (SELECT 1 FROM " + from + " WHERE " + m.Predicate + "))"
	case "none":
		return "(NOT EXISTS (SELECT 1 FROM " + from + " WHERE " + m.Predicate + "))"
	case "all":
		return "(NOT EXISTS (SELECT 1 FROM " + from + " WHERE NOT (" + m.Predicate + ")))"
	case "single":
		return "((SELECT COUNT(1) FROM " + from + " WHERE " + m.Predicate + ") = 1)"
	default:
		return "(EXISTS (SELECT 1 FROM " + from + " WHERE " + m.Predicate + "))"
	}
}

func (d *postgresDialect) RenderListComprehension(m *ListCompModel) string {
	from := "jsonb_array_elements_text(CASE WHEN jsonb_typeof((" + m.List + ")::jsonb) = 'array' THEN (" + m.List + ")::jsonb ELSE '[]'::jsonb END) AS " + m.Var + "(value)"
	filterClause := ""
	if m.Filter != "" {
		filterClause = " WHERE " + m.Filter
	}
	return "(SELECT COALESCE(jsonb_agg(" + m.Projection + "), '[]'::jsonb) FROM " + from + filterClause + ")"
}

func (d *postgresDialect) JSONObject(pairs []KeyValuePair) string {
	var parts []string
	for _, p := range pairs {
		parts = append(parts, "'"+p.Key+"'", p.Value)
	}
	return "jsonb_build_object(" + strings.Join(parts, ", ") + ")"
}

func (d *postgresDialect) RenderUnwind(expr, alias string, isFirst bool) (table, joinType string) {
	tbl := "(SELECT jsonb_array_elements_text((" + expr + ")::jsonb) AS value)"
	if isFirst {
		return tbl, ""
	}
	return tbl, "CROSS JOIN LATERAL"
}
