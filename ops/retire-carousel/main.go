// Run from the project root after stopping the old application:
// go run ./ops/retire-carousel          (read-only inventory)
// go run ./ops/retire-carousel --apply  (backup, drop table, remove exclusive files)
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"zeroone/db"
	setting "zeroone/pkg/settings"
)

func main() {
	apply := flag.Bool("apply", false, "back up and remove the retired carousel")
	flag.Parse()
	if err := run(*apply); err != nil {
		log.Fatal(err)
	}
}

func identifier(s string) string { return "`" + strings.ReplaceAll(s, "`", "``") + "`" }

func run(apply bool) error {
	if err := setting.Init(); err != nil {
		return err
	}
	if err := db.ConnectDB(); err != nil {
		return err
	}
	conn, err := db.DB.DB()
	if err != nil {
		return err
	}
	defer conn.Close()
	if !db.DB.Migrator().HasTable("banners") {
		fmt.Println("banners table already absent; no changes needed")
		return nil
	}
	var records []map[string]interface{}
	if err := db.DB.Table("banners").Find(&records).Error; err != nil {
		return err
	}
	for _, record := range records {
		for key, value := range record {
			if b, ok := value.([]byte); ok {
				record[key] = string(b)
			}
		}
	}
	var tableName, schema string
	if err := conn.QueryRow("SHOW CREATE TABLE banners").Scan(&tableName, &schema); err != nil {
		return err
	}
	type column struct{ TableName, ColumnName string }
	var columns []column
	if err := db.DB.Raw(`SELECT TABLE_NAME AS table_name, COLUMN_NAME AS column_name
		FROM information_schema.columns
		WHERE table_schema = DATABASE() AND table_name <> 'banners'
		AND data_type IN ('char','varchar','tinytext','text','mediumtext','longtext','json','blob','mediumblob','longblob')`).
		Scan(&columns).Error; err != nil {
		return err
	}
	root, err := filepath.Abs(".")
	if err != nil {
		return err
	}
	files := map[string][]byte{}
	candidates := []string{"/static/img/default-banner.svg"}
	for _, record := range records {
		raw, _ := record["img"].(string)
		candidates = append(candidates, raw)
	}
	for _, raw := range candidates {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || u.Host != "" || u.Scheme != "" {
			fmt.Printf("Preserved non-local or unsupported asset: %q\n", raw)
			continue
		}
		directory := ""
		switch {
		case strings.HasPrefix(u.Path, "/upload/images/"):
			directory = "upload/images"
		case strings.HasPrefix(u.Path, "/static/upload/images/"):
			directory = "static/upload/images"
		case u.Path == "/static/img/default-banner.svg":
			directory = "static/img"
		default:
			fmt.Printf("Preserved unsupported asset: %q\n", raw)
			continue
		}
		name := strings.TrimPrefix(u.Path, "/"+directory+"/")
		if name == "" || filepath.Base(name) != name || name == "." || name == ".." {
			return fmt.Errorf("unexpected image path: %q", raw)
		}
		relativePath := filepath.Join(directory, name)
		path := filepath.Join(root, relativePath)
		resolved, err := filepath.EvalSymlinks(path)
		if os.IsNotExist(err) {
			fmt.Printf("Asset already absent: %s\n", name)
			continue
		}
		if err != nil {
			return err
		}
		if resolved != path {
			fmt.Printf("Preserved symlink: %s\n", name)
			continue
		}
		shared := false
		for _, col := range columns {
			var count int64
			query := "SELECT COUNT(*) FROM " + identifier(col.TableName) +
				" WHERE LOCATE(?, " + identifier(col.ColumnName) + ") > 0"
			if err := conn.QueryRow(query, name).Scan(&count); err != nil {
				return err
			}
			if count > 0 {
				fmt.Printf("Preserved shared asset %s (%s.%s)\n", name, col.TableName, col.ColumnName)
				shared = true
				break
			}
		}
		if shared {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[relativePath] = data
	}
	fmt.Printf("Inventory: %d carousel rows, %d exclusive local assets\n", len(records), len(files))
	if !apply {
		fmt.Println("Dry run complete; nothing changed")
		return nil
	}
	backupDir := filepath.Join("backups", "retired-carousel-"+time.Now().Format("20060102-150405.000000000"))
	if err := os.MkdirAll(filepath.Join(backupDir, "images"), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(backupDir, "rows.json"), data, 0600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(backupDir, "schema.sql"), []byte(schema+";\n"), 0600); err != nil {
		return err
	}
	for path, data := range files {
		destination := filepath.Join(backupDir, "images", path)
		if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(destination, data, 0600); err != nil {
			return err
		}
	}
	if err := db.DB.Migrator().DropTable("banners"); err != nil {
		return err
	}
	for path := range files {
		if err := os.Remove(filepath.Join(root, path)); err != nil {
			return fmt.Errorf("table removed; asset cleanup failed (backup at %s): %w", backupDir, err)
		}
	}
	fmt.Printf("Removed banners table and %d assets; backup: %s\n", len(files), backupDir)
	return nil
}
