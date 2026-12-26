package test

import (
	"database/sql"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/vmikhailov/cypher-sql-go"
	_ "modernc.org/sqlite"
)

func setupACLTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ddl := `
	CREATE TABLE nodes (
		id TEXT PRIMARY KEY,
		kind TEXT NOT NULL,
		properties TEXT NOT NULL
	);
	CREATE TABLE edges (
		from_id TEXT NOT NULL,
		to_id TEXT NOT NULL,
		kind TEXT NOT NULL,
		properties TEXT NOT NULL DEFAULT '{}'
	);
	CREATE TABLE node_acl (
		node_id TEXT NOT NULL,
		subject_id TEXT NOT NULL,
		effect TEXT NOT NULL CHECK(effect IN ('allow', 'deny')),
		PRIMARY KEY (node_id, subject_id)
	);
	CREATE TABLE perms (
		entity_id TEXT NOT NULL,
		principal TEXT NOT NULL,
		rule TEXT NOT NULL,
		PRIMARY KEY (entity_id, principal)
	);
	`
	if _, err := db.Exec(ddl); err != nil {
		t.Fatalf("create schema: %v", err)
	}

	nodes := []struct {
		id, kind, props string
	}{
		{"a", "Person", `{"name":"Alice"}`},
		{"b", "Person", `{"name":"Bob"}`},
		{"c", "Person", `{"name":"Carol"}`},
		{"d", "Person", `{"name":"Dave"}`},
		{"secret", "Secret", `{"name":"TaxID"}`},
		{"unlisted", "Person", `{"name":"Ghost"}`}, // no ACL rows at all (default-deny)
	}
	for _, n := range nodes {
		if _, err := db.Exec(`INSERT INTO nodes(id, kind, properties) VALUES (?, ?, ?)`, n.id, n.kind, n.props); err != nil {
			t.Fatalf("insert node %s: %v", n.id, err)
		}
	}

	edges := []struct {
		from, to, kind string
	}{
		{"a", "secret", "HAS_SECRET"},
		{"secret", "c", "LINKS_TO"},
		{"a", "b", "KNOWS"},
		{"b", "d", "KNOWS"},
		{"d", "c", "KNOWS"},
		{"a", "unlisted", "KNOWS"},
		{"unlisted", "b", "KNOWS"},
	}
	for _, e := range edges {
		if _, err := db.Exec(`INSERT INTO edges(from_id, to_id, kind) VALUES (?, ?, ?)`, e.from, e.to, e.kind); err != nil {
			t.Fatalf("insert edge %s->%s: %v", e.from, e.to, e.kind)
		}
	}

	acls := []struct {
		nodeID, subj, effect string
	}{
		// Owner sees everything except unlisted (testing default-deny even for owner unless granted).
		{"a", "user:slava", "allow"},
		{"b", "user:slava", "allow"},
		{"c", "user:slava", "allow"},
		{"d", "user:slava", "allow"},
		{"secret", "user:slava", "allow"},

		// Group family sees a, b, c, d. Node 'a' granted to BOTH group:family and user:timur to test no row multiplication.
		{"a", "group:family", "allow"},
		{"a", "user:timur", "allow"},
		{"b", "group:family", "allow"},
		{"c", "group:family", "allow"},
		{"d", "group:family", "allow"},
		// Explicit deny for user:timur on 'd' overrides group:family allow.
		{"d", "user:timur", "deny"},
		// Explicit deny for user:timur on 'secret' even if allowed elsewhere.
		{"secret", "group:family", "allow"},
		{"secret", "user:timur", "deny"},
	}
	for _, a := range acls {
		if _, err := db.Exec(`INSERT INTO node_acl(node_id, subject_id, effect) VALUES (?, ?, ?)`, a.nodeID, a.subj, a.effect); err != nil {
			t.Fatalf("insert acl: %v", err)
		}
	}

	if _, err := db.Exec(`INSERT INTO perms(entity_id, principal, rule) VALUES ('a', 'role:reader', 'grant'), ('b', 'role:reader', 'grant'), ('b', 'user:bob', 'block')`); err != nil {
		t.Fatalf("insert perms: %v", err)
	}

	return db
}

func queryStrings(t *testing.T, db *sql.DB, cypher string, params map[string]any, cfg cyphersql.SchemaConfig) []string {
	t.Helper()
	compiled, err := cyphersql.CompileWithOptions(cypher, params, cfg)
	if err != nil {
		t.Fatalf("compile %q: %v", cypher, err)
	}
	rows, err := db.Query(compiled.SQL, compiled.NamedArgs()...)
	if err != nil {
		t.Fatalf("exec %q\nSQL: %s\nerr: %v", cypher, compiled.SQL, err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var val sql.NullString
		if err := rows.Scan(&val); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if val.Valid {
			out = append(out, val.String)
		} else {
			out = append(out, "<NULL>")
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows err: %v", err)
	}
	return out
}

func queryInt(t *testing.T, db *sql.DB, cypher string, params map[string]any, cfg cyphersql.SchemaConfig) int {
	t.Helper()
	compiled, err := cyphersql.CompileWithOptions(cypher, params, cfg)
	if err != nil {
		t.Fatalf("compile %q: %v", cypher, err)
	}
	var count int
	if err := db.QueryRow(compiled.SQL, compiled.NamedArgs()...).Scan(&count); err != nil {
		t.Fatalf("exec %q\nSQL: %s\nerr: %v", cypher, compiled.SQL, err)
	}
	return count
}

func TestACL_NilLeavesSQLUnchanged(t *testing.T) {
	compiled, err := cyphersql.Compile("MATCH (n:Person) RETURN n.id")
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if strings.Contains(compiled.SQL, "node_acl") || strings.Contains(compiled.SQL, "acl_subject_") {
		t.Fatalf("expected no ACL predicates when ACL is nil, got: %s", compiled.SQL)
	}
}

func TestACL_FailClosedWhenSubjectsEmpty(t *testing.T) {
	db := setupACLTestDB(t)
	for _, subjects := range [][]string{nil, {}} {
		cfg := cyphersql.DefaultSchemaConfig()
		cfg.ACL = &cyphersql.ACLConfig{Subjects: subjects}
		got := queryStrings(t, db, "MATCH (n) RETURN n.id", nil, cfg)
		if len(got) != 0 {
			t.Fatalf("subjects=%v: expected 0 rows (fail-closed), got %v", subjects, got)
		}
	}
}

func TestACL_AllowDenyAndNoRowMultiplication(t *testing.T) {
	db := setupACLTestDB(t)

	// Timur belongs to group:family AND has direct allow on 'a' (must appear once),
	// direct deny on 'd' and 'secret' (deny must override group allow), and 'unlisted' has no rule (default-deny).
	cfg := cyphersql.DefaultSchemaConfig()
	cfg.ACL = &cyphersql.ACLConfig{
		Subjects: []string{"user:timur", "group:family", "group:family"}, // duplicate subject tests dedupe
	}

	got := queryStrings(t, db, "MATCH (n) RETURN n.id ORDER BY n.id", nil, cfg)
	want := []string{"a", "b", "c"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("nodes: got %v, want %v", got, want)
	}

	// COUNT must equal 3 (no row multiplication even though 'a' has 2 matching allow rows).
	if cnt := queryInt(t, db, "MATCH (n) RETURN count(n)", nil, cfg); cnt != 3 {
		t.Fatalf("count(n): got %d, want 3", cnt)
	}

	// User params must coexist cleanly with ACL params.
	filtered := queryStrings(t, db, "MATCH (n:Person {name: $name}) RETURN n.id", map[string]any{"name": "Bob"}, cfg)
	if !reflect.DeepEqual(filtered, []string{"b"}) {
		t.Fatalf("filtered Bob: got %v, want [b]", filtered)
	}
	denied := queryStrings(t, db, "MATCH (n:Person {name: $name}) RETURN n.id", map[string]any{"name": "Dave"}, cfg)
	if len(denied) != 0 {
		t.Fatalf("filtered Dave should be denied, got %v", denied)
	}
}

func TestACL_EdgesAndOptionalMatch(t *testing.T) {
	db := setupACLTestDB(t)

	cfg := cyphersql.DefaultSchemaConfig()
	cfg.ACL = &cyphersql.ACLConfig{
		Subjects: []string{"user:timur", "group:family"},
	}

	// Only edge a->b has BOTH endpoints visible to timur (d, secret, unlisted are denied).
	edgeCount := queryInt(t, db, "MATCH (a)-[r]->(b) RETURN count(r)", nil, cfg)
	if edgeCount != 1 {
		t.Fatalf("visible edge count: got %d, want 1", edgeCount)
	}

	// OPTIONAL MATCH must preserve 'a' with NULL target when edges lead to denied nodes.
	opt := queryStrings(t, db,
		"MATCH (n:Person {id: 'a'}) OPTIONAL MATCH (n)-[:HAS_SECRET]->(s) RETURN s.id",
		nil, cfg,
	)
	if !reflect.DeepEqual(opt, []string{"<NULL>"}) {
		t.Fatalf("optional match to denied secret: got %v, want [<NULL>]", opt)
	}
}

func TestACL_VarLenBlocksTraversalThroughDeniedNodes(t *testing.T) {
	db := setupACLTestDB(t)

	// Path a -> secret -> c (2 hops) and a -> b -> d -> c (3 hops).
	// For slava: BOTH paths are accessible, so shortestPath a->c is reachable and 2-hop target includes c.
	slavaCfg := cyphersql.DefaultSchemaConfig()
	slavaCfg.ACL = &cyphersql.ACLConfig{Subjects: []string{"user:slava"}}
	slavaReached := queryStrings(t, db,
		"MATCH (a:Person {id: 'a'})-[*1..3]->(x) RETURN DISTINCT x.id ORDER BY x.id",
		nil, slavaCfg,
	)
	wantSlava := []string{"b", "c", "d", "secret"}
	if !reflect.DeepEqual(slavaReached, wantSlava) {
		t.Fatalf("slava varlen: got %v, want %v", slavaReached, wantSlava)
	}

	// For timur: 'secret' and 'd' are denied, so 'c' MUST NOT be reachable via a->secret->c OR a->b->d->c!
	timurCfg := cyphersql.DefaultSchemaConfig()
	timurCfg.ACL = &cyphersql.ACLConfig{Subjects: []string{"user:timur", "group:family"}}
	timurReached := queryStrings(t, db,
		"MATCH (a:Person {id: 'a'})-[*1..4]->(x) RETURN DISTINCT x.id ORDER BY x.id",
		nil, timurCfg,
	)
	wantTimur := []string{"b"}
	if !reflect.DeepEqual(timurReached, wantTimur) {
		t.Fatalf("timur varlen leaked through denied node: got %v, want %v", timurReached, wantTimur)
	}

	// Undirected varlen must also block traversal through denied 'secret' and 'unlisted' (cycle check prevents returning to 'a').
	timurUndir := queryStrings(t, db,
		"MATCH (a:Person {id: 'a'})-[*1..4]-(x) RETURN DISTINCT x.id ORDER BY x.id",
		nil, timurCfg,
	)
	wantTimurUndir := []string{"b"}
	if !reflect.DeepEqual(timurUndir, wantTimurUndir) {
		t.Fatalf("timur undirected varlen leaked: got %v, want %v", timurUndir, wantTimurUndir)
	}

	// For group:family (without timur's deny on 'd' and 'secret'), shortestPath reaches 'c' via depth 2.
	familyCfg := cyphersql.DefaultSchemaConfig()
	familyCfg.ACL = &cyphersql.ACLConfig{Subjects: []string{"group:family"}}
	familyDepth := queryInt(t, db,
		"MATCH (a:Person {id: 'a'})-[r*1..4]->(c:Person {id: 'c'}) RETURN min(length(r))",
		nil, familyCfg,
	)
	if familyDepth != 2 {
		t.Fatalf("family min hops a->c: got %d, want 2", familyDepth)
	}

	// Remove group:family's access to 'secret': shortest path MUST reroute via a->b->d->c (depth 3),
	// proving it does not leak the hidden 2-hop shortcut.
	if _, err := db.Exec(`DELETE FROM node_acl WHERE node_id = 'secret' AND subject_id = 'group:family'`); err != nil {
		t.Fatalf("delete acl: %v", err)
	}
	reroutedDepth := queryInt(t, db,
		"MATCH (a:Person {id: 'a'})-[r*1..4]->(c:Person {id: 'c'}) RETURN min(length(r))",
		nil, familyCfg,
	)
	if reroutedDepth != 3 {
		t.Fatalf("rerouted min hops without secret: got %d, want 3", reroutedDepth)
	}
}

func TestACL_ExistsAndCountSubqueriesNoOracleLeak(t *testing.T) {
	db := setupACLTestDB(t)

	timurCfg := cyphersql.DefaultSchemaConfig()
	timurCfg.ACL = &cyphersql.ACLConfig{Subjects: []string{"user:timur", "group:family"}}

	// EXISTS must return empty for denied HAS_SECRET target.
	hasSecret := queryStrings(t, db,
		"MATCH (n:Person {id: 'a'}) WHERE EXISTS { MATCH (n)-[:HAS_SECRET]->(s) } RETURN n.id",
		nil, timurCfg,
	)
	if len(hasSecret) != 0 {
		t.Fatalf("EXISTS leaked denied secret: got %v", hasSecret)
	}

	// COUNT subquery counts only allowed outgoing neighbors (only 'b', not 'secret' or 'unlisted').
	cnt := queryInt(t, db,
		"MATCH (n:Person {id: 'a'}) RETURN COUNT { MATCH (n)-->(x) }",
		nil, timurCfg,
	)
	if cnt != 1 {
		t.Fatalf("COUNT subquery: got %d, want 1", cnt)
	}
}

func TestACL_UnionAndCustomSchemaAndInjectionSafety(t *testing.T) {
	db := setupACLTestDB(t)

	timurCfg := cyphersql.DefaultSchemaConfig()
	timurCfg.ACL = &cyphersql.ACLConfig{Subjects: []string{"user:timur", "group:family"}}

	unionGot := queryStrings(t, db,
		"MATCH (n:Person {id: 'a'}) RETURN n.id UNION MATCH (n:Person {id: 'd'}) RETURN n.id UNION MATCH (n:Secret) RETURN n.id",
		nil, timurCfg,
	)
	sort.Strings(unionGot)
	if !reflect.DeepEqual(unionGot, []string{"a"}) {
		t.Fatalf("UNION leaked denied nodes: got %v, want [a]", unionGot)
	}

	// Custom ACL table / column names / effect values.
	customCfg := cyphersql.DefaultSchemaConfig()
	customCfg.ACL = &cyphersql.ACLConfig{
		Table:      "perms",
		NodeIDCol:  "entity_id",
		SubjectCol: "principal",
		EffectCol:  "rule",
		AllowValue: "grant",
		DenyValue:  "block",
		Subjects:   []string{"role:reader", "user:bob"},
	}
	customGot := queryStrings(t, db, "MATCH (n) RETURN n.id ORDER BY n.id", nil, customCfg)
	if !reflect.DeepEqual(customGot, []string{"a"}) {
		t.Fatalf("custom ACL schema: got %v, want [a]", customGot)
	}

	// Malicious identifier in ACLConfig must be rejected.
	badCfg := cyphersql.DefaultSchemaConfig()
	badCfg.ACL = &cyphersql.ACLConfig{
		Table:    "node_acl; DROP TABLE nodes--",
		Subjects: []string{"user:slava"},
	}
	if _, err := cyphersql.CompileWithSchema("MATCH (n) RETURN n.id", badCfg); err == nil {
		t.Fatalf("expected error for unsafe ACL table identifier")
	}

	// Malicious subject value must be safely parameterized and yield 0 rows.
	injCfg := cyphersql.DefaultSchemaConfig()
	injCfg.ACL = &cyphersql.ACLConfig{
		Subjects: []string{"x' OR '1'='1"},
	}
	compiled, err := cyphersql.CompileWithSchema("MATCH (n) RETURN n.id", injCfg)
	if err != nil {
		t.Fatalf("compile inj subject: %v", err)
	}
	if strings.Contains(compiled.SQL, "OR '1'='1") {
		t.Fatalf("subject string was interpolated into SQL: %s", compiled.SQL)
	}
	if got := queryStrings(t, db, "MATCH (n) RETURN n.id", nil, injCfg); len(got) != 0 {
		t.Fatalf("injection subject returned rows: %v", got)
	}
}

func TestACL_PostgresAndClickHousePlaceholders(t *testing.T) {
	pgCfg := cyphersql.PostgresSchemaConfig()
	pgCfg.ACL = &cyphersql.ACLConfig{Subjects: []string{"u:1", "g:fam"}}
	pgCompiled, err := cyphersql.CompileWithOptions(
		"MATCH (n:Person {name: $name}) RETURN n.id UNION MATCH (s:Secret) RETURN s.id",
		map[string]any{"name": "Alice"},
		pgCfg,
	)
	if err != nil {
		t.Fatalf("pg compile: %v", err)
	}
	args := pgCompiled.PositionalArgs()
	if len(args) != 3 {
		t.Fatalf("pg positional args: got %d (%v), want 3", len(args), args)
	}
	if !strings.Contains(pgCompiled.SQL, "$1") || !strings.Contains(pgCompiled.SQL, "$2") || !strings.Contains(pgCompiled.SQL, "$3") {
		t.Fatalf("pg SQL missing expected $1..$3 placeholders: %s", pgCompiled.SQL)
	}

	chCfg := cyphersql.ClickHouseSchemaConfig()
	chCfg.ACL = &cyphersql.ACLConfig{Subjects: []string{"u:1"}}
	chCompiled, err := cyphersql.CompileWithSchema("MATCH (n:Person) RETURN n.id", chCfg)
	if err != nil {
		t.Fatalf("ch compile: %v", err)
	}
	if !strings.Contains(chCompiled.SQL, "{acl_subject_0:String}") || chCompiled.Params["acl_subject_0"] != "u:1" {
		t.Fatalf("ch SQL/params mismatch: SQL=%s params=%v", chCompiled.SQL, chCompiled.Params)
	}
}

func TestACL_RejectsReservedParamShadowingAndLeak(t *testing.T) {
	cfg := cyphersql.DefaultSchemaConfig()
	cfg.ACL = &cyphersql.ACLConfig{Subjects: []string{"user:timur"}}

	// 1. Caller passing a parameter with reserved acl_subject_ prefix must be rejected.
	if _, err := cyphersql.CompileWithOptions(
		"MATCH (n:Secret) RETURN n.id",
		map[string]any{"acl_subject_0": "user:slava"},
		cfg,
	); err == nil {
		t.Fatalf("expected error when initialParams contains reserved acl_subject_0")
	}

	// 2. Case-insensitive reserved prefix in initialParams must also be rejected.
	if _, err := cyphersql.CompileWithOptions(
		"MATCH (n) RETURN n.id",
		map[string]any{"ACL_SUBJECT_0": "user:slava"},
		cfg,
	); err == nil {
		t.Fatalf("expected error for case-insensitive reserved ACL_SUBJECT_0 param")
	}

	// 3. Query referencing $acl_subject_0 (subject exfiltration or UNION shadowing) must be rejected.
	for _, q := range []string{
		"MATCH (n) RETURN $acl_subject_0",
		"MATCH (n:Secret) RETURN n.id UNION RETURN $acl_subject_0",
		"MATCH (n) WHERE EXISTS { MATCH (m) WHERE m.id = $acl_subject_0 } RETURN n.id",
	} {
		if _, err := cyphersql.CompileWithSchema(q, cfg); err == nil {
			t.Fatalf("expected error for query referencing reserved ACL param: %s", q)
		}
	}
}

func TestACL_RejectsIdenticalAllowAndDenyValues(t *testing.T) {
	cfg := cyphersql.DefaultSchemaConfig()
	cfg.ACL = &cyphersql.ACLConfig{
		AllowValue: "allow",
		DenyValue:  "ALLOW",
		Subjects:   []string{"user:slava"},
	}
	if _, err := cyphersql.CompileWithSchema("MATCH (n) RETURN n.id", cfg); err == nil {
		t.Fatalf("expected error when AllowValue and DenyValue are equal")
	}
}

func TestACL_DecomposedOptionalMatchPatternComprehensionAndCall(t *testing.T) {
	db := setupACLTestDB(t)
	timurCfg := cyphersql.DefaultSchemaConfig()
	timurCfg.ACL = &cyphersql.ACLConfig{Subjects: []string{"user:timur", "group:family"}}

	// 1. Decomposed multiple OPTIONAL MATCH branches (2+ optional branches aggregated with collect/count).
	compiled, err := cyphersql.CompileWithSchema(`
		MATCH (n:Person {id: 'a'})
		OPTIONAL MATCH (n)-[:KNOWS]->(k)
		OPTIONAL MATCH (n)-[:HAS_SECRET]->(s)
		RETURN count(k), count(s)
	`, timurCfg)
	if err != nil {
		t.Fatalf("compile decomposed optional match: %v", err)
	}
	var knowsCnt, secretCnt int
	if err := db.QueryRow(compiled.SQL, compiled.NamedArgs()...).Scan(&knowsCnt, &secretCnt); err != nil {
		t.Fatalf("exec decomposed optional match: %v\nSQL: %s", err, compiled.SQL)
	}
	// Timur sees only 'b' (not 'unlisted') and 0 secrets ('secret' is denied).
	if knowsCnt != 1 || secretCnt != 0 {
		t.Fatalf("decomposed optional match: got knows=%d secret=%d, want knows=1 secret=0", knowsCnt, secretCnt)
	}

	// 2. Pattern comprehension must filter out denied target nodes.
	pc := queryStrings(t, db,
		"MATCH (n:Person {id: 'a'}) RETURN [(n)-[:HAS_SECRET]->(s) | s.name]",
		nil, timurCfg,
	)
	if !reflect.DeepEqual(pc, []string{"[]"}) {
		t.Fatalf("pattern comprehension leaked denied secret: got %v, want [[]]", pc)
	}

	// 3. Bare PatternExpr in WHERE must not act as existence oracle for denied edges/nodes.
	bare := queryStrings(t, db,
		"MATCH (n:Person {id: 'a'}) WHERE (n)-[:HAS_SECRET]->() RETURN n.id",
		nil, timurCfg,
	)
	if len(bare) != 0 {
		t.Fatalf("bare PatternExpr leaked denied secret: got %v", bare)
	}

	// 4. CALL { ... } subquery must enforce ACL.
	callCnt := queryInt(t, db,
		"CALL { MATCH (s:Secret) RETURN count(s) AS sc } RETURN sc",
		nil, timurCfg,
	)
	if callCnt != 0 {
		t.Fatalf("CALL subquery leaked denied secret count: got %d, want 0", callCnt)
	}
}
