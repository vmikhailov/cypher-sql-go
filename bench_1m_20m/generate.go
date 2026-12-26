package main

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	_ "modernc.org/sqlite"
)

const (
	NumServices = 10_000
	NumDbs      = 5_000
	NumTopics   = 5_000
	NumClasses  = 200_000
	NumMethods  = 780_000
	TotalNodes  = NumServices + NumDbs + NumTopics + NumClasses + NumMethods // 1,000,000

	MethodCallsEdges = 9_450_000
	ClassDependsEdges = 9_450_000
)

var (
	layers     = []string{"Presentation", "Application", "Domain", "Infrastructure"}
	frameworks = []string{"aspnet", "express", "spring", "gin", "fastapi"}
	languages  = []string{"csharp", "typescript", "java", "go", "python"}
	dbEngines  = []string{"postgres", "sqlite", "mongodb", "mysql", "clickhouse"}
	brokers    = []string{"kafka", "rabbitmq"}
)

func main() {
	dataDir := "bench_data_20m"
	if len(os.Args) > 1 {
		dataDir = os.Args[1]
	}
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		panic(err)
	}

	fmt.Println("==========================================================================")
	fmt.Println("  GRAPH DATA GENERATOR: 1,000,000 NODES & 20,000,000 RELATIONSHIPS")
	fmt.Println("==========================================================================")
	fmt.Printf("Output directory: %s\n\n", dataDir)

	tStart := time.Now()

	// 1. Generate CSVs
	fmt.Println("--> [Step 1/3] Generating CSV datasets for DuckDB & LadybugDB...")
	generateCSVs(dataDir)

	// 2. Generate SQLite Database
	fmt.Println("\n--> [Step 2/3] Building SQLite 1M / 20M graph database...")
	sqliteDbPath := filepath.Join(dataDir, "bench_graph_1m_20m.db")
	buildSqliteDb(dataDir, sqliteDbPath)

	fmt.Println("\n==========================================================================")
	fmt.Printf("✓ ALL DATA GENERATION COMPLETED in %.2f s!\n", time.Since(tStart).Seconds())
	fmt.Println("==========================================================================")
}

func generateCSVs(dataDir string) {
	t0 := time.Now()

	// Node CSVs
	writeNodeCSV(filepath.Join(dataDir, "services.csv"), NumServices, func(i int) (string, string, string, string, string) {
		return "service_" + strconv.Itoa(i), "service_" + strconv.Itoa(i), layers[i%len(layers)], frameworks[i%len(frameworks)], languages[i%len(languages)]
	})
	writeNodeCSV(filepath.Join(dataDir, "databases.csv"), NumDbs, func(i int) (string, string, string, string, string) {
		return "db_" + strconv.Itoa(i), "database_" + strconv.Itoa(i), "Infrastructure", dbEngines[i%len(dbEngines)], "sql"
	})
	writeNodeCSV(filepath.Join(dataDir, "topics.csv"), NumTopics, func(i int) (string, string, string, string, string) {
		return "topic_" + strconv.Itoa(i), "topic_events_" + strconv.Itoa(i), "Infrastructure", brokers[i%len(brokers)], ""
	})
	writeNodeCSV(filepath.Join(dataDir, "classes.csv"), NumClasses, func(i int) (string, string, string, string, string) {
		return "class_" + strconv.Itoa(i), "OrderManagerClass_" + strconv.Itoa(i), "Domain", "", "csharp"
	})
	writeNodeCSV(filepath.Join(dataDir, "methods.csv"), NumMethods, func(i int) (string, string, string, string, string) {
		return "method_" + strconv.Itoa(i), "ExecuteProcessMethod_" + strconv.Itoa(i), "Domain", "", "csharp"
	})
	fmt.Printf("    * 1,000,000 Nodes CSVs created in %.2fs\n", time.Since(t0).Seconds())

	// Edge CSVs
	tEdges := time.Now()
	// 1. calls_service_service.csv: 5 per service = 50,000
	writeEdgeCSV(filepath.Join(dataDir, "calls_service_service.csv"), NumServices*5, func(idx int) (string, string) {
		s := idx / 5
		k := (idx % 5) + 1
		tgt := (s + k*17) % NumServices
		return "service_" + strconv.Itoa(s), "service_" + strconv.Itoa(tgt)
	})

	// 2. uses_db.csv: 3 per service = 30,000
	writeEdgeCSV(filepath.Join(dataDir, "uses_db.csv"), NumServices*3, func(idx int) (string, string) {
		s := idx / 3
		d := idx % 3
		dbIdx := (s*3 + d) % NumDbs
		return "service_" + strconv.Itoa(s), "db_" + strconv.Itoa(dbIdx)
	})

	// 3. produces.csv: 2 per service = 20,000
	writeEdgeCSV(filepath.Join(dataDir, "produces.csv"), NumServices*2, func(idx int) (string, string) {
		s := idx / 2
		topProd := (s*2 + (idx % 2)) % NumTopics
		return "service_" + strconv.Itoa(s), "topic_" + strconv.Itoa(topProd)
	})

	// 4. consumes.csv: 2 per service = 20,000
	writeEdgeCSV(filepath.Join(dataDir, "consumes.csv"), NumServices*2, func(idx int) (string, string) {
		s := idx / 2
		topCons := (s*2 + 1 + (idx % 2)) % NumTopics
		return "service_" + strconv.Itoa(s), "topic_" + strconv.Itoa(topCons)
	})

	// 5. contains_service_class.csv: 20 per service = 200,000
	writeEdgeCSV(filepath.Join(dataDir, "contains_service_class.csv"), NumServices*20, func(idx int) (string, string) {
		s := idx / 20
		c := idx % 20
		classIdx := (s*20 + c) % NumClasses
		return "service_" + strconv.Itoa(s), "class_" + strconv.Itoa(classIdx)
	})

	// 6. contains_class_method.csv: 780,000
	writeEdgeCSV(filepath.Join(dataDir, "contains_class_method.csv"), NumMethods, func(m int) (string, string) {
		classIdx := m % NumClasses
		return "class_" + strconv.Itoa(classIdx), "method_" + strconv.Itoa(m)
	})

	// 7. calls_method_method.csv: 9,450,000
	fmt.Print("    * Generating calls_method_method.csv (9,450,000 edges)... ")
	tSub := time.Now()
	writeEdgeCSV(filepath.Join(dataDir, "calls_method_method.csv"), MethodCallsEdges, func(idx int) (string, string) {
		srcM := idx % NumMethods
		tgtM := (idx*7 + 13) % NumMethods
		if srcM == tgtM {
			tgtM = (srcM + 1) % NumMethods
		}
		return "method_" + strconv.Itoa(srcM), "method_" + strconv.Itoa(tgtM)
	})
	fmt.Printf("DONE in %.2fs\n", time.Since(tSub).Seconds())

	// 8. depends_on.csv: 9,450,000
	fmt.Print("    * Generating depends_on.csv (9,450,000 edges)... ")
	tSub = time.Now()
	writeEdgeCSV(filepath.Join(dataDir, "depends_on.csv"), ClassDependsEdges, func(idx int) (string, string) {
		srcC := idx % NumClasses
		tgtC := (idx*11 + 19) % NumClasses
		if srcC == tgtC {
			tgtC = (srcC + 1) % NumClasses
		}
		return "class_" + strconv.Itoa(srcC), "class_" + strconv.Itoa(tgtC)
	})
	fmt.Printf("DONE in %.2fs\n", time.Since(tSub).Seconds())

	fmt.Printf("    * 20,000,000 Edges CSVs created in %.2fs\n", time.Since(tEdges).Seconds())
}

func writeNodeCSV(path string, count int, rowFn func(i int) (string, string, string, string, string)) {
	f, err := os.Create(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()

	w := bufio.NewWriterSize(f, 4*1024*1024)
	w.WriteString("id,name,layer,framework,language\n")

	for i := 0; i < count; i++ {
		id, name, layer, framework, language := rowFn(i)
		w.WriteString(id)
		w.WriteByte(',')
		w.WriteString(name)
		w.WriteByte(',')
		w.WriteString(layer)
		w.WriteByte(',')
		w.WriteString(framework)
		w.WriteByte(',')
		w.WriteString(language)
		w.WriteByte('\n')
	}
	w.Flush()
}

func writeEdgeCSV(path string, count int, rowFn func(i int) (string, string)) {
	f, err := os.Create(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()

	w := bufio.NewWriterSize(f, 4*1024*1024)
	w.WriteString("from,to\n")

	for i := 0; i < count; i++ {
		from, to := rowFn(i)
		w.WriteString(from)
		w.WriteByte(',')
		w.WriteString(to)
		w.WriteByte('\n')
	}
	w.Flush()
}

func buildSqliteDb(dataDir, dbPath string) {
	os.Remove(dbPath)

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		panic(err)
	}
	defer db.Close()

	// High throughput pragmas for bulk ingest
	pragmas := []string{
		"PRAGMA synchronous = OFF;",
		"PRAGMA journal_mode = OFF;",
		"PRAGMA cache_size = -2000000;", // 2 GB RAM cache
		"PRAGMA temp_store = MEMORY;",
		"PRAGMA locking_mode = EXCLUSIVE;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			panic(err)
		}
	}

	schema := `
		CREATE TABLE nodes (
			id TEXT PRIMARY KEY,
			kind TEXT NOT NULL,
			properties TEXT NOT NULL
		);
		CREATE TABLE edges (
			from_id TEXT NOT NULL,
			to_id TEXT NOT NULL,
			kind TEXT NOT NULL,
			properties TEXT NOT NULL
		);
	`
	if _, err := db.Exec(schema); err != nil {
		panic(err)
	}

	// 1. Insert Nodes
	tNodes := time.Now()
	fmt.Print("    * Inserting 1,000,000 nodes into SQLite... ")
	tx, err := db.Begin()
	if err != nil {
		panic(err)
	}
	stmtNode, err := tx.Prepare("INSERT INTO nodes (id, kind, properties) VALUES (?, ?, ?)")
	if err != nil {
		panic(err)
	}

	// Services
	for i := 0; i < NumServices; i++ {
		id := "service_" + strconv.Itoa(i)
		props, _ := json.Marshal(map[string]string{
			"id":        id,
			"name":      id,
			"layer":     layers[i%len(layers)],
			"framework": frameworks[i%len(frameworks)],
			"language":  languages[i%len(languages)],
		})
		stmtNode.Exec(id, "Service", string(props))
	}
	// Databases
	for i := 0; i < NumDbs; i++ {
		id := "db_" + strconv.Itoa(i)
		props, _ := json.Marshal(map[string]string{
			"id":        id,
			"name":      "database_" + strconv.Itoa(i),
			"layer":     "Infrastructure",
			"framework": dbEngines[i%len(dbEngines)],
			"language":  "sql",
		})
		stmtNode.Exec(id, "Database", string(props))
	}
	// Topics
	for i := 0; i < NumTopics; i++ {
		id := "topic_" + strconv.Itoa(i)
		props, _ := json.Marshal(map[string]string{
			"id":        id,
			"name":      "topic_events_" + strconv.Itoa(i),
			"layer":     "Infrastructure",
			"framework": brokers[i%len(brokers)],
		})
		stmtNode.Exec(id, "Topic", string(props))
	}
	// Classes
	for i := 0; i < NumClasses; i++ {
		id := "class_" + strconv.Itoa(i)
		props, _ := json.Marshal(map[string]string{
			"id":       id,
			"name":     "OrderManagerClass_" + strconv.Itoa(i),
			"layer":    "Domain",
			"language": "csharp",
		})
		stmtNode.Exec(id, "Class", string(props))
	}
	// Methods
	for i := 0; i < NumMethods; i++ {
		id := "method_" + strconv.Itoa(i)
		props, _ := json.Marshal(map[string]string{
			"id":       id,
			"name":     "ExecuteProcessMethod_" + strconv.Itoa(i),
			"layer":    "Domain",
			"language": "csharp",
		})
		stmtNode.Exec(id, "Method", string(props))
	}

	stmtNode.Close()
	if err := tx.Commit(); err != nil {
		panic(err)
	}
	fmt.Printf("DONE in %.2fs\n", time.Since(tNodes).Seconds())

	// 2. Insert Edges in Batches
	tEdges := time.Now()
	fmt.Println("    * Inserting 20,000,000 edges into SQLite (streaming batches)...")

	insertEdgesStream(db, "CALLS", NumServices*5, func(idx int) (string, string) {
		s := idx / 5
		k := (idx % 5) + 1
		tgt := (s + k*17) % NumServices
		return "service_" + strconv.Itoa(s), "service_" + strconv.Itoa(tgt)
	}, "CALLS (Service->Service)")

	insertEdgesStream(db, "USES_DB", NumServices*3, func(idx int) (string, string) {
		s := idx / 3
		d := idx % 3
		dbIdx := (s*3 + d) % NumDbs
		return "service_" + strconv.Itoa(s), "db_" + strconv.Itoa(dbIdx)
	}, "USES_DB (Service->Database)")

	insertEdgesStream(db, "PRODUCES", NumServices*2, func(idx int) (string, string) {
		s := idx / 2
		topProd := (s*2 + (idx % 2)) % NumTopics
		return "service_" + strconv.Itoa(s), "topic_" + strconv.Itoa(topProd)
	}, "PRODUCES (Service->Topic)")

	insertEdgesStream(db, "CONSUMES", NumServices*2, func(idx int) (string, string) {
		s := idx / 2
		topCons := (s*2 + 1 + (idx % 2)) % NumTopics
		return "service_" + strconv.Itoa(s), "topic_" + strconv.Itoa(topCons)
	}, "CONSUMES (Service->Topic)")

	insertEdgesStream(db, "CONTAINS", NumServices*20, func(idx int) (string, string) {
		s := idx / 20
		c := idx % 20
		classIdx := (s*20 + c) % NumClasses
		return "service_" + strconv.Itoa(s), "class_" + strconv.Itoa(classIdx)
	}, "CONTAINS (Service->Class)")

	insertEdgesStream(db, "CONTAINS", NumMethods, func(m int) (string, string) {
		classIdx := m % NumClasses
		return "class_" + strconv.Itoa(classIdx), "method_" + strconv.Itoa(m)
	}, "CONTAINS (Class->Method)")

	insertEdgesStream(db, "CALLS", MethodCallsEdges, func(idx int) (string, string) {
		srcM := idx % NumMethods
		tgtM := (idx*7 + 13) % NumMethods
		if srcM == tgtM {
			tgtM = (srcM + 1) % NumMethods
		}
		return "method_" + strconv.Itoa(srcM), "method_" + strconv.Itoa(tgtM)
	}, "CALLS (Method->Method: 9.45M)")

	insertEdgesStream(db, "DEPENDS_ON", ClassDependsEdges, func(idx int) (string, string) {
		srcC := idx % NumClasses
		tgtC := (idx*11 + 19) % NumClasses
		if srcC == tgtC {
			tgtC = (srcC + 1) % NumClasses
		}
		return "class_" + strconv.Itoa(srcC), "class_" + strconv.Itoa(tgtC)
	}, "DEPENDS_ON (Class->Class: 9.45M)")

	fmt.Printf("    * All 20,000,000 edges inserted in %.2fs\n", time.Since(tEdges).Seconds())

	// 3. Create Indexes & Analyze
	tIdx := time.Now()
	fmt.Print("    * Building B-Tree indexes on 20,000,000 edges... ")
	indexes := []string{
		"CREATE INDEX idx_edges_from_kind ON edges(from_id, kind);",
		"CREATE INDEX idx_edges_to_kind ON edges(to_id, kind);",
		"CREATE INDEX idx_nodes_kind ON nodes(kind);",
	}
	for _, idxSql := range indexes {
		if _, err := db.Exec(idxSql); err != nil {
			panic(err)
		}
	}
	fmt.Printf("DONE in %.2fs\n", time.Since(tIdx).Seconds())

	fmt.Print("    * Running ANALYZE for SQLite query planner... ")
	tAn := time.Now()
	if _, err := db.Exec("ANALYZE;"); err != nil {
		panic(err)
	}
	fmt.Printf("DONE in %.2fs\n", time.Since(tAn).Seconds())

	fi, err := os.Stat(dbPath)
	if err == nil {
		fmt.Printf("    * SQLite 1M/20M Database Size: %.2f MB\n", float64(fi.Size())/(1024*1024))
	}
}

func insertEdgesStream(db *sql.DB, kind string, count int, rowFn func(i int) (string, string), label string) {
	t0 := time.Now()
	batchSize := 200_000
	for start := 0; start < count; start += batchSize {
		end := start + batchSize
		if end > count {
			end = count
		}
		tx, err := db.Begin()
		if err != nil {
			panic(err)
		}
		stmt, err := tx.Prepare("INSERT INTO edges (from_id, to_id, kind, properties) VALUES (?, ?, ?, '{}')")
		if err != nil {
			panic(err)
		}
		for i := start; i < end; i++ {
			from, to := rowFn(i)
			stmt.Exec(from, to, kind)
		}
		stmt.Close()
		if err := tx.Commit(); err != nil {
			panic(err)
		}
	}
	fmt.Printf("      - %s: %s rows in %.2fs\n", label, formatInt(count), time.Since(t0).Seconds())
}

func formatInt(n int) string {
	s := strconv.Itoa(n)
	var res []byte
	l := len(s)
	for i, c := range []byte(s) {
		if i > 0 && (l-i)%3 == 0 {
			res = append(res, ',')
		}
		res = append(res, c)
	}
	return string(res)
}
