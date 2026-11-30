package test

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/vmikhailov/cypher-sql-go"
	_ "modernc.org/sqlite"
)

func setupPromotedDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	ddl := `
		CREATE TABLE nodes (
			id TEXT PRIMARY KEY,
			kind TEXT NOT NULL,
			rating REAL DEFAULT 0,
			quality TEXT DEFAULT '',
			properties TEXT DEFAULT '{}'
		);
		CREATE TABLE edges (
			from_id TEXT NOT NULL,
			to_id TEXT NOT NULL,
			kind TEXT NOT NULL,
			weight REAL DEFAULT 1,
			properties TEXT DEFAULT '{}'
		);

		INSERT INTO nodes (id, kind, rating, quality, properties) VALUES
			('m1', 'Media', 8.7, '2160p', '{"title":"Interstellar"}'),
			('m2', 'Media', 7.4, '1080p', '{"title":"Armageddon"}'),
			('m3', 'Media', 8.8, '2160p', '{"title":"Inception"}'),
			('g1', 'Genre', 0, '', '{"name":"Sci-Fi"}');

		INSERT INTO edges (from_id, to_id, kind, weight, properties) VALUES
			('m1', 'g1', 'HAS_GENRE', 2.0, '{"note":"primary"}'),
			('m2', 'g1', 'HAS_GENRE', 1.0, '{"note":"secondary"}'),
			('m3', 'g1', 'HAS_GENRE', 2.0, '{"note":"primary"}');
	`
	if _, err := db.Exec(ddl); err != nil {
		t.Fatalf("seed db: %v", err)
	}
	return db
}

func TestPromotedProps_SQLiteMixedMode(t *testing.T) {
	db := setupPromotedDB(t)

	cfg := cyphersql.DefaultSchemaConfig()
	cfg.NodePromotedProps = map[string]string{
		"rating":  "rating",
		"quality": "quality",
	}
	cfg.EdgePromotedProps = map[string]string{
		"weight": "weight",
	}

	cypher := `
		MATCH (m:Media)-[r:HAS_GENRE]->(g:Genre)
		WHERE m.rating >= 8.0 AND m.quality = '2160p' AND r.weight >= 2.0
		RETURN m.title AS title, m.rating AS rating, r.weight AS weight, r.note AS note
		ORDER BY m.rating DESC
	`
	compiled, err := cyphersql.CompileWithOptions(cypher, nil, cfg)
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}

	// Promoted properties must NOT use json_extract
	for _, forbidden := range []string{
		"json_extract(m.properties, '$.rating')",
		"json_extract(m.properties, '$.quality')",
		"json_extract(r.properties, '$.weight')",
	} {
		if strings.Contains(compiled.SQL, forbidden) {
			t.Errorf("expected promoted property to bypass json_extract, found %q in SQL:\n%s", forbidden, compiled.SQL)
		}
	}
	// Non-promoted properties MUST still use json_extract
	for _, required := range []string{
		"json_extract(m.properties, '$.title')",
		"json_extract(r.properties, '$.note')",
		"m.rating",
		"m.quality",
		"r.weight",
	} {
		if !strings.Contains(compiled.SQL, required) {
			t.Errorf("expected %q in SQL:\n%s", required, compiled.SQL)
		}
	}

	rows, err := db.Query(compiled.SQL)
	if err != nil {
		t.Fatalf("execute SQL failed: %v\nSQL:\n%s", err, compiled.SQL)
	}
	defer rows.Close()

	type row struct {
		title  string
		rating float64
		weight float64
		note   string
	}
	var got []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.title, &r.rating, &r.weight, &r.note); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got = append(got, r)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 rows, got %d: %+v", len(got), got)
	}
	if got[0].title != "Inception" || got[0].rating != 8.8 || got[0].weight != 2.0 || got[0].note != "primary" {
		t.Errorf("unexpected first row: %+v", got[0])
	}
	if got[1].title != "Interstellar" || got[1].rating != 8.7 {
		t.Errorf("unexpected second row: %+v", got[1])
	}
}

func TestPromotedProps_InlineFiltersAndMapProjection(t *testing.T) {
	db := setupPromotedDB(t)

	cfg := cyphersql.DefaultSchemaConfig()
	cfg.NodePromotedProps = map[string]string{
		"rating":  "rating",
		"quality": "quality",
	}
	cfg.EdgePromotedProps = map[string]string{
		"weight": "weight",
	}

	cypher := `
		MATCH (m:Media {quality: '2160p'})-[r:HAS_GENRE {weight: 2}]->(g:Genre)
		RETURN m { .rating, .title } AS card
		ORDER BY m.rating DESC
		LIMIT 1
	`
	compiled, err := cyphersql.CompileWithOptions(cypher, nil, cfg)
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}

	if strings.Contains(compiled.SQL, "json_extract(m.properties, '$.quality')") {
		t.Errorf("inline node filter should use promoted column m.quality:\n%s", compiled.SQL)
	}
	if strings.Contains(compiled.SQL, "json_extract(r.properties, '$.weight')") {
		t.Errorf("inline rel filter should use promoted column r.weight:\n%s", compiled.SQL)
	}
	if strings.Contains(compiled.SQL, "json_extract(m.properties, '$.rating')") {
		t.Errorf("map projection should use promoted column m.rating:\n%s", compiled.SQL)
	}

	var raw string
	if err := db.QueryRow(compiled.SQL).Scan(&raw); err != nil {
		t.Fatalf("query failed: %v\nSQL:\n%s", err, compiled.SQL)
	}
	var card map[string]any
	if err := json.Unmarshal([]byte(raw), &card); err != nil {
		t.Fatalf("unmarshal card %q: %v", raw, err)
	}
	if card["title"] != "Inception" || card["rating"] != 8.8 {
		t.Errorf("unexpected map projection: %+v", card)
	}
}

func TestPromotedProps_AliasedColumnName(t *testing.T) {
	cfg := cyphersql.DefaultSchemaConfig()
	cfg.NodePromotedProps = map[string]string{
		"score": "imdb_rating",
	}
	cfg.EdgePromotedProps = map[string]string{
		"strength": "edge_weight",
	}

	cypher := `MATCH (m:Media)-[r:SIMILAR]->(o:Media) WHERE m.score > 7.5 AND r.strength >= 0.5 RETURN m.score, r.strength`
	compiled, err := cyphersql.CompileWithOptions(cypher, nil, cfg)
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	if !strings.Contains(compiled.SQL, "m.imdb_rating") {
		t.Errorf("expected m.imdb_rating in SQL:\n%s", compiled.SQL)
	}
	if !strings.Contains(compiled.SQL, "r.edge_weight") {
		t.Errorf("expected r.edge_weight in SQL:\n%s", compiled.SQL)
	}
}

func TestPromotedProps_ClickHouseDialect(t *testing.T) {
	cfg := cyphersql.ClickHouseSchemaConfig()
	cfg.NodePromotedProps = map[string]string{
		"rating": "rating",
	}
	cfg.EdgePromotedProps = map[string]string{
		"weight": "weight",
	}

	cypher := `MATCH (m:Media)-[r:HAS_GENRE]->(g:Genre) WHERE m.rating > 8.0 AND r.weight > 1 RETURN m.title, m.rating, r.weight`
	compiled, err := cyphersql.CompileWithOptions(cypher, nil, cfg)
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	if strings.Contains(compiled.SQL, "JSONExtractFloat(m.properties, 'rating')") ||
		strings.Contains(compiled.SQL, "JSONExtractString(m.properties, 'rating')") {
		t.Errorf("expected ClickHouse promoted node prop to bypass JSONExtract:\n%s", compiled.SQL)
	}
	if strings.Contains(compiled.SQL, "JSONExtractFloat(r.properties, 'weight')") ||
		strings.Contains(compiled.SQL, "JSONExtractString(r.properties, 'weight')") {
		t.Errorf("expected ClickHouse promoted edge prop to bypass JSONExtract:\n%s", compiled.SQL)
	}
	if !strings.Contains(compiled.SQL, "JSONExtractString(m.properties, 'title')") {
		t.Errorf("expected non-promoted ClickHouse prop to use JSONExtractString:\n%s", compiled.SQL)
	}
	if !strings.Contains(compiled.SQL, "m.rating") || !strings.Contains(compiled.SQL, "r.weight") {
		t.Errorf("expected direct m.rating and r.weight in ClickHouse SQL:\n%s", compiled.SQL)
	}
}

func TestPromotedProps_InvalidIdentifierRejected(t *testing.T) {
	cfg := cyphersql.DefaultSchemaConfig()
	cfg.NodePromotedProps = map[string]string{
		"rating": "rating; DROP TABLE nodes",
	}
	if _, err := cyphersql.CompileWithOptions(`MATCH (m:Media) RETURN m.rating`, nil, cfg); err == nil {
		t.Fatalf("expected error for unsafe NodePromotedProps column name, got nil")
	}

	cfg2 := cyphersql.DefaultSchemaConfig()
	cfg2.EdgePromotedProps = map[string]string{
		"weight": "weight OR 1=1",
	}
	if _, err := cyphersql.CompileWithOptions(`MATCH (a)-[r:E]->(b) RETURN r.weight`, nil, cfg2); err == nil {
		t.Fatalf("expected error for unsafe EdgePromotedProps column name, got nil")
	}
}
